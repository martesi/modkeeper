const { test } = require("node:test");
const assert = require("node:assert/strict");
const http = require("node:http");
const {
  assertGuardedE2EServerInfo,
  isLoopbackRequest,
  parseGoBuildMetadata,
  startLoopbackBrowserProxy,
} = require("./network-guard.cjs");

const guardedServerInfo = [
  "binary: go1.27.3",
  "\tpath\tgithub.com/martes/modkeeper",
  "\tbuild\t-tags=server,e2e,modkeeper_test_network",
].join("\n");

test("E2E server identity requires the guarded Modkeeper server build", () => {
  const info = parseGoBuildMetadata(guardedServerInfo);
  assert.equal(info.modulePath, "github.com/martes/modkeeper");
  assert.deepEqual([...info.tags].sort(), [
    "e2e",
    "modkeeper_test_network",
    "server",
  ]);
  assert.doesNotThrow(() => assertGuardedE2EServerInfo(guardedServerInfo));
  assert.throws(
    () =>
      assertGuardedE2EServerInfo(
        guardedServerInfo.replace(",modkeeper_test_network", ""),
      ),
    /modkeeper_test_network/,
  );
  assert.throws(
    () =>
      assertGuardedE2EServerInfo(
        guardedServerInfo.replace("github.com/martes/modkeeper", "example.invalid/server"),
      ),
    /module/,
  );
});

test("browser network guard accepts only numeric loopback destinations", () => {
  for (const url of [
    "http://127.0.0.1:8080/health",
    "http://127.22.1.9:8080/api",
    "https://[::1]:8443/",
    "ws://127.0.0.1:8080/events",
  ]) {
    assert.equal(isLoopbackRequest(url), true, url);
  }
  for (const url of [
    "http://example.com/",
    "http://localhost:8080/",
    "https://192.0.2.1/",
    "wss://[2001:db8::1]/",
    "file:///etc/passwd",
  ]) {
    assert.equal(isLoopbackRequest(url), false, url);
  }
});


test("browser proxy refuses HTTPS tunnels at the local proxy socket", async (t) => {
  const attempts = [];
  const proxy = await startLoopbackBrowserProxy((method, url) => attempts.push([method, url]));
  t.after(() => proxy.close());
  const proxyURL = new URL(proxy.args[0].replace("--proxy-server=", ""));
  const target = "forge-image-fixture.invalid:443";
  const status = await new Promise((resolve, reject) => {
    const request = http.request(proxyURL, { method: "CONNECT", path: target });
    request.once("connect", (response, socket) => {
      socket.destroy();
      resolve(response.statusCode);
    });
    request.once("error", reject);
    request.end();
  });
  assert.equal(status, 403);
  assert.deepEqual(attempts, [["CONNECT", target]]);
});
