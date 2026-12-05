const { test } = require("node:test");
const assert = require("node:assert/strict");
const { waitForCanvasLayout, assertStatusAlignment } = require("./library-pair-diagnostics.cjs");

test("status alignment requires the switch eight pixels right of its header", () => {
  const header = { x: 100 };
  for (const x of [107, 108, 109]) assert.doesNotThrow(() => assertStatusAlignment("fixture", header, { x }));
  for (const x of [92, 106, 110]) assert.throws(() => assertStatusAlignment("fixture", header, { x }), /status misaligned/);
});

test("canvas readiness rejects stale layout and waits for resized grid", async () => {
  const frame = { width: 350, height: 800, view: "grid" };
  const snapshots = [
    {
      windowWidth: 350,
      windowHeight: 800,
      canvasWidth: 350,
      canvasHeight: 800,
      pixelWidth: 350,
      pixelHeight: 800,
      frame,
      layout: { width: 800, height: 800, view: "grid" },
    },
    {
      windowWidth: 350,
      windowHeight: 800,
      canvasWidth: 350,
      canvasHeight: 800,
      pixelWidth: 350,
      pixelHeight: 800,
      frame,
      layout: frame,
    },
  ];
  let reads = 0;
  const page = { evaluate: async () => snapshots[reads++] };
  await waitForCanvasLayout(page, 350, 800, "grid", async (predicate) => {
    assert.equal(
      await predicate(),
      false,
      "old geometry must not satisfy readiness",
    );
    assert.equal(
      await predicate(),
      true,
      "matching canvas and rendered layout should be ready",
    );
  });
  assert.equal(reads, 2);
});

test("canvas readiness rejects a list still selected after the grid click", async () => {
  const list = { width: 350, height: 800, view: "list" };
  const page = {
    evaluate: async () => ({
      windowWidth: 350,
      windowHeight: 800,
      canvasWidth: 350,
      canvasHeight: 800,
      pixelWidth: 350,
      pixelHeight: 800,
      frame: list,
      layout: list,
    }),
  };
  await waitForCanvasLayout(page, 350, 800, "grid", async (predicate) => {
    assert.equal(await predicate(), false);
  });
});
