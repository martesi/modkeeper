// Exercise Playwright's real launcher with an owned argument recorder, not Chromium.
const assert = require("node:assert/strict");
const { mkdtempSync, readFileSync, rmSync, writeFileSync } = require("node:fs");
const { tmpdir } = require("node:os");
const path = require("node:path");
const { test, after } = require("node:test");

const root = mkdtempSync(path.join(tmpdir(), "registry-launch-test-"));
process.env.REGISTRY_ROOT = root;
process.env.REGISTRY_EVIDENCE = root;
const { browserLaunchOptions } = require("./runner.cjs");
const { chromium } = require(process.env.REGISTRY_PLAYWRIGHT);
const { startLoopbackBrowserProxy } = require("../browser/network-guard.cjs");
after(() => rmSync(root, { recursive: true, force: true }));

test("Playwright uses an owned profile without disabling the sandbox", async () => {
  const record = path.join(root, "args.json");
  const executable = path.join(root, "record-args");
  const profile = path.join(root, "profile");
  writeFileSync(
    executable,
    `#!${process.execPath}\nrequire('node:fs').writeFileSync(${JSON.stringify(record)}, JSON.stringify(process.argv.slice(2))); process.exit(23);\n`,
    { mode: 0o700 },
  );
  const network = await startLoopbackBrowserProxy();
  try {
    await assert.rejects(
      chromium.launchPersistentContext(profile, browserLaunchOptions(executable, network.args)),
    );
  } finally {
    await network.close();
  }
  const args = JSON.parse(readFileSync(record, "utf8"));
  assert.ok(args.includes("--headless"));
  assert.ok(args.includes("--disable-gpu"));
  assert.ok(args.includes("--no-first-run"));
  assert.ok(args.includes(`--user-data-dir=${profile}`));
  assert.ok(args.includes("--remote-debugging-pipe"));
  assert.ok(network.args.every((arg) => args.includes(arg)));
  for (const flag of [
    "--no-sandbox",
    "--disable-setuid-sandbox",
    "--disable-seccomp-filter-sandbox",
    "--disable-gpu-sandbox",
    "--disable-web-security",
    "--enable-unsafe-swiftshader",
    "--unsafely-disable-devtools-self-xss-warnings",
  ]) {
    assert.ok(!args.includes(flag), `unexpected browser flag: ${flag}`);
  }
});
