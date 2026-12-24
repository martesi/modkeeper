const marker = "<!-- modkeeper:ui-screenshots:v1 -->";
const rankPattern = /^<!-- ui-screenshot-run:(\d+)\.(\d+) -->$/m;
const producerPath = ".github/workflows/ui-screenshots.yml";
const legacyScenes = {
  "library": "Library",
  "manage-library-picker": "Manage Library picker",
};
const reviewScenes = {
  "library-review.png": "Library toolbar",
  "library-empty-review.png": "Empty Library",
  "library-sync-menu-review.png": "Sync → Purge",
  "library-sync-menu-closed-base-review.png": "Sync → Purge (before: menu unavailable, Sync closed)",
  "library-add-menu-review.png": "Add Mod → Add folder",
  "manage-library-footer-review.png": "Manage Library footer",
  "manage-library-remove-review.png": "Remove library confirmation",
  "manage-library-picker-review.png": "New Library picker",
};
const legacyKinds = ["before", "after", "diff"];
const positiveInt = (value) => Number.isSafeInteger(value) && value > 0;

module.exports = async function report({ github, context, core }) {
  const event = context.payload.workflow_run;
  const repository = context.payload.repository;
  const { owner, repo } = context.repo;
  const association = event?.pull_requests?.[0];
  if (
    !event || !repository || repository.full_name !== owner + "/" + repo ||
    !positiveInt(event.id) || !positiveInt(event.run_number) || !positiveInt(event.run_attempt) ||
    event.name !== "UI screenshots" || event.path !== producerPath ||
    event.event !== "pull_request" || event.conclusion !== "success" ||
    event.repository?.id !== repository.id || event.head_repository?.id !== repository.id ||
    event.pull_requests?.length !== 1 || !positiveInt(association?.number) ||
    association.base?.repo?.id !== repository.id || association.head?.repo?.id !== repository.id ||
    association.head.ref !== event.head_branch || !/^[0-9a-f]{40}$/.test(event.head_sha)
  ) {
    core.info("No single same-repository screenshot PR to update.");
    return;
  }

  const query = { owner, repo };
  const pullQuery = { ...query, pull_number: association.number };
  const runQuery = { ...query, run_id: event.id };
  const { data: run } = await github.rest.actions.getWorkflowRun(runQuery);
  if (
    run.id !== event.id || run.workflow_id !== event.workflow_id ||
    run.run_number !== event.run_number || run.run_attempt !== event.run_attempt ||
    run.event !== "pull_request" || run.path !== producerPath ||
    run.head_sha !== event.head_sha || run.status !== "completed" || run.conclusion !== "success"
  ) return;

  function currentPR(pr) {
    return pr.state === "open" && pr.number === association.number &&
      pr.base.repo.id === repository.id && pr.base.ref === association.base.ref &&
      pr.head.repo?.id === repository.id && pr.head.ref === event.head_branch &&
      pr.head.sha === event.head_sha;
  }
  const { data: pr } = await github.rest.pulls.get(pullQuery);
  if (!currentPR(pr)) return;

  // The write-enabled job uses GitHub metadata only. Artifact contents,
  // artifact-provided links, PR text and PR-provided scripts never enter it.
  const { data: results } = await github.rest.actions.listWorkflowRunArtifacts({ ...runQuery, per_page: 100 });
  if (results.total_count > 100) throw new Error("Too many screenshot artifacts");
  const v2Prefix = "modkeeper-ui-review-v2-" + event.run_attempt + "-";
  const v2 = results.artifacts.some((artifact) => artifact.name.startsWith(v2Prefix));
  const prefix = v2 ? v2Prefix : "modkeeper-ui-review-" + event.run_attempt + "-";
  const suffixes = new Set(["complete.txt", ...(v2 ? ["full-frames", ...Object.keys(reviewScenes)] :
    Object.keys(legacyScenes).flatMap((scene) => legacyKinds.map((kind) => scene + "-" + kind + ".png")))]);
  const ids = new Map();
  for (const artifact of results.artifacts) {
    const standaloneEmpty = v2 && artifact.name === "modkeeper-library-empty-" + event.run_attempt + "-review.png";
    if (!standaloneEmpty && !artifact.name.startsWith(prefix)) continue;
    const suffix = standaloneEmpty ? "library-empty-review.png" : artifact.name.slice(prefix.length);
    const limit = suffix === "complete.txt" ? 16 * 1024 : suffix === "full-frames" ? 150 * 1024 * 1024 : 8 * 1024 * 1024;
    if (
      !suffixes.has(suffix) || ids.has(suffix) || !positiveInt(artifact.id) ||
      artifact.expired || !positiveInt(artifact.size_in_bytes) || artifact.size_in_bytes > limit ||
      artifact.workflow_run?.id !== event.id || artifact.workflow_run?.repository_id !== repository.id ||
      artifact.workflow_run?.head_repository_id !== repository.id ||
      artifact.workflow_run?.head_sha !== event.head_sha
    ) throw new Error("Invalid screenshot artifact metadata");
    ids.set(suffix, artifact.id);
  }
  if (!ids.has("complete.txt")) return;

  const artifactURL = "https://github.com/" + owner + "/" + repo + "/actions/runs/" + event.id + "/artifacts/";
  const link = (label, id) => "[" + label + "](" + artifactURL + id + ")";
  const rows = [];
  let contextRows = [];
  if (v2) {
    if (ids.has("library-sync-menu-review.png") && ids.has("library-sync-menu-closed-base-review.png")) {
      throw new Error("Conflicting Sync screenshot artifacts");
    }
    for (const [name, label] of Object.entries(reviewScenes)) {
      if (ids.has(name)) rows.push("- " + label + ": " + link("close-up", ids.get(name)));
    }
    if (Boolean(rows.length) !== ids.has("full-frames")) throw new Error("Incomplete screenshot artifact set");
    if (rows.length) {
      contextRows = ["Close-ups: before, after, then pink diff (left to right or top to bottom). " +
        link("Download all full frames", ids.get("full-frames")) + ".", ""];
    }
  } else {
    for (const [scene, label] of Object.entries(legacyScenes)) {
      const sceneIds = legacyKinds.map((kind) => ids.get(scene + "-" + kind + ".png"));
      if (sceneIds.every((id) => id === undefined)) continue;
      if (!sceneIds.every(positiveInt)) throw new Error("Incomplete screenshot artifact set");
      rows.push("- " + label + ": " + sceneIds.map((id, i) => link(legacyKinds[i], id)).join(" · "));
    }
  }

  const commentQuery = { ...query, issue_number: association.number };
  let existing;
  for (let page = 1; page <= 10; page++) {
    const { data: comments } = await github.rest.issues.listComments({ ...commentQuery, per_page: 100, page });
    existing = comments.find((comment) => comment.user?.login === "github-actions[bot]" &&
      comment.user?.type === "Bot" && comment.body?.startsWith(marker + "\n"));
    if (existing || comments.length < 100) break;
    if (page === 10) throw new Error("Screenshot comment search exceeded 1,000 comments");
  }
  if (!existing && !rows.length) return;
  const prior = existing?.body.match(rankPattern);
  if (prior && (
    Number(prior[1]) > event.run_number ||
    (Number(prior[1]) === event.run_number && Number(prior[2]) > event.run_attempt)
  )) return;

  const stamp = "<!-- ui-screenshot-run:" + event.run_number + "." + event.run_attempt + " -->";
  const body = [marker, stamp, "", "### UI screenshot review", "",
    ...contextRows, ...(rows.length ? rows : ["No screenshot changes."])].join("\n");
  if (existing?.body === body) return;
  const { data: latest } = await github.rest.pulls.get(pullQuery);
  if (!currentPR(latest)) return;
  if (existing) {
    await github.rest.issues.updateComment({ ...query, comment_id: existing.id, body });
  } else {
    await github.rest.issues.createComment({ ...commentQuery, body });
  }
};
