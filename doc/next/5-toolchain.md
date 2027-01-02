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

## Ready-made distributions {#ready-made-distributions}

Testing Gecko no longer starts with compiling it. The
`v1.0.0-beta.1` prerelease ships self-contained archives for
linux/amd64, linux/arm64, darwin/amd64, darwin/arm64,
windows/amd64, windows/arm64 and android/arm64 (Termux), each with
`bin/gecko`, `bin/gpm`, `bin/gecko-lsp` and the bundled toolchain —
no Go on the user's machine. Archives carry SHA256SUMS checksums
(archive-level and inside the unpacked tree) and GitHub build
provenance attestation. The release workflow marks `-beta` versions
as prereleases and smoke-tests the linux/amd64 archive end to end
(version, `gpm init`, run, build, test, LSP initialize) with no Go
on PATH before publishing; other platforms are cross-built and
verified by checksum, manifest, archive contents and binary format.
