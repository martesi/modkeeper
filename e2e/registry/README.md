# Registry browser comparison

This is fixture-based evidence. It is not evidence of live Forge data or native
and visual parity. It runs the committed MyGo `HEAD` and the `afe5897` Wails
reference from temporary source archives. Wails uses its browser mock bridge.
Registry search delegates to a separate production MyGo server and the same
loopback fixture. MyGo uses its normal browser-to-server command path. The
Registry, Manage picker, Settings, and Task Center journeys exercise the MyGo
canvas with real Chromium pointer or keyboard input. The Task Center journey
uses an isolated simulated event session. It uses the real checkpoint only to
capture the initial workspace snapshot, then uses a unique fixture epoch and
fixture-only cursor journal. The checkpoint stays at the journal start so a
fresh client replays simulated task events, including terminal cancellation.
It does not verify live task events, a real sync operation, backend cancellation,
or restart behavior. Browser requests to other hosts are blocked.

Run from a committed issue branch in an isolated checkout. The runner archives
`HEAD`, not uncommitted edits. It checks that `afe5897` exists in the local Git
object database and prints an actionable error if it does not. The runtime needs
Go, Task, Bun, Node, Wails 3, and sandbox-capable Chromium. The runner installs
with frozen Bun lockfiles and uses Go module checksums. The project's Nix E2E
shell supplies the build tools when Nix and its inputs are available.

```sh
nix develop .#e2e -c bash -c '
  mkdir -p build/e2e-artifacts/registry
  REGISTRY_OUTPUT_ROOT="$PWD/build/e2e-artifacts/registry" \
  CHROMIUM="$(command -v chromium)" bash e2e/registry/run.sh
'
```

To check builds, the production server, fixture, and command states without
launching Chromium, set `REGISTRY_PREFLIGHT=1` on that command. The runner does
not disable the Chromium sandbox. It checks that the owned renderer has seccomp
mode 2 and filters, and rejects a `--no-sandbox` process. Chromium must start
with sandboxing enabled in the execution environment.

The command prints both revisions and the evidence directory. Build trees,
profiles, libraries, configuration, and processes are disposable. Evidence is
retained separately, including screenshots and Wails control bounds. Inspect
the matched 1200×800 and 600×800 images for empty, populated, failure, and retry
states. A read-only trace in the journey build provides MyGo canvas bounds,
state, and focus. Registry changes to list and grid views and activates a result
with Enter, then checks MyGo focus, selected state, detail, and version requests.
Manage browses with real `HomeDirectory` and `ListDirectory` commands and creates
a disposable library. On eligible Linux hosts, Manage changes the deployment
policy through the UI, checks the save, restarts the server on the same isolated
data, and verifies the reopened policy. It does not force host capability or
policy overrides. Settings changes the theme through the UI and verifies the
saved setting after a fresh page load. Task Center asserts simulated progress,
cancellation IDs, terminal state, keyboard close, and focus return. Its isolated
fixture journal cannot prove live event delivery, real sync, backend cancellation,
or restart behavior. Image-request status
checks alone do not prove pixels rendered. Inspect the red image and initials
for failed and missing images.

Before building, the runner executes focused driver tests with browser doubles.
These tests check state sequencing, search argument forwarding, async waits,
trace-driven pointer coordinates, and sandbox-check failure cases. It checks
Playwright's actual launch arguments using an owned argument-recording
executable, not a browser. It also tests the injected bridge against the actual
reference Registry repository and runs the reference screen tests. These checks
do not verify browser rendering or click coordinates.

If a browser journey times out, inspect the retained failure screenshot and
trace rather than treating the run as a pass. Native verification and live
endpoint checks are separate from this runner.

## Registry-only check

Build the real guarded server and journey WASM. Run the Registry screen at
1200×800 and 600×800 without rebuilding Wails or running unrelated journeys:

```sh
nix develop .#e2e -c bash -c '
  set -euo pipefail
  root=$(mktemp -d /tmp/mkr.XXXXXX)
  trap "rm -rf -- \"$root\"" EXIT
  evidence=$(mktemp -d /tmp/modkeeper-registry-evidence.XXXXXX)
  bun install --cwd e2e/browser --frozen-lockfile --ignore-scripts
  task build:server-e2e
  go build -o "$root/fixture" ./e2e/registry/fixture
  REGISTRY_SCREEN_ONLY=1 REGISTRY_ROOT="$root" REGISTRY_EVIDENCE="$evidence" \
    REGISTRY_PLAYWRIGHT="$PWD/e2e/browser/node_modules/playwright" \
    MODKEEPER_E2E_BINARY="$PWD/build/bin/modkeeper-server-e2e" \
    CHROMIUM="$(command -v chromium)" node e2e/registry/runner.cjs
  printf "Evidence: %s\n" "$evidence"
'
```

Check startup, empty and populated results, HTTP 503 and Retry, and the
filter layout. Change category on page two and verify page one opens. Check
rendered thumbnail and fallback pixels
after successful and failed loopback image requests. The check uses only
fixture data. Use the paired comparison above for Wails screenshots.
