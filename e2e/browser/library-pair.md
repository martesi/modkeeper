# Library parity comparison

Run from the issue worktree after committing the revision under test. The
runner compares the current revision with the published issue #40 migration
snapshot `e58ae641d0fdf1417c87747313f1e8f27a97b407` and the Wails reference
`afe5897`. Its pre-fix comparison restores only the exact pre-fix Library
source blob in the archived snapshot; the tracked reverse patch and blob check
pin that source. It does not require the historical commit or its ancestry.
The runner verifies required commit objects, then builds archived source in a
disposable scratch tree. It does not build in the caller checkout or install
browser packages there. Worktree edits and untracked files are not included. It creates
75 distinct archives, including one with a
long name, installs them through the real MyGo server, and checks that all
three servers read the same library. It also creates a separate active empty
library. No user library or checkout is used.

The shell needs Go, Bun, Wails CLI, Task, Node, Git, tar, and sandbox-capable
Chromium. Bun installs use the committed lockfiles. Run as
a user able to launch Chromium's namespace sandbox; do not disable it. Run in
the Nix shell with a short temporary path, because Chromium's profile socket
has a path-length limit:

```sh
nix develop .#e2e -c bash -c '
  export TMPDIR=/tmp
  export PLAYWRIGHT_CHROMIUM_EXECUTABLE="$(command -v chromium)"
  bash e2e/browser/library-pair.sh "$(mktemp -d "$TMPDIR/mk32out.XXXXXX")/captures"
'
```

The runner launches Chromium directly, binds CDP and servers to loopback, and
checks renderer seccomp mode. It cleans up its processes, profiles, builds and
fixture data. Captures and revision information remain at the printed output
path. The scratch tree is removed on exit; the caller checkout is not changed.
Before launching Chromium, it checks that the current server actually
serves WASM containing the `library_pair` trace marker. On a capture failure,
it saves the current trace and screenshot next to the captures. It records
Wails DOM bounds and, in a `library_pair`-tagged MyGo WASM
build only, previous-frame canvas element bounds. After each resize and view
change it waits until both the canvas and the bounds' layout frame match the
requested size and view; it does not accept bounds from the preceding frame.
It asserts list column alignment, selection containment, the Wails table
geometry and a visible view change. It captures grid, list, scrolled and
active-empty states at 1664×1105, 800×800 and 350×800 in both themes. Casing,
avatars, and spacing can differ. Inspect the images for alignment and scroll
behavior; do not claim exact visual parity or native window behavior.
The baseline canvas uses the current button's measured position with a compact
toolbar offset; a missed click fails the visible-change assertion and needs
investigation, not a product fix.

To check the builds and real-server fixture without a browser:

```sh
nix develop .#e2e -c bash -c '
  export TMPDIR=/tmp LIBRARY_PAIR_SEED_ONLY=1
  bash e2e/browser/library-pair.sh "$(mktemp -d /tmp/mk32out.XXXXXX)/captures"
'
```

If the sandbox or any assertion fails, retain the output and return the exact
error. This runner must itself be exercised in a sandbox-capable environment
before its browser assertions or screenshots are treated as evidence.
