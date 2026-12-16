# The Gecko Programming Language

Gecko is an open source, cross-platform programming language built to be as fast
as Go and as easy to learn as TypeScript and Python.

![Gecko image](https://github.com/TheKingDevs/gecko/raw/master/doc/gecko/fiveyears.jpg)
*Gecko image by [Renee French][rf], licensed under [Creative Commons 4.0 Attribution license][cc4-by].*

## Identity

| Field | Value |
| --- | --- |
| Project | `gecko` |
| Organization | TheKingDevs |
| Author | alisson farias |
| Canonical repository | https://github.com/TheKingDevs/gecko |
| Upstream | https://github.com/golang/go |

Gecko is derived from the upstream Go project. All upstream credits remain with
The Go Authors and Google LLC. Project configuration lives in
[`gecko.json`](gecko.json), which is always required. The
[`gecko-lock.json`](gecko-lock.json) file is optional and is created by `gpm`
only after packages are installed. Registry, cache and lockfile locations are
internal to Gecko and cannot be configured by a project. Command-line and build
variables use the `GK` prefix (`GKOS`, `GKARCH`, `GKROOT`, `GKPATH`, `GKPROXY`,
and so on).

The standard library is already Gecko: 278 packages (practically the whole
public std and all of `internal/*`) are written in native Gecko syntax and
shipped in the distribution — see
[`doc/gecko-toolchain.md`](doc/gecko-toolchain.md). Until Gecko has its own
registry, packages are resolved from the public Go module proxy, and Go
dependencies keep their `.go` sources, compiled next to `.gk` sources. This is
an implementation detail: `gecko.json` and the `gpm` commands stay the same
when Gecko's own registry arrives.

Unless otherwise noted, the Gecko source files are distributed under the
BSD-style license found in the LICENSE file. See PATENTS for the upstream
patent grant.

### Download and Install

#### Binary Distributions

Official binary distributions are published at
https://github.com/TheKingDevs/gecko/releases.

#### Install From Source

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko
make dist
```

`make dist` produces the self-contained distribution in `dist/gecko`
(`bin/gecko`, `bin/gpm`, and `libexec/gecko/goroot` with driver, compiler,
linker and standard library), both at version **1.0.0**. End users do **not**
need Go installed: builds compile `.gk` directly to a native executable with
the bundled Gecko compiler, with no intermediate Go and no fallback. Go is
used only in the internal bootstrap/packaging step (reference tree pinned in
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) and as a module source.
`make build` produces only `bin/gecko` and `bin/gpm` for development and
requires Go on PATH.

```text
.gk sources + gecko.json/gecko-lock.json
        |
        v
bin/gecko  --(staging: .gk unchanged, go.mod/go.sum from lockfile)-->
        |
        v
bundled driver (libexec/gecko/goroot/bin/driver)
        |
        +--> native Gecko stdlib (278 shipped packages)
        +--> Go dependencies (.go) next to .gk sources
        |
        v
patched Gecko compiler + linker
        |
        v
native executable
```

### Quick Start

```sh
mkdir hello && cd hello
gpm init
cat > main.gk <<'EOF'
package main

func main() {
	var name = "gecko"
	println(`hello, ${name}`)
}
EOF
gecko run
gecko build -o hello
```

### Project Manifest

`gecko.json` is the only user-facing configuration file. A fresh project
contains only:

```json
{
  "name": "hello",
  "version": "1.0.0",
  "description": "",
  "main": "main.gk",
  "scripts": {
    "test": "echo \"Error: no test specified\" && exit 1"
  }
}
```

`gpm init` asks for the fields above in an npm-style questionnaire with Gecko's
own prompts; `gpm init -y` accepts the defaults without interaction.

`main` is the default input for `gecko build` and `gecko run` when no path is
given. `outDir` is optional and is not written by `gpm init`; when you add it,
`gecko build` writes the binary into that directory instead of `bin/`. Relative
paths are resolved from the directory containing `gecko.json`, and an explicit
`-o` still takes precedence. `gecko version` and `gpm version` work without a
`gecko.json`. Scripts are executed by `gpm`, not by the compiler: use
`gpm run <name>` for any script, or the shorthands `gpm start`, `gpm dev` and
`gpm build` for the conventional names. `dependencies` and `devDependencies`
are the source of truth for `gpm`, but they are omitted until the first package
is installed. A regular install adds `dependencies`; `-D` / `--save-dev` adds
`devDependencies` instead. Registry, package cache and lockfile settings are
deliberately absent: Gecko owns those defaults internally so that projects
cannot conflict with one another. Extra keys are ignored.

`gecko build` discovers all `.gk` files from the given paths, always reads
`gecko.json`, applies `gecko-lock.json` dependencies (including dev dependencies)
when the lockfile exists, and writes a native binary (by default into `bin/`).
`gecko run` builds and executes the single `main` package. There is no
`gecko init` and no `gecko script`: project setup and script execution belong
to `gpm`.

### Package Management with gpm

`gpm` (Gecko Package Manager) is a standalone, version 1.0.0 tool that resolves
and installs dependencies independently of the compiler. `gpm init` creates only
`gecko.json`; `gecko-lock.json` appears after the first package installation.
`gpm add` and `gpm update` write both the manifest and the lockfile. The compiler
only reads the lockfile, so packages can be managed without invoking
`gecko build`.

`gpm add` is for changing what the project depends on: it requires a spec,
resolves it, and records it in `gecko.json` and `gecko-lock.json`. `gpm install`
with no arguments is for restoring what the project already depends on: it
reads the existing declarations and lockfile and downloads their sources again
(useful after cloning a project or after `gpm clean`). `gpm install <spec>` is a
convenience form that behaves like `gpm add` for the spec you pass.

Registry packages are copied into the internal cache (`.gecko/packages` in the
project, `~/.gecko/packages` with `-g`) so the installed files are visible
locally. The lockfile keeps the registry checksums, which the compiler uses
when building.

```sh
gpm init                                  # create gecko.json
gpm add example.com/greet=../local-greet  # add a local package (writes the lockfile)
gpm add example.com/lib                   # add the latest version
gpm add example.com/lib@v1.2.3             # add a specific version
gpm add example.com/lib@latest             # add the latest version explicitly
gpm add -D example.com/test@v1.0.0         # add to devDependencies
gpm install                               # install every declared package
gpm i                                     # alias for install
gpm install example.com/lib               # install a package, adding it if needed
gpm install example.com/lib@v1.2.3         # add or switch to a specific version
gpm install example.com/lib@latest         # add or switch to the latest version
gpm list                                  # show declared and locked packages
gpm run <script>                          # run a script from gecko.json
gpm start                                 # run the "start" script
gpm dev                                   # run the "dev" script
gpm build                                 # run the "build" script
gpm search greet                          # search the full package registry
gpm search --limit 50 --json greet        # machine-readable results
gpm show example.com/greet                # show a locked/cached package
gpm info example.com/lib@v1.2.3            # show registry metadata
gpm verify                                # verify checksums and show vulnerability report card
gpm audit                                 # audit and fix known vulnerabilities (OSV)
gpm update example.com/lib                # move a package to its latest version
gpm remove example.com/greet              # drop a dependency
gpm clean                                 # clear the internal package cache
```

By default, packages are installed into the project and recorded in
`gecko.json`/`gecko-lock.json`. Add `-g` or `--global` to `add`, `install` (`i`),
`remove`, `list`, `show`, `verify`, `audit` or `clean` to work with user-wide
packages instead:

```sh
gpm add -g example.com/tool                # install for the current user
gpm install -g                             # reinstall all user-wide packages
gpm list -g                                # list user-wide packages
gpm show -g example.com/tool               # inspect a user-wide package
gpm verify -g                              # verify checksums and vulnerabilities for user-wide packages
gpm audit -g                               # audit and fix vulnerabilities for user-wide packages
gpm remove -g example.com/tool             # remove a user-wide package
gpm clean -g                               # clear the user-wide package cache
```

Global packages live in the user's own Gecko directory with a separate
`global-lock.json`; they never modify the project manifest or lockfile. Global
and dev flags cannot be combined. As with every other `gpm` command, a
`gecko.json` must still be reachable from the working directory.

`dependencies` and `devDependencies` are written only when a package is added;
`devDependencies` requires `-D` or `--dev`/`--save-dev`. The same flags work
with `gpm remove`, `gpm add` and `gpm install`, which also moves a package
between the two sections. The sections are removed again when their last
package is removed.

`gpm search` queries the full public Go package registry through pkg.go.dev's
JSON API, with results ordered by relevance. Use `--limit` (up to 100) and
`--json` for scripts; `find`, `s` and `se` are aliases. `gpm info` uses the Go
module proxy and checksum database as Gecko's backing registry. When those
services are unreachable, `gpm search` falls back to the module index and then
to declared, locked and cached packages, `gpm info` falls back to locked
metadata, and `gpm show` still works from the lockfile and local cache. The
registry endpoints, cache directory (`.gecko/packages`) and lockfile name
(`gecko-lock.json`) are fixed by Gecko and cannot be overridden by a project.

### Verification and auditing

`gpm verify` verifies cached/locked package checksums and shows the known-vulnerability report card (OSV). `gpm audit` audits and automatically applies fixes when a patched version is available, updating the manifest/lockfile.

```sh
gpm verify                  # checksums + vulnerability report card
gpm verify <module>         # checksums + audit for specific package(s)
gpm verify -g               # checksums + audit for user-wide packages

gpm audit                   # audit and fix project vulnerabilities
gpm audit <module>          # audit/fix specific package(s)
gpm audit -g                # audit/fix user-wide packages
```

Recommended flow:

1. Run `gpm verify` to see checksums and the vulnerability/failure card.
2. Run `gpm audit` to apply available fixes automatically.
3. If `gpm audit` reports vulnerabilities with no fix, assess impact, replace/remove (`gpm remove <module>`), or mitigate and track the advisory.
4. Re-run `gpm verify`.

### Cross-Platform Builds

`make build-cross` compiles the Gecko CLI for Linux, macOS, and Windows on both
amd64 and arm64. The same variables work for any Gecko project:

```sh
GKOS=linux GKARCH=arm64 gecko build -o app-linux-arm64 ./cmd/app
gecko build -os windows -arch amd64 -o app.exe ./cmd/app
```

Gecko environment variables use the `GK` prefix (`GKOS`, `GKARCH`, `GKPATH`,
`GKPROXY`, `GKSUMDB`, `GKTOOLCHAIN`, and so on). 38 variables are mapped into the bundled driver's environment, plus
`GKROOT`/`GKVERSION`/`GECKO_HOME`; source files and public APIs use only the
`GK*` names. `GKROOT` locates the bundled toolchain (a root holding
`bin/driver`, or a distribution layout) and takes precedence over
`GECKO_HOME`. Run `gecko env` to inspect the mapping; `make env-check` tests
all of them against the distribution.

### Contributing

Gecko is the work of many contributors. We appreciate your help!

Read the contribution guidelines in [CONTRIBUTING.md](CONTRIBUTING.md) before
opening an issue or sending a patch. Bug reports and proposals are tracked at
https://github.com/TheKingDevs/gecko/issues and questions are welcome at
https://github.com/TheKingDevs/gecko/discussions.

[rf]: https://reneefrench.blogspot.com/
[cc4-by]: https://creativecommons.org/licenses/by/4.0/
