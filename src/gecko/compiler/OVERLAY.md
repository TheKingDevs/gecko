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

The first slices of that move have landed in
`src/cmd/compile/internal/syntax/*.gk`: the Gecko scanner and tokens
(`?`, `??`, `?.`, `=>`, the `null`/`number`/`boolean` renames, template
literal scanning), the `while` loop, typed declarations (`var`/`const`,
parameters, results, receivers, fields and interface shapes with `:`
annotations), parenthesized `if`/`for`/`switch` headers (including
`var` initializers and `in`/`of`), ES imports (`import name from`,
named and combined, with renames), null-safety lowering (`?.`,
`??`, `T?`, postfix `!` and the `?:` ternary), template literals
(with format specs and dynamic width/precision) and the
print/println/input/quote, `error(...)` and `throw` lowering, with
the per-file runtime helpers they inject, try/catch/finally,
bare-name loop variable scoping, common-mode type inference for
untyped parameters and missing result lists, `export` in all its
spellings, and classes with inheritance (virtual dispatch, `super`,
upcasts) plus the package graph that carries a hierarchy across
files and packages, and nominal enums (closed variant sets with
switch exhaustiveness, exported across packages through the same
graph), and arrow functions. The overlay remains the production frontend;
`scripts/check-migrated-frontend.sh` builds a compile tool with the
migrated syntax package and compares both frontends over the same
programs, including real cross-file and cross-package projects run
through the migrated compile, so a slice only counts as moved when
its fixtures reach parity there. Constructs whose lowering has not
moved yet (shorthand array/map literals, runtime
`const` bindings, the `range(...)` builtin call, manifest import
alias resolution) are rejected by the migrated frontend instead of
being silently compiled differently.
