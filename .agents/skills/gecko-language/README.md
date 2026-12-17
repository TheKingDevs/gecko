# Gecko Language Skill

A complete, project-local agent skill for writing **Gecko** code correctly and
for keeping Gecko project and CLI code distinct from the repository's Go-derived
`src/` machinery.

The skill is built from the actual Gecko repository at version `1.0.0`: the
language docs, `examples/check.sh`, the CLI sources, and end-to-end builds with
`bin/gecko` and `bin/gpm`. It does not invent syntax or commands.

`SKILL.md` v1.3.0 opens with a **hard gate** for Go → Gecko transcription: never
copy a `.go` file to `.gk`, rewrite line by line with the included table, and
run `gecko fmt` after every file. It also records Go-looking constructs that
are genuinely valid Gecko (`[]T{}`, `map[K]V{}`, `&T{}`, `go`, `defer`, channels,
`const`/`iota`) and the ES-module-style imports that replace rejected Go-style
forms, so agents neither copy forbidden syntax nor "fix" valid syntax.

## What it covers

- Mandatory Gecko syntax: parenthesized control headers, `:` type annotations,
  lowercase canonical primitive types (uppercase aliases are legacy), `var`
  instead of `:=`, braced `case`/`default` blocks, and no `struct`.
- ES-module-style imports only, with grouped/plain/aliased Go-style imports
  rejected, and PascalCase `interface`/`class`/`extends` names.
- The full language surface: declarations, control flow, functions and arrows,
  classes, interfaces, generics, collections, shorthand literals, concurrency,
  exceptions, template strings, imports, visibility, builtins, and formatting.
- The `"type": "common" | "typed"` manifest switch: default inference versus
  strict explicit typing in build/run paths, with `gecko fmt` staying unchanged.
- Classes with `new`, parameter properties, inheritance, and interface data
  shapes; generics, collections, concurrency, and errors.
- Template strings with `${...}`, `try`/`catch`/`finally`/`throw`, braced arrow
  functions, and ES-style imports.
- Visibility and cross-package exports, including the generated
  `New<ClassName>` constructor rule.
- `gecko build/run/fmt/env`, `GK*` variables, and the full `gpm` command surface.
- `gecko.json`, `gecko-lock.json`, scripts, local dependencies, and
  cross-compilation.
- The boundary between user `.gk` files and the repository's Go-derived
  `src/**/*.gk` tree; `src/cmd/gecko/**/*.gk` and `src/cmd/gpm/**/*.gk` are
  native Gecko sources compiled directly by the bootstrap Gecko.
- Go-to-Gecko migration tables and exact diagnostics.

## Layout

```text
.agents/skills/gecko-language/
├── SKILL.md
├── README.md
├── references/
│   ├── syntax.md
│   ├── toolchain-cli.md
│   ├── repo-boundaries.md
│   ├── migration-from-go.md
│   └── diagnostics.md
├── assets/
│   ├── main.gk
│   └── gecko.json
├── scripts/
│   └── validate-gecko-project.sh
└── evals/
    └── evals.json
```

## Install

This copy lives in the Gecko repository at:

```text
/home/runner/workspace/gecko/.agents/skills/gecko-language/
```

Keep it there for agents working in this repository. To use it in another
project, copy the whole `gecko-language/` directory into that project's
`.agents/skills/` directory, or into the skills directory used by your agent
harness.

The validation script needs a built `gecko` binary. Either put `bin/gecko` on
`PATH` or set `GECKO_BIN`:

```sh
make build
export GECKO_BIN="$PWD/bin/gecko"
```

## Use

Ask the agent for a Gecko task normally; the skill description triggers on
`.gk`, `gecko.json`, `gecko build/run/fmt`, `gpm`, and Gecko syntax work. You
can also name it explicitly:

```text
Use the gecko-language skill to add a Person class and a main that exercises it.
```

```text
Use the gecko-language skill to review this .gk file. Do not convert it to Go.
```

```text
Use the gecko-language skill to fix this Gecko build error without running gofmt.
```

## Validate the starter project

The assets are a verified, formatted Gecko project:

```sh
tmp="$(mktemp -d)"
cp assets/main.gk assets/gecko.json "$tmp/"
(cd "$tmp" && gecko run)
(cd "$tmp" && gecko build)
```

Expected output:

```text
Ana is 30
hello, Gecko
total: 6
sum ok
```

The build writes `bin/gecko-starter`.

## Validate a project

```sh
GECKO_BIN="$PWD/bin/gecko" \
  scripts/validate-gecko-project.sh /path/to/project
```

The script:

1. Requires `gecko.json`.
2. Rejects `go.mod`, `go.sum`, `go.work`, `vendor/`, and `.go` sources.
3. Greps every `.gk` source for leaked Go-isms (`:=`, `struct`,
   unparenthesized control headers, unbraced `case`/`default`) before parsing.
4. Parses every project `.gk` file with `gecko fmt` (without rewriting).
5. Runs `gecko build` with the manifest default, or with
   `GECKO_BUILD_TARGET=.` for a multi-file package.

It never invokes `go`, `gofmt`, or any Go project command.

## Evaluate an agent

`evals/evals.json` contains 23 scenarios with traps and assertions. They cover:

- creating a project without Go files
- Gecko type annotations
- range loops without `:=`
- braced switch cases
- classes with `new` and parameter properties
- cross-package class exports and the generated constructor
- multi-file packages
- `gecko fmt` vs `gofmt`
- fixing a parser diagnostic
- the `src/` bootstrap boundary and the native `cmd/` CLI sources
- Go interfaces vs Gecko interfaces
- custom error types and the `export Error` rule
- refreshing local dependencies with `gpm`
- template strings instead of `fmt.Sprintf`
- `try`/`catch`/`finally` instead of `panic`/`recover`
- braced arrow functions
- ES-style imports, with grouped/plain/aliased Go-style imports replaced
- PascalCase `interface`/`class` declarations and `extends` parents
- `interface` instead of `struct`, and rejection of Go type syntax
- full Go → Gecko transcription of a project with Go syntax (including imports)
  and `struct`, rewriting imports as ES-style `from` imports
- keeping valid Go-looking Gecko constructs (`[]T{}`, `iota`, channels,
  `defer`) instead of "fixing" them
- one-line annotated `var`/`const` groups that pass `fmt` but fail the build
- `gecko.local/<name>/` imports, `gecko build .`, and flag ordering
- multi-value if-init and exported `PascalCase` fields

Run the scenarios against an agent and score the assertions. A passing agent
should never add Go build files, run Go tooling, or emit Go syntax in `.gk`
files.

## Verified version and provenance

- Gecko: `v1.0.0`, built with `make build` from this repository.
- `gpm`: `1.0.0`.
- Language rules: `doc/gecko-syntax.md`, `doc/next/2-language.md`, and the
  `examples/*.gk` suite.
- Toolchain behavior: `cmd/gecko/main.gk`, `cmd/gpm/main.gk`,
  `src/gecko/scripts/build-gecko.sh`, `src/gecko/scripts/build-dist.sh`,
  and the `Makefile`.
- End-to-end checks: `examples/check.sh` (`examples: ok`), plus temporary
  projects exercising builds, runs, formatting, cross-package exports,
  multi-file packages, local dependencies, and error diagnostics.

## Maintenance

Gecko is evolving, and some documentation in the repository is inherited from
the Go project. When updating this skill:

1. Re-read `doc/gecko-syntax.md` and the `examples/` suite first.
2. Run `make build` and `examples/check.sh`.
3. Re-verify any command or diagnostic you change.
4. Keep user-facing `.gk` rules separate from the Go-derived `src/` tree;
   `cmd/` sources are native Gecko too.
5. Update `evals/evals.json` when a new trap or command is added.

This skill is not part of the Gecko compiler and does not change its behavior.
