# Third-party notices

`notices.txt` is the shared, offline notice bundle for the Windows and Linux
executables. It carries the release-tagged Go 1.27.4 runtime and standard library
notices, 20 modules used by both Windows architectures, and `golang.org/x/image`
used by Linux. ModKeeper's own GPL license is separate. Each entry identifies
the module version and exact source tree, then reproduces its upstream notices
without replacing them with SPDX labels.

The module inventory comes from `go version -m` on the v0.4.0 release binaries,
not every module in `go.mod`. The Go release source supplies `LICENSE`,
`PATENTS`, and the notices for linked toolchain-vendored `golang.org/x/*`
packages. Package-specific files with additional labels in the bundle:

| Module | Files beyond the root license |
| --- | --- |
| Brotli | `flate/LICENSE` |
| Go LRU | `simplelru/LICENSE_list` |
| Go Zip/Compression | `internal/snapref/LICENSE`, `zstd/internal/xxhash/LICENSE.txt` |
For the MPL-covered Go LRU module, its entry tells recipients where to get the
exact corresponding source.

## Check before releases

The release workflow checks the executable with
`scripts/check-release-notices.sh`. To review by hand, inspect each actual
executable (extract it from an installer if needed). Compare these lists; Windows should differ only by omitting `golang.org/x/image`.

```sh
go version -m "$binary" | awk '$1 == "dep" { print $2, $3 }' | sort
awk '$1 == "Module:" { m=$2 } $1 == "Version:" && m != "std" { print m, $2 }' \
  internal/licenses/notices.txt | sort
```

Match the toolchain version on the first output line to the Go entry. Refresh
upstream notices and corresponding-source links when the executable inventory
changes. Run `go test ./internal/licenses` to check the embedded inventory.
