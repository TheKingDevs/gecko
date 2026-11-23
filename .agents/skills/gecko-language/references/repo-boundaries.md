# Repository Boundaries: Gecko Code vs Go Bootstrap Code

The Gecko repository contains two very different kinds of `.gk` files. Mixing
them up is the most common way to produce invalid code or break the toolchain.

## The short version

| Path | What it really is | Which syntax rules apply |
| --- | --- | --- |
| A user project with `gecko.json` and `.gk` sources | Gecko source | Full Gecko syntax from `syntax.md` |
| `examples/**/*.gk` | Gecko source, run by `gecko run` | Full Gecko syntax |
| `cmd/gecko/*.gk`, `cmd/gpm/*.gk` | Go source with parenthesized control headers; bootstrap inputs | Go syntax plus the control-header shape accepted by `gksyntax`; `:=` is allowed here |
| `src/**/*.gk` | Go source with mechanically renamed identifiers | Go syntax; exempt from the Gecko frontend |
| `scripts/gksyntax.go` | Go bootstrap tool | Go |
| `test/**` | Go-derived toolchain harness | Go/toolchain rules |

`AGENTS.md` says "`.gk` is not a new language". That describes the repository's
Go-derived internals, especially `src/`. It does **not** mean user projects may
be written in Go syntax. User `.gk` files are parsed by Gecko's own frontend and
must follow the Gecko rules in this skill.

## Why there are two kinds

Gecko is a reskinned fork of the Go toolchain. Most of `src/` is Go source with
mechanically renamed identifiers: `.gk` files, `gkroot`, `cmd/gecko`,
`internal/gk*`, and so on. Those renames are intentional. Do not "fix" them,
"restore" Go names, or rewrite that tree into Gecko syntax.

The compiler's own command sources under `cmd/gecko` and `cmd/gpm` are also Go
source, not user Gecko source. They use Go type syntax, `:=`, and Go standard
library APIs. Their control headers use the Gecko spelling `if (...)`, `for
(...)`, and so on because `scripts/gksyntax.go` translates that shape into plain
Go before the bootstrap compiler runs.

`scripts/build-gecko.sh` shows the actual flow:

1. Copy `cmd/gecko/*.gk` and `cmd/gpm/*.gk` into a temporary directory.
2. Rename them to `.go`.
3. Write a throwaway `go.mod`.
4. Build `gksyntax`, run it over the copied sources, and run `gofmt`.
5. Build `bin/gecko` and `bin/gpm` with the Go compiler.

The translator accepts the legacy `:=` spelling in this bootstrap context only.
Gecko projects do not get that exception.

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
`go build`, `go run`, `go test`, `go vet`, or `gofmt` for the project. Do not
apply the parenthesized-control-header exception from `cmd/` to user code; user
code needs the full Gecko rules, including `:` type annotations and braced
`case` clauses.

### When the task is the Gecko toolchain itself

Read `AGENTS.md` and the surrounding source before editing. In
`cmd/gecko/*.gk` and `cmd/gpm/*.gk`:

- Keep Go type syntax and Go APIs.
- `:=` is allowed.
- Keep the existing parenthesized control headers; `gksyntax` expects them.
- Do not convert the file to user-style Gecko syntax (no `:` type annotations,
  no `export`, no `class`/`interface` rewriting).
- Do not copy these files into examples or user projects.

In `src/**/*.gk`:

- Treat the files as Go source with renamed identifiers.
- Do not rename `gkroot`, `cmd/gecko`, `internal/gk*`, or similar symbols back
  to Go names.
- Do not run the Gecko frontend over them; they are build machinery and are
  exempt.
- Follow the existing repository conventions and the upstream-derived layout.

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

1. Does the path contain `gecko.json` and user sources, or is it inside this
   repository's `src/`, `cmd/gecko`, or `cmd/gpm`?
2. If user code: apply full Gecko syntax, validate with `gecko fmt` and
   `gecko build`.
3. If toolchain code: apply Go syntax and repository conventions, validate with
   `make build` and `make test`.
4. If examples: apply full Gecko syntax and run `examples/check.sh`.
5. Never move code between these contexts without translating it deliberately.
   A toolchain snippet is not a Gecko example, and a Gecko example is not a
   drop-in replacement for toolchain source.
