# Gecko toolchain architecture

## User build

```text
.gk sources + gecko.json/gecko-lock.json
        |
        v
bin/gecko  --(staging: .gk unchanged, go.mod/go.sum from lockfile)-->
        |
        v
bundled driver (libexec/gecko/goroot/bin/driver)
        |
        v
patched compiler (pkg/tool/<host>/compile) + linker
        |
        v
native executable
```

- No intermediate Go source is generated for user code and there is no
  bridge fallback. The frontend in `src/cmd/gecko/internal/gkfrontend`
  provides diagnostics, formatting and validation only.
- End users do not need Go installed. The distribution built by `make dist`
  is self-contained: `bin/gecko`, `bin/gpm`, and `libexec/gecko/goroot`
  (stdlib, runtime, patched `compile`, `link`, `asm`, `cgo`, `cover`).
- Go module compatibility is intentional: dependencies resolved by `gpm`
  from the Go module proxy keep their `.go` sources and are compiled by the
  bundled driver next to `.gk` sources. This is the package source until
  Gecko has its own registry.
- The driver runs with `GOTOOLCHAIN=local`, `GOENV=off`, `GOWORK=off` and
  `CGO_ENABLED=0` by default, so builds never download a toolchain, never
  read a user's Go configuration, and do not require a C compiler unless a
  module opts into cgo.

## Repository layout

All custom Gecko project code lives under `src/`:

| Path | What |
| --- | --- |
| `src/cmd/gecko/gkmain` | `gecko` CLI entry point |
| `src/cmd/gecko/internal/gkcli` | build/run/fmt/env use cases |
| `src/cmd/gecko/internal/gkfrontend` | lexer/parser/diagnostics/formatter |
| `src/cmd/gecko/internal/gktoolchain` | bundled-toolchain discovery and driver execution |
| `src/cmd/gecko/internal/{project,sourcefs}` | manifest/lockfile and build staging |
| `src/cmd/gpm` | package manager |
| `src/cmd/gkbuild` | internal bootstrap seed (release builders only) |
| `src/gecko/scripts` | build, distribution and security-check scripts |
| `src/gecko/compiler/overlay` | compiler frontend source, mirroring GOROOT paths |

The rest of `src/` is the Go-derived toolchain/stdlib tree. Its files are
`.gk` and the Gecko compiler accepts them as the compatible subset of the
language; they are migrated to native Gecko syntax incrementally, package
by package, with tests — not by mass rename.

## Bootstrap boundary

Building Gecko from a source checkout (`make build`, `make dist`) may use
the release builder's pinned Go toolchain to materialize the compiler overlay and
assemble the distribution. That is an internal packaging step. Nothing in
the produced distribution requires Go, Python or bash at user build time.
