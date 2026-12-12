#!/usr/bin/env bash
set -euo pipefail

# Run from this checkout. All builds, profiles, and application data use a new
# temporary directory. Results remain in a separate directory for inspection.
repo=$(git rev-parse --show-toplevel)
if ! git -C "$repo" cat-file -e 'afe5897^{commit}' 2>/dev/null; then
  echo "Required Wails reference revision 'afe5897' is missing from the local Git object database." >&2
  echo 'Fetch repository history, then rerun the Registry comparison.' >&2
  exit 1
fi
chrome=${CHROMIUM:-}
if [[ ${REGISTRY_PREFLIGHT:-0} != 1 ]]; then
  : "${chrome:?Set CHROMIUM to a sandbox-capable Chromium executable}"
  test -x "$chrome"
fi
root=$(mktemp -d "${TMPDIR:-/tmp}/modkeeper-registry-build.XXXXXXXX")
results=$(mktemp -d "${REGISTRY_OUTPUT_ROOT:-${TMPDIR:-/tmp}}/modkeeper-registry-evidence.XXXXXXXX")
trap 'rm -rf -- "$root"' EXIT
mkdir -p "$root/mygo" "$root/mygo/build/bin" "$root/wails"
git -C "$repo" archive HEAD | tar -x -C "$root/mygo"
git -C "$repo" archive afe5897 | tar -x -C "$root/wails"
# The historical Wails archive predates this guard; inject it only for the
# test-tagged comparison binary below.
mkdir -p "$root/wails/internal/testnetwork"
cp "$root/mygo/internal/testnetwork/loopback.go" \
  "$root/mygo/internal/testnetwork/force_default.go" \
  "$root/mygo/internal/testnetwork/force_test_build.go" \
  "$root/wails/internal/testnetwork/"
cat > "$root/wails/testnetwork_guard_testpath.go" <<'GUARD'
//go:build modkeeper_test_network

package main

import _ "github.com/martes/modkeeper/internal/testnetwork"
GUARD
printf 'MyGo revision: %s\nWails revision: %s\nEvidence: %s\n' \
  "$(git -C "$repo" rev-parse HEAD)" "$(git -C "$repo" rev-parse afe5897)" "$results"
node --test "$root/mygo/e2e/registry/runner.test.cjs" "$root/mygo/e2e/registry/fetch-observer.test.cjs" "$root/mygo/e2e/registry/task-fixture.test.cjs" "$root/mygo/e2e/registry/task-proxy.test.cjs"

(
  cd "$root/mygo"
  task build:web:journey
  CGO_ENABLED=0 go build -tags server,modkeeper_test_network -o "$root/mygo/build/bin/modkeeper-server" .
  go build -o "$root/fixture" ./e2e/registry/fixture
)
(
  cd "$root/wails"
  bun install --frozen-lockfile --ignore-scripts
  REGISTRY_PLAYWRIGHT="$root/wails/node_modules/playwright" \
    node --test "$root/mygo/e2e/registry/launch.test.cjs"
  env -u WAILS_APP -u WAILS_DEV VITE_E2E_MOCK=1 bun run build
  cp "$root/mygo/e2e/registry/wails-reference.test.ts" src/redesign/data/registry-runner.test.ts
  cp "$root/mygo/e2e/registry/wails-bridge.cjs" src/redesign/data/registry-driver.cjs
  # The screen test supplies its own DOM. Avoid Vitest's ambient browser
  # environment starting the Wails runtime WebSocket against an unrelated port.
  sed -i '1i// @vitest-environment node' src/redesign/registry/registry-screen.test.tsx
  bun run vitest run src/redesign/data/registry-runner.test.ts src/redesign/registry/registry-screen.test.tsx
  CGO_ENABLED=0 go build -tags server,modkeeper_test_network -o "$root/wails-server" .
)

CHROMIUM="$chrome" REGISTRY_ROOT="$root" REGISTRY_EVIDENCE="$results" \
  node "$root/mygo/e2e/registry/runner.cjs"
