const TaskStage = Object.freeze({
  Started: "sync_plan",
  Progress: "sync_deploy",
  Cancelled: "task_cancelled",
});

class TaskEventFixture {
  constructor(epoch = `fixture-${randomUUID()}`) {
    this.epoch = epoch;
    this.cursor = 0;
    // The checkpoint contains only the initial workspace snapshot. Keep its
    // cursor at the journal start so new clients can replay every task event.
    this.snapshotCursor = 0;
    this.initialized = false;
    this.versionedWorkspace = null;
    this.events = [];
    this.task = null;
    this.cancelRequests = [];
  }

  initialize(realCheckpoint) {
    if (this.initialized) return this.checkpoint();
    const workspace = realCheckpoint?.versionedWorkspace;
    if (!realCheckpoint?.epoch || !workspace || workspace.serverEpoch !== realCheckpoint.epoch || !workspace.workspaceRevision)
      throw new Error("task fixture requires a valid initial workspace checkpoint");
    this.versionedWorkspace = { ...workspace, serverEpoch: this.epoch };
    this.initialized = true;
    return this.checkpoint();
  }

  checkpoint() {
    if (!this.initialized) throw new Error("task fixture has no initial workspace snapshot");
    return {
      epoch: this.epoch,
      afterCursor: this.snapshotCursor,
      versionedWorkspace: { ...this.versionedWorkspace },
    };
  }

  start(taskId, libraryId, clientAttemptId, admissionCursor) {
    if (!this.initialized) throw new Error("task fixture has no initial workspace snapshot");
    if (typeof clientAttemptId !== "string" || !clientAttemptId)
      throw new Error("task fixture requires the submitted client attempt ID");
    if (admissionCursor !== this.cursor) throw new Error("task admission cursor does not match fixture checkpoint");
    this.admissionCursor = admissionCursor;
    this.task = { taskId, libraryId, clientAttemptId, executionId: `fixture-execution-${randomUUID()}` };
    this.publish("started", TaskStage.Started, 0, null);
    this.publish("progress", TaskStage.Progress, 42, null);
    return {
      accepted: true,
      cancellable: true,
      executionId: this.task.executionId,
      admissionCursor,
      serverEpoch: this.epoch,
      clientAttemptId: this.task.clientAttemptId,
    };
  }

  cancel(taskId, libraryId) {
    if (!this.task || taskId !== this.task.taskId || libraryId !== this.task.libraryId)
      throw new Error("cancel task or library ID did not match admitted task");
    this.cancelRequests.push({ taskId, libraryId });
    this.publish("completed", TaskStage.Cancelled, 42, null);
  }

  eventsAfter(cursor) {
    if (!Number.isSafeInteger(cursor) || cursor < 0) throw new Error("invalid fixture event cursor");
    if (cursor > this.cursor) {
      return {
        events: [{
          kind: "reset",
          cursor,
          data: { reason: "future_cursor", epoch: this.epoch },
        }],
        next: cursor,
        epoch: this.epoch,
        missingRange: null,
      };
    }
    const events = this.events.filter((event) => event.cursor > cursor);
    return {
      events,
      next: events.at(-1)?.cursor ?? this.cursor,
      epoch: this.epoch,
      missingRange: null,
    };
  }

  publish(kind, stage, percent, log) {
    this.cursor++;
    this.events.push({
      kind: "progress",
      cursor: this.cursor,
      data: {
        taskId: this.task.taskId,
        libraryId: this.task.libraryId,
        clientAttemptId: this.task.clientAttemptId,
        executionId: this.task.executionId,
        cancellable: true,
        admissionCursor: this.admissionCursor,
        serverEpoch: this.epoch,
        operation: "sync",
        sequence: this.events.length + 1,
        kind,
        stage,
        percent: percent === 0 ? null : percent,
        log,
      },
    });
  }
}

module.exports = { TaskEventFixture };
const { randomUUID } = require("node:crypto");
