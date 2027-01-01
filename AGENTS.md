# AGENTS.md

## Direction and decision principles

- Gecko is its own backend language: easy, fast and multiplatform. It was
  born from the Go compiler, but it is leaving the Go ecosystem toward
  global independence, not only in syntax. Go compatibility (modules,
  bootstrap) is a bridge with an exit, not the destination: never let a Go
  habit silently become a Gecko design decision.
- Every decision starts from a critical senior analysis of the facts end
  to end: no redundancy, no duplicated mechanism, nothing that does not
  make sense for the language. When two mechanisms do the same job, one
  goes. When a name lies about what it does, the name or the mechanism
  changes.
- Audit/report files are temporary: they live in the chat, never in the
  repository or the remote.

## Architecture (current direction)

- Gecko is a language and toolchain. User code is `.gk`; `gecko build`
  compiles `.gk` sources **directly to a native executable** with the bundled
  Gecko compiler. There is no intermediate Go source in a user build and no
  bridge fallback.
- End users do **not** need Go installed. `make dist` produces the
  self-contained distribution in `dist/gecko` (`bin/gecko`, `bin/gpm`,
  `bin/gecko-lsp` for editor diagnostics, hover, go-to-definition and semantic-token highlighting, and
  `libexec/gecko` with the patched compiler/driver and stdlib).
  Only the internal bootstrap/packaging step may use Go.
- Go module compatibility is a feature: dependencies resolved by `gpm` keep
  their `.go` sources and are compiled by the bundled driver alongside `.gk`
  sources. The module proxy/checksum DB are the package source until Gecko
  has its own registry.
- Custom Gecko project code lives under `src/`, except `tools/gecko-lsp`,
  `examples/`, `bench/` and `diagrams/`:
  - CLI: `src/cmd/gecko/gkmain` + `src/cmd/gecko/internal/{gkcli,gkfrontend,gktoolchain,sourcefs}`
  - Shared by CLI and gpm: `src/cmd/internal/{gkhelp,gkmanifest,gksandbox,gkembed}` (help rendering; manifest and lockfile; opt-in Landlock filesystem sandbox; embedded-resource pattern scanning and credential names, mirrored in Go under the compiler overlay for the driver)
  - Package manager: `src/cmd/gpm`
  - Build/packaging scripts: `src/gecko/scripts`
  - Compiler source: the production frontend is the migrated syntax
    package `src/cmd/compile/internal/syntax/*.gk`; packaging builds it
    with a stage0 toolchain from `src/gecko/compiler/overlay/` (real
    files mirroring GOROOT paths: stage0 syntax, loader/driver, shared
    alias package, copied over the pinned bootstrap tree)
- The stdlib (332 packages plus `gecko/test`) and the production syntax
  frontend are native Gecko. The remaining `cmd/*` tree is Go-derived
  with mechanically renamed identifiers (`.gk` files, `gkroot`,
  `internal/gk*`); migrate it incrementally, with tests, instead of
  mass-renaming. Do not "fix" renames blindly.
- The frontend in `gkfrontend` is for diagnostics/formatting/validation. It
  must not become a transpilation step in `gecko build` again.
- There is no root `go.mod` or `go.work`; `go test ./...` from the repo root
  does not work.

## Build and test

- `make build` → `bin/gecko` + `bin/gpm` + `bin/gecko-lsp`, compiled
  from `.gk` by a bootstrap Gecko: `GKBOOTSTRAP` (distribution dir, toolchain root or
  driver binary), else `dist/gecko` in the checkout, else the
  distribution is built first. No Go is used in this step. For user
  builds, `bin/gecko` discovers the toolchain automatically (layout
  relative to the binary, Termux `$PREFIX`, `~/.local`, `~/.gecko`,
  `/usr/local`, `/opt/gecko`, the checkout's `dist/gecko`); it never
  uses a Go from PATH and needs no `GECKO_HOME` for a standard install.
  See `doc/gecko-toolchain.md`.
- `make dist` → self-contained distribution in `dist/gecko`. Verify it with
  a PATH that has no `go` before claiming users do not need Go.
- `make test` = `build` + `smoke`. `make security-check` runs the security
  regressions. `examples/check.sh` runs every example and compares output.
- `bin/`, `dist/`, `pkg/`, `.gecko/` and `.bootstrap/` are gitignored
  artifacts — rebuild instead of debugging stale binaries.
- The inherited `src/*.bash`/`src/*.bat` toolchain harness is gone: it
  required the removed `cmd/dist`. The real gates are the Makefile targets
  and `src/gecko/scripts/*-check.sh`.

## Toolchain and env

- Gecko env vars are `GK*`: 35 form the surface, 33 mapped into the
  driver environment (`GKPROXY`/`GKSUMDB` are gpm's alone and never
  reach the driver; see `doc/gecko-toolchain.md`). `gecko env` prints
  the installation root (`GKROOT`), `GKVERSION` and the GK* variables
  in effect. `GKROOT`/`GECKO_HOME` only override toolchain discovery;
  neither is needed for a standard install.
- The driver runs with `GOTOOLCHAIN=local`, `GOENV=off`, `GOWORK=off`,
  `GO111MODULE=on`, `GOPROXY=off`, `GOSUMDB=off` and `CGO_ENABLED=0`
  by default: no toolchain downloads, no user Go config leaking in,
  no dependency fetching at build time (the graph is the installed
  lockfile, `-mod=readonly` always), no C compiler required unless a
  module opts into cgo.

## Manifests and packages

- Project `gpm` commands require `gecko.json`; `search`, `info`,
  `version`, `help` and `--global` commands work without one.
  `dependencies`/`devDependencies` are written by `gpm`, not by hand
  (`-D` → dev).
- Scripts run via `gpm run|start|dev|build`, never `gecko`.
- `gecko build` reads `gecko.json` and applies `gecko-lock.json` when
  present. `gpm add`/`install` accept `module`, `module@version`,
  `module@latest`.
- Optional `"source": { "root": "src" }` makes the source root the module
  root with short local imports; manifest `alias` maps short names to
  project directories.
- Registry endpoints, cache and lockfile locations are internal — don't add
  config knobs for them.

## Repo conventions that bite

- Pull requests go through GitHub against `master`. Release notes for
  user-visible changes go in `doc/next/**` files.
- `src/simd/AGENTS.md` governs generated SIMD files: check
  `head -1 | grep 'Code generated'` before reading generated files.

## Language rules that bite

Current surface, detailed in `doc/gecko-syntax.md` and
`doc/gecko-testing.md`: `bool` is the only truth type (`boolean` is a
compile error); loops have no compatibility spellings (pair is
`for (k, v of xs)`, infinite is `for (true)`); `enum` is nominal with
exhaustive switch; export prefers a block at the end of the file or
declaring exported; raw escapes live in double quotes and backtick is
always a template; `-fast` is a dev-only tier for `run`/`test` and
`build` rejects it; `gpm init` asks name/description/entry and derives
scripts; `@latest` resolves to the concrete version written into the
manifest.

## Branches and commits

Semantic branches keep the repo organized: a minimal set of permanent
branches, one per kind of work, and **no branch ever uses a suffix**
(never `branch/something`).

- `fix` — corrections only; `feat` — new features only; `styles` — style
  and detail changes only; `docs` — documentation and comments only;
  `refactor` — refactoring code/features.
- `test` — prototyping features before implementation only, kept apart
  from real work; when committing for real, the work moves to its final
  branch (`feat`, `fix`, ...).
- `build` or `release` — one of these names (still to be decided) will be
  the branch that produces the final `gecko`, `gpm`, `fmt` and `lsp`
  executables for distribution (`gecko`, `gpm`, `gecko-lsp`; `fmt` is a
  subcommand, not a binary). Do not pick the name unilaterally.
- Other semantic branches only when and if necessary, also without suffix.
- `master` is the final branch: everything from the other branches merges
  into it.
- Commits are semantic in the same type as their branch:
  `fix: details`, `fix(ref): details`, `feat: details`, and so on.

Full rule: `.agents/workrules/regras-gerais.md` section 6.

## Comments and GkDoc

- Short comment that fits on one line: `//` (inline when that reads
  better). Long comment or documentation: a `/** ... */` block with the
  `*` aligned and the closing ` */` on its own line.
- GkDoc is that block before a declaration, only where documentation is
  actually needed (public/exported API, didactic examples): summary line,
  `@param { type } name - description` per parameter and
  `@returns { type } - description` when it returns a value. Do not add
  GkDoc to every declaration or restate the obvious.
- Comments are always in English, and this rule covers the whole repo,
  including the inherited std/toolchain/vendor trees. The only exceptions
  are directives (`//go:...`, `//line`, build tags), license headers,
  generated files (`DO NOT EDIT`) and testdata/fixtures, which keep their
  own forms. Changing comment form never changes code or behavior.
