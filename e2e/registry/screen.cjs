const assert = require("node:assert/strict");
const path = require("node:path");

async function captureRegistryScreen(browser, base, width, state, tools) {
  const {
    clickBounds, waitForTrace, traceValue, waitFor, observeSearch, installSearchObserver,
    waitForInitialSearchError, evidence, readPNG, restoreFixture,
  } = tools;
  const page = await browser.newPage();
  const images = new Map();
  page.on("response", (response) => {
    const url = new URL(response.url());
    if (url.pathname === "/image.png" || url.pathname === "/missing.png") {
      images.set(url.pathname, response.status());
    }
  });
  const save = (name) => page.screenshot({ path: path.join(evidence, `registry-${width}-${name}.png`) });
  const waitForResults = (kind, count, pageNumber = 1) => waitFor(async () => {
    const results = await traceValue(page, "registry.results");
    return (results?.kind || "All") === kind && results?.count === count && results.page === pageNumber;
  }, `${kind} page ${pageNumber} with ${count} rendered Registry results`);
  const search = (key) => observeSearch(page, async (requests) => {
    await clickBounds(page, await waitForTrace(page, key));
    await waitFor(() => requests.length > 0, `ForgeSearch from ${key}`);
  });

  try {
    await page.setViewportSize({ width, height: 800 });
    await page.addInitScript(installSearchObserver);
    assert.ok((await page.goto(base, { waitUntil: "load" })).ok(), "server startup failed");
    await page.locator("canvas").waitFor();
    const response = await search("shell.nav.registry");
    await assertFilterBounds(page, waitForTrace, width);
    if (state === "empty") {
      assert.equal(response.error || "", "");
      await waitForResults("All", 0);
      await save(state);
    } else {
      if (state === "error") {
        assert.match(String(response.error), /503/, "expected fixture failure");
        await waitForInitialSearchError(page);
        assert.equal(await traceValue(page, "registry.results"), null);
        await waitForTrace(page, "registry.retry-search");
        await save("error");
        await restoreFixture();
        const retry = await search("registry.retry-search");
        assert.equal(retry.error || "", "");
      } else {
        assert.equal(response.error || "", "");
      }
      await waitForResults("All", 3);
      assert.equal(await traceValue(page, "registry.retry-search"), null);
      await waitFor(() => images.get("/image.png") === 200 && images.get("/missing.png") === 404,
        "fixture image success and failure responses");
      await assertAvatarPixels(page, waitForTrace, waitFor, readPNG);
      await save(state === "error" ? "retry" : state);
      if (state === "populated") {
        await clickBounds(page, await waitForTrace(page, "registry.next-page"));
        await waitForResults("All", 1, 2);
        const reset = await search("registry.filter.Add-ons");
        assert.equal(reset.error || "", "");
        await waitForResults("Add-ons", 1);
        await clickBounds(page, await waitForTrace(page, "registry.filter.Mods"));
        await waitForResults("Mods", 2);
      }
    }
    console.log(`Registry ${width}px ${state}: rendered results and filter bounds verified`);
  } catch (error) {
    console.error("Registry trace", await traceValue(page, "registry.state").catch(() => null),
      await traceValue(page, "registry.results").catch(() => null));
    await save(`${state}-failure`).catch(() => {});
    throw error;
  } finally {
    await page.close();
  }
}

async function assertFilterBounds(page, waitForTrace, width) {
  const panel = await waitForTrace(page, "registry.toolbar");
  const keys = ["search", "filter.All items", "filter.Mods", "filter.Add-ons", "spt-filter"];
  const controls = await Promise.all(keys.map((key) => waitForTrace(page, `registry.${key}`)));
  for (const [i, control] of controls.entries()) {
    assert.ok(control.x >= panel.x && control.y >= panel.y &&
      control.x + control.width <= Math.min(width, panel.x + panel.width) + 1 &&
      control.y + control.height <= panel.y + panel.height + 1,
    `${keys[i]} clipped at ${width}px: ${JSON.stringify({ control, panel })}`);
  }
  const [, all, mods, addons, spt] = controls;
  for (const [first, second] of [[all, mods], [mods, addons], [addons, spt]]) {
    const gap = second.x - (first.x + first.width);
    assert.ok(gap >= 0 && gap <= 16 && Math.abs(first.y - second.y) <= 8,
      `Registry filter controls overlap or leave a blank slot at ${width}px: ${gap}px`);
  }
}

async function assertAvatarPixels(page, waitForTrace, waitFor, readPNG) {
  const names = ["Pinned Mod", "Failed Image", "Pinned Addon"];
  const bounds = await Promise.all(names.map((name) => waitForTrace(page, `registry.thumbnail.${name}`)));
  await waitFor(async () => {
    const raster = readPNG(await page.screenshot());
    const [image, failed, missing] = bounds.map((rect) => avatarPixels(raster, rect));
    // The differentiated fixture image is solid red. Each initials fallback
    // must retain both its background and a visible non-red glyph.
    return image.red > image.total * 0.9 && [failed, missing].every((sample) =>
      sample.red === 0 && sample.colors >= 2,
    );
  }, "red Registry image plus painted initials for failed and missing thumbnails");
}

function avatarPixels(png, bounds) {
  const { x, y, width, height } = bounds;
  let red = 0;
  let total = 0;
  const colors = new Set();
  for (let row = Math.ceil(y) + 5; row < Math.floor(y + height) - 5; row++) {
    for (let col = Math.ceil(x) + 5; col < Math.floor(x + width) - 5; col++) {
      assert.ok(row >= 0 && row < png.height && col >= 0 && col < png.width, "thumbnail clipped");
      const offset = (row * png.width + col) * 4;
      const [r, g, b] = png.data.subarray(offset, offset + 3);
      if (r > 240 && g < 20 && b < 20) red++;
      colors.add((r << 16) | (g << 8) | b);
      total++;
    }
  }
  assert.ok(total > 0, "thumbnail sample must be non-empty");
  return { red, total, colors: colors.size };
}

module.exports = { captureRegistryScreen };
