const assert = require("node:assert/strict");
const { mkdtempSync, rmSync, readFileSync } = require("node:fs");
const { tmpdir } = require("node:os");
const path = require("node:path");
const { test, after } = require("node:test");

const root = mkdtempSync(path.join(tmpdir(), "registry-driver-test-"));
process.env.REGISTRY_ROOT = root;
process.env.REGISTRY_EVIDENCE = root;
const {
  captureMyGo,
  captureWails,
  clickBounds,
  libraryByGameRoot,
  activeLibrary,
  pickerTarget,
  observeSearch,
  waitForInitialSearchError,
  activeLibrarySummary,
  installSearchObserver,
  installPolicyKeyDiagnostics,
  validateSandbox,
  waitFor,
} = require("./runner.cjs");
after(() => rmSync(root, { recursive: true, force: true }));

function searchPage() {
  const { EventEmitter } = require("node:events");
  const page = new EventEmitter();
  const records = [];
  page.on("request", (request) => records.push(request));
  page.evaluate = async (_, arg) => {
    if (!arg) return records.length;
    return Promise.all(records.slice(arg.start).filter((request) => request.postData() === arg.request).map(async (request) => {
      const response = await request.response();
      if (!response) return { request: arg.request, error: "without a response" };
      return response.json().then((body) => ({ request: arg.request, body }), (error) => ({ request: arg.request, error: String(error) }));
    }));
  };
  return page;
}

test("search observer binds the action request, ignores unrelated and late responses", async () => {
  const page = searchPage();
  const input = { query: "", modPage: 1, addonPage: 1, perPage: 20 };
  const request = (name, reply, args = input) => ({
    url: () => "http://localhost/api/command",
    postData: () => JSON.stringify({ name, input: args }),
    response: async () => ({ json: reply }),
  });
  let release;
  const old = request("ForgeSearch", () => new Promise((resolve) => { release = resolve; }));
  const first = observeSearch(page, async () => page.emit("request", old));
  await new Promise((resolve) => setImmediate(resolve));
  release({ error: "503" });
  assert.deepEqual(await first, { error: "503" });
  const unrelated = request("NotForgeSearch", async () => { throw new Error("unrelated body"); });
  const retry = request("ForgeSearch", async () => ({ result: "retry" }));
  const late = request("ForgeSearch", async () => { throw new Error("late body must not be read"); });
  page.emit("request", late);
  const result = await observeSearch(page, async () => {
    page.emit("request", unrelated);
    page.emit("request", request("ForgeSearch", async () => { throw new Error("wrong input"); }, { ...input, query: "other" }));
    page.emit("response", { request: () => late });
    page.emit("request", retry);
  });
  assert.deepEqual(result, { result: "retry" });
  assert.equal(page.listenerCount("request"), 1);
  await assert.rejects(observeSearch(page, async () => page.emit("request", request("ForgeSearch", async () => { throw new Error("required body"); }))), /required body/);
  await assert.rejects(observeSearch(page, async () => { page.emit("request", retry); page.emit("request", retry); }), /ambiguous/);
  assert.equal(page.listenerCount("request"), 1);
});

test("search observer waits for an action even if its response arrives first", async () => {
  const page = searchPage();
  let finishAction;
  let finished = false;
  const request = searchRequest(async () => ({ result: "early" }));
  const observed = observeSearch(page, async () => {
    page.emit("request", request);
    page.emit("response", { request: () => request });
    await new Promise((resolve) => { finishAction = resolve; });
  }).then((result) => { finished = true; return result; });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(finished, false);
  finishAction();
  assert.deepEqual(await observed, { result: "early" });
  assert.equal(page.listenerCount("request"), 1);
});

test("search observer rejects a second matching request while reading the body", async () => {
  const page = searchPage();
  let finishBody;
  const first = searchRequest(() => new Promise((resolve) => { finishBody = resolve; }));
  const observed = observeSearch(page, async () => page.emit("request", first));
  await new Promise((resolve) => setImmediate(resolve));
  page.emit("request", searchRequest(async () => ({})));
  finishBody({});
  await assert.rejects(observed, /ambiguous/);
  assert.equal(page.listenerCount("request"), 1);
});

test("search observer stays active until the UI applies the response", async () => {
  const page = searchPage();
  let settle;
  const gate = new Promise((resolve) => { settle = resolve; });
  const observed = observeSearch(page,
    async () => page.emit("request", searchRequest(async () => ({}))),
    async () => gate);
  await new Promise((resolve) => setImmediate(resolve));
  page.emit("request", searchRequest(async () => ({})));
  settle();
  await assert.rejects(observed, /ambiguous/);
  assert.equal(page.listenerCount("request"), 1);
  await assert.rejects(observeSearch(page,
    async () => page.emit("request", searchRequest(async () => ({}))),
    async () => { throw new Error("UI did not settle"); }), /UI did not settle/);
  assert.equal(page.listenerCount("request"), 1);
});

test("search observer handles missing response and action failure and removes listener", async () => {
  const page = searchPage();
  const missing = searchRequest(async () => ({}));
  missing.response = async () => null;
  await assert.rejects(observeSearch(page, async () => page.emit("request", missing)), /without a response/);
  assert.equal(page.listenerCount("request"), 1);
  await assert.rejects(observeSearch(page, async () => {}), /ambiguous/);
  assert.equal(page.listenerCount("request"), 1);
  await assert.rejects(observeSearch(page, async () => { throw new Error("action failed"); }), /action failed/);
  assert.equal(page.listenerCount("request"), 1);
});

test("initial error boundary rejects loading, wrong query, wrong error and absent trace", async () => {
  for (const state of [null, { query: "", loading: true, error: "503" },
    { query: "other", loading: false, error: "503" },
    { query: "", loading: false, error: "other" }]) {
    const page = { evaluate: async () => state };
    await assert.rejects(waitForInitialSearchError(page, async (predicate) => {
      assert.equal(await predicate(), false);
      throw new Error("not settled");
    }), /not settled/);
    }
});

test("fetch observer clones only same-origin ForgeSearch responses", async () => {
  const previousWindow = global.window;
  const nativeCalls = [];
  let cloneReads = 0;
  const nativeResponse = {
    status: 503,
    bodyUsed: false,
    clone() {
      return { json: async () => { cloneReads++; return { error: "503" }; } };
    },
  };
  global.window = {
    location: { href: "http://localhost/" },
    fetch: async (...args) => { nativeCalls.push(args); return nativeResponse; },
  };
  try {
    installSearchObserver();
    const payload = JSON.stringify({ name: "ForgeSearch", input: { query: "" } });
    const response = await global.window.fetch("/api/command", {
      method: "POST", body: new TextEncoder().encode(payload),
    });
    assert.equal(response, nativeResponse, "observer must return the app's original response");
    assert.equal(response.bodyUsed, false, "observer must not consume the app's response");
    assert.equal(global.window.__registrySearchObserver.length, 1);
    const captured = await global.window.__registrySearchObserver[0].response;
    assert.deepEqual(captured, { body: { error: "503" }, status: 503 });
    assert.equal(cloneReads, 1);

    await global.window.fetch("/api/command", {
      method: "POST", body: JSON.stringify({ name: "GetSettings" }),
    });
    await global.window.fetch("http://other.test/api/command", {
      method: "POST", body: payload,
    });
    assert.equal(global.window.__registrySearchObserver.length, 1);
    assert.equal(nativeCalls.length, 3, "all requests must reach the original fetch");
  } finally {
    if (previousWindow === undefined) delete global.window;
    else global.window = previousWindow;
  }
});

function searchRequest(json) {
  return {
    url: () => "http://localhost/api/command",
    postData: () => JSON.stringify({ name: "ForgeSearch", input: { query: "", modPage: 1, addonPage: 1, perPage: 20 } }),
    response: async () => ({ json }),
  };
}

test("workspace lookups use flattened summaries and ignore path-only stubs", () => {
  const summary = { id: "library-1", gameRoot: "/game", targetRuntime: "linux", deploymentMethod: "copy" };
  const workspace = { activeLibraryId: "library-1", libraries: [{ path: "/missing" }, summary] };
  assert.equal(libraryByGameRoot(workspace, "/game"), summary);
  assert.equal(libraryByGameRoot(workspace, "/missing"), undefined);
  assert.equal(activeLibrary(workspace), summary);
  assert.equal(activeLibrary({ ...workspace, activeLibraryId: "missing" }), undefined);
});

function response(url, body, status = 200) {
  return {
    url: () => url,
    status: () => status,
    request: () => ({ postData: () => '{"name":"ForgeSearch"}' }),
    json: async () => body,
  };
}

function makeBrowser(state, errorMessage = "503", traceGate, bodyGate) {
  const events = [];
  const screenshots = [];
  const clicks = [];
  const texts = [];
  const mock = { commands: {} };
  const forwarded = [];
  const listeners = new Map();
  const records = [];
  let clickCount = 0;
  let detailsOpen = false;
  let focused = "";
  const result = (empty) => ({
    error: "",
    result: {
      mods: { items: empty ? [] : [{}, {}] },
      addons: { items: empty ? [] : [{}] },
    },
  });
  const emitResults = (failure) => {
    const reply = response(
      "http://127.0.0.1/api/command",
      failure ? { error: errorMessage } : result(state === "empty"),
    );
    if (failure && bodyGate) {
      const json = reply.json;
      reply.json = async () => { await bodyGate; return json(); };
    }
    const request = {
      url: reply.url,
      postData: () => JSON.stringify({ name: "ForgeSearch", input: { query: "", modPage: 1, addonPage: 1, perPage: 20 } }),
      response: async () => reply,
    };
    records.push(request);
    listeners.get("request")?.(request);
    if (!failure && state !== "empty") {
      listeners.get("response")?.(response("http://127.0.0.1/image.png", null, 200));
      listeners.get("response")?.(response("http://127.0.0.1/missing.png", null, 404));
    }
  };
  const locator = (label) => ({
    waitFor: async (options) => {
      texts.push(label);
      if (label === "button:Close details")
        assert.equal(detailsOpen, options?.state !== "hidden");
    },
    focus: async () => {
      if (label === "button:Grid view") assert.equal(detailsOpen, false);
      focused = label;
      events.push(`focus:${label}`);
    },
    evaluate: async () => true,
    getAttribute: async () => "true",
    first() {
      return this;
    },
    filter() {
      return this;
    },
    click: async () => {
      if (label === "button:Close details") detailsOpen = false;
      events.push(`click:${label}`);
    },
    evaluateAll: async () => [],
  });
  const page = {
    setViewportSize: async (size) => events.push(size),
    addInitScript: async (_, settings) => events.push(settings),
    on: (event, listener) => listeners.set(event, listener),
    off: (event) => listeners.delete(event),
    goto: async () => {},
    locator,
    getByRole: (role, options) => locator(`${role}:${String(options.name)}`),
    getByText: (text) => locator(text),
    exposeFunction: async () => {},
    evaluate: async (fn, key) => {
      if (fn.toString().includes("__registrySearchObserver")) {
        if (!key) return records.length;
        return Promise.all(records.slice(key.start).filter((request) => request.postData() === key.request).map(async (request) => ({ request: key.request, body: await (await request.response()).json() })));
      }
      if (key === "registry.state") {
        if (traceGate && clickCount === 1) await traceGate;
        return {
          query: "",
          loading: false,
          error: state === "error" && clickCount === 1 ? errorMessage : "",
        };
      }
      global.window = {
        __MK_WAILS_MOCK__: mock,
        registryFixtureSearch: (...args) => forwarded.push(args),
      };
      fn();
      assert.equal(global.window._wails.environment.OS, "linux");
      delete global.window;
    },
    mouse: {
      click: async (x, y) => {
        clicks.push([x, y]);
        clickCount++;
        emitResults(state === "error" && clickCount === 1);
      },
    },
    keyboard: {
      press: async (key) => {
        events.push(`key:${key}`);
        if (key === "Enter" && (focused === '[role="row"]' || focused === '[role="button"][tabindex="0"]')) detailsOpen = true;
      },
    },
    screenshot: async (options) =>
      screenshots.push(path.basename(options.path)),
    close: async () => events.push("closed"),
  };
  return {
    browser: { newPage: async () => page },
    mock,
    forwarded,
    events,
    screenshots,
    clicks,
    texts,
  };
}

test("retry waits for the delayed initial response to be applied", async () => {
  require("node:fs").writeFileSync(path.join(root, "mode"), "error");
  let settle;
  let deliver;
  const gate = new Promise((resolve) => { settle = resolve; });
  const bodyGate = new Promise((resolve) => { deliver = resolve; });
  const fake = makeBrowser("error", "503", gate, bodyGate);
  const capture = captureMyGo(fake.browser, "http://127.0.0.1", 1200, "error", async () => {});
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(fake.clicks.length, 1, "retry must not click before the initial response");
  assert.equal(readFileSync(path.join(root, "mode"), "utf8"), "error");
  deliver();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(fake.clicks.length, 1, "retry must not click before the initial UI error is applied");
  assert.equal(readFileSync(path.join(root, "mode"), "utf8"), "error");
  settle();
  await capture;
  assert.equal(fake.clicks.length, 2);
});

test("MyGo capture handles all states and retry at both widths", async () => {
  for (const width of [600, 1200])
    for (const state of ["empty", "populated", "error"]) {
      const fake = makeBrowser(state);
      await captureMyGo(
        fake.browser,
        "http://127.0.0.1",
        width,
        state,
        async () => {},
      );
      assert.ok(fake.screenshots.includes(`mygo-${width}-${state}.png`));
      assert.ok(fake.events.includes("key:Tab"));
      assert.ok(fake.events.includes("closed"));
      assert.deepEqual(fake.clicks[0], [70, 106]);
      if (state === "error") {
        assert.ok(fake.screenshots.includes(`mygo-${width}-retry.png`));
        assert.equal(
          readFileSync(path.join(root, "mode"), "utf8"),
          "populated",
        );
        assert.deepEqual(fake.clicks[1], [
          (width + 184) / 2,
          width < 700 ? 371 : 289,
        ]);
      }
    }
});

test("Wails capture waits for each state and forwards search arguments", async () => {
  for (const width of [600, 1200])
    for (const state of ["empty", "populated", "error"]) {
      const fake = makeBrowser(state);
      await captureWails(
        fake.browser,
        "http://127.0.0.1",
        "http://127.0.0.1",
        width,
        state,
      );
      assert.ok(fake.screenshots.includes(`wails-${width}-${state}.png`));
      assert.ok(fake.events.includes("key:Tab"));
      assert.ok(fake.events.includes("closed"));
      if (state === "empty")
        assert.ok(
          fake.texts.includes(
            "No mods or addons found matching your filter criteria.",
          ),
        );
      if (state === "error")
        assert.ok(fake.events.includes("click:button:Retry Search"));
      if (state !== "empty") {
        assert.ok(fake.events.includes("focus:button:List view"));
        assert.ok(fake.events.includes('focus:[role="row"]'));
        assert.ok(fake.events.includes('focus:[role="button"][tabindex="0"]'));
        assert.ok(
          fake.events.filter((event) => event === "key:Enter").length >= 4,
        );
      }
      global.window = {
        registryFixtureSearch: (...args) => fake.forwarded.push(args),
      };
      fake.mock.commands.forgeSearch("query", 2, 3, 10);
      delete global.window;
      assert.deepEqual(fake.forwarded, [["query", 2, 3, 10]]);
    }
});

test("MyGo capture rejects an unrelated search error", async () => {
  const fake = makeBrowser("error", "unexpected transport error");
  await assert.rejects(
    captureMyGo(
      fake.browser,
      "http://127.0.0.1",
      1200,
      "error",
      async () => {},
    ),
    /expected fixture add-on failure/,
  );
});

test("trace-driven MyGo input targets the center of actual canvas bounds", async () => {
  let point;
  await clickBounds({ mouse: { click: async (x, y) => (point = [x, y]) } }, {
    x: 31, y: 67, width: 92, height: 28,
  });
  assert.deepEqual(point, [77, 81]);
});

test("picker target requires the requested completed listing and laid-out bounds", () => {
  const target = { x: 10, y: 20, width: 30, height: 40, layoutKey: "1:false:" };
  const state = { browsePath: "/game", browseLoading: false, browseError: "", browseLayoutKey: "1:false:" };
  const trace = { "manage.state": state, "manage.select-directory": target };
  assert.equal(pickerTarget(trace, "/game", "manage.select-directory"), target);
  assert.equal(pickerTarget(trace, "/other", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.state": { ...state, browseLoading: true } }, "/game", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.state": { ...state, browseError: "failed" } }, "/game", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.state": { ...state, browseLayoutKey: undefined } }, "/game", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.select-directory": { ...target, width: 0 } }, "/game", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.select-directory": { ...target, height: 0 } }, "/game", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.select-directory": { ...target, layoutKey: "stale" } }, "/game", "manage.select-directory"), null);
  assert.equal(pickerTarget({ ...trace, "manage.select-directory": null }, "/game", "manage.select-directory"), null);
});

test("picker rejects a directory trace left over from an earlier listing", () => {
  const target = { x: 10, y: 20, width: 30, height: 40, layoutKey: "1:false:" };
  const trace = {
    "manage.state": { browsePath: "/first", browseLoading: false, browseError: "", browseLayoutKey: "1:false:" },
    "manage.directory.child": target,
  };
  assert.equal(pickerTarget(trace, "/first", "manage.directory.child"), target);
  trace["manage.state"] = { browsePath: "/second", browseLoading: false, browseError: "", browseLayoutKey: "2:false:" };
  assert.equal(pickerTarget(trace, "/second", "manage.directory.child"), null);
});

test("policy workspace lookup selects one flat summary for the active library", () => {
  const active = {
    id: "active",
    targetRuntime: "linux",
    deploymentMethod: "copy",
  };
  const workspace = {
    activeLibraryId: "active",
    libraries: [
      { path: "/unreadable" },
      { id: "other", targetRuntime: "windows", deploymentMethod: "link" },
      active,
    ],
  };
  assert.equal(activeLibrarySummary(workspace, "unit test"), active);
  assert.throws(
    () =>
      activeLibrarySummary(
        {
          activeLibraryId: "active",
          libraries: [{ summary: { id: "active" } }],
        },
        "nested-only response",
      ),
    /expected exactly one flat summary/,
  );
  assert.throws(
    () =>
      activeLibrarySummary(
        {
          activeLibraryId: "active",
          libraries: [active, { ...active }],
        },
        "duplicate response",
      ),
    /expected exactly one flat summary/,
  );
});

test("policy key diagnostics capture distinct targets and final prevention", async () => {
  let onKeyDown;
  let useCapture;
  const target = {
    tagName: "INPUT",
    id: "mygo-surface-input",
    className: "surface-input",
    getAttribute: (name) => ({ role: "textbox", name: "", type: "text" })[name] ?? null,
  };
  const sameTagTarget = { ...target };
  const active = { ...target, id: "another-input" };
  const fakeWindow = {
    addEventListener: (name, listener, capture) => {
      assert.equal(name, "keydown");
      onKeyDown = listener;
      useCapture = capture;
    },
  };
  installPolicyKeyDiagnostics(fakeWindow, { activeElement: active });
  assert.equal(useCapture, true, "listen in capture phase before propagation can stop");

  const event = {
    key: "Home",
    code: "Home",
    timeStamp: 12.5,
    isTrusted: true,
    target,
    defaultPrevented: false,
  };
  onKeyDown(event);
  event.defaultPrevented = true;
  onKeyDown({ ...event, target: sameTagTarget, defaultPrevented: false });
  await new Promise((resolve) => setTimeout(resolve, 0));

  const [recorded, second] = fakeWindow.__policyKeyEvents;
  assert.equal(recorded.target.id, "mygo-surface-input");
  assert.equal(recorded.active.id, "another-input");
  assert.equal(recorded.defaultPrevented, true);
  assert.match(recorded.timestamp, /^\d{4}-\d\d-\d\dT/);
  assert.equal(recorded.timeStamp, 12.5);
  assert.equal(recorded.target.tag, second.target.tag);
  assert.equal(recorded.target.id, second.target.id);
  assert.notEqual(recorded.target.nodeId, second.target.nodeId);
});

test("waitFor awaits asynchronous false-then-true predicates", async () => {
  let checks = 0;
  await waitFor(async () => ++checks === 3, "async fixture predicate");
  assert.equal(checks, 3);
});

test("sandbox validation rejects disabled flags and missing renderer filters", () => {
  const profile = "/owned/profile";
  const valid = [
    {
      pid: "1",
      parent: "0",
      cmd: `chromium\0--user-data-dir=${profile}`,
      status: "",
    },
    { pid: "2", parent: "1", cmd: "chromium\0--type=zygote", status: "" },
    {
      pid: "3",
      parent: "2",
      cmd: "chromium\0--type=renderer",
      status: "Seccomp:\t2\nSeccomp_filters:\t3\n",
    },
  ];
  assert.equal(validateSandbox(valid, profile), 1);
  for (const flag of [
    "--no-sandbox",
    "--disable-setuid-sandbox",
    "--disable-seccomp-filter-sandbox",
    "--disable-gpu-sandbox",
    "--disable-web-security",
  ]) {
    assert.throws(
      () =>
        validateSandbox(
          [{ ...valid[0], cmd: valid[0].cmd + "\0" + flag }, ...valid.slice(1)],
          profile,
        ),
      /sandbox disabled/,
    );
  }
  assert.throws(
    () =>
      validateSandbox(
        [
          ...valid.slice(0, 2),
          { ...valid[2], status: "Seccomp:\t0\nSeccomp_filters:\t0\n" },
        ],
        profile,
      ),
    /seccomp/,
  );
  assert.throws(
    () => validateSandbox(valid.slice(0, 2), profile),
    /no Chromium renderer/,
  );
});
