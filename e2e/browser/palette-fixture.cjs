const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { mkdir, readFile, writeFile } = require("node:fs/promises");
const net = require("node:net");
const path = require("node:path");

async function startServer(binary, root) {
  const port = await freePort();
  const url = `http://127.0.0.1:${port}`;
  const env = {
    ...process.env,
    HOME: root,
    USERPROFILE: root,
    APPDATA: path.join(root, "config"),
    LOCALAPPDATA: path.join(root, "local"),
    XDG_CONFIG_HOME: path.join(root, "config"),
    XDG_DATA_HOME: path.join(root, "data"),
    XDG_CACHE_HOME: path.join(root, "cache"),
    XDG_RUNTIME_DIR: root,
    TMPDIR: root,
    TMP: root,
    TEMP: root,
    MODKEEPER_TEST_NETWORK_POLICY: "loopback",
    MODKEEPER_SERVER_HOST: "127.0.0.1",
    MODKEEPER_SERVER_PORT: String(port),
  };
  const child = spawn(binary, [], { env, stdio: ["ignore", "pipe", "pipe"] });
  let log = "";
  child.stdout.on("data", (part) => (log += part));
  child.stderr.on("data", (part) => (log += part));
  let ended = false;
  const closed = new Promise((resolve) => {
    child.once("error", (error) => {
      log += String(error);
    });
    child.once("close", () => {
      ended = true;
      resolve();
    });
  });
  const server = {
    url,
    child,
    closed,
    get log() {
      return log;
    },
  };
  await waitFor(async () => {
    if (ended) throw new Error(`Server exited: ${log}`);
    return fetch(`${url}/`)
      .then((r) => r.ok)
      .catch(() => false);
  }, "server readiness").catch(async (error) => {
    await stopServer(server);
    throw error;
  });
  return server;
}

async function stopServer(server) {
  if (server.child.exitCode === null && server.child.signalCode === null) {
    let timer;
    server.child.once("close", () => clearTimeout(timer));
    timer = setTimeout(() => {
      if (server.child.exitCode === null && server.child.signalCode === null) server.child.kill("SIGKILL");
    }, 3000);
    server.child.kill("SIGTERM");
    await server.closed;
    clearTimeout(timer);
  }
}

async function command(server, name, input = null) {
  const response = await fetch(`${server.url}/api/command`, {
    method: "POST",
    headers: {
      "content-type": "application/json",
      origin: server.url,
      "x-modkeeper-request": "1",
    },
    body: JSON.stringify({ name, input }),
  });
  const reply = await response.json();
  assert.ok(response.ok && !reply.error, `${name}: ${JSON.stringify(reply)}`);
  return reply.result;
}

async function seed(server, root, archive) {
  const game = path.join(root, "game");
  const registry = path.join(game, "SPT", "user", "sptRegistry");
  await mkdir(registry, { recursive: true });
  await writeFile(path.join(game, "SPT", "SPT.Server.exe"), "fixture");
  await writeFile(path.join(game, "EscapeFromTarkov.exe"), "fixture");
  await writeFile(
    path.join(registry, "registry.json"),
    '{"SPT_Version":"SPT 4.0.11 - 278e72"}',
  );
  const workspace = await command(server, "CreateLibrary", { gameRoot: game });
  const id = workspace.libraries[0].id;
  assert.ok(
    id,
    `CreateLibrary returned no library: ${JSON.stringify(workspace)}`,
  );
  await command(server, "ActivateLibrary", { libraryId: id });
  const form = new FormData();
  form.append("file", new Blob([await readFile(archive)]), "fixture-mod.zip");
  const response = await fetch(`${server.url}/api/archive`, {
    method: "POST",
    headers: { origin: server.url, "x-modkeeper-request": "1" },
    body: form,
  });
  const upload = await response.json();
  assert.ok(
    response.ok && upload.path,
    `Archive upload: ${JSON.stringify(upload)}`,
  );
  const accepted = await command(server, "InstallModArchives", {
    taskId: "palette-fixture-install",
    libraryId: id,
    archivePaths: [upload.path],
  });
  assert.ok(accepted.accepted, "Archive install was not accepted");
  let mods;
  await waitFor(async () => {
    const current = await command(server, "GetLibraryWorkspace");
    mods = current.modsByLibraryId[id];
    return mods && mods.length === 1;
  }, "fixture archive installation");
  return { id, modName: mods[0].name };
}

async function setTheme(server, theme) {
  const settings = await command(server, "GetSettings");
  await command(server, "SaveSettings", { ...settings, theme });
}

async function waitFor(predicate, description) {
  const end = Date.now() + 30000;
  while (Date.now() < end) {
    if (await predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`Timed out waiting for ${description}`);
}

function freePort() {
  return new Promise((resolve, reject) => {
    const listener = net.createServer().once("error", reject);
    listener.listen(0, "127.0.0.1", () => {
      const port = listener.address().port;
      listener.close((error) => (error ? reject(error) : resolve(port)));
    });
  });
}

module.exports = { command, seed, setTheme, startServer, stopServer, waitFor };
