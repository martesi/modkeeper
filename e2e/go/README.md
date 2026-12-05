# Go real-server journeys

These tests build the server-tagged application from the repository root and
start the real process. They use its HTTP command, event, archive-upload, and
health endpoints. They do not mock backend behavior.

Each test uses a fresh temporary root for the game fixture, user configuration,
application data, cache, and process temporary files. The server binds to an
available loopback port. The harness stops the process during test cleanup and
prints its captured output when a test fails. It also creates a minimal embedded
asset only when the checkout has no frontend build output; this asset supports
the Go server build and is not used to exercise the UI.

The journeys verify:

- Library creation and activation against a temporary game tree.
- Upload and installation of a real zip fixture, progress and completion events,
  workspace contents, and installed bytes on disk.
- Bulk enable and disable, including persisted per-mod metadata and the enabled
  state after a server restart.
- Sync progress and completion events, and deployed file contents.
- Settings persistence across a restart with the same isolated configuration.
- Deployment policy persistence, directory browsing, and isolation of server
  state under temporary roots.

Run them with:

```sh
nix develop -c go test -count=1 ./e2e/go
```

## Browser coverage that remains

These are deterministic backend journeys, not browser E2E tests. A real browser
journey must still run the compiled MyGo UI in WASM and exercise the user-visible
flow with pointer and keyboard input. In particular, it must verify canvas hit
targets, dialogs and menus, file selection and archive upload from the browser,
navigation, and visible progress/completion feedback. The Go tests cannot prove
canvas rendering, browser event handling, focus behavior, or that users can
complete the same journeys through the UI.
