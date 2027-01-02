# Gecko Toolchain and CLI Reference

Verified against `gecko v1.0.0` and `gpm v1.0.0` built from this repository.
Run project commands from the directory that contains `gecko.json` unless a
section says otherwise.

## Installing the tools

From the Gecko repository:

```sh
make bootstrap      # once: pinned reference tree (stable Go + git + network)
export PATH="$PWD/.bootstrap/go-tip/bin:$PATH"
make dist           # self-contained distribution in dist/gecko
make install        # installs bin/ + libexec/ intact ($PREFIX or ~/.local)
```

A stable Go alone cannot build the distribution; the preflight says so
before touching any file. With a previous Gecko distribution,
`GKBOOTSTRAP=/path/to/distribution make build` skips the bootstrap.
Installed `gecko`/`gpm` find their toolchain automatically in standard
install locations (relative to the executable, Termux `$PREFIX`,
`~/.local`, `~/.gecko`, `/usr/local`, `/opt/gecko`, and a checkout's
`dist/gecko`); no `GECKO_HOME` is needed, and end users need no Go at all.

```sh
gecko version       # gecko v1.0.0 (linux/amd64)
gpm version         # gpm v1.0.0 (linux/amd64)
```

`gecko version`, `gpm version`, `gpm help`, `gpm search` and
`gpm info` work without a manifest, as do global (`-g`/`--global`)
commands, which operate on the user-wide package store instead of
the current project. Ordinary project commands require a reachable
`gecko.json`.

## Create a project

```sh
mkdir hello
cd hello
gpm init            # asks only name, description and entry
gpm init -y         # accept defaults, no interaction
```

`gpm init` creates `gecko.json` plus the entry point when it does not exist
yet (never overwriting either); no lockfile. Flags: `-y`/`--yes`,
`--name`, `--description`, `--entry`, and an optional target directory:
`gpm init -y myproject`. Scripts are derived from the entry point.

Minimal manifest:

```json
{
  "name": "hello",
  "version": "1.0.0",
  "description": "",
  "main": "main.gk",
  "type": "common",
  "scripts": {
    "build": "gecko build",
    "dev": "gecko run -fast main.gk",
    "start": "gecko run main.gk",
    "test": "gecko test"
  }
}
```

Fields:

| Field | Meaning |
| --- | --- |
| `name` | Project name; used for the default binary name |
| `version` | Project version string |
| `description` | Free-form description |
| `main` | Default source path for `gecko build`/`gecko run` when no path is given |
| `type` | `"common"` (default when missing) allows inference; `"typed"` requires explicit types in build/run paths |
| `outDir` | Optional output directory for `gecko build`; relative paths resolve from the manifest directory |
| `source` | Optional object with a relative `root`; when present, it becomes the generated module root and local imports use the sanitized project name (`pgk/models` → `src/models`) |
| `alias` | Optional map of import-prefix keys to fallback directory lists; `$root` expands to `source.root` (or the manifest directory), the first existing target wins, and aliases take precedence over standard-library and dependency names |
| `scripts` | Named shell commands executed by `gpm run` |
| `dependencies` | Written by `gpm` when a regular package is added |
| `devDependencies` | Written by `gpm -D` when a dev package is added |

A fresh manifest omits `dependencies` and `devDependencies` until the first
package is installed. Unknown keys are rejected: the manifest is validated strictly. `outDir` is not written by
`gpm init`; add it by hand when needed.

`gpm init` writes `"type": "common"`. When the field is absent, tools also treat
the project as `"common"`. Use `"typed"` to reject inferred `var`/`const`
declarations, untyped arrow/constructor/method parameters, and omitted results
on value-returning methods during `gecko build`/`run`. Other values are rejected
by both `gecko` and `gpm`. `gecko fmt` is mode-independent and never expands
shorthand literals.

`gecko-lock.json` is created by `gpm` after the first package install. The
compiler reads it; do not hand-edit it. It records locked dependency versions,
checksums, and local paths.

## `gecko` commands

```text
gecko build      Compile .gk sources into a native binary (package main required).
gecko run        Build and run the main package.
gecko test       Run the project tests (*.test.gk).
gecko fmt        Format .gk sources with the Gecko frontend.
gecko cache      Show or clean the build cache.
gecko env        Show the Gecko build environment.
gecko version    Show the Gecko version.
gecko help       Show this message.
```

There is no `gecko init` or `gecko script`. Project setup and script
execution belong to `gpm`.

### `gecko build`

```sh
gecko build [options] [paths...]
```

Options:

| Option | Effect |
| --- | --- |
| `-o out` | Output path; overrides `outDir` and the default |
| `-os OS` | Target operating system |
| `-arch ARCH` | Target architecture |
| `-module path` | Module path for the generated build |
| `-strip` | Strip symbol/DWARF data (about a third smaller); opt-in only, panic traces lose symbol names |
| `-json` | Diagnostics as JSON lines on stderr (one object per diagnostic, `schemaVersion` 1) instead of text; see `diagnostics.md` |

Behavior:

- `gecko build` requires a main package (`package main` with
  `func main`). A library package is refused: the build compiles it to
  surface real errors, then fails with exit code 1 (`no main package
  found ... writes nothing for library packages`) and writes no
  artifact. Import the library from a program instead.
- With no paths, uses the `main` entry from `gecko.json` (default `main.gk`),
  unless `source.root` is set, in which case the whole source root is discovered.
- The default build is the whole main package: every `.gk` file beside
  the manifest `main` is included and the whole package graph
  resolves, multi-package projects included, so a package split across
  files builds with a plain `gecko build`. An explicit file argument
  builds that one file only; `gecko build .` builds the whole tree.
- Discovers `.gk` files from the given paths, always reads `gecko.json`, and
  applies `gecko-lock.json` dependencies when present (including dev
  dependencies).
- Default output is `bin/<project-name>` beside the manifest
  (`gecko.json`), not relative to the working directory; `outDir`
  redirects it; `-o` takes precedence over both.
- More than one `main` package is an error:
  `found N main packages; build one explicit path at a time`.
- No sources is an error: `no .gk files found`.

### `gecko run`

```sh
gecko run [options] [path] [-- program-args...]
```

`gecko run` accepts `-os`, `-arch`, `-module`, `-o` (also keep the binary),
`-json` (diagnostics as JSON lines; everything after `--` belongs to
the program) and `-fast` (dev-only fast tier: most of the stdlib compiles without
inlining while user code, the runtime and hot packages stay optimized;
same semantics and unwinding). `gecko build` rejects `-fast`, and
`gecko run` rejects `-strip` (the shipped binary is `gecko build
-strip`; a run keeps symbols for panic traces). `gecko run` requires exactly one `main`
package:

```text
gecko run requires exactly one main package, found N
```

With no path it uses the manifest `main` entry, or the whole `source.root`
when one is declared. The default run builds the whole main package —
every `.gk` file beside `main` — and resolves the whole package
graph, multi-package included, so a package split across files runs
with a plain `gecko run`. An explicit file argument runs that one file
only (`gecko run main.gk` does not pull in siblings); `gecko run .`
builds the whole tree.

Run from the project root. The manifest is found by walking upward, but paths
are resolved from the current working directory.

### `gecko test`

```sh
gecko test [options] [paths...]
```

| Option | Effect |
| --- | --- |
| `-name text` | Only run cases whose full name contains this text |
| `-timeout dur` | Timeout per `Test<Name>` function (default `10s`) |
| `-module path` | Module path for the generated build |
| `-fast` | Dev-only fast tier, same as `gecko run -fast` |
| `-sandbox` | Confine each test binary to the filesystem (Landlock, Linux only) |
| `-sandbox-allow dir` | Extra writable directory for a sandboxed test binary (repeatable; requires `-sandbox`) |
| `-json` | Compile diagnostics as JSON lines instead of text; test results stay text |

There is no `-strip` on `gecko test` (it is a `gecko build` flag);
passing it is a flag error.

`-sandbox` is opt-in confinement: the project, its staging and temp
directories stay writable, the system stays readable, every other
path is denied, and a kernel without Landlock refuses the run instead
of running unconfined. The network is **not** restricted — filesystem
confinement, not network confinement. The build/driver itself is not
confined by default.

Tests are `*.test.gk` files beside the code, same package, declaring
`Test<Name>` functions; `describe`/`it`/`expect`/`beforeEach`/`afterEach`
come from `gecko/test`. With no paths every package in the project is
tested; paths limit discovery to directories or test files. Cases run
sequentially per package in a native binary whose working directory is
the package directory. Exit code is non-zero on failure, throw,
timeout, no test files, or a `-name` filter matching nothing. Test
files are excluded from `gecko build`/`run`. See `doc/gecko-testing.md`.

### `gecko fmt`

```sh
gecko fmt [options] [paths...]
```

| Option | Effect |
| --- | --- |
| `-w` | Write the formatted source back to each file |

- With no paths, formats every `.gk` file below the current directory.
- Without `-w`, prints formatted source to stdout.
- Requires no manifest.
- Keeps Gecko parentheses and braced `case` blocks intact.
- It is a syntax-aware printer, not a full normalizer. `var x=1` and `x>0` can
  remain, and blank lines inside statement blocks may be collapsed. Run it
  without `-w` first to see the canonical output.
- It rejects Go-isms with the diagnostics in `diagnostics.md`; it does not
  auto-fix them.

### `gecko cache`

```sh
gecko cache [info]
gecko cache clean
```

`info` reports each cache area (build, direct toolchain, maintainer
bootstrap, shipped standard-library seed). `clean` empties the build
and direct caches and reports what it freed, refusing unsafe targets
(relative paths, root/home, symlinks, a seed tree). Package modules
belong to `gpm` and are never touched; entries unused for five days
trim automatically, so there is no prune command or size limit.

### `gecko env`

```sh
gecko env
```

It prints the installation root (`GKROOT`), `GKVERSION`, and the `GK*`
variables in effect. No inherited `GO*` names or proxy endpoints are shown.

35 `GK*` variables form the surface; 33 of them are mapped into the
driver environment, each to the driver variable with the same suffix
(`GKOS` → `GOOS`, `GK111MODULE` → `GO111MODULE`, and so on).
`GKPROXY` and `GKSUMDB` are `gpm`'s alone and never reach the driver:

`GKOS`, `GKARCH`, `GKPATH`, `GKBIN`, `GKPROXY`, `GKSUMDB`, `GKCACHE`,
`GKMODCACHE`, `GKFLAGS`, `GKWORK`, `GKENV`, `GKTOOLCHAIN`,
`GK111MODULE`, `GKAUTH`, `GKVCS`, `GKEXPERIMENT`, `GKDEBUG`,
`GKTMPDIR`, `GKCACHEPROG`, `GKGCCFLAGS`, `GKHOSTOS`, `GKHOSTARCH`,
`GKAMD64`, `GK386`, `GKARM`, `GKARM64`, `GKPPC64`, `GKRISCV64`,
`GKMIPS`, `GKMIPS64`, `GKWASM`, `GKMAXPROCS`, `GKTRACEBACK`,
`GKMEMLIMIT`, `GKGC`.

Deliberately not mapped (ignored if set, for security):
`GKPRIVATE`/`GKNOPROXY`/`GKNOSUMDB`/`GKINSECURE` would silently
disable module checksum verification; there is no telemetry or cover
tool to configure. `GKENV`, `GKTOOLCHAIN` and `GKWORK` are mapped for
visibility but forced by the driver (`GOENV=off`, `GOTOOLCHAIN=local`,
`GOWORK=off`). Inherited `GO*` variables are stripped from Gecko project
builds. Use the `GK*` names, or the `-os`/`-arch` flags.

`GKROOT` is not part of the forwarding table: it names the
distribution root itself (e.g. `dist/gecko`, the directory holding
`bin/` and `libexec/`), not a source checkout, and only overrides
toolchain discovery — as does `GECKO_HOME`, with `GKROOT`
taking precedence. Neither is needed for a standard install
(discovery covers the layout relative to the binary, Termux `$PREFIX`,
`~/.local`, `~/.gecko`, `/usr/local`, `/opt/gecko` and a checkout's
`dist/gecko`). `GKVERSION` is only reported by `gecko env`.

### `GKDEBUG`

`GKDEBUG` is one of the 33 mapped variables (35 on the surface): at build time it carries
a comma-separated list of `key=value` debug/compatibility knobs to the
bundled driver (for example `GKDEBUG=gocacheverify=1 gecko build`);
unknown keys are ignored and the full inherited list lives in
`doc/gkdebug.md`. It does not bake defaults into the produced program:
a compiled program reads the same settings at run time from the
inherited `GODEBUG` name, and the two are not interchangeable today.
Separately, the exact value `GKDEBUG=gomod` makes the CLI print the
generated `go.mod` during a build. Ordinary projects do not need
`GKDEBUG`, and it is not a project configuration file.

## Cross-compilation

Both forms are verified:

```sh
GKOS=linux GKARCH=arm64 gecko build -o app-arm64
gecko build -os windows -arch amd64 -o app.exe
```

When the target differs from the host, Gecko sets `CGO_ENABLED=0` unless the
environment already sets it explicitly.

## `gpm` commands

`gpm` is the Gecko Package Manager, a separate binary. It resolves, installs,
and locks packages without invoking the compiler. The compiler only reads
`gecko-lock.json`.

| Command | Purpose |
| --- | --- |
| `gpm init [dir]` | Create `gecko.json` + entry; asks name/description/entry, `-y` accepts defaults, `--name/--description/--entry` set them; no lockfile |
| `gpm add <spec>...` | Add dependencies and write the manifest + lockfile; `-D`, `--dev`, `--save-dev`, or `-dev` for dev; `-g`/`--global` for user-wide |
| `gpm install [spec]...` | With no specs, restore declared packages; with a spec, add it like `add` |
| `gpm update <module>...` | Re-resolve named modules to their latest version |
| `gpm remove <module>...` | Remove dependencies; alias `rm`; dev and global flags |
| `gpm list` | List declared and locked packages; alias `ls`; `-g` |
| `gpm search <term>...` | Search the registry; aliases `find`, `s`, `se`; `--limit N`/`--limit=N`, `--searchlimit N`/`--searchlimit=N` (default 20, max 100), `--json` |
| `gpm show <module>` | Inspect a locked or cached package; `-g` |
| `gpm info <module>[@version]` | Show registry metadata and checksums |
| `gpm verify [module...]` | Verify checksums and show known-vulnerability report card (OSV); `-g` |
| `gpm audit [module...]` | Audit and auto-fix known vulnerabilities in locked registry deps via OSV; `-g` |
| `gpm clean` | Clear the internal package cache; `-g` |
| `gpm run [-sandbox] [-sandbox-allow dir]... <name> [args...]` | Execute a script from `gecko.json`, optionally confined |
| `gpm start` | Shorthand for the `start` script |
| `gpm dev` | Shorthand for the `dev` script |
| `gpm build` | Shorthand for the `build` script |
| `gpm version` | Show versions |
| `gpm help` | Show help |

`start`, `dev`, and `build` are real `gpm` subcommands: shorthands
that run the same-named manifest script, exactly like `gpm run start`
(and they are listed in `gpm help`). `test` has no shorthand — there
is no `gpm test`; run the `test` script with `gpm run test`. Scripts run in a shell with the project
directory as the working directory. `gpm run hello world` appends `world` as an
argument to the `hello` script.

`gpm run -sandbox <name>` confines the script to the filesystem the
same way `gecko test -sandbox` confines a test binary: project and a
declared temp directory (`TMPDIR` points at it) writable, system
readable and executable, every other path denied, network not
restricted, and a kernel without Landlock refuses instead of running
unconfined. `-sandbox-allow dir` (repeatable) adds a writable
directory. A sandboxed script that itself calls `gecko` needs
`-sandbox-allow` for the distribution and the build cache; prefer
`gecko test -sandbox`, which needs neither. `gpm start`/`dev`/`build`
take the same flags before the script arguments.

More flag details that the built binary accepts beyond the help text:
`gpm init` accepts the flags above and an optional target directory; dependency
commands accept `-dev` as a dev flag and `--` to end flag parsing; search
accepts `--limit=N` and `--searchlimit[=]N` in addition to the spaced forms.
`-g`/`--global` and dev flags cannot be combined. Project commands require a
reachable `gecko.json`. Global commands use a separate user-wide lockfile.
`version`, `help`, `search` and `info` work without a manifest.

### Dependency specs

```sh
gpm add example.com/lib                  # latest
gpm add example.com/lib@v1.2.3          # pinned
gpm add example.com/lib@latest          # latest explicitly
gpm add -D example.com/test@v1.0.0      # devDependencies
gpm add "example.com/greet=./lib"        # local directory
gpm add example.com/lib=git+https://host/repo
gpm add example.com/lib=https://host/pkg.tgz
```

`@latest` (or no version) is only a request spelling: `gpm add` resolves it
and writes the concrete version into `gecko.json` and `gecko-lock.json` — a
manifest never contains a floating `latest`. `gpm install` with no
specs restores what is already declared, which is the command to run after
cloning a project or `gpm clean`.

Registry packages may require other modules: `gpm add`/`install`/`update`
close the lockfile over those requirements recursively. Transitive
packages live in `gecko-lock.json` only, marked `"indirect": true`, each
with its own checksum; `gecko.json` keeps only declared dependencies.
Selection is minimal version selection (a locked version at or above
every requirement stands), and `gpm remove` prunes indirect entries
nothing requires any more. `gecko build` recomputes every locked
checksum with the algorithm `gpm` recorded it with and refuses a
tampered cache copy or lockfile sum.

### Local package workflow

```sh
# project/lib is a Gecko package with its own package clause, e.g. package greet
gpm add "example.com/greet=./lib"
gecko run
```

Local sources are copied into `.gecko/packages` at add time. After editing
`./lib`, refresh the copy:

```sh
gpm install example.com/greet
gecko run
```

The import path is the module path recorded with `gpm`; the package name in the
`package` clause is the name used at call sites.

## Scripts

Scripts belong to the manifest and are executed by `gpm`:

```json
{
  "scripts": {
    "start": "gecko run",
    "dev": "gecko run -fast main.gk",
    "build": "gecko build",
    "check": "gecko fmt -w . && gecko build"
  }
}
```

```sh
gpm run check
gpm start
gpm dev
gpm build
```

Never use `gecko run <script-name>` for scripts; `gecko run` treats its
argument as a source path.

## Verification and vulnerability audit

`gpm verify` verifies cached/locked package checksums and shows the OSV vulnerability report card. `gpm audit` audits locked registry package versions and automatically applies available fixes, updating `gecko.json`/`gecko-lock.json`.

```sh
gpm verify                      # checksums + vulnerability card
gpm verify <module>             # specific package checksum(s) + card
gpm verify -g                   # user-wide checksums + card

gpm audit                       # audit and auto-fix project vulnerabilities
gpm audit <module>              # audit/fix specific package(s)
gpm audit -g                    # audit/fix user-wide packages
```

When vulnerabilities are found, the report shows package, version, severity, advisory ID/aliases, URL, summary, and `Fix: update to <version>` when OSV provides a fixed version.

**Remediation workflow:**

1. **Inspect**: run `gpm verify` to view checksums and the vulnerability card.
2. **Auto-fix**: run `gpm audit`; it applies available fixes and rewrites manifest/lockfile.
3. **Handle no-fix cases**: if no fix is available, assess impact, replace/remove (`gpm remove <module>`), or mitigate and track the advisory.
4. **Re-verify**: run `gpm verify` (and `gpm audit` if needed).

**Notes:**
- OSV audit targets locked registry versions with meaningful public versions. Local/source dependencies and non-auditable versions are excluded from OSV targeting; checksum verification still applies where applicable.
- If the advisory lookup is incomplete, the command reports the lookup issue but still prints vulnerabilities it could retrieve.

## Common command failures

| Message | Cause and fix |
| --- | --- |
| `gecko: gecko.json not found; run 'gpm init' to create a Gecko project` | Run from a project root or create the manifest with `gpm init` |
| `gecko: no .gk files found` | Pass a path containing `.gk` sources, or create `main.gk` |
| `gecko run requires exactly one main package, found N` | Run one `main` package; pass `.` or the specific package directory |
| `found N main packages; build one explicit path at a time` | Build one `main` package at a time |
| `gpm: script "start" is not defined in gecko.json` | Add the script to the manifest, or use a defined name |
| `invalid type "strict" in <manifest>: use "typed" or "common"` | Fix the manifest `type` field in `gecko.json` |
| `typed mode requires explicit types: use 'name: Type'` | Add a type annotation, or switch the manifest to `"type": "common"` |
| `undefined: helper` when building one explicit file of a multi-file package | An explicit file argument builds that file only; use plain `gecko build` / `gecko run` (whole main package and package graph, multi-package included) |
| `no main package found ... writes nothing for library packages` (exit 1) | `gecko build` on a library; import it from a `package main` program |
| Local dependency changes are not visible | Refresh with `gpm install <module>` |

For language diagnostics, see `diagnostics.md`.
