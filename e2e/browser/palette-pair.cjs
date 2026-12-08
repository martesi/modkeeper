const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { mkdir, readFile, readdir } = require("node:fs/promises");
const path = require("node:path");
const { chromium } = require("playwright");
const { startLoopbackBrowserProxy } = require("./network-guard.cjs");
const { PNG } = require("pngjs");
const {
  command,
  seed,
  setTheme,
  startServer,
  stopServer,
  waitFor,
} = require("./palette-fixture.cjs");
const {
  installTrace,
  waitForPaletteInput,
  resultTarget,
  assertPicked,
  saveTrace,
} = require("./palette-trace.cjs");

const root = process.env.PALETTE_PAIR_ROOT;
const output = process.env.PALETTE_PAIR_OUTPUT;
const executable = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE;
assert.ok(
  root && output && executable,
  "Set PALETTE_PAIR_ROOT, PALETTE_PAIR_OUTPUT and PLAYWRIGHT_CHROMIUM_EXECUTABLE",
);

async function main() {
  const state = path.join(root, "fixture");
  await mkdir(state);
  const seedServer = await startServer(
    path.join(root, "current/build/bin/modkeeper-server"),
    state,
  );
  const fixture = await seed(
    seedServer,
    state,
    path.join(root, "current/e2e/go/testdata/fixture-mod.zip"),
  ).finally(() => stopServer(seedServer));
  console.log(`Seeded one real installed mod: ${fixture.modName}`);
  if (process.env.PALETTE_PAIR_SEED_ONLY === "1") {
    await verifyFixtureStartup(state, fixture);
    return;
  }
  const browser = await launchBrowser(path.join(root, "browser"));
  await compare(browser, state, fixture).finally(() => stopBrowser(browser));
}

async function verifyFixtureStartup(state, fixture) {
  const baseline = await startServer(
    path.join(root, "baseline/build/bin/modkeeper-server"),
    state,
  );
  await (async () => {
    const workspace = await command(baseline, "GetLibraryWorkspace");
    assert.equal(
      workspace.modsByLibraryId[fixture.id][0].name,
      fixture.modName,
    );
    console.log("Baseline real server reads the same installed fixture");
  })().finally(() => stopServer(baseline));
  const wails = await startServer(path.join(root, "wails-server"), state);
  await (async () => {
    const response = await fetch(wails.url);
    assert.match(
      await response.text(),
      /<html/i,
      "Wails did not serve its frontend",
    );
    const runtime = await fetch(`${wails.url}/wails/runtime`, {
      method: "POST",
      headers: {
        "content-type": "application/json",
        origin: wails.url,
        "x-wails-client-id": "palette-pair",
      },
      body: JSON.stringify({
        object: 0,
        method: 0,
        args: {
          "call-id": "palette-pair-workspace",
          methodID: 188297059,
          args: [],
        },
      }),
    });
    const workspace = await runtime.json();
    assert.ok(
      runtime.ok,
      `Wails workspace request failed: ${JSON.stringify(workspace)}`,
    );
    assert.equal(
      workspace.modsByLibraryId[fixture.id][0].name,
      fixture.modName,
    );
    console.log(
      "Wails real server served its frontend and read the same installed fixture",
    );
  })().finally(() => stopServer(wails));
}

async function launchBrowser(profile) {
  await mkdir(profile);
  // Launch directly: Playwright's default Chromium arguments include sandbox
  // overrides. CDP is bound to loopback and uses this disposable profile.
  const network = await startLoopbackBrowserProxy();
  const child = spawn(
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
      env: {
        ...process.env,
        HOME: profile,
        USERPROFILE: profile,
        XDG_CONFIG_HOME: profile,
        XDG_CACHE_HOME: profile,
        XDG_RUNTIME_DIR: profile,
        TMPDIR: profile,
        TMP: profile,
        TEMP: profile,
      },
      stdio: ["ignore", "pipe", "pipe"],
    },
  );
  let log = "";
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
  const result = { child, closed, connection: null, network };
  let port;
  await waitFor(async () => {
    if (ended) throw new Error(`Chromium exited before CDP was ready: ${log}`);
    const contents = await readFile(
      path.join(profile, "DevToolsActivePort"),
      "utf8",
    ).catch(() => "");
    port = Number(contents.split("\n")[0]);
    return port > 0;
  }, "sandboxed Chromium CDP").catch(async (error) => {
    await stopBrowser(result);
    throw error;
  });
  result.connection = await chromium
    .connectOverCDP(`http://127.0.0.1:${port}`)
    .catch(async (error) => {
      await stopBrowser(result);
      throw error;
    });
  return result;
}

async function stopBrowser(browser) {
  if (browser.connection) await browser.connection.close();
  if (browser.child.exitCode === null && browser.child.signalCode === null) {
    let timer;
    browser.child.once("close", () => clearTimeout(timer));
    timer = setTimeout(() => {
      if (browser.child.exitCode === null && browser.child.signalCode === null) browser.child.kill("SIGKILL");
    }, 3000);
    browser.child.kill("SIGTERM");
    await browser.closed;
    clearTimeout(timer);
  }
  await browser.network.close();
}

async function compare(browser, state, fixture) {
  const versions = [
    ["wails", path.join(root, "wails-server")],
    ["before", path.join(root, "baseline/build/bin/modkeeper-server")],
    ["after", path.join(root, "current/build/bin/modkeeper-server")],
  ];
  for (const theme of ["light", "dark"]) {
    const settings = await startServer(versions[2][1], state);
    await setTheme(settings, theme).finally(() => stopServer(settings));
    for (const [version, binary] of versions) {
      const server = await startServer(binary, state);
      await captureVersion(browser, server, fixture, version, theme).finally(
        () => stopServer(server),
      );
    }
  }
  console.log(
    `Screenshots saved to ${output}; inspect each matching triplet before declaring visual parity.`,
  );
}

async function captureVersion(browser, server, fixture, version, theme) {
  for (const [size, width] of [
    ["wide", 1200],
    ["narrow", 350],
  ]) {
    const context = await browser.connection.newContext({
      viewport: { width, height: 800 },
      deviceScaleFactor: 1,
    });
    await context.route("**/*", (route) => {
      const url = new URL(route.request().url());
      return url.hostname === "127.0.0.1" ? route.continue() : route.abort();
    });
    const page = await context.newPage();
    await installTrace(page);
    await (async () => {
      await page.goto(server.url);
      if (version === "wails") {
        await page
          .getByText(fixture.modName, { exact: false })
          .first()
          .waitFor();
      } else {
        await page.locator("canvas").waitFor();
        await waitFor(
          async () => (await page.screenshot()).length > 10000,
          "MyGo painted canvas",
        );
      }
      await verifySandbox(browser);
      const base = `${version}-${theme}-${size}`;
      const closed = await page.screenshot({
        path: path.join(output, `${base}-closed.png`),
      });
      await page.keyboard.press("Control+k");
      await page.waitForTimeout(350);
      const opened = await page.screenshot({
        path: path.join(output, `${base}-open.png`),
      });
      assertBackdrop(
        opened,
        closed,
        width,
        `${base}: Ctrl+K did not show the overlay`,
      );
      if (version === "wails") await exerciseWails(page, fixture, base);
      else if (version === "before") {
        await exerciseMyGo(page, fixture, base, width, false, closed).catch(
          (error) => {
            console.log(
              `${base}: baseline interaction failed: ${error.message}`,
            );
          },
        );
      } else
        await exerciseMyGo(page, fixture, base, width, true, closed).catch(
          async (error) => {
            await saveTrace(page, output, base, error);
            throw error;
          },
        );
      console.log(`${base}: captured and exercised pointer and keyboard`);
    })().finally(() => context.close());
  }
}

async function exerciseWails(page, fixture, base) {
  const input = page.getByRole("combobox", { name: "Search mods" });
  await input.waitFor();
  assert.ok(
    await input.evaluate((element) => element === document.activeElement),
    "Wails search lacks focus",
  );
  await input.fill("no-such-palette-result");
  await page.getByText("No matching mods").waitFor();
  await page.screenshot({ path: path.join(output, `${base}-no-results.png`) });
  await input.fill(fixture.modName);
  await page
    .getByRole("option", { name: new RegExp(fixture.modName) })
    .waitFor();
  await page.screenshot({ path: path.join(output, `${base}-filtered.png`) });
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await page.getByRole("dialog").waitFor({ state: "hidden" });
  await page.getByRole("button", { name: "Search mods" }).click();
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "hidden" });
  assert.ok(
    await page
      .getByRole("button", { name: "Search mods" })
      .evaluate((element) => element === document.activeElement),
    "Wails did not restore search focus",
  );
}

async function exerciseMyGo(
  page,
  fixture,
  base,
  width,
  expectKeyboard,
  closed,
) {
  await page.keyboard.type("no-such-palette-result");
  await page.waitForTimeout(250);
  await page.screenshot({ path: path.join(output, `${base}-no-results.png`) });
  await page.keyboard.press("Control+a");
  await page.keyboard.type(fixture.modName);
  await page.waitForTimeout(250);
  await page.screenshot({ path: path.join(output, `${base}-filtered.png`) });
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Enter");
  await page.waitForTimeout(250);
  if (expectKeyboard)
    assertNotBackdrop(
      await page.screenshot(),
      closed,
      width,
      `${base}: Enter did not close the filtered result`,
    );
  await page.mouse.click(width / 2, 20);
  await page.waitForTimeout(250);
  assertBackdrop(
    await page.screenshot(),
    closed,
    width,
    `${base}: pointer search did not open overlay`,
  );
  await page.keyboard.press("Escape");
  await page.waitForTimeout(250);
  assertNotBackdrop(
    await page.screenshot(),
    closed,
    width,
    `${base}: Escape did not dismiss overlay`,
  );
  if (expectKeyboard) {
    await page.keyboard.press("Enter");
    await page.waitForTimeout(250);
    assertBackdrop(
      await page.screenshot(),
      closed,
      width,
      `${base}: focus did not return to search trigger`,
    );
    await page.keyboard.press("Escape");
    await page.waitForTimeout(250);
  }
  await page.mouse.click(width / 2, 20);
  await page.waitForTimeout(250);
  await page.mouse.click(4, 790);
  await page.waitForTimeout(250);
  assertNotBackdrop(
    await page.screenshot(),
    closed,
    width,
    `${base}: backdrop click did not dismiss overlay`,
  );
  if (!expectKeyboard) return;
  await page.mouse.click(width / 2, 20);
  await waitForPaletteInput(page, base);
  await page.keyboard.press("Control+a");
  await page.keyboard.type(fixture.modName);
  const target = await resultTarget(page, fixture, base);
  const beforePick = await page.screenshot({
    path: path.join(output, `${base}-pointer-target.png`),
  });
  await page.evaluate(() => {
    window.__paletteProbe.events = [];
  });
  await page.mouse.down();
  await page.mouse.up();
  await assertPicked(page, base, target.id);
  await waitFor(
    async () =>
      pixel(await page.screenshot(), width) - pixel(beforePick, width) > 8,
    `${base}: pointer result did not dismiss the backdrop`,
  );
  const afterPick = await page.screenshot({
    path: path.join(output, `${base}-pointer-after.png`),
  });
  // Locate can change the page behind the dialog, so comparing against the
  // original closed screenshot can give a false failure. Reopening must dim
  // the just-captured page; if the result click missed, this click dismisses
  // the still-open dialog instead and cannot satisfy the postcondition.
  await page.mouse.click(width / 2, 20);
  await waitFor(
    async () =>
      pixel(afterPick, width) - pixel(await page.screenshot(), width) > 8,
    `${base}: pointer result did not close overlay and allow reopening`,
  );
  await page.evaluate(() => {
    const input = document.activeElement;
    input.dispatchEvent(
      new CompositionEvent("compositionstart", { bubbles: true, data: "" }),
    );
    input.dispatchEvent(
      new CompositionEvent("compositionupdate", { bubbles: true, data: "に" }),
    );
    for (const key of ["ArrowDown", "Enter", "Escape"]) {
      input.dispatchEvent(
        new KeyboardEvent("keydown", { bubbles: true, key, isComposing: true }),
      );
    }
  });
  await page.waitForTimeout(250);
  assertBackdrop(
    await page.screenshot(),
    closed,
    width,
    `${base}: composition key dismissed the overlay`,
  );
  await page.evaluate(() =>
    document.activeElement.dispatchEvent(
      new CompositionEvent("compositionend", { bubbles: true, data: "" }),
    ),
  );
  await page.keyboard.press("Escape");
  await page.waitForTimeout(250);
  assertNotBackdrop(
    await page.screenshot(),
    closed,
    width,
    `${base}: Escape after composition did not dismiss overlay`,
  );
}

// The canvas has no DOM result nodes. These checks prove modal presence and
// dismissal, not the text or alignment; the saved images still need inspection.
function pixel(buffer, width) {
  const png = PNG.sync.read(buffer);
  const i = (790 * width + 4) * 4;
  return png.data[i] + png.data[i + 1] + png.data[i + 2];
}
function assertBackdrop(buffer, closed, width, message) {
  assert.ok(pixel(closed, width) - pixel(buffer, width) > 8, message);
}
function assertNotBackdrop(buffer, closed, width, message) {
  assert.ok(
    Math.abs(pixel(closed, width) - pixel(buffer, width)) < 12,
    message,
  );
}

async function verifySandbox(browser) {
  const pages = browser.connection
    .contexts()
    .flatMap((context) => context.pages());
  assert.ok(pages.length, "No browser page available for sandbox check");
  const renderer = [];
  const pending = [String(browser.child.pid)];
  const visited = new Set();
  while (pending.length) {
    const pid = pending.pop();
    if (visited.has(pid)) continue;
    visited.add(pid);
    const cmd = await readFile(`/proc/${pid}/cmdline`, "utf8").catch(() => "");
    if (cmd.includes("--type=renderer")) {
      assert.ok(!cmd.includes("--no-sandbox"), "Renderer has --no-sandbox");
      const status = await readFile(`/proc/${pid}/status`, "utf8");
      assert.match(
        status,
        /^Seccomp:\s+2$/m,
        "Renderer seccomp filter is not active",
      );
      renderer.push(pid);
    }
    const threads = await readdir(`/proc/${pid}/task`).catch(() => []);
    for (const tid of threads) {
      const children = await readFile(
        `/proc/${pid}/task/${tid}/children`,
        "utf8",
      ).catch(() => "");
      pending.push(...children.trim().split(/\s+/).filter(Boolean));
    }
  }
  assert.ok(
    renderer.length,
    "Could not find an owned sandboxed Chromium renderer",
  );
  console.log(
    `Renderer sandbox verified: ${renderer.length} renderer(s), seccomp mode 2`,
  );
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
