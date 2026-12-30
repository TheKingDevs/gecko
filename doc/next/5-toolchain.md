## Bootstrap {#bootstrap}

The distribution layout is flatter: the bundled toolchain root is now
`libexec/gecko` itself (`libexec/gecko/bin/driver`,
`libexec/gecko/src`, `libexec/gecko/pkg/tool`) instead of the nested
`libexec/gecko/goroot`. `GKROOT` and `GECKO_HOME` keep working as
before, and a previous distribution can still bootstrap a build.

The shipped `lib/` now comes from the repository instead of the
bootstrap tree: the wasm host scripts expose the `Gecko` class and
read `GK*` variables, and the bundled time zone archive is IANA
2026f. The `lib/time/mkzip.gk` generator that rebuilds that archive
is written in current Gecko syntax and builds by name again.
