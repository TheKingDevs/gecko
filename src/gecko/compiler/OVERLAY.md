# Compiler overlay

Real source files mirroring GOROOT paths. This tree is the single source of
truth for the Gecko compiler frontend: scanner, parser, AST lowering
(`gecko_lower.go`), package loader, the bundled driver entry point
(`src/cmd/go/main.go`, build command only, no telemetry or toolchain
switching) and the shared import-alias package
(`src/internal/geckoalias`, used by cmd/compile, go/parser and cmd/go).

Packaging (`scripts/apply-overlay.sh`) copies this tree over a stock Go
tree of the version pinned in `../BOOTSTRAP_GO_VERSION` and refuses any
other version. To rebase: diff each file against the new upstream release,
port the Gecko changes, bump the pin, run `make check-direct` and
`make dist`.

These files are Go because they build with the stock bootstrap compiler.
As the `src/` tree migrates to native Gecko syntax, each file moves to its
`.gk` counterpart under `src/cmd/compile`, `src/cmd/gecko` or `src/gecko`
and leaves the overlay.
