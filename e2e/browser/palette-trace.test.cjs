const { test } = require("node:test");
const assert = require("node:assert/strict");
const { resultTarget, assertPicked } = require("./palette-trace.cjs");

test("target follows a reflow and waits for stable hovered bounds", async () => {
  const trace = {
    state: { open: true, query: "fixture-mod" },
    rowSequence: 1,
    row: {
      id: "mod:fixture",
      label: "fixture-mod",
      query: "fixture-mod",
      count: 1,
      x: 20,
      y: 420,
      w: 300,
      h: 36,
    },
    panel: { x: 10, y: 370, w: 320, h: 110 },
    events: [],
  };
  const moves = [];
  const page = {
    evaluate: async () => structuredClone(trace),
    locator: () => ({
      boundingBox: async () => ({ x: 8, y: 12, width: 350, height: 800 }),
    }),
    mouse: { move: async (x, y) => moves.push({ x, y }) },
    keyboard: {
      press: async () => {
        if (trace.rowSequence === 1) trace.row.y = 450;
        trace.rowSequence++;
      },
    },
  };
  const target = await resultTarget(page, { modName: "fixture-mod" }, "reflow");
  assert.equal(target.id, "mod:fixture");
  assert.equal(target.point.y, 12 + 450 + 18);
  assert.ok(moves.length >= 2);
});

test("pointer result requires ordered click, close, and locate events", async () => {
  const events = [
    { event: "pointerdown", target: "CANVAS" },
    { event: "pointerup", target: "CANVAS" },
    { event: "row-clicked", id: "mod:fixture" },
    { event: "close", wasOpen: true },
    { event: "action-start", id: "mod:fixture", open: false },
    { event: "locate", id: "fixture", available: true },
    { event: "action-end", id: "mod:fixture", open: false },
    { event: "state", open: false },
  ];
  const page = { evaluate: async () => ({ events, state: { open: false } }) };
  await assertPicked(page, "ordered", "mod:fixture");
  [events[2], events[3]] = [events[3], events[2]];
  await assert.rejects(
    assertPicked(page, "out-of-order", "mod:fixture"),
    /missing ordered close/,
  );
});
