# Repository Boundaries: Gecko Code vs Go Bootstrap Code

The Gecko repository contains two kinds of `.gk` files. Mixing them up is the
most common way to produce invalid code or break the toolchain.

## The short version

| Path | What it really is | Which syntax rules apply |
| --- | --- | --- |
| A user project with `gecko.json` and `.gk` sources | Gecko source | Full Gecko syntax from `syntax.md` |
| `examples/**/*.gk` | Gecko source, run by `gecko run` | Full Gecko syntax |
| `cmd/gecko/**/*.gk`, `cmd/gpm/**/*.gk` | Native Gecko CLI sources, lowered at bootstrap time | Full Gecko syntax |
| `src/**/*.gk` | Go source with mechanically renamed identifiers | Go syntax; exempt from the Gecko frontend |
| `scripts/gkbuild.go`, `scripts/bootstrap/frontend/`, `scripts/bootstrap/syntax/` | Frozen Go bootstrap helpers | Go |
| `test/**` | Go-derived toolchain harness | Go/toolchain rules |

`AGENTS.md` previously described `.gk` as "not a new language". That describes
the repository's Go-derived internals, especially `src/`. It does **not** apply
to user projects or to the CLI sources under `cmd/`, which are parsed by
Gecko's own frontend.

## Why there are two kinds

Gecko is a reskinned fork of the Go toolchain. Most of `src/` is Go source with
mechanically renamed identifiers: `.gk` files, `gkroot`, `cmd/gecko`,
`internal/gk*`, and so on. Those renames are intentional. Do not "fix" them,
"restore" Go names, or rewrite that tree into Gecko syntax.

The compiler and package-manager command sources under `cmd/gecko/` and
`cmd/gpm/` are genuine Gecko source. They use ES-style imports, `export`,
`var`, `null`, parenthesized control headers, and braced `case` clauses.
`scripts/build-gecko.sh` shows the actual flow:

1. Copy `cmd/gecko/**/*.gk` and `cmd/gpm/**/*.gk` into a temporary directory.
2. Build `gkbuild` from `scripts/gkbuild.go` and the frozen frontend seed in
   `scripts/bootstrap/`.
3. Run `gkbuild` over both CLI packages to emit Go sources.
4. Run `gofmt` on the generated Go when available.
5. Build `bin/gecko` and `bin/gpm` with the Go compiler.

The legacy control-header translator was removed after the CLI migration; all
`cmd/` sources go through the native frontend path now.

## What this means in practice

### When the task is a user Gecko project

Touch only:

- `.gk` sources in the project
- `gecko.json`
- `gecko-lock.json` only through `gpm`

Use only:

- `gecko build`, `gecko run`, `gecko fmt`, `gecko env`, `gecko version`
- `gpm init/add/install/update/remove/list/search/show/info/verify/clean/run/...`
- `GK*` environment variables and `-os`/`-arch`

Do not add `go.mod`, `go.sum`, `go.work`, `vendor/`, or `.go` files. Do not run
`go build`, `go run`, `go test`, `go vet`, or `gofmt` for the project. User code
needs the full Gecko rules, including `:` type annotations and braced `case`
clauses.

### When the task is the Gecko toolchain CLI

Read `AGENTS.md` and the surrounding source before editing. In
`cmd/gecko/**/*.gk` and `cmd/gpm/**/*.gk`:

- Apply the full Gecko syntax from `syntax.md`.
- Use ES-style imports (`import x from "y"`), `var`, `null`, `export`, and
  braced `case`/`default` blocks.
- Do not introduce Go-style imports, `:=`, `struct`, or unbraced cases.
- Validate with `gecko fmt <files>`, then `make build` and `make test`.

In `src/**/*.gk`:

- Treat the files as Go source with renamed identifiers.
- Do not rename `gkroot`, `cmd/gecko`, `internal/gk*`, or similar symbols back
  to Go names.
- Do not run the Gecko frontend over them; they are build machinery and are
  exempt.
- Follow the existing repository conventions and the upstream-derived layout.

In `scripts/bootstrap/`:

- Treat `frontend/` and `syntax/` as the frozen bootstrap seed used by
  `gkbuild`.
- Do not copy snippets from them into user projects or examples.

### When the task is the examples suite

`examples/*.gk` are user-facing Gecko programs. They must pass the Gecko
frontend, `gecko fmt`, and `gecko run`. The negative examples
`examples/invalid_*.gk` are expected to fail with specific diagnostics.

Validate with:

```sh
make build
examples/check.sh
```

`examples/check.sh` also runs the full example suite, formatting checks,
cross-build, local-package flow, and diagnostic checks. It is part of
`make test`.

## Repository build commands

```sh
make build          # bin/gecko and bin/gpm v1.0.0
make test           # build + smoke tests (includes examples)
make build-cross    # linux/darwin/windows x amd64/arm64
examples/check.sh   # full example validation
```

Important repository facts:

- There is no root `go.mod` or `go.work`.
- `go test ./...` from the repository root does not work.
- `make build` uses `go` from `PATH`, not a vendored toolchain.
- `bin/`, `pkg/`, `.gecko/`, and `.bootstrap/` are ignored build artifacts.
  Rebuild rather than debugging stale binaries.
- `test/README.md` mentions `bin/gecko test ...`, but the built `gecko` has no
  `test` subcommand. That document is stale; use `make test` and
  `examples/check.sh`.

## Environment boundary

Gecko project commands use `GK*` names. The implementation strips backend
`GO*` variables from project builds and maps the supported `GK*` variables
internally. The mapping table is in `toolchain-cli.md`.

- Use `GKOS`, `GKARCH`, `GKTOOLCHAIN`, `GKFLAGS`, and the other documented
  `GK*` names.
- Do not tell a Gecko user to set `GOOS` or `GOARCH`; use `-os`/`-arch` or the
  `GK*` equivalents.
- `GKROOT` identifies the Gecko source checkout and is not part of the
  forwarding table.
- `gecko env` prints the actual mapping and backend version; run it from a
  project root.

## Boundary checklist

Before editing any `.gk` file, answer:

1. Does the path contain `gecko.json` and user sources, is it under `cmd/`,
   or is it inside this repository's `src/` tree?
2. If user code or `cmd/` CLI code: apply full Gecko syntax; validate with
   `gecko fmt` and `gecko build` (plus `make build` / `make test` for `cmd/`).
3. If `src/` or a `scripts/bootstrap/` Go helper: follow the Go-derived
   repository conventions; validate with `make build` and `make test`.
4. If examples: apply full Gecko syntax and run `examples/check.sh`.
5. Never move code between these contexts without translating it deliberately.
   A toolchain snippet is not a Gecko example, and a Gecko example is not a
   drop-in replacement for `src/` internals.
