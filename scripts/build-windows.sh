#!/bin/sh
# Build both Windows executables and both NSIS installer scopes.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

if [ "${MODKEEPER_BUILD_SHELL:-0}" != 1 ] && command -v nix >/dev/null 2>&1; then
  exec nix develop .#windows-release -c env MODKEEPER_BUILD_SHELL=1 sh scripts/build-windows.sh "$@"
fi

wails3 task windows:package "$@"
