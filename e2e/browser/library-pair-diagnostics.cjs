const fs = require("node:fs/promises");
const assert = require("node:assert/strict");
const path = require("node:path");
const { PNG } = require("pngjs");

async function saveFailure(page, output, version, theme, error) {
  const prefix = path.join(output, `${version}-${theme}-failure`);
  const diagnostics = await page
    .evaluate(() => {
      const canvas = document.querySelector("canvas");
      const rect = canvas?.getBoundingClientRect();
      return {
        geometry: globalThis.__modkeeperLibraryGeometry ?? null,
        viewport: { width: innerWidth, height: innerHeight, devicePixelRatio },
        canvas: rect
          ? {
              x: rect.x,
              y: rect.y,
              width: rect.width,
              height: rect.height,
              pixelWidth: canvas.width,
              pixelHeight: canvas.height,
            }
          : null,
      };
    })
    .catch(() => null);
  await Promise.allSettled([
    fs.writeFile(
      `${prefix}.json`,
      JSON.stringify({ error: String(error), ...diagnostics }, null, 2),
    ),
    page.screenshot({ path: `${prefix}.png` }),
  ]);
}

async function waitForCanvasLayout(page, width, height, view, waitFor) {
  await waitFor(async () => {
    const state = await page.evaluate(() => {
      const canvas = document.querySelector("canvas");
      const rect = canvas?.getBoundingClientRect();
      const trace = globalThis.__modkeeperLibraryGeometry;
      return {
        windowWidth: innerWidth,
        windowHeight: innerHeight,
        canvasWidth: rect?.width,
        canvasHeight: rect?.height,
        pixelWidth: canvas?.width,
        pixelHeight: canvas?.height,
        frame: trace?.__frame,
        layout: trace?.__layout,
      };
    });
    return (
      state.windowWidth === width &&
      state.windowHeight === height &&
      state.canvasWidth === width &&
      state.canvasHeight === height &&
      state.pixelWidth === width &&
      state.pixelHeight === height &&
      state.frame?.width === width &&
      state.frame?.height === height &&
      state.frame?.view === view &&
      state.layout?.width === width &&
      state.layout?.height === height &&
      state.layout?.view === view
    );
  }, `${width}x${height} ${view} canvas layout`);
}

function differentPixels(a, b) {
  const left = PNG.sync.read(a),
    right = PNG.sync.read(b);
  let count = 0;
  for (let i = 0; i < left.data.length; i += 4) {
    if (
      Math.abs(left.data[i] - right.data[i]) +
        Math.abs(left.data[i + 1] - right.data[i + 1]) +
        Math.abs(left.data[i + 2] - right.data[i + 2]) >
      30
    )
      count++;
  }
  return count;
}

function assertStatusAlignment(key, statusHeader, status) {
  assert.ok(
    Math.abs(status.x - statusHeader.x - 8) <= 1,
    `${key} status misaligned: ${JSON.stringify({ statusHeader, status })}`,
  );
}

async function verifySandbox(browser) {
  const pending = [String(browser.child.pid)],
    seen = new Set();
  let renderers = 0;
  while (pending.length) {
    const pid = pending.pop();
    if (seen.has(pid)) continue;
    seen.add(pid);
    const cmd = await fs
      .readFile(`/proc/${pid}/cmdline`, "utf8")
      .catch(() => "");
    if (cmd.includes("--type=renderer")) {
      assert.ok(!cmd.includes("--no-sandbox"), "renderer sandbox disabled");
      assert.match(
        await fs.readFile(`/proc/${pid}/status`, "utf8"),
        /^Seccomp:\s+2$/m,
      );
      renderers++;
    }
    for (const tid of await fs.readdir(`/proc/${pid}/task`).catch(() => [])) {
      const children = await fs
        .readFile(`/proc/${pid}/task/${tid}/children`, "utf8")
        .catch(() => "");
      pending.push(...children.trim().split(/\s+/).filter(Boolean));
    }
  }
  assert.ok(renderers > 0, "no sandboxed renderer found");
  console.log(`Chromium sandbox: ${renderers} renderer(s) with seccomp mode 2`);
}

module.exports = {
  assertStatusAlignment,
  saveFailure,
  differentPixels,
  verifySandbox,
  waitForCanvasLayout,
};
