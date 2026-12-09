const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const fs = require("node:fs/promises");
const net = require("node:net");
const path = require("node:path");
const { chromium } = require("playwright");
const { startLoopbackBrowserProxy } = require("./network-guard.cjs");
const {
  seed,
  seedEmpty,
  verifyTraceAsset,
} = require("./library-pair-fixture.cjs");
const {
  assertStatusAlignment,
  saveFailure,
  differentPixels,
  verifySandbox,
  waitForCanvasLayout,
} = require("./library-pair-diagnostics.cjs");
const { selectWailsView } = require("./library-pair-wails.cjs");
const root = process.env.LIBRARY_PAIR_ROOT;
const output = process.env.LIBRARY_PAIR_OUTPUT;
const current = process.env.LIBRARY_PAIR_CURRENT;
assert.ok(root && output && current, "Run library-pair.sh");
async function main() {
  const state = path.join(root, "state");
  await fs.mkdir(state);
  const initial = await startServer(current, state);
  await verifyTraceAsset(initial).catch(async (error) => {
    await stop(initial);
    throw error;
  });
  const fixture = await seed(initial, state, command, headers, waitFor).finally(
    () => stop(initial),
  );
  const versions = [
    ["after", current],
    ["before", path.join(root, "before/build/bin/modkeeper-server")],
    ["wails", path.join(root, "wails-server")],
  ];
  for (const [name, binary] of versions) {
    const server = await startServer(binary, state);
    await verifyWorkspace(server, fixture, name).finally(() => stop(server));
  }
  const emptyState = path.join(root, "empty-state");
  await fs.mkdir(emptyState);
  const emptyServer = await startServer(current, emptyState);
  const emptyID = await seedEmpty(emptyServer, emptyState, command).finally(
    () => stop(emptyServer),
  );
  for (const [name, binary] of versions) {
    const server = await startServer(binary, emptyState);
    await verifyWorkspace(server, { id: emptyID, names: [] }, name).finally(
      () => stop(server),
    );
  }
  if (process.env.LIBRARY_PAIR_SEED_ONLY === "1") return;
  const browser = await startBrowser();
  await compare(browser, state, fixture, versions, emptyState).finally(() =>
    stop(browser),
  );
}
async function verifyWorkspace(server, fixture, version) {
  let workspace;
  if (version === "wails") {
    const response = await fetch(`${server.url}/wails/runtime`, {
      method: "POST",
      headers: {
        "content-type": "application/json",
        origin: server.url,
        "x-wails-client-id": "library-pair",
      },
      body: JSON.stringify({
        object: 0,
        method: 0,
        args: { "call-id": "library-pair", methodID: 188297059, args: [] },
      }),
    });
    workspace = await response.json();
    assert.ok(response.ok, JSON.stringify(workspace));
  } else workspace = await command(server, "GetLibraryWorkspace");
  assert.deepEqual(
    (workspace.modsByLibraryId[fixture.id] || []).map((m) => m.name).sort(),
    fixture.names,
  );
  console.log(`${version}: same ${fixture.names.length} installed mod names`);
}

async function compare(browser, state, fixture, versions, emptyState) {
  const targets = {};
  for (const theme of ["light", "dark"]) {
    const settingsServer = await startServer(current, state);
    await (async () => {
      const settings = await command(settingsServer, "GetSettings");
      await command(settingsServer, "SaveSettings", { ...settings, theme });
    })().finally(() => stop(settingsServer));
    for (const [version, binary] of versions) {
      const server = await startServer(binary, state);
      await capture(browser, server, fixture, version, theme, targets).finally(
        () => stop(server),
      );
    }
    const emptySettings = await startServer(current, emptyState);
    await (async () => {
      const settings = await command(emptySettings, "GetSettings");
      await command(emptySettings, "SaveSettings", { ...settings, theme });
    })().finally(() => stop(emptySettings));
    for (const [version, binary] of versions) {
      const server = await startServer(binary, emptyState);
      await captureEmpty(browser, server, version, theme).finally(() =>
        stop(server),
      );
    }
  }
}

async function captureEmpty(browser, server, version, theme) {
  const context = await browser.connection.newContext({
    viewport: { width: 1664, height: 1105 },
    deviceScaleFactor: 1,
  });
  await context.route("**/*", (route) =>
    new URL(route.request().url()).hostname === "127.0.0.1"
      ? route.continue()
      : route.abort(),
  );
  const page = await context.newPage();
  await (async () => {
    await page.goto(server.url);
    if (version === "wails") await page.getByText("0 mods installed").waitFor();
    else {
      await page.locator("canvas").waitFor();
      await waitFor(
        async () => (await page.screenshot()).length > 10000,
        "painted empty MyGo canvas",
      );
    }
    for (const [size, width, height] of [
      ["wide", 1664, 1105],
      ["compact", 800, 800],
      ["narrow", 350, 800],
    ]) {
      await page.setViewportSize({ width, height });
      await page.waitForTimeout(500);
      await page.screenshot({
        path: path.join(output, `${version}-${theme}-${size}-empty.png`),
      });
    }
  })()
    .catch(async (error) => {
      await saveFailure(page, output, version, theme, error);
      throw error;
    })
    .finally(() => context.close());
}

async function capture(browser, server, fixture, version, theme, targets) {
  const context = await browser.connection.newContext({
    viewport: { width: 1664, height: 1105 },
    deviceScaleFactor: 1,
  });
  await context.route("**/*", (route) =>
    new URL(route.request().url()).hostname === "127.0.0.1"
      ? route.continue()
      : route.abort(),
  );
  const page = await context.newPage();
  await (async () => {
    await page.goto(server.url);
    if (version === "wails")
      await page
        .getByText(fixture.names[0], { exact: false })
        .first()
        .waitFor();
    else {
      await page.locator("canvas").waitFor();
      await waitFor(
        async () => (await page.screenshot()).length > 10000,
        "painted MyGo canvas",
      );
    }
    await verifySandbox(browser);
    for (const [size, width, height] of [
      ["wide", 1664, 1105],
      ["compact", 800, 800],
      ["narrow", 350, 800],
    ]) {
      await page.setViewportSize({ width, height });
      if (version === "after")
        await waitForCanvasLayout(page, width, height, "grid", waitFor);
      if (version === "wails") await selectWailsView(page, "grid", waitFor);
      await page.waitForTimeout(500);
      const grid = await page.screenshot({
        path: path.join(output, `${version}-${theme}-${size}-grid.png`),
      });
      if (version === "wails") {
        await selectWailsView(page, "list", waitFor);
        const geometry = await page.locator("table").evaluate((table) => {
          const rect = (el) => {
            const r = el.getBoundingClientRect();
            return { x: r.x, y: r.y, width: r.width, height: r.height };
          };
          return {
            table: rect(table),
            headers: [...table.querySelectorAll("thead th")].map(rect),
            cells: [...table.querySelectorAll("tbody tr:first-child td")].map(
              rect,
            ),
            rows: table.querySelectorAll("tbody tr").length,
          };
        });
        assert.equal(geometry.rows, 75);
        for (let i = 0; i < 4; i++)
          assert.ok(
            Math.abs(geometry.headers[i].x - geometry.cells[i].x) < 1,
            `Wails header/cell ${i} differs`,
          );
        await fs.writeFile(
          path.join(output, `${version}-${theme}-${size}-geometry.json`),
          JSON.stringify(geometry, null, 2),
        );
      } else {
        const key = `${theme}-${size}`;
        let target;
        if (version === "after") {
          await waitFor(async () => {
            target = await page.evaluate(
              () => globalThis.__modkeeperLibraryGeometry?.["view.list"],
            );
            return (
              target?.width > 0 &&
              target.height > 0 &&
              target.x >= 0 &&
              target.y >= 0 &&
              target.x + target.width <= width &&
              target.y + target.height <= height
            );
          }, `${key} list button bounds`);
          targets[key] = target;
        } else {
          target = targets[key];
          assert.ok(target, `missing current list target for ${key}`);
          if (width < 700) target = { ...target, x: target.x + 12 };
        }
        await page.evaluate(() => {
          delete globalThis.__modkeeperLibraryGeometry;
        });
        await page.mouse.click(
          target.x + target.width / 2,
          target.y + target.height / 2,
        );
        if (version === "after") {
          await waitForCanvasLayout(page, width, height, "list", waitFor);
          const name = fixture.names[0];
          let geometry;
          await waitFor(async () => {
            geometry = await page.evaluate(
              () => globalThis.__modkeeperLibraryGeometry,
            );
            return (
              geometry?.["header.type"]?.width > 0 &&
              geometry?.[`row.${name}`]?.height > 0
            );
          }, `${key} rendered list`);
          const header = geometry["header.type"],
            type = geometry[`type.${name}`];
          const statusHeader = geometry["header.status"],
            status = geometry[`status.${name}`];
          const nameHeader = geometry["header.name"],
            nameCell = geometry[`name.${name}`];
          assert.ok(
            Math.abs(nameHeader.x - nameCell.x) <= 1,
            `${key} name misaligned: ${JSON.stringify({ nameHeader, nameCell })}`,
          );
          assert.ok(
            Math.abs(header.x - type.x) <= 1,
            `${key} type misaligned: ${JSON.stringify({ header, type })}`,
          );
          assertStatusAlignment(key, statusHeader, status);
          const row = geometry[`row.${name}`],
            check = geometry[`check.${name}`];
          assert.ok(
            check.x >= row.x && check.x + check.width <= row.x + row.width,
            `${key} check outside row`,
          );
          const toolbar = geometry.toolbar;
          for (const view of ["list", "grid", "icons"]) {
            const button = geometry[`view.${view}`];
            assert.ok(
              button.x >= toolbar.x &&
                button.x + button.width <= toolbar.x + toolbar.width + 1 &&
                button.y >= toolbar.y &&
                button.y + button.height <= toolbar.y + toolbar.height + 1,
              `${key} ${view} escapes toolbar`,
            );
          }
          await fs.writeFile(
            path.join(output, `${version}-${key}-geometry.json`),
            JSON.stringify(geometry, null, 2),
          );
        }
      }
      await page.waitForTimeout(300);
      const list = await page.screenshot({
        path: path.join(output, `${version}-${theme}-${size}-list.png`),
      });
      assert.ok(
        differentPixels(grid, list) > 1000,
        `${version}-${theme}-${size}: list did not change visible content`,
      );
      await page.mouse.move(width / 2, height / 2);
      await page.mouse.wheel(0, 1200);
      await page.waitForTimeout(400);
      await page.screenshot({
        path: path.join(output, `${version}-${theme}-${size}-scrolled.png`),
      });
      if (version === "wails") await selectWailsView(page, "grid", waitFor);
      else if (version === "after") {
        const target = await page.evaluate(
          () => globalThis.__modkeeperLibraryGeometry["view.grid"],
        );
        await page.mouse.click(
          target.x + target.width / 2,
          target.y + target.height / 2,
        );
      } else {
        const target = targets[`${theme}-${size}`];
        await page.mouse.click(
          target.x + (width < 700 ? 12 : 0) + target.width * 1.5,
          target.y + target.height / 2,
        );
      }
      await page.waitForTimeout(300);
    }
  })()
    .catch(async (error) => {
      await saveFailure(page, output, version, theme, error);
      throw error;
    })
    .finally(() => context.close());
}

async function startBrowser() {
  const executable = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE;
  assert.ok(executable, "Set PLAYWRIGHT_CHROMIUM_EXECUTABLE");
  const profile = await fs.mkdtemp(
    path.join(process.env.TMPDIR || "/tmp", "mk32b."),
  );
  const network = await startLoopbackBrowserProxy();
  const proc = launch(
    executable,
    [
      "--headless",
      "--disable-gpu",
      "--no-first-run",
      ...network.args,
      `--user-data-dir=${profile}`,
      "--remote-debugging-address=127.0.0.1",
      "--remote-debugging-port=0",
      "about:blank",
    ],
    {
      ...process.env,
      HOME: profile,
      XDG_RUNTIME_DIR: profile,
      TMPDIR: profile,
    },
  );
  proc.profile = profile;
  proc.network = network;
  let port;
  await waitFor(async () => {
    if (proc.ended) throw new Error(`Chromium exited: ${proc.log}`);
    port = Number(
      (
        await fs
          .readFile(path.join(profile, "DevToolsActivePort"), "utf8")
          .catch(() => "")
      ).split("\n")[0],
    );
    return port > 0;
  }, "sandboxed Chromium").catch(async (error) => {
    await stop(proc);
    throw error;
  });
  proc.connection = await chromium.connectOverCDP(`http://127.0.0.1:${port}`).catch(async (error) => {
    await stop(proc);
    throw error;
  });
  return proc;
}

async function startServer(binary, state) {
  const port = await freePort();
  const env = {
    ...process.env,
    HOME: state,
    USERPROFILE: state,
    APPDATA: path.join(state, "config"),
    LOCALAPPDATA: path.join(state, "local"),
    XDG_CONFIG_HOME: path.join(state, "config"),
    XDG_DATA_HOME: path.join(state, "data"),
    XDG_CACHE_HOME: path.join(state, "cache"),
    XDG_RUNTIME_DIR: state,
    TMPDIR: state,
    MODKEEPER_TEST_NETWORK_POLICY: "loopback",
    MODKEEPER_SERVER_HOST: "127.0.0.1",
    MODKEEPER_SERVER_PORT: String(port),
  };
  const proc = launch(binary, [], env);
  proc.url = `http://127.0.0.1:${port}`;
  await waitFor(async () => {
    if (proc.ended) throw new Error(`Server exited: ${proc.log}`);
    return fetch(proc.url)
      .then((r) => r.ok)
      .catch(() => false);
  }, "server readiness").catch(async (error) => {
    await stop(proc);
    throw error;
  });
  return proc;
}

function launch(binary, args, env) {
  const child = spawn(binary, args, { env, stdio: ["ignore", "pipe", "pipe"] });
  const proc = { child, log: "", ended: false };
  child.stdout.on("data", (data) => {
    proc.log += data;
  });
  child.stderr.on("data", (data) => {
    proc.log += data;
  });
  proc.closed = new Promise((resolve) => {
    child.once("error", (error) => {
      proc.log += String(error);
    });
    child.once("close", () => {
      proc.ended = true;
      resolve();
    });
  });
  return proc;
}

async function stop(proc) {
  if (proc.connection) await proc.connection.close();
  if (!proc.ended) {
    let timer;
    proc.child.once("close", () => clearTimeout(timer));
    timer = setTimeout(() => {
      if (proc.child.exitCode === null && proc.child.signalCode === null) proc.child.kill("SIGKILL");
    }, 3000);
    proc.child.kill("SIGTERM");
    await proc.closed;
    clearTimeout(timer);
  }
  if (proc.network) await proc.network.close();
  if (proc.profile) await fs.rm(proc.profile, { recursive: true, force: true });
}

function headers(server) {
  return { origin: server.url, "x-modkeeper-request": "1" };
}
async function command(server, name, input = null) {
  const response = await fetch(`${server.url}/api/command`, {
    method: "POST",
    headers: { ...headers(server), "content-type": "application/json" },
    body: JSON.stringify({ name, input }),
  });
  const reply = await response.json();
  assert.ok(response.ok && !reply.error, `${name}: ${JSON.stringify(reply)}`);
  return reply.result;
}
async function waitFor(predicate, description, timeout = 30000) {
  const end = Date.now() + timeout;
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
main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
