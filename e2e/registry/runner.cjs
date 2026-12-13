/* Fixture evidence only: the MyGo command endpoint is real; the Wails bridge is mocked. */
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { mkdir, readFile, writeFile } = require("node:fs/promises");
const net = require("node:net");
const path = require("node:path");
const readline = require("node:readline");
const { requireGuardedE2EServer, startLoopbackBrowserProxy } = require("../browser/network-guard.cjs");
const {
  configureWailsRegistryMock,
  prepareWailsRegistryFixture,
} = require("./wails-bridge.cjs");
const { closeTaskEventProxy, startTaskEventProxy } = require("./task-event-proxy.cjs");

const root = process.env.REGISTRY_ROOT;
const evidence = process.env.REGISTRY_EVIDENCE;
const children = [];
let browser;
let network;
let serverCount = 0;
const modeFile = path.join(root, "mode");

if (require.main === module) {
  main()
    .finally(cleanup)
    .catch((error) => {
      console.error(error);
      process.exitCode = 1;
    });
}

async function main() {
  await writeFile(modeFile, "populated");
  const fixture = start(path.join(root, "fixture"), [modeFile], process.env);
  const fixtureURL = await firstLine(fixture);
  assert.match(fixtureURL, /^http:\/\/127\.0\.0\.1:\d+$/);
  if (process.env.REGISTRY_PREFLIGHT === "1") {
    await preflight(fixtureURL);
    console.log("Preflight passed; browser was not launched");
    return;
  }

  const playwrightPath =
    process.env.REGISTRY_PLAYWRIGHT ||
    path.join(root, "wails/node_modules/playwright");
  const { chromium } = require(playwrightPath);
  network = await startLoopbackBrowserProxy();
  browser = await chromium.launchPersistentContext(
    path.join(root, "browser-profile"),
    browserLaunchOptions(process.env.CHROMIUM, network.args),
  );
  await browser.route("**/*", (route) => {
    const url = new URL(route.request().url());
    if (
      url.hostname === "127.0.0.1" ||
      url.protocol === "data:" ||
      url.protocol === "about:"
    )
      return route.continue();
    return route.abort();
  });
  const sandboxPage = await browser.newPage();
  await sandboxPage.goto("about:blank");
  await checkSandbox(path.join(root, "browser-profile"));
  await sandboxPage.close();
  if (process.env.REGISTRY_TASK_ONLY === "1") {
    assert.ok(process.env.MODKEEPER_E2E_BINARY, "Set MODKEEPER_E2E_BINARY to the guarded server");
    const binary = path.resolve(process.env.MODKEEPER_E2E_BINARY);
    requireGuardedE2EServer(binary);
    const mygo = await startServer("mygo", binary);
    await seed(mygo.url, fixtureURL);
    await captureTaskCenterFixture(browser, mygo.url);
    await stop(mygo.child);
    return;
  }
  if (process.env.REGISTRY_SCREEN_ONLY === "1") {
    assert.ok(process.env.MODKEEPER_E2E_BINARY, "Set MODKEEPER_E2E_BINARY to the guarded server");
    const binary = path.resolve(process.env.MODKEEPER_E2E_BINARY);
    requireGuardedE2EServer(binary);
    const { captureRegistryScreen } = require("./screen.cjs");
    const { PNG } = require(path.join(path.dirname(playwrightPath), "pngjs"));
    for (const width of [1200, 600]) {
      for (const state of ["empty", "populated", "error"]) {
        const mygo = await startServer("mygo", binary);
        await seed(mygo.url, fixtureURL);
        await writeFile(modeFile, state === "populated" ? "paged" : state);
        await captureRegistryScreen(browser, mygo.url, width, state, {
          clickBounds, waitForTrace, traceValue, waitFor, observeSearch, installSearchObserver,
          waitForInitialSearchError, evidence, readPNG: PNG.sync.read,
          restoreFixture: () => writeFile(modeFile, "populated"),
        });
        await stop(mygo.child);
      }
    }
    return;
  }
  if (process.env.REGISTRY_POLICY_ONLY === "1") {
    const mygo = await startServer(
      "mygo",
      path.join(root, "mygo/build/bin/modkeeper-server"),
    );
    await seed(mygo.url, fixtureURL);
    const restarted = await capturePolicyPersistence(browser, mygo);
    await stop(restarted.child);
    console.log("Policy-only browser journey passed");
    return;
  }

  const wails = await startServer("wails", path.join(root, "wails-server"));
  for (const width of [1200, 600]) {
    for (const state of ["empty", "populated", "error"]) {
      // Each case uses a fresh server so its Forge cache cannot mask failure.
      let mygo = await startServer(
        "mygo",
        path.join(root, "mygo/build/bin/modkeeper-server"),
      );
      await seed(mygo.url, fixtureURL);
      await writeFile(modeFile, state);
      await captureMyGo(browser, mygo.url, width, state);
      if (state === "populated" && width === 1200)
        await captureMyGoRegistryActivation(browser, mygo.url);
      if (state === "populated" && width === 1200)
        mygo = await capturePolicyPersistence(browser, mygo);
      if (state === "populated" && width === 1200)
        await captureManagePicker(browser, mygo);
      if (state === "populated" && width === 1200)
        await captureSettingsPersistence(browser, mygo.url);
      if (state === "populated" && width === 1200)
        await captureTaskCenterFixture(browser, mygo.url);
      await stop(mygo.child);
      const referenceBackend = await startServer(
        "mygo",
        path.join(root, "mygo/build/bin/modkeeper-server"),
      );
      await seed(referenceBackend.url, fixtureURL);
      await writeFile(modeFile, state);
      await captureWails(
        browser,
        wails.url,
        referenceBackend.url,
        width,
        state,
      );
      await stop(referenceBackend.child);
    }
  }
  console.log(
    "Browser checks finished. Inspect screenshots and measurements; fixture data is not live evidence.",
  );
}

function start(file, args, env) {
  const child = spawn(file, args, { env, stdio: ["ignore", "pipe", "pipe"] });
  children.push(child);
  child.stderr.on("data", (data) => process.stderr.write(data));
  return child;
}

async function firstLine(child) {
  const lines = readline.createInterface({ input: child.stdout });
  const line = await Promise.race([
    new Promise((resolve) => lines.once("line", resolve)),
    new Promise((_, reject) =>
      child.once("exit", (code) => reject(new Error(`fixture exited ${code}`))),
    ),
  ]);
  lines.close();
  return line;
}

async function freePort() {
  const listener = net.createServer();
  await new Promise((resolve, reject) =>
    listener.once("error", reject).listen(0, "127.0.0.1", resolve),
  );
  const port = listener.address().port;
  await new Promise((resolve, reject) =>
    listener.close((err) => (err ? reject(err) : resolve())),
  );
  return port;
}

async function startServer(name, binary, existingHome) {
  const home = existingHome || path.join(root, `${name}-home-${serverCount++}`);
  await mkdir(home, { recursive: true });
  const port = await freePort();
  const env = {
    ...process.env,
    HOME: home,
    XDG_CONFIG_HOME: path.join(home, "config"),
    XDG_DATA_HOME: path.join(home, "data"),
    XDG_CACHE_HOME: path.join(home, "cache"),
    MODKEEPER_TEST_NETWORK_POLICY: "loopback",
    MODKEEPER_SERVER_HOST: "127.0.0.1",
    MODKEEPER_SERVER_PORT: String(port),
  };
  const pickerGame = path.join(home, "picker-game");
  await mkdir(path.join(pickerGame, "SPT/user/sptRegistry"), { recursive: true });
  await writeFile(path.join(pickerGame, "SPT/SPT.Server.exe"), "fixture");
  await writeFile(path.join(pickerGame, "EscapeFromTarkov.exe"), "fixture");
  await writeFile(path.join(pickerGame, "SPT/user/sptRegistry/registry.json"), '{"SPT_Version":"SPT 4.0.11 - fixture"}');
  delete env.MODKEEPER_DEBUG;
  const child = start(binary, [], env);
  child.stdout.on("data", (data) => process.stderr.write(data));
  const url = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 100; i++) {
    if (child.exitCode !== null) throw new Error(`${name} server exited`);
    const ready = await fetch(url, { signal: AbortSignal.timeout(1000) }).then(
      (r) => r.ok,
      () => false,
    );
    if (ready) return { url, child, home, pickerGame };
    await delay(100);
  }
  throw new Error(`${name} server did not start`);
}

async function command(base, name, input) {
  const response = await fetch(base + "/api/command", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Origin: base,
      "X-Modkeeper-Request": "1",
    },
    body: JSON.stringify({ name, input }),
  });
  const reply = await response.json();
  if (!response.ok || reply.error)
    throw new Error(reply.error || `HTTP ${response.status}`);
  return reply.result;
}

function activeLibrarySummary(workspace, phase) {
  const activeId = workspace?.activeLibraryId;
  assert.equal(typeof activeId, "string", `${phase}: workspace has no active library ID`);
  assert.ok(activeId, `${phase}: active library ID is empty`);
  assert.ok(Array.isArray(workspace?.libraries), `${phase}: workspace has no library list`);
  const matches = workspace.libraries.filter((entry) => entry?.id === activeId);
  assert.equal(
    matches.length,
    1,
    `${phase}: expected exactly one flat summary for active library ${activeId}`,
  );
  return matches[0];
}

async function seed(base, fixtureURL) {
  const game = path.join(root, "game");
  await mkdir(path.join(game, "SPT/user/sptRegistry"), { recursive: true });
  await writeFile(path.join(game, "SPT/SPT.Server.exe"), "fixture");
  await writeFile(path.join(game, "EscapeFromTarkov.exe"), "fixture");
  await writeFile(
    path.join(game, "SPT/user/sptRegistry/registry.json"),
    '{"SPT_Version":"SPT 4.0.11 - 278e72"}',
  );
  const workspace = await command(base, "CreateLibrary", { gameRoot: game });
  assert.ok(workspace.libraries[0]?.id, "fixture library creation failed");
  await command(base, "ActivateLibrary", {
    libraryId: workspace.libraries[0].id,
  });
  const settings = await command(base, "GetSettings", null);
  await command(base, "SaveSettings", {
    ...settings,
    theme: "light",
    accentColor: "default",
    forgeEndpoint: fixtureURL,
  });
}

async function search(
  base,
  query = "",
  modPage = 1,
  addonPage = 1,
  perPage = 20,
) {
  return command(base, "ForgeSearch", {
    query,
    modPage,
    addonPage,
    perPage,
  });
}

async function preflight(fixtureURL) {
  for (const state of ["empty", "populated", "error"]) {
    const server = await startServer(
      "mygo",
      path.join(root, "mygo/build/bin/modkeeper-server"),
    );
    await seed(server.url, fixtureURL);
    await writeFile(modeFile, state);
    if (state === "error") {
      await assert.rejects(search(server.url), /503/);
      await writeFile(modeFile, "populated");
    }
    const result = await search(server.url);
    assert.equal(result.mods.items.length, state === "empty" ? 0 : 2);
    assert.equal(result.addons.items.length, state === "empty" ? 0 : 1);
    console.log(`preflight ${state}: expected ForgeSearch result`);
    await stop(server.child);
  }
}

async function captureMyGo(browser, base, width, state, pause = delay) {
  const page = await browser.newPage();
  await page.setViewportSize({ width, height: 800 });
  await page.addInitScript(installSearchObserver);
  const images = [];
  const observeImages = (response) => {
    if (/\/(?:image|missing)\.png$/.test(response.url()))
      images.push([new URL(response.url()).pathname, response.status()]);
  };
  page.on("response", observeImages);
  // The page and its listeners must be released even when an assertion fails.
  try {
  await page.goto(base, { waitUntil: "load" });
  await page.locator("canvas").waitFor();
  await pause(1500);
  const first = await observeSearch(page, async (requests) => {
    await page.mouse.click(70, 106);
    await waitFor(() => requests.length > 0, "MyGo Registry search");
  }, async (reply) => {
    if (state !== "error") return;
    assert.match(String(reply.error), /503/, "expected fixture add-on failure");
    // The initial empty query has no pending debounce on this fresh page.
    await waitForInitialSearchError(page);
  });
  if (state === "error") {
    assert.match(String(first.error), /503/, "expected fixture add-on failure");
  } else {
    assert.equal(first.error || "", "");
    assert.equal(first.result.mods.items.length, state === "empty" ? 0 : 2);
    assert.equal(first.result.addons.items.length, state === "empty" ? 0 : 1);
  }
  if (state === "populated")
    await waitFor(() => images.length >= 2, "fixture thumbnail requests");
  await pause(1000);
  await page.screenshot({
    path: path.join(evidence, `mygo-${width}-${state}.png`),
  });
  if (state === "error") {
    await writeFile(modeFile, "populated");
    // Measured in TestRegistryRetryBoundsInShell with the same Registry error
    // state. Allow small font-metric differences while staying inside the button.
    const retryY = width < 700 ? 371 : 289;
    const retry = await observeSearch(page, async (requests) => {
      for (const offset of [0, -6, 6]) {
        await page.mouse.click((width + 184) / 2, retryY + offset);
        await pause(500);
        if (requests.length > 0) break;
      }
      await waitFor(() => requests.length > 0,
        "MyGo Retry Search click; inspect error screenshot if coordinates differ");
    }, async () => {
      await waitFor(async () => {
        const current = await traceValue(page, "registry.state");
        return current?.query === "" && current.loading === false && current.error === "";
      }, "empty-query Registry retry applied");
    });
    assert.equal(retry.error || "", "");
    assert.equal(retry.result.mods.items.length, 2);
    assert.equal(retry.result.addons.items.length, 1);
    await waitFor(
      () => images.length >= 2,
      "fixture thumbnail requests after retry",
    );
    await pause(1000);
    await page.screenshot({
      path: path.join(evidence, `mygo-${width}-retry.png`),
    });
  }
  await page.keyboard.press("Tab");
  await page.screenshot({
    path: path.join(evidence, `mygo-${width}-${state}-keyboard.png`),
  });
  if (state !== "empty") {
    assert.ok(
      images.some(([name, status]) => name === "/image.png" && status === 200),
    );
    assert.ok(
      images.some(
        ([name, status]) => name === "/missing.png" && status === 404,
      ),
    );
  }
  console.log(
    `MyGo ${width} ${state}: captured; ForgeSearch checked; thumbnail responses ${JSON.stringify(images)}`,
  );
  } finally {
    page.off("response", observeImages);
    await page.close();
  }
}

async function waitForInitialSearchError(page, wait = waitFor) {
  await wait(async () => {
    const state = await traceValue(page, "registry.state");
    return state?.query === "" && state.loading === false &&
      typeof state.error === "string" && /503/.test(state.error);
  }, "initial empty-query Registry 503 applied before retry");
}

async function observeSearch(page, action, afterResponse = async () => {}) {
  const requests = [];
  const start = await page.evaluate(() => window.__registrySearchObserver.length);
  const listener = (request) => {
    if (!request.url().endsWith("/api/command")) return;
    const body = parseCommand(request.postData());
    if (body?.name === "ForgeSearch" && body.input?.query === "" &&
        body.input.modPage === 1 && body.input.addonPage === 1 && body.input.perPage === 20)
      requests.push(request);
  };
  page.on("request", listener);
  // Listener cleanup is required on action, response, and body failures.
  try {
    await action(requests);
    assert.equal(requests.length, 1, "ambiguous ForgeSearch requests after action");
    const captured = await page.evaluate(async ({ start, request }) => {
      const matches = window.__registrySearchObserver.slice(start)
        .filter((record) => record.request === request);
      return Promise.all(matches.map((record) => record.response));
    }, { start, request: requests[0].postData() });
    assert.equal(captured.length, 1, "ambiguous or missing captured ForgeSearch response");
    assert.equal(captured[0].error, undefined, captured[0].error);
    const body = captured[0].body;
    await afterResponse(body);
    assert.equal(requests.length, 1, "ambiguous ForgeSearch requests after action");
    return body;
  } finally {
    page.off("request", listener);
  }
}

function installSearchObserver() {
  const fetch = window.fetch;
  const records = window.__registrySearchObserver = [];
  window.fetch = function (...args) {
    let request;
    // Go's WASM transport passes fetch(url, options) with a Uint8Array body.
    // Read only that input (or a fixture string), never another request stream.
    try {
      const location = new URL(window.location.href);
      const url = new URL(args[0], location);
      const body = args[1]?.body;
      if (url.origin === location.origin && url.pathname === "/api/command") {
        request = typeof body === "string" ? body :
          body instanceof Uint8Array ? new TextDecoder().decode(body) : undefined;
        if (request && JSON.parse(request)?.name !== "ForgeSearch") request = undefined;
      }
    } catch {
      request = undefined;
    }
    const response = fetch.apply(this, args);
    if (!request) return response;
    const body = response.then((value) => value.clone().json().then((body) => ({ body, status: value.status })))
      .then((result) => result, (error) => ({ error: String(error) }));
    records.push({ request, response: body });
    return response;
  };
}

function parseCommand(data) {
  // Other requests can contain non-JSON data; they are not command matches.
  try { return JSON.parse(data || "null"); } catch { return null; }
}

async function captureWails(browser, base, mygo, width, state) {
  const page = await browser.newPage();
  await page.setViewportSize({ width, height: 800 });
  await page.addInitScript(prepareWailsRegistryFixture, {
    theme: "light",
    accentColor: "default",
    language: "en-US",
    enableModsOnInstall: true,
    warnIncompatibleForgeInstall: true,
    forgeEndpoint: "",
  });
  await page.exposeFunction("registryFixtureSearch", (...args) =>
    search(mygo, ...args),
  );
  await page.goto(base, { waitUntil: "load" });
  const registry = page.getByRole("link", { name: /registry/i });
  await registry.waitFor();
  await page.evaluate(configureWailsRegistryMock);
  await registry.click();
  if (state === "error") await page.getByText("Forge search failed").waitFor();
  if (state === "populated") {
    await page.getByText("Pinned Mod", { exact: true }).first().waitFor();
    await page.getByText("Pinned Addon", { exact: true }).first().waitFor();
  }
  if (state === "empty")
    await page
      .getByText("No mods or addons found matching your filter criteria.")
      .waitFor();
  await page.screenshot({
    path: path.join(evidence, `wails-${width}-${state}.png`),
  });
  const controls = await page.locator("button,input").evaluateAll((elements) =>
    elements
      .map((e) => {
        const r = e.getBoundingClientRect();
        return {
          label:
            e.getAttribute("aria-label") ||
            e.textContent?.trim() ||
            e.getAttribute("placeholder"),
          x: r.x,
          y: r.y,
          width: r.width,
          height: r.height,
        };
      })
      .filter((item) => item.width && item.height),
  );
  await writeFile(
    path.join(evidence, `wails-${width}-${state}-bounds.json`),
    JSON.stringify(controls, null, 2),
  );
  if (state === "error") {
    await writeFile(modeFile, "populated");
    await page.getByRole("button", { name: "Retry Search" }).click();
    await page.getByText("Pinned Mod", { exact: true }).first().waitFor();
    await page.screenshot({
      path: path.join(evidence, `wails-${width}-retry.png`),
    });
    await exerciseRegistryKeyboard(page);
  } else if (state === "populated") {
    await exerciseRegistryKeyboard(page);
  }
  await page.keyboard.press("Tab");
  await page.screenshot({
    path: path.join(evidence, `wails-${width}-${state}-keyboard.png`),
  });
  console.log(
    `Wails ${width} ${state}: captured; reference uses fixture-backed mock transport`,
  );
  await page.close();
}

// This journey uses the actual canvas-rendered MyGo controls. The trace hook
// supplies bounds and MyGo focus state only; Playwright sends real pointer and
// keyboard input to Chromium.
async function captureMyGoRegistryActivation(browser, base) {
  const page = await browser.newPage();
  await page.setViewportSize({ width: 1200, height: 800 });
  const commands = [];
  page.on("request", (request) => {
    if (!request.url().endsWith("/api/command")) return;
    try {
      commands.push(JSON.parse(request.postData() || "{}").name);
    } catch {}
  });
  try {
    await page.goto(base, { waitUntil: "load" });
    await page.locator("canvas").waitFor();
    const nav = await waitForTrace(page, "shell.nav.registry");
    await clickBounds(page, nav);
    await waitForTrace(page, "registry.search");
    await waitFor(() => commands.includes("ForgeSearch"), "actual Registry search");
    await tabUntilFocused(page, "registry.view.list");
    await page.keyboard.press("Enter");
    await waitFor(async () => (await traceValue(page, "registry.state"))?.view === "list",
      "MyGo list view keyboard activation");
    await tabUntilFocused(page, "registry.item.Pinned Mod");
    await page.keyboard.press("Enter");
    await waitFor(async () => {
      const state = await traceValue(page, "registry.state");
      return state?.selected === "Pinned Mod" && state?.detail === true;
    }, "MyGo list result Enter activation and details");
    await waitFor(
      () => commands.includes("ForgeModDetail") && commands.includes("ForgeModVersions"),
      "real Forge detail and version commands",
    );
    await waitForTrace(page, "registry.detail-close");
    await clickBounds(page, await waitForTrace(page, "shell.nav.settings"));
    await waitFor(async () => (await traceValue(page, "root"))?.destination === "Settings",
      "navigating away from open Registry details");
    await waitFor(async () => (await traceValue(page, "registry.detail-close")) == null,
      "clearing detail close trace when leaving Registry");
    await clickBounds(page, await waitForTrace(page, "shell.nav.registry"));
    await waitFor(async () => (await traceValue(page, "root"))?.destination === "Registry",
      "returning to Registry details");
    await clickBounds(page, await waitForTrace(page, "registry.detail-close"));
    await waitFor(async () => (await traceValue(page, "registry.state"))?.detail === false,
      "closing MyGo list result details");
    await waitFor(async () => (await traceValue(page, "registry.detail-close")) == null,
      "clearing MyGo detail close trace");
    await tabUntilFocused(page, "registry.view.grid");
    await page.keyboard.press("Enter");
    await waitFor(async () => (await traceValue(page, "registry.state"))?.view === "grid",
      "MyGo grid view keyboard activation");
    await tabUntilFocused(page, "registry.item.Pinned Mod");
    await page.keyboard.press("Enter");
    await waitFor(async () => {
      const state = await traceValue(page, "registry.state");
      return state?.selected === "Pinned Mod" && state?.detail === true;
    }, "MyGo grid result Enter activation and details");
    await waitForTrace(page, "registry.detail-close");
    const state = await traceValue(page, "registry.state");
    const focused = await traceValue(page, "registry.item.Pinned Mod");
    assert.equal(state.selected, "Pinned Mod");
    assert.equal(state.detail, true);
    assert.equal(focused.focused, true, "MyGo result did not report keyboard focus");
    await page.screenshot({ path: path.join(evidence, "mygo-registry-activated.png") });
    console.log("MyGo Registry: real canvas pointer + Enter activated Pinned Mod; detail and versions fetched");
  } catch (error) {
    console.error("MyGo Registry activation diagnostics:", await page.evaluate(() => ({
      trace: window.__modkeeperJourneyTrace ?? null,
      canvas: (() => { const r = document.querySelector("canvas")?.getBoundingClientRect(); return r?.toJSON() ?? null; })(),
    })).catch(() => null), { commands });
    await page.screenshot({ path: path.join(evidence, "mygo-registry-activation-failure.png") }).catch(() => {});
    throw error;
  } finally {
    await page.close();
  }
}

function libraryByGameRoot(workspace, gameRoot) {
  return workspace.libraries.find((entry) => entry.gameRoot === gameRoot);
}

function activeLibrary(workspace) {
  return workspace.libraries.find((entry) => entry.id && entry.id === workspace.activeLibraryId);
}

async function captureManagePicker(browser, server) {
  const page = await browser.newPage();
  await page.setViewportSize({ width: 1200, height: 800 });
  const commands = [];
  const createResponses = [];
  page.on("request", (request) => {
    if (!request.url().endsWith("/api/command")) return;
    try { commands.push(JSON.parse(request.postData() || "{}")); } catch {}
  });
  page.on("response", (response) => {
    if (!response.url().endsWith("/api/command")) return;
    const request = response.request();
    const body = request.postDataJSON();
    if (body?.name !== "CreateLibrary") return;
    createResponses.push(response.json().then(
      (reply) => ({ input: body.input, status: response.status(), reply }),
      (error) => ({ input: body.input, status: response.status(), error: String(error) }),
    ));
  });
  try {
    await page.goto(server.url, { waitUntil: "load" });
    await page.locator("canvas").waitFor();
    await clickBounds(page, await waitForTrace(page, "library.manage"));
    await clickBounds(page, await waitForTrace(page, "manage.add"));
    await clickBounds(page, await waitForTrace(page, "manage.browse"));
    await waitFor(() => commands.some((entry) => entry.name === "HomeDirectory"), "real HomeDirectory command");
    await waitFor(() => commands.some((entry) => entry.name === "ListDirectory"), "real ListDirectory command");
    await clickBounds(page, await waitForPickerTarget(page, server.home, "manage.directory.picker-game"));
    const selectBounds = await waitForPickerTarget(page, server.pickerGame, "manage.select-directory");
    await clickBounds(page, selectBounds);
    await waitFor(async () => (await traceValue(page, "manage.state"))?.gameRoot === server.pickerGame,
      `picker selecting ${server.pickerGame}; target ${JSON.stringify(selectBounds)}`);
    assert.equal((await traceValue(page, "manage.state")).gameRoot, server.pickerGame);
    await clickBounds(page, await waitForTrace(page, "manage.library-name"));
    await page.keyboard.type("Picker Journey Library");
    await clickBounds(page, await waitForTrace(page, "manage.create"));
    await waitFor(() => commands.some((entry) => entry.name === "CreateLibrary"), "real CreateLibrary command");
    assert.equal(commands.find((entry) => entry.name === "CreateLibrary").input.gameRoot, server.pickerGame);
    await waitFor(async () => (await traceValue(page, "manage.state"))?.adding === false,
      "manage picker library creation");
    const workspace = await command(server.url, "GetLibraryWorkspace", null);
    assert.ok(libraryByGameRoot(workspace, server.pickerGame),
      "the real picker path was not used to create the library");
    assert.ok(commands.some((entry) => entry.name === "HomeDirectory"));
    assert.ok(commands.filter((entry) => entry.name === "ListDirectory").length >= 2);
    await page.screenshot({ path: path.join(evidence, "mygo-manage-picker-created.png") });
    console.log("MyGo Manage: pointer/keyboard picker used HomeDirectory/ListDirectory and created a disposable library");
  } catch (error) {
    const diagnostics = await page.evaluate(() => {
      const canvas = document.querySelector("canvas");
      const rect = canvas?.getBoundingClientRect();
      const trace = window.__modkeeperJourneyTrace ?? null;
      return {
        trace,
        focusedTraceEntries: Object.entries(trace ?? {}).filter(([, value]) => value?.focused === true),
        canvas: rect ? {
          x: rect.x, y: rect.y, width: rect.width, height: rect.height,
          backingWidth: canvas.width, backingHeight: canvas.height,
        } : null,
        activeElement: document.activeElement?.tagName ?? null,
      };
    }).catch((cause) => ({ error: String(cause) }));
    const details = {
      expectedHome: server.home,
      expectedGamePath: server.pickerGame,
      directoryCommands: commands.filter((entry) => entry.name === "HomeDirectory" || entry.name === "ListDirectory"),
      createCommands: commands.filter((entry) => entry.name === "CreateLibrary"),
      createResponses: await Promise.all(createResponses),
      state: await traceValue(page, "manage.state").catch((cause) => ({ error: String(cause) })),
      selectTarget: await traceValue(page, "manage.select-directory").catch((cause) => ({ error: String(cause) })),
      gameTarget: await traceValue(page, "manage.directory.picker-game").catch((cause) => ({ error: String(cause) })),
      ui: diagnostics,
      workspace: await command(server.url, "GetLibraryWorkspace", null).catch((cause) => ({ error: String(cause) })),
    };
    await writeFile(path.join(evidence, "mygo-manage-picker-diagnostics.json"), JSON.stringify(details, null, 2)).catch(() => {});
    console.error("MyGo Manage picker diagnostics:", details);
    await page.screenshot({ path: path.join(evidence, "mygo-manage-picker-failure.png") }).catch(() => {});
    throw error;
  } finally {
    await page.close();
  }
}

async function capturePolicyPersistence(browser, server) {
  if (process.platform !== "linux") {
    console.log("MyGo Manage policy: skipped; the browser process is not on Linux");
    return server;
  }
  const page = await browser.newPage();
  await page.setViewportSize({ width: 1200, height: 800 });
  const policyKeyDiagnostics = [];
  const policyDiagnosticFailures = [];
  const reportPolicyDiagnosticFailure = (step, key, stage, error) => {
    const failure = {
      step,
      key,
      stage,
      timestamp: new Date().toISOString(),
      error: String(error),
    };
    policyDiagnosticFailures.push(failure);
    console.warn("MyGo policy diagnostic capture failed:", JSON.stringify(failure));
  };
  const persistPolicyKeyDiagnostics = async (journeyError) => {
    try {
      await writeFile(
        path.join(evidence, "mygo-policy-key-diagnostics.json"),
        JSON.stringify({
          journeyError: journeyError ? String(journeyError) : null,
          snapshots: policyKeyDiagnostics,
          diagnosticFailures: policyDiagnosticFailures,
        }, null, 2),
      );
    } catch (error) {
      reportPolicyDiagnosticFailure("policy journey", "", "write diagnostics JSON", error);
    }
  };
  const journey = async () => {
    await page.addInitScript(installPolicyKeyDiagnostics);
    await page.goto(server.url, { waitUntil: "load" });
    await page.locator("canvas").waitFor();
    await clickBounds(page, await waitForTrace(page, "library.manage"));
    await waitFor(
      async () => (await traceValue(page, "manage.policy-state"))?.active !== undefined,
      "deployment policy state trace",
    );
    const policy = await traceValue(page, "manage.policy-state");
    assert.equal(
      policy.hostRuntime,
      "linux",
      "deployment policy journey requires an eligible Linux host",
    );
    assert.equal(
      policy.enabled,
      true,
      "deployment policy UI is not eligible; no policy override is allowed",
    );
    assert.equal(
      policy.targetRuntime,
      "windows",
      "policy journey must start from the seeded Windows runtime",
    );
    assert.equal(
      policy.deploymentMethod,
      "copy-first",
      "policy journey must start from the seeded legacy deployment method",
    );
    const readPolicyInteraction = () => page.evaluate(() => {
      const trace = window.__modkeeperJourneyTrace ?? {};
      const active = document.activeElement;
      return {
        policy: trace["manage.policy-state"] ?? null,
        runtimeControl: trace["manage.policy.target-runtime"] ?? null,
        methodControl: trace["manage.policy.deployment-method"] ?? null,
        activeElement: active ? {
          tag: active.tagName,
          id: active.id,
          className: typeof active.className === "string" ? active.className : "",
        } : null,
        keyEvents: (window.__policyKeyEvents ?? []).slice(-24),
      };
    });
    const readPolicyInteractionForTimeout = async () => {
      try {
        return { state: await readPolicyInteraction(), readError: null };
      } catch (error) {
        return { state: null, readError: String(error) };
      }
    };
    const capturePolicyKeyState = async (step, key, stage) => {
      const sequence = policyKeyDiagnostics.length + 1;
      const stamp = new Date().toISOString().replaceAll(":", "-");
      const screenshot = `mygo-policy-key-${String(sequence).padStart(2, "0")}-${stage}-${stamp}.png`;
      const record = {
        sequence,
        step,
        key,
        stage,
        capturedAt: new Date().toISOString(),
        screenshot,
      };
      try {
        record.state = await readPolicyInteraction();
      } catch (error) {
        record.stateError = String(error);
        reportPolicyDiagnosticFailure(step, key, `${stage} state read`, error);
      }
      try {
        await page.screenshot({ path: path.join(evidence, screenshot) });
        record.screenshotCompletedAt = new Date().toISOString();
      } catch (error) {
        record.screenshotError = String(error);
        reportPolicyDiagnosticFailure(step, key, `${stage} screenshot`, error);
      }
      policyKeyDiagnostics.push(record);
      await persistPolicyKeyDiagnostics();
    };
    const pressPolicyKey = async (step, key) => {
      await capturePolicyKeyState(step, key, "before");
      await page.keyboard.press(key);
      await capturePolicyKeyState(step, key, "after");
    };
    const waitForPolicyDraft = async (field, value, label) => {
      for (let attempt = 0; attempt < 100; attempt++) {
        const current = await traceValue(page, "manage.policy-state");
        if (current?.[field] === value) return;
        await delay(100);
      }
      const { state: current, readError } = await readPolicyInteractionForTimeout();
      const diagnostic = JSON.stringify({
        expected: { [field]: value },
        current,
        currentReadError: readError,
        keySnapshots: policyKeyDiagnostics,
      });
      throw new Error(
        `Timed out waiting for ${label}; policy keyboard diagnostics=${diagnostic}`,
      );
    };
    const focusPolicyControl = async (name) => {
      for (let attempt = 0; attempt < 60; attempt++) {
        if ((await traceValue(page, name))?.focused === true) return;
        await page.keyboard.press("Tab");
        await page.waitForTimeout(40);
      }
      const { state: current, readError } = await readPolicyInteractionForTimeout();
      const diagnostic = JSON.stringify({ current, currentReadError: readError });
      throw new Error(
        `Timed out waiting for MyGo focus on ${name}; policy keyboard diagnostics=${diagnostic}`,
      );
    };
    await focusPolicyControl("manage.policy.target-runtime");
    // MyGo's select opens on the current value. A second ArrowDown highlights
    // the next option; Enter then chooses it. Home would select Windows again.
    await pressPolicyKey("target-runtime open", "ArrowDown");
    await pressPolicyKey("target-runtime next option", "ArrowDown");
    await pressPolicyKey("target-runtime choose", "Enter");
    await waitForPolicyDraft(
      "draftTargetRuntime",
      "linux",
      "target runtime keyboard selection",
    );
    await focusPolicyControl("manage.policy.deployment-method");
    await pressPolicyKey("deployment method open", "ArrowDown");
    await pressPolicyKey("deployment method first option", "Home");
    await pressPolicyKey("deployment method choose", "Enter");
    await waitForPolicyDraft(
      "draftDeploymentMethod",
      "copy",
      "deployment method keyboard selection",
    );
    await clickBounds(page, await waitForTrace(page, "manage.save-settings"));
    await waitFor(async () => {
      const current = await traceValue(page, "manage.policy-state");
      return current?.targetRuntime === "linux" && current?.deploymentMethod === "copy";
    }, "eligible Linux deployment policy save");
    const workspace = await command(server.url, "GetLibraryWorkspace", null);
    const saved = activeLibrarySummary(workspace, "after policy save");
    assert.equal(saved.targetRuntime, "linux");
    assert.equal(saved.deploymentMethod, "copy");
    await page.screenshot({ path: path.join(evidence, "mygo-policy-saved.png") });
  };
  await journey().catch(async (error) => {
    try {
      await page.screenshot({ path: path.join(evidence, "mygo-policy-failure.png") });
    } catch (diagnosticError) {
      reportPolicyDiagnosticFailure("policy journey", "", "failure screenshot", diagnosticError);
    }
    await persistPolicyKeyDiagnostics(error);
    throw error;
  }).finally(() => page.close());
  await persistPolicyKeyDiagnostics();
  if (policyDiagnosticFailures.length > 0) {
    console.warn(
      "MyGo policy journey passed with incomplete diagnostics:",
      JSON.stringify(policyDiagnosticFailures),
    );
  }
  await stop(server.child);
  const restarted = await startServer("mygo-policy-restart", path.join(root, "mygo/build/bin/modkeeper-server"), server.home);
  const reopened = await browser.newPage();
  await reopened.setViewportSize({ width: 1200, height: 800 });
  const verify = async () => {
    await reopened.goto(restarted.url, { waitUntil: "load" });
    await reopened.locator("canvas").waitFor();
    await clickBounds(reopened, await waitForTrace(reopened, "library.manage"));
    await waitFor(async () => {
      const policy = await traceValue(reopened, "manage.policy-state");
      return policy?.targetRuntime === "linux" && policy?.deploymentMethod === "copy";
    }, "deployment policy UI after server restart");
    const workspace = await command(restarted.url, "GetLibraryWorkspace", null);
    const saved = activeLibrarySummary(workspace, "after server restart");
    assert.equal(saved.targetRuntime, "linux");
    assert.equal(saved.deploymentMethod, "copy");
    await reopened.screenshot({ path: path.join(evidence, "mygo-policy-reopened.png") });
  };
  await verify().catch(async (error) => {
    await reopened.screenshot({ path: path.join(evidence, "mygo-policy-reopen-failure.png") }).catch(() => {});
    throw error;
  }).finally(() => reopened.close());
  console.log("MyGo Manage policy: eligible Linux UI save and new-server reopen verified without overrides");
  return restarted;
}

function installPolicyKeyDiagnostics(targetWindow = window, documentRef = document) {
  targetWindow.__policyKeyEvents = [];
  const nodeIds = new WeakMap();
  let nextNodeId = 1;
  const defer = (callback) => setTimeout(callback, 0);
  targetWindow.addEventListener("keydown", (event) => {
    const descriptor = (element) => {
      if (
        !element ||
        (typeof element !== "object" && typeof element !== "function")
      )
        return null;
      let nodeId = nodeIds.get(element);
      if (!nodeId) {
        nodeId = nextNodeId++;
        nodeIds.set(element, nodeId);
      }
      return {
        nodeId,
        tag: element.tagName ?? null,
        id: element.id ?? "",
        role: element.getAttribute?.("role") ?? "",
        label: element.getAttribute?.("aria-label")?.slice(0, 120) ?? "",
        name: element.getAttribute?.("name")?.slice(0, 120) ?? "",
        type: element.getAttribute?.("type")?.slice(0, 40) ?? "",
        className: typeof element.className === "string"
          ? element.className.slice(0, 120)
          : "",
      };
    };
    const events = targetWindow.__policyKeyEvents;
    const entry = {
      key: event.key,
      code: event.code,
      timestamp: new Date().toISOString(),
      timeStamp: event.timeStamp,
      trusted: event.isTrusted,
      target: descriptor(event.target),
      active: descriptor(documentRef.activeElement),
    };
    events.push(entry);
    if (events.length > 32) events.shift();
    defer(() => {
      entry.defaultPrevented = event.defaultPrevented;
    });
  }, true);
}

async function captureSettingsPersistence(browser, base) {
  const page = await browser.newPage();
  await page.setViewportSize({ width: 1200, height: 800 });
  const saves = [];
  page.on("request", (request) => {
    if (!request.url().endsWith("/api/command")) return;
    try {
      const body = JSON.parse(request.postData() || "{}");
      if (body.name === "SaveSettings") saves.push(body.input);
    } catch {}
  });
  try {
    await page.goto(base, { waitUntil: "load" });
    await page.locator("canvas").waitFor();
    await clickBounds(page, await waitForTrace(page, "shell.nav.settings"));
    await waitFor(async () => (await traceValue(page, "settings.state"))?.theme === "light",
      "initial persisted settings");
    const theme = await waitForTrace(page, "settings.theme");
    await page.mouse.click(theme.x + theme.width * 0.86, theme.y + theme.height / 2);
    await waitFor(() => saves.some((settings) => settings?.theme === "dark"),
      "real Settings UI save to dark theme");
    assert.equal((await command(base, "GetSettings", null)).theme, "dark");
    await page.reload({ waitUntil: "load" });
    await page.locator("canvas").waitFor();
    await clickBounds(page, await waitForTrace(page, "shell.nav.settings"));
    await waitFor(async () => (await traceValue(page, "settings.state"))?.theme === "dark",
      "settings UI reload persistence");
    await page.screenshot({ path: path.join(evidence, "mygo-settings-persisted.png") });
    console.log("MyGo Settings: real pointer changed theme; GetSettings and a fresh page verified persistence");
  } catch (error) {
    await page.screenshot({ path: path.join(evidence, "mygo-settings-failure.png") }).catch(() => {});
    throw error;
  } finally {
    await page.close();
  }
}

async function captureTaskCenterFixture(browser, base) {
  const proxy = await startTaskEventProxy(base);
  const page = await browser.newPage();
  await page.setViewportSize({ width: 1200, height: 800 });
  const legacy = {
    origin: proxy.url,
    key: "modkeeper.taskHistory.v1",
    value: JSON.stringify([{
      taskId: "synthetic-legacy-task", libraryId: "synthetic-legacy-library",
      operation: "sync", status: "success", timestamp: "2026-01-01T00:00:00Z", logTail: [],
    }]),
  };
  await page.addInitScript(({ origin, key, value }) => {
    if (window.location.origin !== origin) return;
    const get = Storage.prototype.getItem;
    const set = Storage.prototype.setItem;
    if (!get.call(sessionStorage, "fixture:legacy-task-history-seeded")) {
      set.call(localStorage, key, value);
      set.call(sessionStorage, "fixture:legacy-task-history-seeded", "1");
    }
    const accesses = [];
    for (const method of ["getItem", "setItem", "removeItem"]) {
      const original = Storage.prototype[method];
      Storage.prototype[method] = function (name, ...args) {
        if (this === localStorage && name === key) accesses.push(method);
        return original.call(this, name, ...args);
      };
    }
    window.readLegacyTaskHistoryFixture = () => ({ value: get.call(localStorage, key), accesses });
  }, legacy);
  const assertLegacyHistoryUntouched = async () => {
    assert.deepEqual(await page.evaluate(() => window.readLegacyTaskHistoryFixture()), {
      value: legacy.value, accesses: [],
    });
  };
  const journey = async () => {
    await page.goto(proxy.url, { waitUntil: "load" });
    await page.locator("canvas").waitFor();
    await clickBounds(page, await waitForTrace(page, "library.sync"));
    await waitFor(() => proxy.fixture.task !== null, "simulated SyncMods admission");
    const task = proxy.fixture.task;
    assert.ok(task.clientAttemptId, "simulated admission omitted the submitted client attempt ID");
    assert.ok(proxy.fixture.events.every((event) => event.data.clientAttemptId === task.clientAttemptId),
      "simulated progress event omitted the submitted client attempt ID");
    await clickBounds(page, await waitForTrace(page, "shell.nav.tasks"));
    await waitFor(async () => {
      const state = await traceValue(page, "tasks.state");
      return state?.active?.some((item) =>
        item.taskId === task.taskId && item.stage === "sync_deploy" && item.percent === 42,
      );
    }, "simulated task progress in Task Center");
    assert.deepEqual((await traceValue(page, "tasks.state")).history, [],
      "a running task must not load the old browser Task Center history");
    await page.screenshot({ path: path.join(evidence, "mygo-task-center-simulated-progress.png") });
    await clickBounds(page, await waitForTrace(page, `tasks.cancel.${task.taskId}`));
    await waitFor(() => proxy.fixture.cancelRequests.length === 1, "CancelTask with exact IDs");
    const cancel = proxy.fixture.cancelRequests[0];
    assert.equal(cancel.taskId, task.taskId);
    assert.equal(cancel.libraryId, task.libraryId);
    await waitFor(async () => {
      const state = await traceValue(page, "tasks.state");
      return state?.history?.some((item) => item.taskId === task.taskId && item.status === "cancelled");
    }, "simulated terminal cancellation state");
    await page.screenshot({ path: path.join(evidence, "mygo-task-center-simulated-cancelled.png") });
    await tabUntilFocused(page, "shell.nav.library");
    await page.keyboard.press("Enter");
    await waitFor(async () => (await traceValue(page, "root"))?.destination === "Library",
      "keyboard navigation away from the Task Center page");
    await tabUntilFocused(page, "shell.nav.tasks");
    await page.keyboard.press("Enter");
    await waitFor(async () => (await traceValue(page, "root"))?.tasksOpen === true,
      "Task Center page keyboard reopen");
    assert.equal((await traceValue(page, "shell.nav.tasks"))?.focused, true,
      "Task Center page button did not retain keyboard focus");
    assert.ok((await traceValue(page, "tasks.state")).history.some((item) => item.taskId === task.taskId && item.status === "cancelled"),
      "closing and reopening Task Center in the same session must retain the outcome");
    await assertLegacyHistoryUntouched();

    // Reopening the same server keeps its old events but starts at a fresh
    // checkpoint, as the real server does. Do not clear the simulated journal.
    const terminal = proxy.fixture.eventsAfter(0).events.find(({ data }) =>
      data.taskId === task.taskId && data.stage === "task_cancelled",
    );
    assert.ok(terminal, "the previous terminal event must still exist in the journal");
    proxy.fixture.snapshotCursor = terminal.cursor;
    const checkpoint = page.waitForResponse((response) =>
      response.ok() && response.url() === proxy.url + "/api/checkpoint",
    );
    await page.reload({ waitUntil: "load" });
    assert.equal((await (await checkpoint).json()).result.afterCursor, terminal.cursor,
      "reloaded browser must start from the current server checkpoint");
    await page.waitForRequest((request) => request.url() === proxy.url + "/api/events?after=" + terminal.cursor);
    await page.locator("canvas").waitFor();
    await clickBounds(page, await waitForTrace(page, "shell.nav.tasks"));
    await waitFor(async () => (await traceValue(page, "root"))?.tasksOpen === true,
      "Task Center opens in a fresh web session");
    await waitFor(async () => await traceValue(page, "tasks.state"), "fresh Task Center state");
    const state = await traceValue(page, "tasks.state");
    assert.deepEqual(state.history, [], "page reload must not restore either old or current-session history");
    assert.deepEqual(state.active, [], "page reload must not adopt the previous session's task");
    await assertLegacyHistoryUntouched();
    console.log("Task Center isolated simulated journey passed: progress, cancel IDs, session history, keyboard navigation and focus, no history after page reload, legacy localStorage left unread and unchanged");
  };
  await journey().catch(async (error) => {
    await page.screenshot({ path: path.join(evidence, "mygo-task-center-failure.png") }).catch(() => {});
    throw error;
  }).finally(async () => {
    await page.close();
    await closeTaskEventProxy(proxy);
  });
}

async function traceValue(page, name) {
  return page.evaluate((key) => window.__modkeeperJourneyTrace?.[key] ?? null, name);
}

async function waitForTrace(page, name) {
  let value;
  await waitFor(async () => {
    value = await traceValue(page, name);
    return value && value.width > 0 && value.height > 0;
  }, `MyGo trace ${name}`);
  return value;
}

function pickerTarget(trace, expectedPath, name) {
  const state = trace?.["manage.state"];
  const target = trace?.[name];
  if (state?.browsePath !== expectedPath || state.browseLoading !== false || state.browseError) return null;
  if (typeof state.browseLayoutKey !== "string" || target?.layoutKey !== state.browseLayoutKey) return null;
  return target?.width > 0 && target?.height > 0 ? target : null;
}

async function waitForPickerTarget(page, expectedPath, name) {
  let target;
  await waitFor(async () => {
    const trace = await page.evaluate(() => window.__modkeeperJourneyTrace ?? null);
    target = pickerTarget(trace, expectedPath, name);
    return target;
  }, `picker ready at ${expectedPath} with ${name}`);
  return target;
}

async function clickBounds(page, bounds) {
  await page.mouse.click(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2);
}

async function tabUntilFocused(page, name) {
  for (let i = 0; i < 60; i++) {
    if ((await traceValue(page, name))?.focused === true) return;
    await page.keyboard.press("Tab");
    await page.waitForTimeout(40);
  }
  assert.fail(`MyGo keyboard focus did not reach ${name}`);
}

async function exerciseRegistryKeyboard(page) {
  const listMode = page.getByRole("button", { name: "List view" });
  await listMode.focus();
  assert.ok(
    await listMode.evaluate((element) => element === document.activeElement),
    "List view did not receive keyboard focus",
  );
  await page.keyboard.press("Enter");
  assert.equal(await listMode.getAttribute("aria-pressed"), "true");
  const row = page
    .locator('[role="row"]')
    .filter({ hasText: "Pinned Mod" })
    .first();
  await row.focus();
  assert.ok(
    await row.evaluate((element) => element === document.activeElement),
    "Registry list result did not receive keyboard focus",
  );
  await page.keyboard.press("Enter");
  assert.equal(await row.getAttribute("aria-selected"), "true");
  await page.getByRole("button", { name: "Close details" }).waitFor();
  await page.getByRole("button", { name: "Close details" }).click();
  await page.getByRole("button", { name: "Close details" }).waitFor({ state: "hidden" });

  const gridMode = page.getByRole("button", { name: "Grid view" });
  await gridMode.focus();
  assert.ok(
    await gridMode.evaluate((element) => element === document.activeElement),
    "Grid view did not receive keyboard focus",
  );
  await page.keyboard.press("Enter");
  assert.equal(await gridMode.getAttribute("aria-pressed"), "true");
  const card = page
    .locator('[role="button"][tabindex="0"]')
    .filter({ hasText: "Pinned Mod" })
    .first();
  await card.focus();
  assert.ok(
    await card.evaluate((element) => element === document.activeElement),
    "Registry grid result did not receive keyboard focus",
  );
  await page.keyboard.press("Enter");
  await page.getByRole("button", { name: "Close details" }).waitFor();
  await page.screenshot({
    path: path.join(evidence, "wails-registry-keyboard-selected.png"),
  });
  await page.getByRole("button", { name: "Close details" }).click();
  await page.getByRole("button", { name: "Close details" }).waitFor({ state: "hidden" });
}

async function checkSandbox(profile) {
  // The browser process contains the unique profile path; inspect its descendants.
  const { readdir } = require("node:fs/promises");
  const entries = (await readdir("/proc")).filter((s) => /^\d+$/.test(s));
  const processes = await Promise.all(
    entries.map(async (pid) => {
      const cmd = await readFile(`/proc/${pid}/cmdline`, "utf8").catch(
        () => "",
      );
      const status = await readFile(`/proc/${pid}/status`, "utf8").catch(
        () => "",
      );
      return { pid, cmd, status, parent: status.match(/^PPid:\s*(\d+)/m)?.[1] };
    }),
  );
  const count = validateSandbox(processes, profile);
  console.log(
    `Chromium sandbox: ${count} owned renderer(s), seccomp mode 2, no disabled sandbox flags`,
  );
}

function validateSandbox(processes, profile) {
  const owner = processes.find(
    (p) => p.cmd.includes(profile) && !p.cmd.includes("--type="),
  );
  assert.ok(owner, "could not identify owned Chromium process");
  const owned = new Set([owner.pid]);
  for (let i = 0; i < 5; i++)
    for (const p of processes) if (owned.has(p.parent)) owned.add(p.pid);
  const renderers = processes.filter(
    (p) => owned.has(p.pid) && p.cmd.includes("--type=renderer"),
  );
  assert.ok(renderers.length, "no Chromium renderer found");
  for (const p of processes.filter((p) => owned.has(p.pid))) {
    assert.doesNotMatch(
      p.cmd,
      /--(?:no-sandbox|disable-setuid-sandbox|disable-seccomp-filter-sandbox|disable-gpu-sandbox|disable-web-security)(?:\0|\s|$)/,
      "sandbox disabled",
    );
  }
  for (const p of renderers) {
    assert.match(
      p.status,
      /^Seccomp:\s*2$/m,
      "renderer seccomp is not enabled",
    );
    assert.ok(
      Number(p.status.match(/^Seccomp_filters:\s*(\d+)/m)?.[1]) > 0,
      "renderer has no seccomp filter",
    );
  }
  return renderers.length;
}

function browserLaunchOptions(executablePath, networkArgs) {
  return {
    executablePath,
    chromiumSandbox: true,
    headless: true,
    args: ["--disable-gpu", "--no-first-run", ...networkArgs],
    ignoreDefaultArgs: [
      "--enable-unsafe-swiftshader",
      "--unsafely-disable-devtools-self-xss-warnings",
    ],
    viewport: { width: 1200, height: 800 },
  };
}

module.exports = {
  libraryByGameRoot,
  activeLibrary,
  browserLaunchOptions,
  captureMyGo,
  captureMyGoRegistryActivation,
  captureManagePicker,
  captureSettingsPersistence,
  captureTaskCenterFixture,
  captureWails,
  clickBounds,
  pickerTarget,
  observeSearch,
  installSearchObserver,
  waitForInitialSearchError,
  waitForPickerTarget,
  activeLibrarySummary,
  installPolicyKeyDiagnostics,
  validateSandbox,
  waitFor,
};

async function waitFor(predicate, label) {
  for (let i = 0; i < 100; i++) {
    if (await predicate()) return;
    await delay(100);
  }
  throw new Error(`Timed out waiting for ${label}`);
}
function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function cleanup() {
  if (browser) await browser.close();
  if (network) await network.close();
  await Promise.all(children.map(stop));
}

function stop(child) {
  if (child.exitCode !== null || child.signalCode !== null)
    return Promise.resolve();
  return new Promise((resolve) => {
    let timer;
    child.once("exit", () => {
      clearTimeout(timer);
      resolve();
    });
    timer = setTimeout(() => {
      if (child.exitCode === null && child.signalCode === null) child.kill("SIGKILL");
    }, 3000);
    timer.unref();
    child.kill("SIGTERM");
  });
}
