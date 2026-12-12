#!/usr/bin/env bash
set -euo pipefail

# Hosted Ubuntu restricts unprivileged user namespaces. Use the helper from
# the same pinned Nix Chromium build without disabling the browser sandbox.
if [[ ${GITHUB_ACTIONS:-} != true || ${RUNNER_OS:-} != Linux || $# -eq 0 ]]; then
  echo 'Run this wrapper in Linux GitHub Actions with a Chromium test command.' >&2
  exit 2
fi
helper="${CHROMIUM_SUID_SANDBOX:?Enter the e2e Nix shell first}"
test -x "$helper"
[[ "$(stat -c '%u:%g %a' /usr/local/sbin)" == '0:0 755' && ! -L /usr/local/sbin ]]
case ",$(/usr/bin/findmnt -n -o OPTIONS -T /usr/local/sbin)," in
  *,noexec,*|*,nosuid,*) echo 'Chromium helper needs an executable SUID mount.' >&2; exit 1 ;;
esac
directory="$(sudo mktemp -d /usr/local/sbin/modkeeper-chromium.XXXXXX)"
target="$directory/sandbox"
trap 'sudo rm -f -- "$target"; sudo rmdir -- "$directory"' EXIT
sudo chmod 0711 "$directory"
sudo install -o root -g root -m 0755 "$helper" "$target"
sudo "${CHROMIUM_SUID_SETACL:?}" -b "$target"
sudo chmod 4755 "$target"
[[ "$(stat -c '%u:%g %a' "$target")" == '0:0 4755' && -x "$target" ]]
export CHROMIUM_SUID_SANDBOX_RUNTIME="$target"
"$@"
