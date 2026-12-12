# Browser build

Build the browser application and the Go WebAssembly runtime with:

```sh
task build:web
```

The generated files are embedded by the server build. Serve the `web/` site
from the same origin as `/api/`. The browser client uses that origin for
commands, events, and archive uploads.
