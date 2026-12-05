const { createServer } = require("node:http");
const { TaskEventFixture } = require("./task-fixture.cjs");

const READ_ONLY_COMMANDS = new Set(["GetLibraryWorkspace", "GetSettings"]);

async function startTaskEventProxy(base) {
  const fixture = new TaskEventFixture();
  const proxy = { fixture, snapshotPromise: null };
  const server = createServer((request, response) => {
    void handleTaskProxyRequest(request, response, base, proxy).catch((error) => {
      if (response.headersSent) {
        response.destroy(error);
        return;
      }
      sendJSON(response, 500, { error: error.message });
    });
  });
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  return { ...proxy, server, url: `http://127.0.0.1:${server.address().port}` };
}

async function handleTaskProxyRequest(request, response, base, proxy) {
  const chunks = [];
  for await (const chunk of request) chunks.push(chunk);
  const body = Buffer.concat(chunks);
  const url = new URL(request.url, "http://127.0.0.1");

  if (url.pathname === "/api/checkpoint" && request.method === "GET") {
    const checkpoint = await initialSnapshot(base, proxy);
    sendJSON(response, 200, { result: proxy.fixture.initialize(checkpoint) });
    return;
  }
  if (url.pathname === "/api/events" && request.method === "GET") {
    const rawCursor = url.searchParams.get("after") || "0";
    if (!/^(0|[1-9]\d*)$/.test(rawCursor) || !Number.isSafeInteger(Number(rawCursor))) {
      sendJSON(response, 400, { error: "invalid fixture event cursor" });
      return;
    }
    sendJSON(response, 200, proxy.fixture.eventsAfter(Number(rawCursor)));
    return;
  }
  if (url.pathname === "/api/command" && request.method === "POST") {
    await handleCommand(response, base, proxy, body);
    return;
  }
  if (url.pathname.startsWith("/api/")) {
    sendJSON(response, 403, { error: "API route is not allowed in the simulated task session" });
    return;
  }
  if ((request.method === "GET" || request.method === "HEAD") && !url.pathname.startsWith("//")) {
    await forwardRequest(request, response, base, body);
    return;
  }
  sendJSON(response, 403, { error: "request is not allowed in the simulated task session" });
}

async function initialSnapshot(base, proxy) {
  if (proxy.fixture.initialized) return proxy.fixture.checkpoint();
  if (!proxy.snapshotPromise) {
    proxy.snapshotPromise = forwardReadOnly(base, "/api/checkpoint", "GET")
      .then(({ status, body }) => {
        if (status < 200 || status >= 300) throw new Error(`initial workspace checkpoint failed (${status})`);
        const response = JSON.parse(body.toString());
        if (response.error || !response.result) throw new Error(response.error || "initial workspace checkpoint is missing");
        return response.result;
      })
      .catch((error) => {
        proxy.snapshotPromise = null;
        throw error;
      });
  }
  return proxy.snapshotPromise;
}

async function handleCommand(response, base, proxy, body) {
  let command;
  try {
    command = JSON.parse(body.toString());
  } catch {
    sendJSON(response, 400, { error: "invalid command JSON" });
    return;
  }
  if (command.name === "SyncMods") {
    const input = command.input || {};
    if (!proxy.fixture.initialized) {
      sendJSON(response, 409, { error: "task fixture has no initial workspace snapshot" });
      return;
    }
    if (typeof input.taskId !== "string" || !input.taskId || typeof input.libraryId !== "string" || !input.libraryId ||
        typeof input.clientAttemptId !== "string" || !input.clientAttemptId) {
      sendJSON(response, 400, { error: "simulated SyncMods requires taskId, libraryId, and clientAttemptId" });
      return;
    }
    sendJSON(response, 200, { result: proxy.fixture.start(input.taskId, input.libraryId, input.clientAttemptId, proxy.fixture.cursor) });
    return;
  }
  if (command.name === "CancelTask") {
    const input = command.input || {};
    try {
      proxy.fixture.cancel(input.taskId, input.libraryId);
    } catch (error) {
      sendJSON(response, 409, { error: error.message });
      return;
    }
    sendJSON(response, 200, { result: null });
    return;
  }
  if (READ_ONLY_COMMANDS.has(command.name)) {
    const upstream = await forwardReadOnly(base, "/api/command", "POST", body);
    if (upstream.status < 200 || upstream.status >= 300) {
      response.writeHead(upstream.status, { "content-type": upstream.contentType, "content-length": upstream.body.length });
      response.end(upstream.body);
      return;
    }
    const value = JSON.parse(upstream.body.toString());
    if (command.name === "GetLibraryWorkspace" && proxy.fixture.initialized && value.result) {
      value.result.serverEpoch = proxy.fixture.epoch;
    }
    sendJSON(response, upstream.status, value);
    return;
  }
  if (command.name === "ApplyWindowEffect") {
    sendJSON(response, 200, { result: null });
    return;
  }
  sendJSON(response, 403, { error: `command ${String(command.name)} is not allowed in the simulated task session` });
}

async function forwardRequest(request, response, base, body) {
  const upstream = await forwardReadOnly(base, request.url, request.method, body);
  response.writeHead(upstream.status, {
    "content-type": upstream.contentType,
    "content-length": upstream.body.length,
  });
  response.end(upstream.body);
}

async function forwardReadOnly(base, path, method, body = Buffer.alloc(0)) {
  const headers = { origin: base, "x-modkeeper-request": "1" };
  if (body.length) headers["content-type"] = "application/json";
  const upstream = await fetch(base + path, {
    method,
    headers,
    body: body.length && method !== "GET" && method !== "HEAD" ? body : undefined,
  });
  return {
    status: upstream.status,
    contentType: upstream.headers.get("content-type") || "application/octet-stream",
    body: Buffer.from(await upstream.arrayBuffer()),
  };
}

function sendJSON(response, status, body) {
  const data = Buffer.from(JSON.stringify(body));
  response.writeHead(status, { "content-type": "application/json", "content-length": data.length });
  response.end(data);
}

async function closeTaskEventProxy(proxy) {
  await new Promise((resolve, reject) => proxy.server.close((error) => error ? reject(error) : resolve()));
}

module.exports = { closeTaskEventProxy, startTaskEventProxy };
