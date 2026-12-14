const { test } = require("node:test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { mkdir, mkdtemp, rm } = require("node:fs/promises");
const net = require("node:net");
const path = require("node:path");
const { chromium } = require("playwright");
const { PNG } = require("pngjs");
const {
  installLoopbackRequestGuard,
  startLoopbackBrowserProxy,
  requireGuardedE2EServer,
} = require("./network-guard.cjs");

// The MyGo browser renderer is a canvas. Measure the selected navigation
// indicator in its pixels, not DOM bounds from an unrelated overlay.
test("navigation collapse changes geometry after pointer, resize and keyboard input", async () => {
  assert.ok(
    process.env.MODKEEPER_E2E_BINARY,
    "Set MODKEEPER_E2E_BINARY to the built server",
  );
  assert.ok(
    process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE,
    "Set PLAYWRIGHT_CHROMIUM_EXECUTABLE",
  );
  const serverBinary = path.resolve(process.env.MODKEEPER_E2E_BINARY);
  requireGuardedE2EServer(serverBinary);
  const root = await mkdtemp(
    path.join(process.env.TMPDIR || "/tmp", "modkeeper-shell-"),
  );
  const port = await freePort();
  const url = `http://127.0.0.1:${port}`;
  const server = spawn(serverBinary, [], {
    env: {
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
    },
    stdio: "ignore",
  });
  const closed = new Promise((resolve) => server.once("close", resolve));
  let browser;
  let network;
  let page;
  let blockedNetworkRequests = [];
  await (async () => {
    await waitFor(async () =>
      fetch(`${url}/health`)
        .then((r) => r.ok)
        .catch(() => false),
    );
    network = await startLoopbackBrowserProxy();
    browser = await chromium.launch({
      executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE,
      chromiumSandbox: true,
      args: network.args,
      env: {
        ...process.env,
        HOME: root,
        XDG_CONFIG_HOME: path.join(root, "browser-config"),
        XDG_CACHE_HOME: path.join(root, "browser-cache"),
        TMPDIR: root,
      },
    });
    const context = await browser.newContext({
      viewport: { width: 1200, height: 800 },
      deviceScaleFactor: 1,
      serviceWorkers: "block",
    });
    blockedNetworkRequests = await installLoopbackRequestGuard(context);
    page = await context.newPage();
    const commandURL = `${url}/api/command`;
    const [settings] = await Promise.all([
      page.waitForResponse((response) => {
        const request = response.request();
        return (
          response.url() === commandURL &&
          request.method() === "POST" &&
          request.frame() === page.mainFrame() &&
          request.postDataJSON()?.name === "GetSettings"
        );
      }, { timeout: 15_000 }),
      page.goto(url, { waitUntil: "domcontentloaded" }),
    ]);
    assert.equal(
      settings.request().redirectedFrom(),
      null,
      "GetSettings followed a redirect",
    );
    assert.deepEqual(settings.request().postDataJSON(), {
      name: "GetSettings",
      input: null,
    });
    assert.equal(settings.status(), 200, "startup GetSettings failed");
    const { result, error } = await settings.json();
    assert.equal(error, "", "startup GetSettings returned an API error");
    assert.equal(
      result?.theme,
      "system",
      "startup GetSettings did not return fresh fixture settings",
    );
    await waitFor(() => navigationMatches(page, false));
    await page.mouse.click(24, 68);
    await waitFor(() => navigationMatches(page, true));
    await page.mouse.click(24, 68);
    await waitFor(() => navigationMatches(page, false));
    const focusedElement = await page.evaluate(() => {
      const active = document.activeElement;
      return active && `${active.tagName}#${active.id}.${active.className}`;
    });
    assert.ok(focusedElement, "collapse click left no active element");
    await page.setViewportSize({ width: 350, height: 800 });
    await waitFor(() => navigationMatches(page, false));
    assert.ok(
      await page.evaluate(() => {
        const active = document.activeElement;
        return active && `${active.tagName}#${active.id}.${active.className}`;
      }) === focusedElement,
      "resize moved focus away from the navigation control",
    );
    await page.setViewportSize({ width: 1200, height: 800 });
    await page.waitForTimeout(500);
    await page.keyboard.press("Enter");
    await waitFor(() => navigationMatches(page, true));
    const settingsNav = await page.evaluate(
      () => window.__modkeeperJourneyTrace?.["shell.nav.settings"],
    );
    assert.ok(settingsNav?.width > 0, "missing Settings navigation target");
    await page.mouse.click(
      settingsNav.x + settingsNav.width / 2,
      settingsNav.y + settingsNav.height / 2,
    );
    await waitFor(() => page.evaluate(
      () => window.__modkeeperJourneyTrace?.["settings.theme"]?.width > 0,
    ));
    assert.equal(
      await page.evaluate(() => window.__modkeeperJourneyTrace["settings.window-effects"]),
      undefined,
      "Windows-only window effects were rendered in browser Settings",
    );
    assert.deepEqual(
      blockedNetworkRequests,
      [],
      "browser attempted requests outside numeric loopback",
    );
  })()
    .catch(async (error) => {
      const artifacts = process.env.MODKEEPER_E2E_ARTIFACTS;
      if (page && artifacts) {
        await mkdir(artifacts, { recursive: true });
        await page
          .screenshot({ path: path.join(artifacts, "shell-failure.png") })
          .catch(() => {});
      }
      throw error;
    })
    .finally(async () => {
      if (browser) await browser.close();
      if (network) await network.close();
      server.kill("SIGTERM");
      await closed;
      await rm(root, { recursive: true, force: true });
    });
});

async function navigationMatches(page, expanded) {
  const image = PNG.sync.read(await page.screenshot());
  const pixel = (x) => {
    const i = (108 * image.width + x) * 4;
    return image.data.subarray(i, i + 3);
  };
  const [r, g, b] = pixel(7);
  return (
    r < 30 && g > 75 && g < 160 && b > 160 &&
    pixel(12).equals(pixel(150)) === expanded
  );
}

async function waitFor(predicate) {
  for (let i = 0; i < 100; i++) {
    if (await predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  assert.fail("Timed out waiting for expected server or navigation geometry");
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
