# Shared UI contract

`uiapp.Backend` is the UI-facing contract. The desktop adapter delegates to
`backend.App`. The WASM adapter sends JSON commands to the server API. Shared
code imports only portable backend models and contracts; it does not use Wails
bindings.

## Commands

`POST /api/command` accepts `{"name":"<MethodName>","input":<json>}`. The
command names are the `Backend` method names:

`ApplyWindowEffect`, `ForgeSearch`, `ForgeModDetail`, `ForgeModVersions`,
`ForgeAddonVersions`, `ForgeDownloadVersion`, `ForgeMatchInstalledMod`,
`GetLibraryWorkspace`, `CreateLibrary`, `ActivateLibrary`, `RenameLibrary`,
`DeleteLibrary`, `BulkUpdateMods`, `SyncMods`, `SetDeploymentPolicy`,
`InstallModArchives`, `CancelTask`, `RebuildLibraryCache`, `GetSettings`,
`SaveSettings`, `ListDirectory`, `HomeDirectory`, `Log`, and `OpenPath`.

`ForgeSearch` clients may include an optional `scope` object with `libraryId`,
`sptVersion`, `endpoint`, and `token`. Optional `browseSpt` filters mods only.
Omit it to use the active library version. Send an empty string to browse all
versions. The response `sptVersion` still identifies the active library.
`ForgeSPTVersions` returns the list of versions from the configured Forge.
A scoped client gets its initial
page-one admission token from `versionedWorkspace.registryScopeToken` in the
authoritative checkpoint. The proof is server-issued for that exact scope
generation; it cannot authorize later pages. The server validates scoped requests
against its current Registry scope and returns a `scopeToken` bound to that
scope, browse version, query, page size, server epoch, and pagination bounds. A missing or stale
admission proof is rejected with `registry_scope_changed` and an authoritative
workspace snapshot. A pagination token for the current scope and authority
generation with a different browse version, query, page size, or pagination bounds causes a
fresh page-1 search and returns `scopeTokenStale: true`; clients should replace
both the token and page bounds. A pagination token from another scope or
authority generation is rejected with `registry_scope_changed` and the
authoritative workspace snapshot. Clients that omit `scope` keep the legacy
unscoped `ForgeSearch` behavior.

After a category page returns HTTP 404, `RefreshForgeSearch` accepts `query`,
`perPage`, and the same `scope` object with a matching pagination token. It
fetches page one of both categories from Forge without a cached fallback.
Use the refreshed bounds to confirm a shrink before retrying a lower page.

Mutating requests require `Content-Type: application/json`, the
`X-Modkeeper-Request: 1` header, and a same-host `Origin`. This rejects simple
cross-origin form requests before command dispatch. Archive uploads use the
same origin and custom-header checks.

Responses contain `result` and `error`. Coded errors also contain `errorCode`
and `errorData`. The readable `error` field remains for compatibility.

## Events and archives

`GET /api/events?after=N` returns events, a monotonic `next` cursor, and an
`epoch` identifier. The epoch changes after a server restart. The replay journal
keeps at most 4096 events. If a cursor has expired, the response starts with a
`reset` event when a cursor is future-dated, expired, or a subscriber queue
overflows. Its data contains a `reason` and `epoch`. The consumer must discard
its active-task projection and apply an authoritative workspace. The WASM
adapter includes that workspace in the reset data. For a future cursor or a
server-epoch change, restart polling from cursor zero. For an expired replay
journal, resume at the response's `next` cursor after applying the workspace.
The task-state consumer clears active tasks when it receives a reset and applies
the workspace in the reset payload. Live subscribers disconnect after a reset
signal rather than silently losing completion events.

Scope mutations and Forge endpoint changes publish a `workspace` event with
type `registry_scope_changed` and an authoritative workspace snapshot. Each
browser session applies that snapshot independently, including its renewed
page-one admission proof. This lets the Registry discard stale bounds and
inspector requests even when the visible scope changes away and back between
polls.

`POST /api/archive` accepts multipart field `file` and returns an opaque
server-owned upload handle in `path`. Uploads are limited to 512 MiB per file
and 2 GiB per process. The server assigns each install request a fresh execution
ID and reserves all handles atomically. Only a matching terminal install
progress event can release that execution's files. Failed admission releases
only its own reservation. All unowned files expire after 24 hours. Each server
owns a leased temporary directory, protected by a native owner lock where
available.

MyGo browser builds run in WASM. They do not have native file dialogs or
backend bindings. The UI must obtain archive bytes through browser-supported
file selection and upload them with `WebBackend.UploadArchive`; filesystem
access and path opening remain server-side commands, not browser-local access.

The browser UI provides an archive picker from the visible `Import archives`
action. It accepts multiple `.zip`, `.7z`, or `.rar` files, reads each selected
browser `File` into a Go buffer, and uploads it through `WebBackend.UploadArchive`
before submitting the server-owned upload handles for admission. The browser
picker is separate from MyGo's drop callback, which exposes dropped data as an
`io.Reader`.

`WebBackend.UploadBrowserFile` can pass a browser `File` or `Blob` directly to
`fetch` `FormData` without copying its bytes into a Go buffer, but the current
picker does not use that API. The current selection path uses `UploadArchive`.
If install admission returns an ambiguous transport error, the task attempt
remains in an unknown state while events continue to reconcile the outcome.
The UI reports upload and admission errors and directs users to inspect Tasks
before selecting again. A confirmed progress event can resolve an admitted
attempt. An unknown admission must not be treated as a rejection because that
could start a duplicate install.

The settings language selector exposes only English (US) until another locale
catalog is available. Browser startup reports checkpoint errors and stops
waiting after a bounded interval; it must not remain on the connecting screen
forever.
