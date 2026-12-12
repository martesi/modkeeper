// @vitest-environment node
// Copied into the archived reference tree by run.sh, after its production build.
import { createRequire } from "node:module";
import { afterEach, expect, test, vi } from "vitest";
import { platformKind } from "@/platform";
import { createInMemoryWailsMock, installWailsMock } from "@/wails/mock";
import { searchForge } from "./registry-repository";

const require = createRequire(import.meta.url);
const {
  configureWailsRegistryMock,
  prepareWailsRegistryFixture,
} = require("./registry-driver.cjs");

afterEach(() => vi.unstubAllGlobals());

test("runner bridge drives the actual reference repository and propagates retry", async () => {
  const requests: unknown[][] = [];
  let failed = true;
  const result = {
    sptVersion: "4.0.11",
    mods: { items: [{ name: "Pinned Mod" }], pagination: {}, stale: false },
    addons: { items: [{ name: "Pinned Addon" }], pagination: {}, stale: false },
  };
  const data = new Map<string, string>();
  const localStorage = {
    setItem: (key: string, value: string) => data.set(key, value),
    getItem: (key: string) => data.get(key) ?? null,
  };
  vi.stubGlobal("localStorage", localStorage);
  vi.stubGlobal("window", {
    localStorage,
    registryFixtureSearch: (...args: unknown[]) => {
      requests.push(args);
      if (failed) throw new Error("fixture add-ons returned HTTP 503");
      return result;
    },
  });
  prepareWailsRegistryFixture({ theme: "light", accentColor: "default" });
  const mock = createInMemoryWailsMock();
  installWailsMock(mock);
  const workspace = await mock.commands!.getLibraryWorkspace!();
  expect(workspace.libraries[0].sptVersion).toBe("4.0.11");
  expect(workspace.settings.accentColor).toBe("default");
  expect(workspace.settings.theme).toBe("light");
  expect(platformKind()).toBe("browser");
  configureWailsRegistryMock();
  expect(platformKind()).toBe("wails");

  const query = { query: "fixture", modPage: 2, addonPage: 3, perPage: 10 };
  await expect(searchForge(query)).rejects.toThrow("HTTP 503");
  failed = false;
  await expect(searchForge(query)).resolves.toEqual(result);
  expect(requests).toEqual([
    ["fixture", 2, 3, 10],
    ["fixture", 2, 3, 10],
  ]);
});
