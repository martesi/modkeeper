const assert = require("node:assert/strict");
const { createServer } = require("node:http");
const { test } = require("node:test");
const { closeTaskEventProxy, startTaskEventProxy } = require("./task-event-proxy.cjs");

test("task proxy isolates its journal after the initial real workspace checkpoint", async (t) => {
  const upstreamRequests = [];
  const realCheckpoint = {
    epoch: "real-server-epoch",
    afterCursor: 41,
    versionedWorkspace: { serverEpoch: "real-server-epoch", workspaceRevision: 7, activeLibraryId: "library-6" },
  };
  const upstream = createServer((request, response) => {
    upstreamRequests.push(`${request.method} ${request.url}`);
    if (request.url === "/api/checkpoint") {
      json(response, { result: realCheckpoint });
      return;
    }
    if (request.url.startsWith("/api/events")) {
      json(response, {
        epoch: "real-server-epoch", next: 42, missingRange: null,
        events: [{ kind: "progress", cursor: 42, data: { taskId: "real-task" } }],
      });
      return;
    }
    if (request.url === "/api/command") {
      let body = "";
      request.on("data", (chunk) => { body += chunk; });
      request.on("end", () => {
        const command = JSON.parse(body);
        if (command.name === "GetSettings") json(response, { result: { theme: "system" } });
        else if (command.name === "GetLibraryWorkspace") json(response, { result: realCheckpoint.versionedWorkspace });
        else json(response, { result: null });
      });
      return;
    }
    json(response, { error: "not found" }, 404);
  });
  const upstreamURL = await listen(upstream);
  const proxy = await startTaskEventProxy(upstreamURL);
  t.after(() => closeTaskEventProxy(proxy));
  t.after(() => close(upstream));

  const beforeInit = await getJSON(`${proxy.url}/api/events?after=0`);
  assert.equal(beforeInit.epoch, proxy.fixture.epoch);
  assert.deepEqual(beforeInit.events, []);
  const earlyAdmission = await postCommand(proxy.url, "SyncMods", { taskId: "task-early", libraryId: "library-6" });
  assert.equal(earlyAdmission.status, 409);

  const initial = (await getJSON(`${proxy.url}/api/checkpoint`)).result;
  assert.equal(initial.epoch, proxy.fixture.epoch);
  assert.notEqual(initial.epoch, realCheckpoint.epoch);
  assert.equal(initial.afterCursor, 0, "fixture cursor must not inherit the real journal cursor");
  assert.equal(initial.versionedWorkspace.serverEpoch, initial.epoch);
  assert.equal(initial.versionedWorkspace.workspaceRevision, 7, "preserve the real workspace snapshot");

  const accepted = await postCommand(proxy.url, "SyncMods", {
    taskId: "task-9", libraryId: "library-6", clientAttemptId: "attempt-9",
  });
  assert.equal(accepted.status, 200);
  const receipt = accepted.result;
  assert.equal(receipt.cancellable, true);
  assert.equal(receipt.serverEpoch, initial.epoch);
  assert.equal(receipt.admissionCursor, 0);
  assert.equal(receipt.clientAttemptId, "attempt-9");
  const progressClient = await freshClientReplay(proxy.url);
  const simulated = progressClient.page;
  assert.equal(simulated.epoch, initial.epoch);
  assert.deepEqual(simulated.events.map((event) => event.cursor), [1, 2]);
  assert.ok(simulated.events.every((event) => event.data.serverEpoch === initial.epoch));
  assert.ok(simulated.events.every((event) => event.data.taskId === "task-9"));
  assert.ok(simulated.events.every((event) => event.data.clientAttemptId === "attempt-9"));
  assert.ok(simulated.events.every((event) => event.data.cancellable === true));
  assert.ok(simulated.events.every((event) => event.data.executionId === receipt.executionId));
  assert.ok(simulated.events.every((event) => event.data.taskId !== "real-task"));
  assert.equal(progressClient.checkpoint.afterCursor, 0);

  const repeated = (await getJSON(`${proxy.url}/api/checkpoint`)).result;
  assert.equal(repeated.epoch, initial.epoch);
  assert.equal(repeated.afterCursor, 0, "checkpoint cursor must keep new clients at the fixture replay start");
  assert.deepEqual(repeated.versionedWorkspace, initial.versionedWorkspace);

  const cancel = await postCommand(proxy.url, "CancelTask", { taskId: "task-9", libraryId: "library-6" });
  assert.equal(cancel.status, 200);
  const afterCancel = await getJSON(`${proxy.url}/api/events?after=2`);
  assert.deepEqual(afterCancel.events.map((event) => event.cursor), [3]);
  assert.equal(afterCancel.events[0].data.kind, "completed");
  assert.equal(afterCancel.events[0].data.executionId, receipt.executionId);

  const terminalClient = await freshClientReplay(proxy.url);
  assert.equal(terminalClient.checkpoint.afterCursor, 0);
  assert.deepEqual(terminalClient.page.events.map((event) => event.cursor), [1, 2, 3]);
  assert.equal(terminalClient.page.events.at(-1).data.kind, "completed");
  assert.equal(terminalClient.page.events.at(-1).data.stage, "task_cancelled");
  assert.ok(terminalClient.page.events.every((event) => event.data.clientAttemptId === "attempt-9"));
  assert.equal((await getJSON(`${proxy.url}/api/checkpoint`)).result.afterCursor, 0);

  const future = await getJSON(`${proxy.url}/api/events?after=99`);
  assert.equal(future.epoch, initial.epoch);
  assert.equal(future.next, 99);
  assert.deepEqual(future.events, [{
    kind: "reset", cursor: 99,
    data: { reason: "future_cursor", epoch: initial.epoch },
  }]);
  // WebBackend recovery reads events through checkpoint.AfterCursor. The stable
  // initial checkpoint has cursor zero, so the following normal poll replays all.
  const recoveryCheckpoint = (await getJSON(`${proxy.url}/api/checkpoint`)).result;
  const recoveryReplay = await getJSON(`${proxy.url}/api/events?after=0`);
  assert.equal(recoveryCheckpoint.afterCursor, 0);
  assert.deepEqual(recoveryReplay.events.filter((event) => event.cursor <= recoveryCheckpoint.afterCursor), []);
  const nextPoll = await getJSON(`${proxy.url}/api/events?after=${recoveryCheckpoint.afterCursor}`);
  assert.deepEqual(nextPoll.events.map((event) => event.cursor), [1, 2, 3]);
  assert.equal(nextPoll.events.at(-1).data.stage, "task_cancelled");

  assert.equal((await postCommand(proxy.url, "CreateLibrary", { name: "forbidden" })).status, 403);
  assert.equal((await getJSON(`${proxy.url}/api/registry/mutate`, "POST")).status, 403);
  await postCommand(proxy.url, "GetSettings", null);
  await postCommand(proxy.url, "GetLibraryWorkspace", null);
  assert.deepEqual(upstreamRequests, [
    "GET /api/checkpoint",
    "POST /api/command",
    "POST /api/command",
  ], "only the initial checkpoint and explicitly allowed read-only commands reach upstream");
});

async function postCommand(base, name, input) {
  return requestJSON(`${base}/api/command`, "POST", { name, input });
}

async function freshClientReplay(base) {
  const checkpointResponse = await getJSON(`${base}/api/checkpoint`);
  const checkpoint = checkpointResponse.result;
  const page = await getJSON(`${base}/api/events?after=${checkpoint.afterCursor}`);
  assert.equal(page.epoch, checkpoint.epoch);
  return { checkpoint, page };
}

async function getJSON(url, method = "GET") {
  return requestJSON(url, method);
}

async function requestJSON(url, method, body) {
  const response = await fetch(url, {
    method,
    headers: body === undefined ? {} : { "content-type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let value = null;
  try { value = await response.json(); } catch {}
  return Object.assign({ status: response.status }, value || {});
}

function json(response, value, status = 200) {
  const data = Buffer.from(JSON.stringify(value));
  response.writeHead(status, { "content-type": "application/json", "content-length": data.length });
  response.end(data);
}

function listen(server) {
  return new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => resolve(`http://127.0.0.1:${server.address().port}`));
  });
}

function close(server) {
  return new Promise((resolve, reject) => server.close((error) => error ? reject(error) : resolve()));
}
