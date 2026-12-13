# Gecko compiler frontend

`gecko build` compiles `.gk` sources directly to an executable with the
patched compiler shipped in the self-contained distribution (`make dist`).
There is no Go intermediate for user code, no bridge fallback, and the user
does not need Go installed.

Layout:

- `overlay/` — the compiler frontend as real source files mirroring
  GOROOT paths (scanner, parser, lowering, loader, shared alias package).
  Packaging copies it over the pinned stock tree; see `OVERLAY.md`.
- `BOOTSTRAP_GO_VERSION` — the exact stock Go version the overlay targets.
- `scripts/direct.sh` — internal test harness for the patched compiler.
- `scripts/check-direct.sh` — fixtures, projects, alias/source-import
  cases and fuzz checks (`make check-direct`).
- `testdata/direct/` — language fixtures with expected output.

Go modules remain compatible: dependencies keep their `.go` sources and are
compiled beside `.gk` sources by the bundled driver. See
`doc/gecko-toolchain.md` at the repository root.
