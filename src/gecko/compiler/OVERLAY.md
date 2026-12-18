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

The first slice of that move has landed in
`src/cmd/compile/internal/syntax/*.gk`: the Gecko scanner and tokens
(`?`, `??`, `?.`, `=>`, the `null`/`number`/`boolean` renames, template
literal scanning) and the `while` loop. The overlay remains the
production frontend; `scripts/check-migrated-frontend.sh` builds a
compile tool with the migrated syntax package and compares both
frontends over the same programs, so a slice only counts as moved when
its fixtures reach parity there. Constructs whose lowering has not
moved yet (template interpolation, `?:`, `??`, `?.`, classes, print,
export, typed declarations) are rejected by the migrated frontend with
a clear diagnostic instead of being silently compiled differently.
