# Gecko compiler frontend

`gecko build` compiles `.gk` sources directly to an executable with the
patched compiler shipped in the self-contained distribution (`make dist`).
There is no Go intermediate for user code, no bridge fallback, and the user
does not need Go installed.

Layout:

- `patches/apply.py` — packaging-time patcher that turns a stock Go tree
  into the Gecko compiler/driver (scanner, parser, lowering, loader).
  It runs only when building the distribution, never on a user machine.
- `scripts/direct.sh` — internal test harness for the patched compiler.
- `scripts/check-direct.sh` — fixtures, projects, alias/source-import
  cases and fuzz checks (`make check-direct`).
- `testdata/direct/` — language fixtures with expected output.

Go modules remain compatible: dependencies keep their `.go` sources and are
compiled beside `.gk` sources by the bundled driver. See
`doc/gecko-toolchain.md` at the repository root.
