const assert = require("node:assert/strict");
const path = require("node:path");
const { writeFile } = require("node:fs/promises");
const { waitFor } = require("./palette-fixture.cjs");

async function installTrace(page) {
  await page.addInitScript(() => {
    const trace = {
      events: [],
      state: null,
      panel: null,
      row: null,
      rowSequence: 0,
    };
    const record = (event, data) => {
      trace.events.push({ event, ...data });
      if (trace.events.length > 200) trace.events.shift();
    };
    window.__paletteProbe = trace;
    window.__modkeeperPaletteTrace = (event, data) => {
      if (event === "panel") trace.panel = data;
      else if (event === "row") {
        trace.row = data;
        trace.rowSequence++;
      } else if (event === "state") {
        if (
          !trace.state ||
          trace.state.open !== data.open ||
          trace.state.query !== data.query
        )
          record(event, data);
        trace.state = data;
      } else record(event, data);
    };
    for (const type of ["pointerdown", "pointerup"]) {
      document.addEventListener(
        type,
        (event) => {
          const canvas = document.querySelector("canvas");
          const bounds = canvas?.getBoundingClientRect();
          record(type, {
            clientX: event.clientX,
            clientY: event.clientY,
            canvasX: bounds ? event.clientX - bounds.left : null,
            canvasY: bounds ? event.clientY - bounds.top : null,
            target: event.target?.tagName,
          });
        },
        true,
      );
    }
  });
}

async function readTrace(page) {
  return page.evaluate(() => ({
    ...window.__paletteProbe,
    active: document.activeElement?.tagName,
    inputMode: document.activeElement?.getAttribute("inputmode"),
  }));
}

async function waitForPaletteInput(page, base) {
  await waitFor(async () => {
    const trace = await readTrace(page);
    return (
      trace.state?.open &&
      trace.active === "TEXTAREA" &&
      trace.inputMode === "text"
    );
  }, `${base}: palette open and text input focused`);
}

async function resultTarget(page, fixture, base) {
  await waitFor(async () => {
    const trace = await readTrace(page);
    return (
      trace.state?.open &&
      trace.state.query === fixture.modName &&
      trace.row?.query === fixture.modName &&
      trace.row.count === 1 &&
      trace.row.label === fixture.modName &&
      trace.row.w > 0 &&
      trace.row.h > 0
    );
  }, `${base}: one matching mod row with rendered bounds`);

  // Bounds are from MyGo's previous frame. Force successive frames and only
  // use a target after two agree, including the frame caused by hovering the
  // target; a result-list reflow can move the panel under the pointer.
  let previous;
  for (let i = 0; i < 8; i++) {
    const before = await readTrace(page);
    const canvas = await page.locator("canvas").boundingBox();
    assert.ok(canvas, `${base}: canvas has no bounds`);
    const point = {
      x: canvas.x + before.row.x + before.row.w / 2 + (i % 2 ? 0.5 : -0.5),
      y: canvas.y + before.row.y + before.row.h / 2,
    };
    await page.mouse.move(point.x, point.y);
    // A move within one element may repaint without rebuilding MyGo's tree.
    // A modifier key produces a new layout frame without changing the query.
    await page.keyboard.press("Shift");
    await waitFor(
      async () => (await readTrace(page)).rowSequence > before.rowSequence,
      `${base}: refreshed result bounds`,
    );
    const current = await readTrace(page);
    const row = current.row;
    if (
      row.query === fixture.modName &&
      row.count === 1 &&
      row.label === fixture.modName &&
      previous &&
      ["x", "y", "w", "h"].every((key) => previous[key] === row[key])
    ) {
      console.log(
        `${base}: pointer target ${JSON.stringify({ canvas, panel: current.panel, row, point })}`,
      );
      return { point, id: row.id };
    }
    previous = row;
  }
  throw new Error(`${base}: result bounds did not stabilize after reflow`);
}

async function assertPicked(page, base, id) {
  await waitFor(async () => {
    const trace = await readTrace(page);
    return (
      trace.events.some(
        (event) => event.event === "action-end" && event.id === id,
      ) &&
      trace.events.some(
        (event) =>
          event.event === "locate" &&
          `mod:${event.id}` === id &&
          event.available,
      ) &&
      trace.state?.open === false
    );
  }, `${base}: matching row click, locate action, and closed palette`);
  const trace = await readTrace(page);
  const names = trace.events.map((event) => event.event);
  let position = -1;
  for (const name of [
    "pointerdown",
    "pointerup",
    "row-clicked",
    "close",
    "action-start",
    "locate",
    "action-end",
    "state",
  ]) {
    position = names.indexOf(name, position + 1);
    assert.ok(
      position >= 0,
      `${base}: missing ordered ${name} event: ${JSON.stringify(trace.events)}`,
    );
  }
  const event = (name) => trace.events.find((item) => item.event === name);
  assert.equal(
    event("pointerdown").target,
    "CANVAS",
    `${base}: pointer missed canvas`,
  );
  assert.equal(
    event("pointerup").target,
    "CANVAS",
    `${base}: pointer release missed canvas`,
  );
  assert.equal(
    event("row-clicked").id,
    id,
    `${base}: a different row was clicked`,
  );
  assert.equal(
    event("close").wasOpen,
    true,
    `${base}: close did not close an open palette`,
  );
  assert.equal(
    event("action-start").open,
    false,
    `${base}: action began before palette closed`,
  );
  assert.equal(
    event("action-end").open,
    false,
    `${base}: action reopened palette`,
  );
  console.log(
    `${base}: pointer action ${JSON.stringify(trace.events.slice(-10))}`,
  );
}

async function saveTrace(page, output, base, error) {
  const trace = await readTrace(page).catch((cause) => ({
    error: String(cause),
  }));
  const diagnostic = { failure: String(error), trace };
  console.error(`${base}: palette diagnostic ${JSON.stringify(diagnostic)}`);
  await writeFile(
    path.join(output, `${base}-pointer-trace.json`),
    JSON.stringify(diagnostic, null, 2),
  );
  await page
    .screenshot({ path: path.join(output, `${base}-pointer-failure.png`) })
    .catch(() => {});
}

module.exports = {
  installTrace,
  readTrace,
  waitForPaletteInput,
  resultTarget,
  assertPicked,
  saveTrace,
};
