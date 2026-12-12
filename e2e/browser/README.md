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

## Library list/grid paired comparison

For the list/grid fixture comparison with 75 installed mods and an empty
library, use [`library-pair.md`](library-pair.md). It builds the real MyGo and
Wails servers and drives a sandboxed Chromium browser. Screenshots can differ
in casing, avatar treatment, and spacing. Treat them as inspection evidence;
do not claim exact visual parity.
