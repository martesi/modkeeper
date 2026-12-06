const assert = require("node:assert/strict");
const { EventEmitter, once } = require("node:events");
const http = require("node:http");
const { test } = require("node:test");
process.env.REGISTRY_ROOT = require("node:os").tmpdir();
const { installSearchObserver, observeSearch } = require("./runner.cjs");

test("real HTTP empty, 503 and retry ignore an unrelated pending body", async (t) => {
  const bodies = [
    { result: { mods: { items: [] }, addons: { items: [] } } },
    { error: "503" },
    { result: { mods: { items: [{}, {}] }, addons: { items: [{}] } } },
  ];
  const received = [];
  let pending;
  const server = http.createServer(async (req, res) => {
    let body = "";
    for await (const chunk of req) body += chunk;
    if (req.url === "/unrelated") {
      res.end(body);
      return;
    }
    received.push(body);
    if (JSON.parse(body).name === "Other") {
      res.writeHead(200, { "content-type": "application/json" });
      res.flushHeaders();
      pending = res;
      return;
    }
    const index = received.filter((value) => JSON.parse(value).name === "ForgeSearch").length - 1;
    res.writeHead(index === 1 ? 503 : 200, { "content-type": "application/json" });
    res.end(index === 3 ? "invalid-json" : JSON.stringify(bodies[index]));
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  t.after(() => {
    pending?.end("{}");
    server.closeAllConnections();
    server.close();
    delete global.window;
  });
  const url = `http://127.0.0.1:${server.address().port}/api/command`;
  global.window = { fetch, location: { href: url } };
  installSearchObserver();
  const stream = new ReadableStream({ start(controller) { controller.enqueue(new TextEncoder().encode("stream body")); controller.close(); } });
  const unrelated = new Request(new URL("/unrelated", url), { method: "POST", body: stream, duplex: "half" });
  assert.equal(await (await window.fetch(unrelated)).text(), "stream body");
  assert.equal(window.__registrySearchObserver.length, 0);
  const page = new EventEmitter();
  page.evaluate = (fn, arg) => fn(arg);
  const input = { query: "", modPage: 1, addonPage: 1, perPage: 20 };
  const data = JSON.stringify({ name: "ForgeSearch", input });
  for (let i = 0; i < bodies.length; i++) {
    let original;
    const observed = observeSearch(page, async () => {
      if (i === 0) await window.fetch(url, { method: "POST", body: JSON.stringify({ name: "Other" }) });
      page.emit("request", { url: () => url, postData: () => data });
      original = await window.fetch(url, { method: "POST", body: new TextEncoder().encode(data) });
      assert.equal(original.status, i === 1 ? 503 : 200);
      assert.deepEqual(await original.json(), bodies[i]);
    });
    const timeout = new Promise((_, reject) => { const timer = setTimeout(() => reject(new Error("unrelated body blocked search")), 1000); timer.unref(); });
    assert.deepEqual(await Promise.race([observed, timeout]), bodies[i]);
    const record = window.__registrySearchObserver[i];
    assert.equal(record.request, data);
    assert.deepEqual(await record.response, { body: bodies[i], status: i === 1 ? 503 : 200 });
  }
  await assert.rejects(observeSearch(page, async () => {
    page.emit("request", { url: () => url, postData: () => data });
    const response = await window.fetch(url, { method: "POST", body: data });
    assert.equal(await response.text(), "invalid-json");
  }), /SyntaxError/);
  assert.deepEqual(received, [JSON.stringify({ name: "Other" }), data, data, data, data]);
});
