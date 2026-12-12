#!/usr/bin/env bash
set -euo pipefail

# Run from the task worktree. The reference and baseline are exported, never
# checked out over another worktree. Builds use committed HEAD content only.
repo=$(git rev-parse --show-toplevel)
output=${1:?Pass a new absolute output directory}
baseline=e58ae641d0fdf1417c87747313f1e8f27a97b407
case "$output" in /*) ;; *) echo 'Output must be an absolute path' >&2; exit 1;; esac
if [ -e "$output" ]; then echo 'Output already exists' >&2; exit 1; fi
for revision in afe5897 "$baseline" HEAD; do
  if ! git -C "$repo" cat-file -e "$revision^{commit}" 2>/dev/null; then
    echo "Required comparison revision '$revision' is missing from this checkout." >&2
    echo "Refusing to substitute or fetch unrelated repository history." >&2
    exit 1
  fi
done
mkdir -p "$output"
printf 'Library parity output: %s\n' "$output"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/mk32.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/wails" "$scratch/before" "$scratch/current" "$scratch/browser"
git -C "$repo" archive afe5897 | tar -x -C "$scratch/wails"
git -C "$repo" archive "$baseline" | tar -x -C "$scratch/before"
git -C "$repo" archive HEAD | tar -x -C "$scratch/current"
git -C "$repo" archive HEAD e2e/browser | tar -x -C "$scratch/browser"
# Restore only the pre-fix screen; the blob check rejects stale or shifted patches.
git -C "$scratch/before" apply \
  --unidiff-zero --reverse \
  "$scratch/current/e2e/browser/library-pair-before.patch"
before_library_blob=$(git -C "$scratch/before" hash-object uiapp/screens/library.go)
if [ "$before_library_blob" != af173b1983fe9da7328d5256caa5b28527e5c5fe ]; then
  echo "Pre-fix Library source hash mismatch: $before_library_blob" >&2
  exit 1
fi
# Trace the baseline's own view buttons: the candidate uses a different toolbar layout.
sed -i 's/^\([[:space:]]*\)if libraryControl(c, view.label, view.icon, state.View == view.value, false, false).Clicked() {/\1control := libraryControl(c, view.label, view.icon, state.View == view.value, false, false)\n\1libraryPairTrace(c, "view."+view.value, control)\n\1if control.Clicked() {/' "$scratch/before/uiapp/screens/library.go"
grep -q 'libraryPairTrace(c, "view."+view.value, control)' "$scratch/before/uiapp/screens/library.go"
# The archived baseline predates the network guard. Inject the same test-only
# guard into its Go and WASM entry points before compiling either fixture.
mkdir -p "$scratch/before/internal/testnetwork"
cp "$scratch/current/internal/testnetwork/loopback.go" \
  "$scratch/current/internal/testnetwork/force_default.go" \
  "$scratch/current/internal/testnetwork/force_test_build.go" \
  "$scratch/before/internal/testnetwork/"
cat > "$scratch/before/testnetwork_guard_testpath.go" <<'GUARD'
//go:build modkeeper_test_network

package main

import _ "github.com/martes/modkeeper/internal/testnetwork"
GUARD
cat > "$scratch/before/cmd/modkeeper-web/testnetwork_guard_testpath.go" <<'GUARD'
//go:build js && wasm && modkeeper_test_network

package main

import _ "github.com/martes/modkeeper/internal/testnetwork"
GUARD
mkdir -p "$scratch/wails/internal/testnetwork"
cp "$scratch/current/internal/testnetwork/loopback.go" \
  "$scratch/current/internal/testnetwork/force_default.go" \
  "$scratch/current/internal/testnetwork/force_test_build.go" \
  "$scratch/wails/internal/testnetwork/"
cat > "$scratch/wails/testnetwork_guard_testpath.go" <<'GUARD'
//go:build modkeeper_test_network

package main

import _ "github.com/martes/modkeeper/internal/testnetwork"
GUARD
{
  printf 'current committed archive '; git -C "$repo" rev-parse HEAD
  printf 'baseline '; git -C "$repo" rev-parse "$baseline"
  printf 'wails '; git -C "$repo" rev-parse afe5897
  printf 'Caller worktree edits are not built or executed by this comparison.\n'
  git -C "$repo" status --short --untracked-files=all
} > "$output/revisions-and-worktree-status.txt"
(
  cd "$scratch/current"
  mkdir -p build/e2e-web
  cp web/index.html build/e2e-web/index.html
  GOOS=js GOARCH=wasm go build -tags library_pair,modkeeper_test_network -trimpath -o build/e2e-web/modkeeper.wasm ./cmd/modkeeper-web
  install -m 644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" build/e2e-web/wasm_exec.js
  mkdir -p build/bin
  CGO_ENABLED=0 go build -trimpath -tags server,modkeeper_test_network -o build/bin/modkeeper-server .
)
(
  cd "$scratch/before"
  GOOS=js GOARCH=wasm go build -tags library_pair,modkeeper_test_network -trimpath -o web/modkeeper.wasm ./cmd/modkeeper-web
  install -m 644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/wasm_exec.js
  mkdir -p build/bin
  CGO_ENABLED=0 go build -trimpath -tags server,modkeeper_test_network -o build/bin/modkeeper-server .
)
(
  cd "$scratch/wails"
  bun install --frozen-lockfile --ignore-scripts
  bun run build:wails
  CGO_ENABLED=0 go build -tags server,modkeeper_test_network -o "$scratch/wails-server" .
)
(cd "$scratch/browser/e2e/browser" && bun install --frozen-lockfile --ignore-scripts)
NODE_PATH="$scratch/browser/e2e/browser/node_modules" \
LIBRARY_PAIR_ROOT="$scratch" LIBRARY_PAIR_OUTPUT="$output" \
  LIBRARY_PAIR_CURRENT="$scratch/current/build/bin/modkeeper-server" \
  node "$scratch/current/e2e/browser/library-pair.cjs"
