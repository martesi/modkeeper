#!/usr/bin/env bash
set -euo pipefail

# Build from Git objects, never from a user's checkout or untracked files.
repo=$(git rev-parse --show-toplevel)
output=${1:?Pass a new, absolute output directory for screenshots}
: "${PLAYWRIGHT_CHROMIUM_EXECUTABLE:?Set the sandbox-capable Chromium executable}"
if [ "${PALETTE_PAIR_SEED_ONLY:-0}" != 1 ] && [ ! -x "$PLAYWRIGHT_CHROMIUM_EXECUTABLE" ]; then
  echo 'Chromium executable is missing or not executable' >&2
  exit 1
fi
case "$output" in /*) ;; *) echo 'Output directory must be absolute' >&2; exit 1;; esac
if [ -e "$output" ]; then echo "Output already exists: $output" >&2; exit 1; fi
for revision in afe5897 HEAD; do
  if ! git -C "$repo" cat-file -e "$revision^{commit}" 2>/dev/null; then
    echo "Required committed revision '$revision' is missing from the local Git object database." >&2
    exit 1
  fi
done
mkdir -p "$(dirname "$output")"
mkdir "$output"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/modkeeper-palette-pair.XXXXXXXX")
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/current" "$scratch/baseline" "$scratch/wails"
git -C "$repo" archive HEAD | tar -x -C "$scratch/current"
git -C "$repo" archive HEAD | tar -x -C "$scratch/baseline"
git -C "$repo" archive afe5897 | tar -x -C "$scratch/wails"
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
# Restore the pre-fix palette sources; blob checks reject stale or shifted patches.
git -C "$scratch/baseline" apply \
  --unidiff-zero --reverse \
  "$scratch/current/e2e/browser/palette-pair-before.patch"
before_palette_blob=$(git -C "$scratch/baseline" hash-object uiapp/palette.go)
before_root_blob=$(git -C "$scratch/baseline" hash-object uiapp/root.go)
if [ "$before_palette_blob" != b12b0cafb572df7492a9d2d5d38dcd1bd5cebb26 ]; then
  echo "Pre-fix palette source hash mismatch: $before_palette_blob" >&2
  exit 1
fi
if [ "$before_root_blob" != 95622026cba1b4b2477c5a064155a18e61d8c4ee ]; then
  echo "Pre-fix root source hash mismatch: $before_root_blob" >&2
  exit 1
fi
{
  printf 'current '; git -C "$repo" rev-parse HEAD
  printf 'pre-fix Palette source blob %s\n' "$before_palette_blob"
  printf 'pre-fix root source blob %s\n' "$before_root_blob"
  printf 'baseline app and dependency tree '; git -C "$repo" rev-parse HEAD
  printf 'wails '; git -C "$repo" rev-parse afe5897
} > "$output/revisions.txt"
(
  cd "$scratch/current"
  mkdir -p build/e2e-web
  cp web/index.html build/e2e-web/index.html
  GOOS=js GOARCH=wasm go build -tags palette_trace,modkeeper_test_network -trimpath -o build/e2e-web/modkeeper.wasm ./cmd/modkeeper-web
  install -m 644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" build/e2e-web/wasm_exec.js
  mkdir -p build/bin
  CGO_ENABLED=0 go build -trimpath -tags server,modkeeper_test_network -o build/bin/modkeeper-server .
)
(
  cd "$scratch/baseline"
  mkdir -p build/e2e-web build/bin
  cp web/index.html build/e2e-web/index.html
  GOOS=js GOARCH=wasm go build -tags modkeeper_test_network -trimpath -o build/e2e-web/modkeeper.wasm ./cmd/modkeeper-web
  install -m 644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" build/e2e-web/wasm_exec.js
  CGO_ENABLED=0 go build -trimpath -tags server,modkeeper_test_network -o build/bin/modkeeper-server .
)
(
  cd "$scratch/wails"
  bun install --frozen-lockfile --ignore-scripts
  bun run build:wails
  CGO_ENABLED=0 go build -tags server,modkeeper_test_network -o "$scratch/wails-server" .
)
(
  cd "$scratch/current/e2e/browser"
  bun install --frozen-lockfile --ignore-scripts
  PALETTE_PAIR_OUTPUT="$output" \
  PALETTE_PAIR_ROOT="$scratch" \
  node palette-pair.cjs
)
