const assert = require("node:assert/strict");
const { test } = require("node:test");
const { TaskEventFixture } = require("./task-fixture.cjs");

test("simulated task events honor cursors and keep terminal after cancellation", () => {
  const fixture = new TaskEventFixture("fixture-epoch");
  fixture.initialize({ epoch: "real-epoch", afterCursor: 803, versionedWorkspace: { serverEpoch: "real-epoch", workspaceRevision: 8 } });
  const receipt = fixture.start("task-7", "library-2", "attempt-7", 0);
  assert.equal(receipt.accepted, true);
  assert.match(receipt.executionId, /^fixture-execution-/);
  assert.equal(receipt.admissionCursor, 0);
  assert.equal(receipt.serverEpoch, "fixture-epoch");
  assert.equal(receipt.clientAttemptId, "attempt-7");
  const progress = fixture.eventsAfter(0).events;
  assert.deepEqual(progress.map((event) => event.cursor), [1, 2]);
  assert.deepEqual(progress.map((event) => event.data.stage), ["sync_plan", "sync_deploy"]);
  assert.deepEqual(progress.map((event) => event.data.sequence), [1, 2]);
  assert.ok(progress.every((event) => event.data.serverEpoch === "fixture-epoch"));
  assert.ok(progress.every((event) => event.data.clientAttemptId === "attempt-7"));
  assert.ok(progress.every((event) => event.data.admissionCursor === 0));
  assert.equal(fixture.checkpoint().afterCursor, 0, "workspace checkpoint stays at replay start");
  assert.deepEqual(fixture.eventsAfter(1).events.map((event) => event.cursor), [2]);
  assert.equal(fixture.eventsAfter(2).events.length, 0);
  fixture.cancel("task-7", "library-2");
  assert.deepEqual(fixture.eventsAfter(2).events.map((event) => event.data.stage), ["task_cancelled"]);
  assert.deepEqual(fixture.cancelRequests, [{ taskId: "task-7", libraryId: "library-2" }]);
  assert.throws(() => fixture.cancel("wrong-task", "library-2"), /did not match/);
  assert.deepEqual(fixture.eventsAfter(99).events[0].data, { reason: "future_cursor", epoch: "fixture-epoch" });
});
