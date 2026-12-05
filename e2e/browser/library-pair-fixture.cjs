const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { crc32 } = require("node:zlib");

async function seedEmpty(server, state, command) {
  const game = path.join(state, "game");
  const registry = path.join(game, "SPT/user/sptRegistry");
  await fs.mkdir(registry, { recursive: true });
  await fs.writeFile(path.join(game, "SPT/SPT.Server.exe"), "fixture");
  await fs.writeFile(path.join(game, "EscapeFromTarkov.exe"), "fixture");
  await fs.writeFile(
    path.join(registry, "registry.json"),
    '{"SPT_Version":"SPT 4.0.11 - 278e72"}',
  );
  const workspace = await command(server, "CreateLibrary", { gameRoot: game });
  const id = workspace.libraries[0].id;
  await command(server, "ActivateLibrary", { libraryId: id });
  return id;
}

async function seed(server, state, command, headers, waitFor) {
  const id = await seedEmpty(server, state, command);
  const archivePaths = [];
  for (let i = 0; i < 75; i++) {
    const name = `Mod${String(i).padStart(2, "0")}${i === 0 ? "-A-very-long-name-for-testing-list-overflow-and-column-alignment" : ""}`;
    const form = new FormData();
    form.append("file", new Blob([archive(name)]), `${name}.zip`);
    const response = await fetch(`${server.url}/api/archive`, {
      method: "POST",
      headers: headers(server),
      body: form,
    });
    const upload = await response.json();
    assert.ok(
      response.ok && upload.path,
      `upload ${name}: ${JSON.stringify(upload)}`,
    );
    archivePaths.push(upload.path);
  }
  const receipt = await command(server, "InstallModArchives", {
    taskId: "library-pair-fixture",
    libraryId: id,
    archivePaths,
  });
  assert.ok(receipt.accepted, "install was not accepted");
  let mods;
  await waitFor(
    async () => {
      const w = await command(server, "GetLibraryWorkspace");
      mods = w.modsByLibraryId[id];
      return mods?.length === 75;
    },
    "75 installed mods",
    120000,
  );
  assert.ok(
    mods.some((mod) => mod.name.length > 50),
    "fixture needs a long name",
  );
  console.log(
    `Installed ${mods.length} real archives, including ${mods.find((m) => m.name.length > 50).name}`,
  );
  return { id, names: mods.map((m) => m.name).sort() };
}

// A minimal stored ZIP with a distinct client mod in each archive.
function archive(name) {
  const file = Buffer.from(`BepInEx/plugins/${name}/fixture.dll`);
  const data = Buffer.from(`fixture ${name}`);
  const local = Buffer.alloc(30);
  local.writeUInt32LE(0x04034b50, 0);
  local.writeUInt16LE(20, 4);
  local.writeUInt32LE(crc32(data), 14);
  local.writeUInt32LE(data.length, 18);
  local.writeUInt32LE(data.length, 22);
  local.writeUInt16LE(file.length, 26);
  const central = Buffer.alloc(46);
  central.writeUInt32LE(0x02014b50, 0);
  central.writeUInt16LE(20, 4);
  central.writeUInt16LE(20, 6);
  central.writeUInt32LE(crc32(data), 16);
  central.writeUInt32LE(data.length, 20);
  central.writeUInt32LE(data.length, 24);
  central.writeUInt16LE(file.length, 28);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(1, 8);
  end.writeUInt16LE(1, 10);
  end.writeUInt32LE(central.length + file.length, 12);
  end.writeUInt32LE(local.length + file.length + data.length, 16);
  return Buffer.concat([local, file, data, central, file, end]);
}

async function verifyTraceAsset(server) {
  const response = await fetch(`${server.url}/modkeeper.wasm`);
  assert.ok(response.ok, `WASM request returned ${response.status}`);
  const wasm = Buffer.from(await response.arrayBuffer());
  assert.ok(
    wasm.includes(Buffer.from("__modkeeperLibraryGeometry")),
    "served WASM is missing the library_pair trace; check build tags and embedding",
  );
  console.log("after: served WASM contains library_pair trace marker");
}

module.exports = { seed, seedEmpty, verifyTraceAsset };
