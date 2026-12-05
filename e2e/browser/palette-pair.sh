#!/usr/bin/env bash
set -euo pipefail

# Build from Git objects, never from a user's checkout or untracked files.
repo=$(git rev-parse --show-toplevel)
output=${1:?Pass a new, absolute output directory for screenshots}
baseline=e58ae641d0fdf1417c87747313f1e8f27a97b407
: "${PLAYWRIGHT_CHROMIUM_EXECUTABLE:?Set the sandbox-capable Chromium executable}"
if [ "${PALETTE_PAIR_SEED_ONLY:-0}" != 1 ] && [ ! -x "$PLAYWRIGHT_CHROMIUM_EXECUTABLE" ]; then
  echo 'Chromium executable is missing or not executable' >&2
  exit 1
fi
case "$output" in /*) ;; *) echo 'Output directory must be absolute' >&2; exit 1;; esac
if [ -e "$output" ]; then echo "Output already exists: $output" >&2; exit 1; fi
mkdir -p "$(dirname "$output")"
mkdir "$output"
{
  printf 'current '; git -C "$repo" rev-parse HEAD
  printf 'before '; git -C "$repo" rev-parse "$baseline"
  printf 'wails '; git -C "$repo" rev-parse afe5897
} > "$output/revisions.txt"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/modkeeper-palette-pair.XXXXXXXX")
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/current" "$scratch/baseline" "$scratch/wails"
git -C "$repo" archive HEAD | tar -x -C "$scratch/current"
git -C "$repo" archive "$baseline" | tar -x -C "$scratch/baseline"
git -C "$repo" archive afe5897 | tar -x -C "$scratch/wails"
(cd "$scratch/current" && GOFLAGS="${GOFLAGS:+$GOFLAGS }-tags=palette_trace" task build:server)
(cd "$scratch/baseline" && task build:server)
(
  cd "$scratch/wails"
  bun install --frozen-lockfile --ignore-scripts
  bun run build:wails
  CGO_ENABLED=0 go build -tags server -o "$scratch/wails-server" .
)
(
  cd "$scratch/current/e2e/browser"
  bun install --frozen-lockfile --ignore-scripts
  PALETTE_PAIR_OUTPUT="$output" \
  PALETTE_PAIR_ROOT="$scratch" \
  node palette-pair.cjs
)
