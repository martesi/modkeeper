# Go message catalog

The catalog keeps the English (US) copy and message IDs from the redesign
TypeScript groups: `common`, `error`, `library`, `registry`, `settings`,
`taskHistory`, and `taskProgress`. IDs remain domain-qualified, such as
`common.nav.home` and `library.task.stage.started`.

Use `T(key, map[string]any{"name": value})` to bind values to `{name}`
placeholders. Named values support placeholder reordering and repetition.
Positional values remain supported and bind to the unique placeholder order in
the English source message. A missing value leaves its placeholder visible, and
unknown values are ignored. An unknown key returns `[key]`. `Load` accepts a
complete JSON catalog. `Validate` checks its keys, messages, and placeholder
sets against the English source; a failed load returns the built-in English
catalog with the error, so callers can keep displaying usable copy.
