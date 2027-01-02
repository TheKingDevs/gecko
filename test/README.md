# Inherited test tree

This directory holds black-box and error-output tests inherited with the
toolchain tree. They are not part of `make test`, and they are not what
`gecko test` runs: that command exists in the shipped CLI — whose
surface is `gecko build`, `gecko run`, `gecko test`, `gecko fmt`,
`gecko cache`, `gecko env`, `gecko version` and `gecko help` — and it
runs a project's own `*.test.gk` files (see `doc/gecko-testing.md`),
not this inherited tree.

The supported validation entry points for this repository are listed in
`doc/gecko-toolchain.md` (gates table) and in `CONTRIBUTING.md`. New
language behavior is covered by the examples suite in
`examples/` (`check.sh`) and by package tests next to the code
they exercise.
