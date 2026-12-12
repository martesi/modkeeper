const { test } = require("node:test");
const assert = require("node:assert/strict");
const { selectWailsView } = require("./library-pair-wails.cjs");

function pageWithView(initial) {
  let view = initial;
  return {
    getByRole(role, { name }) {
      const target = name === "Grid view" ? "grid" : "list";
      if (role === "region")
        return { count: async () => Number(view === target) };
      return {
        click: async () => {
          view = target;
        },
        getAttribute: async () => String(view === target),
      };
    },
    locator: () => ({ count: async () => Number(view === "list") }),
  };
}

test("selects grid from the Wails default list, then selects list", async () => {
  const page = pageWithView("list");
  const ready = async (predicate) => assert.equal(await predicate(), true);
  await selectWailsView(page, "grid", ready);
  await selectWailsView(page, "list", ready);
});

test("rejects a grid button that leaves the list table visible", async () => {
  const page = pageWithView("list");
  page.locator = () => ({ count: async () => 1 });
  await selectWailsView(page, "grid", async (predicate) => {
    assert.equal(await predicate(), false);
  });
});
