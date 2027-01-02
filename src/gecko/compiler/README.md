# Gecko compiler frontend

`gecko build` compiles `.gk` sources directly to an executable with the
patched compiler shipped in the self-contained distribution (`make dist`).
There is no Go intermediate for user code, no bridge fallback, and the user
does not need Go installed.

Layout:

- `overlay/` — real source files mirroring GOROOT paths: the stage0
  syntax frontend (bootstrap only), the package loader/driver, the
  shared alias package and the embed-pattern scanner
  (`src/cmd/internal/gkembed/gkembed.go`, the stage0 mirror of
  `src/cmd/internal/gkembed/gkembed.gk`). Packaging copies it over the pinned stock
  tree, builds a stage0 toolchain, then builds the shipped compile
  tool from the migrated syntax package
  (`src/cmd/compile/internal/syntax/*.gk`); see `OVERLAY.md`.
- `BOOTSTRAP_GO_VERSION` — the exact stock Go version the overlay targets.
- `scripts/direct.sh` — internal test harness for the patched compiler.
- `scripts/check-direct.sh` — fixtures, projects, alias/source-import
  cases and fuzz checks (`make check-direct`).
- `testdata/direct/` — language fixtures with expected output.

Go modules remain compatible: dependencies keep their `.go` sources and are
compiled beside `.gk` sources by the bundled driver. See
`doc/gecko-toolchain.md` at the repository root.
