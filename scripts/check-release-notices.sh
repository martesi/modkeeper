#!/bin/sh
# Run from the repository root with the release Go toolchain.
set -eu

if [ "$#" -eq 0 ]; then
  echo 'Usage: check-release-notices.sh BINARY...' >&2
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export LC_ALL=C

bundle=internal/licenses/notices.txt
toolchain="$(awk '$1 == "Module:" && $2 == "std" { getline; print $2; exit }' "$bundle")"
for binary do
  go version -m "$binary" > "$tmp/build-info"
  actual_toolchain="$(awk 'NR == 1 { print $NF }' "$tmp/build-info")"
  if [ -z "$toolchain" ] || [ "$actual_toolchain" != "$toolchain" ]; then
    echo "$binary: bundled Go notices are for $toolchain, built with $actual_toolchain" >&2
    exit 1
  fi

  target="$(awk '$1 == "build" && $2 ~ /^GOOS=/ { sub(/^GOOS=/, "", $2); print $2; exit }' "$tmp/build-info")"
  case "$target" in
    linux|windows) ;;
    *) echo "$binary: unsupported build target $target" >&2; exit 1 ;;
  esac

  awk -v target="$target" '
    $1 == "Module:" { module = $2 }
    $1 == "Version:" && module != "" {
      if (module != "std" && !(target == "windows" && module == "golang.org/x/image"))
        print module, $2
      module = ""
    }
  ' "$bundle" | sort > "$tmp/bundled"
  awk '$1 == "dep" { print $2, $3 }' "$tmp/build-info" | sort > "$tmp/linked"
  if ! diff -u "$tmp/bundled" "$tmp/linked"; then
    echo "$binary: refresh third-party notices for the linked modules before publishing" >&2
    exit 1
  fi
done
