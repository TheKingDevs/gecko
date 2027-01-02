# Gecko toolchain architecture

## User build

```text
.gk sources + gecko.json/gecko-lock.json
        |
        v
bin/gecko  --(staging: .gk unchanged; internal module files from lockfile)-->
        |
        v
bundled driver (libexec/gecko/bin/driver)
        |
        +--> native Gecko stdlib (332 shipped packages + gecko/test,
        |    src/gecko/compiler/migrated-std.txt)
        +--> Go dependencies (.go sources) next to .gk sources
        |
        v
patched Gecko compiler (pkg/tool/<host>/compile) + linker
        |
        v
native executable
```

- No intermediate source in another language is generated for user code
  and there is no transpilation fallback. The frontend in
  `src/cmd/gecko/internal/gkfrontend` provides diagnostics, formatting and validation only.
- End users do not need Go installed. The distribution built by `make dist`
  is self-contained: `bin/gecko`, `bin/gpm`, `bin/gecko-lsp` (the
  language server from `tools/gecko-lsp`: diagnostics from the same
  `gecko build -json` check, hover, go-to-definition and highlighting) and `libexec/gecko`
  (stdlib, runtime, patched `compile`, `link`, `asm`, `cgo`).
  The driver registers only its internal `build` command: there is no
  `fix`/`vet`/`doc`/`tool`/`mod`/`work`/`telemetry` surface in it
  (`gecko test` is a CLI command that stages packages and drives the
  same `build`, see `doc/gecko-testing.md`),
  no telemetry and no toolchain downloading.
  There is no `go`/`gofmt` binary in the distribution.
- Go module compatibility is intentional: dependencies resolved by `gpm`
  from the Go module proxy keep their `.go` sources and are compiled by the
  bundled driver next to `.gk` sources. This is the package source until
  Gecko has its own registry.
- The driver runs with `GOTOOLCHAIN=local`, `GOENV=off`, `GOWORK=off`,
  `GO111MODULE=on`, `GOPROXY=off`, `GOSUMDB=off` and
  `CGO_ENABLED=0` by default, so builds never download a toolchain, never
  read a user's Go configuration, and do not require a C compiler unless a
  module opts into cgo. Fetching is `gpm`'s job, never the driver's: the
  generated module graph is exactly `gecko-lock.json` with a local
  replace per installed dependency, every driver invocation carries
  `-mod=readonly`, and a locked dependency that is not installed, a
  manifest dependency outside the lock, or a transitive requirement
  outside the lock fails the build teaching `gpm install` instead of
  downloading anything. `GKFLAGS` carrying `-mod` or `-modfile` (any
  spelling) is refused for the same reason.
- Environment variables use the `GK` prefix: 35 `GK*` variables form the
  surface, 33 of them mapped into the driver environment — `GKPROXY`
  and `GKSUMDB` are `gpm`'s alone (where it fetches from) and never
  reach the driver — plus `GKROOT`/`GECKO_HOME` handled by
  toolchain discovery (`GKROOT` locates the bundled toolchain and takes
  precedence over `GECKO_HOME`); `GKVERSION` is only reported by
  `gecko env`. Neither variable is needed for
  a standard install: discovery also covers the layout relative to the
  binary, the Termux `$PREFIX`, `~/.local`, `~/.gecko`, `/usr/local` and
  `/opt/gecko`, so a bare `bin/gecko` copied into `$PREFIX/bin` still
  finds the distribution installed in any of those places. `make install`
  installs the whole distribution under `$PREFIX` (Termux) or `~/.local`.
  Variables that would silently
  disable module checksum verification are intentionally not mapped.
  Registry sums are accepted only after transparency-log
  verification in `gpm`: every checksum-database lookup must verify
  under both pinned keys (ML-DSA-44 and Ed25519, the same keys the
  driver carries), with Merkle inclusion of the record and
  consistency against the latest tree head accepted on this machine
  (cached under the user cache directory, `gecko/sumdb`). A tampered,
  inconsistent or unverifiable answer fails the install closed and
  is never cached; `GKSUMDB=off` remains the explicit operator
  opt-out, recording sums from the download itself, and local, git
  and tarball sources never consult the checksum database.
  `gecko env` prints the GK* variables in effect; `make env-check` exercises all of them
  against the distribution.
- Builds are reproducible and cache-friendly by default. Sources are
  staged into a fresh temporary directory per build, so the driver
  always runs with `-trimpath` unless `GKFLAGS` sets the flag
  explicitly (`GKFLAGS=-trimpath=false` opts out): without it the
  random staging path would be part of every user package's compile
  action, nothing user-written would ever hit the build cache, and
  two builds of the same program would differ. Panic traces still
  name the original files through the staged copies' `//line`
  directives. `gecko run` and `gecko test` additionally cache their
  linked executables (their binaries live in the staging directory,
  so no up-to-date output file can skip the link); a plain
  `gecko build` does not, because executables are large and a
  shipped binary is not reused.
- A native distribution carries a prebuilt standard-library build
  cache in `libexec/gecko/build-cache`, compiled at packaging time
  with the exact tools it ships. The first build seeds the user's
  build cache from it (hard links when possible, copies otherwise,
  once per distribution, best effort: any failure just leaves the
  cold compile to happen). Entries are content-addressed by action
  id — tool identity, flags and source contents — so a seeded entry
  only hits for the exact compilation that produced it; a different
  target, `GKFLAGS`, cgo or `-fast` tier simply misses and compiles.
  A cross-built distribution carries no seed: its tools cannot run
  on the packaging host and their identities differ from the host
  tools, so no entry would ever hit on the target.
- `gecko cache info` reports the size of each cache area (build,
  direct toolchain, maintainer bootstrap, and the shipped seed with
  whether this machine has been seeded); `gecko cache clean` empties
  the build and direct caches and reports what it freed, refusing
  unsafe targets (relative paths, the root or home directory,
  symlinks, a distribution seed tree). Package modules belong to
  `gpm` and are never touched, and entries unused for five days are
  trimmed automatically — there is deliberately no prune command or
  size limit to manage. After a clean, the next build recompiles
  what it needs and reseeds from the distribution.
- `gecko build -strip` strips symbol and DWARF data from the shipped
  binary (linker `-s -w`, about a third smaller; a `-ldflags` in
  `GKFLAGS` is merged, not overridden). It is opt-in only, never the
  default and rejected by `gecko run`: panic traces and debuggers
  read exactly what stripping removes.

## Bootstrap and packaging (`make dist`)

Go is used only here, on the release builder's machine, against a pinned
reference tree (`go1.28rc1`, the Go 1.28 release candidate; the exact pin lives in
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`). There is no patch script:
the stage0 frontend, loader and driver are a real source tree in
`src/gecko/compiler/overlay/`, mirroring GOROOT paths, copied over the
pinned tree at packaging time; the overlay refuses any other version.
The production frontend is the migrated syntax package
(`src/cmd/compile/internal/syntax/*.gk`, written in Gecko): packaging
builds a stage0 toolchain from the overlay, uses it to build the
shipped compile tool from the migrated sources, and swaps that in.
The overlay syntax files remain only as the bootstrap frontend a
clean checkout can build with the stock reference compiler, which
cannot read `.gk`; see `src/gecko/compiler/OVERLAY.md`.

```text
pinned reference tree (BOOTSTRAP_GO_VERSION)
        +
src/gecko/compiler/overlay/  (stage0 frontend + loader/driver)
        |
        v
apply overlay -> build stage0 compile/driver/link with the stock tree
        |
        v
stage0 driver builds the production compile tool from the migrated
syntax package (src/cmd/compile/internal/syntax/*.gk) and swaps it in
        |
        v
materialize migrated stdlib: .gk packages from
src/gecko/compiler/migrated-std.txt replace stock .go in the goroot
        |
        v
bootstrap driver compiles src/cmd/gecko/gkmain + src/cmd/gpm +
tools/gecko-lsp (.gk directly to bin/gecko, bin/gpm and
bin/gecko-lsp, no lowering step)
        |
        v
dist/gecko  (bin/gecko, bin/gpm, bin/gecko-lsp, libexec/gecko)
self-contained, relocatable, no Go required for users
```

A clean checkout starts with `make bootstrap` (pinned tree from a stable
Go 1.26.0 or newer + git + network; an older bootstrap is refused
before anything is fetched) or, with a previous distribution,
`GKBOOTSTRAP=/path/to/distribution make build`. The build preflight
refuses a non-pinned Go before touching any file and teaches both exits;
the distribution is staged and swapped in only on success.

Rebasing to a new reference version is: diff the overlay files, bump the
pin, then run the gates below (see `src/gecko/compiler/OVERLAY.md`).

Building the tools from a clean checkout needs no separate seed: the
distribution above bootstraps its own CLI and gpm. For day-to-day tool
builds, `make build` compiles the same `.gk` sources with a bootstrap
Gecko — `GKBOOTSTRAP` pointing at a previous distribution, toolchain
root or driver binary, or the checkout's own `dist/gecko` when present.
The reference compiler is only needed to build the bundled toolchain
itself (compile/driver from the pinned tree); it never compiles the
CLI, gpm or user code.

## Standard library migration state

The stdlib shipped in the distribution is Gecko: 332 packages plus
`gecko/test` (333 entries listed in
`src/gecko/compiler/migrated-std.txt`) are written in native Gecko
syntax — practically the whole public standard library plus all of
`internal/*`. Migration continues package by package into the rest of
`cmd/*` (the compile syntax frontend, CLI and gpm are already native), each wave validated by building a public
consumer against a copy of the distribution with no Go on PATH, plus the
gates below. The rest of `src/` is the Go-derived toolchain tree; its
files are `.gk` and the Gecko compiler accepts them as the compatible
subset of the language until they are migrated — not by mass rename.

## Repository layout

Custom Gecko project code lives under `src/`, except `tools/gecko-lsp`,
`examples/`, `bench/` and `diagrams/`:

| Path | What |
| --- | --- |
| `src/cmd/gecko/gkmain` | `gecko` CLI entry point |
| `src/cmd/gecko/internal/gkcli` | build/run/test/fmt/cache/env use cases |
| `src/cmd/gecko/internal/gkfrontend` | lexer/parser/diagnostics/formatter |
| `src/cmd/gecko/internal/gktoolchain` | bundled-toolchain discovery and driver execution |
| `src/cmd/gecko/internal/sourcefs` | build staging |
| `src/cmd/internal/{gkhelp,gkmanifest,gksandbox,gkembed}` | shared by CLI and gpm: help rendering; manifest and lockfile; opt-in Landlock filesystem sandbox; embedded-resource pattern scanning and credential names |
| `src/cmd/gpm` | package manager |
| `src/cmd/compile/internal/syntax` | production compiler frontend, written in Gecko |
| `src/gecko/compiler/overlay` | stage0 bootstrap frontend + loader/driver, mirroring GOROOT paths |
| `src/gecko/compiler/migrated-std.txt` | stdlib packages shipped as native Gecko |
| `src/gecko/scripts` | build, distribution and check scripts |
| `examples` | examples, exercised by `examples/check.sh` |

Note: the rest of `src/cmd/gecko/` is the inherited driver tree, not the
Gecko CLI, and `src/gecko/` likewise mixes inherited packages with the
Gecko project areas named above. The table maps the custom code; it is
not an inventory of the inherited tree. The examples live at the repo
root, in `examples/`.

## Gates

| Gate | What it proves |
| --- | --- |
| `make dist` | self-contained distribution builds |
| `make smoke` | end-to-end user flow (init, add, build, run) |
| `make check-direct` | direct compiler parity, no transpilation fallback |
| `make check-migrated-frontend` | rebuilt migrated frontend vs shipped production compile parity |
| `make bench` | paired Go/Gecko performance against `bench/baseline.json` |
| `make security-check` | security regressions |
| `make lsp-check` | `gecko-lsp` protocol test against `bin/` (diagnostics, hover, definition) |
| `make test-check` | `gecko test` fixtures (pass/fail/throw/filter/timeout) |
| `make std-test` | inherited std `*_test.gk` subset through the distribution |
| `make env-check` | every `GK*` variable against the distribution |
| `examples/check.sh` | every example builds and prints the expected output |
| `make migrate-check` | every migrated package case |
| `make build-cross` | cross-compiled CLI/gpm/lsp binaries |
| `make install` | distribution installed intact under `$PREFIX`/`~/.local` |
| `make dist-archive` | reproducible distribution archive with checksums |

## Bootstrap boundary

Building Gecko from a source checkout (`make build`, `make dist`) may use
the release builder's pinned Go toolchain to materialize the compiler
overlay and assemble the distribution. That is an internal packaging step.
Nothing in the produced distribution requires Go, Python or bash at user
build time.

## Related documents

- [Runtime debug settings (GKDEBUG)](gkdebug.md)
- [Assembly reference](asm.html) (internal/contributor)
