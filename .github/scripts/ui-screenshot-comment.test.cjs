const assert = require("node:assert/strict");
const test = require("node:test");
const report = require("./ui-screenshot-comment.cjs");

const repo = { id: 15, name: "modkeeper", full_name: "martesi/modkeeper" };
const marker = "<!-- modkeeper:ui-screenshots:v1 -->\n";
const bot = { login: "github-actions[bot]", type: "Bot" };
const head = { repo, ref: "fix/ui", sha: "a".repeat(40) };
const base = { repo, ref: "main", sha: "b".repeat(40) };

function fixture(changed = ["command-palette"]) {
  const pr = { number: 7, state: "open", head: { ...head }, base };
  const event = {
    id: 100, workflow_id: 34, run_number: 50, run_attempt: 2,
    head_repository: repo, repository: repo, head_branch: head.ref, head_sha: head.sha,
    name: "UI screenshots", path: ".github/workflows/ui-screenshots.yml",
    event: "pull_request", status: "completed", conclusion: "success", pull_requests: [pr],
  };
  const names = ["complete.txt", ...changed.flatMap((scene) => ["before", "after", "diff"].map((kind) => scene + "-" + kind + ".png"))];
  const artifacts = names.map((name, i) => ({
    id: 1000 + i, name: "modkeeper-ui-review-2-" + name, size_in_bytes: 100, expired: false,
    workflow_run: { id: event.id, repository_id: repo.id, head_repository_id: repo.id, head_sha: head.sha },
  }));
  const comments = [];
  const writes = [];
  const context = {
    repo: { owner: "martesi", repo: "modkeeper" },
    payload: { repository: repo, workflow_run: event },
  };
  const run = { ...event };
  const github = { rest: {
    actions: {
      getWorkflowRun: async () => ({ data: run }),
      listWorkflowRunArtifacts: async () => ({ data: { artifacts, total_count: artifacts.length } }),
    },
    pulls: { get: async () => ({ data: pr }) },
    issues: {
      listComments: async () => ({ data: comments }),
      updateComment: async (input) => writes.push({ action: "update", ...input }),
      createComment: async (input) => writes.push({ action: "create", ...input }),
    },
  } };
  return { artifacts, comments, event, pr, run, writes, invoke: () => report({ github, context, core: { info() {} } }) };
}

test("links only changed scenes from the current attempt and creates one comment", async () => {
  const f = fixture();
  f.artifacts.push({ name: "modkeeper-ui-review-1-manage-library-picker-diff" });
  f.comments.push({ id: 21, user: { login: "martesi", type: "User" }, body: marker });
  await f.invoke();
  assert.equal(f.writes.length, 1);
  const [comment] = f.writes;
  assert.equal(comment.action, "create");
  assert.equal(comment.issue_number, 7);
  assert.match(comment.body, /Command palette.*before.*after.*diff/);
  assert.match(comment.body, /github\.com\/martesi\/modkeeper\/actions\/runs\/100\/artifacts\/1001/);
  assert.doesNotMatch(comment.body, /Manage Library/);

  f.comments.push({ id: 22, user: bot, body: comment.body });
  await f.invoke();
  assert.equal(f.writes.length, 1);
});

test("updates the bot comment when a later successful run has zero changes", async () => {
  const f = fixture([]);
  f.comments.push({ id: 94, user: bot, body: marker + "<!-- ui-screenshot-run:49.1 -->\nOld links" });
  await f.invoke();
  assert.equal(f.writes.length, 1);
  assert.equal(f.writes[0].action, "update");
  assert.equal(f.writes[0].comment_id, 94);
  assert.match(f.writes[0].body, /No screenshot changes\./);
  assert.doesNotMatch(f.writes[0].body, /Old links/);
});

test("leaves a new PR without a comment when no image changed", async () => {
  const f = fixture([]);
  await f.invoke();
  assert.equal(f.writes.length, 0);
});

test("ignores stale heads, stale attempts, other workflows and fork associations", async () => {
  for (const modify of [
    (f) => { f.pr.head.sha = "d".repeat(40); },
    (f) => { f.run.run_attempt++; },
    (f) => { f.event.path = ".github/workflows/different.yml"; },
    (f) => { f.event.head_repository = { id: 16 }; },
    (f) => { f.event.pull_requests = []; },
    (f) => { f.comments.push({ id: 95, user: bot, body: marker + "<!-- ui-screenshot-run:51.1 -->\nNew links" }); },
  ]) {
    const f = fixture();
    modify(f);
    await f.invoke();
    assert.equal(f.writes.length, 0);
  }
});

test("rejects incomplete sets, mismatched run IDs and unrecognized names", async () => {
  for (const modify of [
    (f) => { f.artifacts.pop(); },
    (f) => { f.artifacts[1].workflow_run.id++; },
    (f) => { f.artifacts[1].name = "modkeeper-ui-review-2-unknown"; },
  ]) {
    const f = fixture();
    modify(f);
    await assert.rejects(f.invoke(), /screenshot artifact/);
    assert.equal(f.writes.length, 0);
  }
});
