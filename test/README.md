# Inherited test tree

This directory holds black-box and error-output tests inherited with the
toolchain tree. They are not part of `make test` and there is no
`gecko test` command in the shipped CLI (`gecko build`, `gecko run`,
`gecko fmt`, `gecko env`, `gecko version`).

The supported validation entry points for this repository are listed in
`doc/gecko-toolchain.md` (gates table) and in `CONTRIBUTING.md`. New
language behavior is covered by the examples suite in
`src/gecko/examples/` (`check.sh`) and by package tests next to the code
they exercise.
