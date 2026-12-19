# Native UI contract

`uiapp.Backend` exposes the application services used by the native MyGo UI.
The desktop adapter calls `backend.App` directly. It publishes ordered task and
workspace updates through the in-process event bus. On startup and recovery,
the root uses an authoritative checkpoint to reconcile library, Registry, and
task state.

Forge requests still use the configured Forge endpoint. The scoped Registry
adapter verifies library identity and pagination context so stale async
responses cannot overwrite the current view.
