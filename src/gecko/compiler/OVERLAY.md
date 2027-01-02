# Compiler overlay

Real source files mirroring GOROOT paths, copied over a stock Go tree of
the version pinned in `../BOOTSTRAP_GO_VERSION` at packaging time
(`scripts/apply-overlay.sh` refuses any other version). To rebase: diff
each file against the new upstream release, port the Gecko changes,
bump the pin, run `make check-direct` and `make dist`.

These files are Go because they build with the stock bootstrap compiler.
What remains here, and why:

- **Stage0 syntax frontend** (`src/cmd/compile/internal/syntax/`):
  scanner, parser and AST lowering. This is no longer the production
  frontend. The shipped compile tool is built from the migrated syntax
  package (`src/cmd/compile/internal/syntax/*.gk`, written in Gecko):
  packaging first builds a stage0 compile/driver from the stock tree
  plus this overlay, then uses that driver to build the production
  compile tool from the migrated sources and swaps it in
  (`src/gecko/scripts/build-dist.sh`). The overlay syntax files stay
  only because a clean checkout has no Gecko binary yet: the stock
  reference compiler cannot read `.gk`, so something written in Go has
  to understand Gecko well enough to build the migrated frontend.
  Deleting them requires bootstrapping `make dist` from a previous
  Gecko distribution instead of the stock reference tree.
- **Package loader and driver** (`src/cmd/go/...`, `src/go/build`,
  `src/go/parser`): the bundled driver entry point (build command
  only, no telemetry or toolchain switching) and the loader changes
  that teach it `.gk` files, manifest aliases and source-root short
  imports. These still ship in the driver binary; their migrated
  counterparts under `src/` serve user programs and the CLI frontend,
  not the driver build, which the stock compiler performs.
- **Shared import-alias package** (`src/internal/geckoalias`): the one
  resolution rule for manifest aliases and source-root short imports,
  used by cmd/compile (both frontends), go/parser and cmd/go's import
  scanner so every process agrees on the canonical import path.
- **Embed-pattern scanner** (`src/cmd/internal/gkembed/gkembed.go`):
  the one place that knows how embedded-resource patterns are spelled
  in Gecko source (the typed `include` const and the inherited
  `//go:embed` directive), shared by the CLI staging step and the
  bundled driver so the two can never disagree about which assets a
  program embeds. It is the stage0 mirror of
  `src/cmd/internal/gkembed/gkembed.gk`, which the CLI builds; keep
  the two in step.

The migrated syntax package carries the whole language frontend:
scanner and tokens (`?`, `??`, `?.`, `=>`, the `null`/`number`
renames, template literal scanning), the `while` loop, typed
declarations (`var`/`const`, parameters, results, receivers, fields
and interface shapes with `:` annotations), parenthesized
`if`/`for`/`switch` headers (including `var` initializers and
`in`/`of`), ES imports (`import name from`, named and combined, with
renames) with manifest alias and source-root short import resolution
through `internal/geckoalias`, null-safety lowering (`?.`, `??`,
`T?`, postfix `!` and the `?:` ternary), template literals (with
format specs and dynamic width/precision) and the
print/println/input/quote, `error(...)` and `throw` lowering, with
the per-file runtime helpers they inject, try/catch/finally,
bare-name loop variable scoping, common-mode type inference for
untyped parameters and missing result lists, `export` in all its
spellings, classes with inheritance (virtual dispatch, `super`,
upcasts) plus the package graph that carries a hierarchy across files
and packages, nominal enums (closed variant sets with switch
exhaustiveness, exported across packages through the same graph), and
arrow functions.

`scripts/check-migrated-frontend.sh` is the gate that keeps this
honest: it rebuilds a compile tool from the migrated syntax package
and compares it against the shipped production compile over the same
programs (parity fixtures both accept, invalid fixtures both reject
with the same diagnostic), including real cross-file, cross-package,
manifest-alias and source-root projects run through the rebuilt
compile. A future language slice that lands in only one frontend
shows up there as a parity failure; the stage0 overlay must keep
understanding every construct the migrated frontend and the shipped
std use, or packaging breaks.
