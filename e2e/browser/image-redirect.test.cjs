const assert = require("node:assert/strict");
const { execFile } = require("node:child_process");
const { mkdtemp, rm } = require("node:fs/promises");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { promisify } = require("node:util");
const { startLoopbackBrowserProxy } = require("./network-guard.cjs");

test("sandboxed Chromium permits fixture image redirects and blocks external image redirects", async (t) => {
  assert.ok(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE, "Set PLAYWRIGHT_CHROMIUM_EXECUTABLE");
  const profile = await mkdtemp(path.join(process.env.TMPDIR || "/tmp", "mk-guard-"));
  t.after(() => rm(profile, { recursive: true, force: true }));
  const blocked = [];
  const network = await startLoopbackBrowserProxy((method, url) => blocked.push([method, url]));
  t.after(() => network.close());

  const foreignHost = "forge-image-fixture.invalid";
  let externalHits = 0;
  const fixture = http.createServer((request, response) => {
    const port = fixture.address().port;
    const external = request.headers.host === `${foreignHost}:${port}`;
    switch (request.url) {
      case "/":
        response.writeHead(200, { "content-type": "text/html" }).end(`
          <img src="/loopback-redirect" onload="this.dataset.result='loaded'">
          <img src="/foreign-redirect" onload="this.dataset.result='loaded'" onerror="this.dataset.result='blocked'">
        `);
        break;
      case "/loopback-redirect":
        response.writeHead(302, { location: "/fixture.svg" }).end();
        break;
      case "/foreign-redirect":
        response.writeHead(302, { location: `http://${foreignHost}:${port}/fixture.svg` }).end();
        break;
      case "/fixture.svg":
        if (external) externalHits++;
        response.writeHead(200, { "content-type": "image/svg+xml" })
          .end('<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>');
        break;
      default:
        response.writeHead(404).end();
    }
  });
  await new Promise((resolve, reject) => fixture.once("error", reject).listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise((resolve) => fixture.close(resolve)));
  const port = fixture.address().port;

  const { stdout, stderr } = await promisify(execFile)(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE, [
    "--headless",
    "--disable-gpu",
    "--no-first-run",
    "--disable-component-update",
    `--user-data-dir=${profile}`,
    // Even without the proxy, the foreign-looking target is this fixture.
    `--host-resolver-rules=MAP ${foreignHost} 127.0.0.1, MAP * ~NOTFOUND, EXCLUDE 127.0.0.1`,
    ...network.args,
    "--dump-dom",
    `http://127.0.0.1:${port}/`,
  ], { timeout: 15_000 });
  assert.match(stdout, /src="\/loopback-redirect"[^>]*data-result="loaded"/, stderr);
  assert.match(stdout, /src="\/foreign-redirect"[^>]*data-result="blocked"/);
  assert.equal(externalHits, 0);
  assert.ok(blocked.some(([method, url]) =>
    method === "GET" && url === `http://${foreignHost}:${port}/fixture.svg`
  ), JSON.stringify(blocked));
});
