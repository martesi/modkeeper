# Browser shell regression

This test runs the built MyGo server with a disposable home, data and cache,
on an available loopback port. It launches its own sandboxed Chromium process. The test
reads the selected rail indicator from the rendered canvas and exercises the
toggle with pointer and keyboard input across a resize.

Build the loopback-guarded server and its separate browser assets with
`task build:server-e2e`, install the test dependencies with
`bun install --cwd e2e/browser`, then run:

```sh
MODKEEPER_E2E_BINARY="$(pwd)/build/bin/modkeeper-server-e2e" \
PLAYWRIGHT_CHROMIUM_EXECUTABLE="$(command -v chromium)" \
bun run --cwd e2e/browser test:shell
```

The repository's `e2e` Nix shell provides Chromium. CI builds the guarded server
E2E artifact; this browser journey remains an optional manual check. The test
checks the server's Go build metadata before launch. Chromium uses a reject-only
local proxy for non-loopback HTTP and WebSocket traffic, including redirects.
Run `bun run --cwd e2e/browser test:network-guard` in the e2e shell to verify the
policy with real Chromium and a local image fixture. The guarded WASM and its
server are built under `build/e2e-web`; production `web/` assets remain
separate. Do not add
`--no-sandbox` to make a local container pass: use an environment that supports
Chromium's sandbox. This test does not verify native window behavior or
screen-reader access to the canvas.

## Paired palette browser comparison

Run this from the committed issue branch in an environment that supports a
sandboxed Chromium. It builds the branch, a sanitized pre-fix MyGo palette
snapshot, and the Wails reference from Git archives in a disposable directory.
It seeds one real archive in a disposable game and serves the three apps
sequentially with the same data. Servers and Chromium CDP bind only to loopback.
Chromium is launched directly with its sandbox enabled; the runner checks
renderer command lines and Linux seccomp state. It does not use the shell
regression's sandbox override.

The pre-fix snapshot uses the same archived `HEAD` application and dependency
tree as the current build, with only `uiapp/palette.go` and `uiapp/root.go`
restored to their exact pre-fix source blobs
`b12b0cafb572df7492a9d2d5d38dcd1bd5cebb26` and
`95622026cba1b4b2477c5a064155a18e61d8c4ee`. The tracked patch records these
source changes, and the runner verifies both blob hashes before building. This
is a controlled pre-fix-palette comparison, not a claim that it reproduces the
entire historical `de0bef4` tree. It does not require or publish that commit or
its ancestors. The #41 `e58ae64` snapshot is not used as the `before` build:
its palette and root source blobs match this `HEAD` and would self-compare. The
Wails comparison and real server fixture remain unchanged.

The runner uses frozen Bun lockfiles and Go module checksums for all three
builds. It needs Go, Bun, Task,
Wails CLI, Node, Git, tar, and Chromium. The output path must be absolute and
must not already exist. `PLAYWRIGHT_CHROMIUM_EXECUTABLE` must name the verified
Chromium executable. For example:

```sh
nix develop .#e2e -c bash -c '
  export TMPDIR=/tmp
  export PLAYWRIGHT_CHROMIUM_EXECUTABLE="$(command -v chromium)"
  bash e2e/browser/palette-pair.sh "$(mktemp -d)/captures"
'
```

Use a short, writable `TMPDIR` inside the development shell. Chromium creates a
Unix singleton socket under its disposable profile; long temporary paths can
exceed the socket path limit. The Nix shell supplies the Chromium executable.

The runner saves closed, open, filtered and no-results images for wide and
narrow views in light and dark themes. It checks the Wails result through the
DOM and exercises the canvas with pointer and keyboard input. Canvas text and
layout cannot be asserted from its DOM: **inspect the matching screenshot
triplets** and check the reported failures before concluding parity. The MyGo
baseline is the published issue #40 migration snapshot; it is compared with the
current issue #41 tree and the Wails reference. A baseline failure is reported
separately and is not evidence that the current build passed. The test does not
establish native window or screen-reader behavior. Screenshots remain in the
selected output directory; the runner deletes its disposable builds, browser
profile and data.

The current MyGo build enables a browser-runner-only trace. For the pointer
result check, it waits for search focus and one matching mod, refreshes the
actual row bounds across layout frames, and logs the panel, row and click
coordinates. It requires the pointer event, row activation, close, and locate
action in order, then independently checks backdrop dismissal and reopening.
On failure it saves a `pointer-trace.json` and a `pointer-failure.png` beside
the screenshots. The trace contains fixture query and mod identifiers; normal
application builds do not include this instrumentation.

The real-server deployment-policy save/reopen journey runs in the Ubuntu Linux
CI job as `TestRealServerPolicyAndPathBrowsingUseTemporaryTree`. It saves on a
real server, restarts that server against the same disposable tree, and checks
the reopened policy. Its host gate uses detected runtime support. The separate
WSL-disabled policy test remains in backend tests; neither path enables a
production override. This is server persistence coverage, not native-window
coverage.

## Library list/grid paired comparison

For the list/grid fixture comparison with 75 installed mods and an empty
library, use [`library-pair.md`](library-pair.md). It builds the real MyGo and
Wails servers and drives a sandboxed Chromium browser. Screenshots can differ
in casing, avatar treatment, and spacing. Treat them as inspection evidence;
do not claim exact visual parity.

To verify only the build and real-server fixture without launching a browser:

```sh
PALETTE_PAIR_SEED_ONLY=1 PLAYWRIGHT_CHROMIUM_EXECUTABLE="$(command -v chromium)" \
  bash e2e/browser/palette-pair.sh "$(mktemp -d)/captures"
```
