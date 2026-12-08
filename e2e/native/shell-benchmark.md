# Built shell benchmark

Native desktop and Chromium each passed three runs on the same Abrego worker. Both started with a fresh empty Library,
clicked to collapse navigation, resized from 1200×800 to 350×800 and back, then pressed Enter to expand.
Native used Xvfb and checked widget focus.
Sandboxed Chromium ran WASM headlessly and checked browser focus across resize.

| Median of three runs | Native desktop | Chromium and server |
| --- | ---: | ---: |
| Launch to first painted shell | 292 ms | 2.41 s |
| Collapse, resize, and expand | 1.08 s | 0.97 s |
| Sampled peak aggregate RSS | 154 MiB | 1.35 GiB |

WSL2 x86-64 worker: 2 CPUs, 2 GiB memory limit, Go 1.27.3, MyGo 0.10.0, Chromium 158.
Runs alternated, used disposable profiles, and retained the loopback-only Forge guard.
The action timer includes a fixed 500 ms resize wait. It ends at the re-expanded indicator; native Registry navigation
is outside the comparison. Paint detection includes a semantic window check on native and a canvas pixel on Chromium.
Browser startup includes the HTTP server and the browser; native startup starts at app launch with Xvfb already ready.
Memory samples every 50 ms sum the test, app and Xvfb trees or the test, Chromium and server trees.
RSS can count shared pages more than once. The numbers describe the test process trees, not app-only memory.

## Build cost

| Go build cache | Desktop + automation CLI | WASM + HTTP server |
| --- | ---: | ---: |
| Empty compiler cache | 32.03 s | 45.45 s |
| Unchanged rebuild | 0.16 s | 0.24 s |

One serial pair per target, with Go build parallelism set to one. Each target started with its own empty cache
and repeated with that cache and its build outputs intact.
Both reused the preloaded module cache and the host page cache.
The timing covers Go builds only, with no dependency downloads or app launches.

Use [the native shell journey](shell_test.go) and [the browser shell journey](../browser/shell.test.cjs) to repeat the
same workload. Build with the loopback-only test tags. Put timers around launch to first paint and first paint to
painted expansion; exclude build and extra navigation from those intervals. Keep the browser sandbox enabled.
