# Gecko Language Skill

A complete, project-local agent skill for writing **Gecko** code correctly and
for keeping Gecko project and CLI code distinct from the repository's Go-derived
`src/` machinery.

The skill is built from the actual Gecko repository at version `1.0.0`: the
language docs, `examples/check.sh`, the CLI sources, and end-to-end builds with
`bin/gecko` and `bin/gpm`. It does not invent syntax or commands.

`SKILL.md` v1.7.0 (2027-01-02) opens with a **hard gate** for Go → Gecko transcription: never
copy a `.go` file to `.gk`, rewrite line by line with the included table, and
run `gecko fmt` after every file. It also records Go-looking constructs that
are genuinely valid Gecko (`[]T{}`, `map[K]V{}`, `&T{}`, `go`, `defer`, channels,
`const`/`iota`) and the ES-module-style imports that replace rejected Go-style
forms, so agents neither copy forbidden syntax nor "fix" valid syntax.

## What it covers

- Mandatory Gecko syntax: parenthesized control headers, `:` type annotations,
  lowercase primitive types (`bool` only; `boolean` and uppercase aliases
  are errors), `var`
  instead of `:=`, braced `case`/`default` blocks, and no `struct`.
- ES-module-style imports only, with grouped/plain/aliased Go-style imports
  rejected, and PascalCase `interface`/`class`/`extends` names.
- The full language surface: declarations, control flow, functions and arrows,
  classes, enums, interfaces, generics, collections, shorthand literals,
  concurrency,
  exceptions, template strings, imports, visibility, builtins, and formatting.
- The `"type": "common" | "typed"` manifest switch: default inference versus
  strict explicit typing in build/run paths, with `gecko fmt` staying unchanged.
- Classes with `new`, parameter properties, inheritance, and interface data
  shapes; generics, collections, concurrency, and errors.
- Template strings with `${...}`, `try`/`catch`/`finally`/`throw`, braced arrow
  functions, and ES-style imports.
- Visibility by name (PascalCase exports as written; lowercase needs
  `export` and is seen capitalized), including construction with
  `new lib.ClassName(...)` or the generated `New<ClassName>` helper.
- Opt-in filesystem confinement: `gecko test -sandbox` and
  `gpm run -sandbox` (repeatable `-sandbox-allow dir`), Landlock on
  Linux, network not restricted; build/driver unconfined by default.
- `gecko build/run/test/fmt/cache/env/version`, the dev-only `-fast` tier in
  run/test, `GK*` variables, toolchain discovery without `GECKO_HOME`,
  and the full `gpm` command surface (`gpm init` asks name, description
  and entry; `@latest` resolves to the concrete version recorded).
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
.agents/skills/gecko-language/   (relative to the repository root)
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
5. Runs plain `gecko build` (whole main package and package graph,
   multi-package included), or with `GECKO_BUILD_TARGET=.`.

It never invokes `go`, `gofmt`, or any Go project command.

## Evaluate an agent

`evals/evals.json` contains 27 scenarios with traps and assertions. They cover:

- creating a project without Go files
- Gecko type annotations
- range loops without `:=`
- braced switch cases
- classes with `new` and parameter properties
- cross-package class exports and construction (`new lib.Class` / `New<Class>`)
- multi-file packages
- `gecko fmt` vs `gofmt`
- fixing a parser diagnostic
- the `src/` bootstrap boundary (overlay stage0, production frontend
  migrated) and the native `src/cmd/` CLI sources
- Go interfaces vs Gecko interfaces
- custom error types (`Error` satisfies `error` as written, no export)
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
- `gecko.local/<name>/` imports, `gecko build .`, and flag ordering
- multi-value if-init and exported `PascalCase` fields
- embedding an asset with the typed `include` const instead of
  `//go:embed` / `import _ "embed"`

Run the scenarios against an agent and score the assertions. A passing agent
should never add Go build files, run Go tooling, or emit Go syntax in `.gk`
files.

## Verified version and provenance

- Gecko: `v1.0.0`, built with `make build` from this repository.
- `gpm`: `v1.0.0`.
- Language rules: `doc/gecko-syntax.md`, `doc/next/2-language.md`, and the
  `examples/` suite.
- Toolchain behavior: `src/cmd/gecko/gkmain/main.gk`,
  `src/cmd/gpm/main.gk`, `src/gecko/scripts/build-dist.sh`, and the
  `Makefile`.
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
   `src/cmd/` CLI/gpm sources are native Gecko, the production frontend
   is migrated, and the overlay is bootstrap stage0 only.
5. Update `evals/evals.json` when a new trap or command is added.
6. Promote the same change to the global copy
   (`~/workspace/custom-skills/gecko_language/`) so the two never drift;
   the global copy only adds its location note and `skill.yaml`.
7. Copyright follows origin (see `NOTICE`): Gecko-created files carry
   only the 2026 Gecko line, migrated/Go-derived files carry the 2026
   Gecko line **and** the original Go line, examples carry no
   per-file header.

This skill is not part of the Gecko compiler and does not change its behavior.
