## Tools {#tools}

### gecko-lsp {#gecko-lsp}

The distribution now ships `bin/gecko-lsp`, the Gecko language server,
next to `bin/gecko` and `bin/gpm`. It speaks JSON-RPC 2.0 over stdio and
provides diagnostics, hover, go-to-definition and semantic-token syntax
highlighting for `.gk` files in any editor with an LSP client.
Diagnostics are the build's own: the server mirrors the project into a
private temporary directory, overlays unsaved editor text there (your
files are never written), runs the sibling `gecko build -json` and
republishes its diagnostics with stable codes and UTF-16 positions, in
both `"common"` and `"typed"` projects. Hover and definition read the
declarations in the open document and its same-package siblings and
show them as written, without inventing inferred types. Every native
builtin (`clear`, `inputInt`, `max`, `min`, `parseInt`, `readLine`
included) highlights as a function and carries hover text, and so
does the named `include` import from `"embed"`, whose hover shows the
three typed package-level `const` forms (`[]byte`, `string`,
`embed.FS`). Unknown
requests answer with the standard JSON-RPC method-not-found error,
and the `exit` notification terminates the server.

### gpm {#gpm}

`gpm init` asks only name, description and entry point (or takes
`-y`/`--name`/`--description`/`--entry`), derives the scripts from the
entry (`start` runs it, `dev` runs the `-fast` tier, `build` compiles,
`test` runs `gecko test`) and prints a two-line summary. A bare
`gecko`/`gpm` binary copied into `$PREFIX/bin` (Termux) now finds the
distribution in the standard install locations (`$PREFIX`, `~/.local`,
`~/.gecko`, `/usr/local`, `/opt/gecko`) with no `GECKO_HOME` set, and gpm scripts
resolve the sibling `gecko` even when its directory is not on `PATH`.
`make install` honors `$PREFIX`. `@latest` (or no version) is only a
request spelling: `gecko.json` always records the concrete resolved
version, never a floating `latest`.

`gpm add` and `gpm install` now use a compact progress report: a progress line,
a `Packages: +N` counter, a grouped `dependencies` / `devDependencies` summary
and a final timing line. The progress line is redrawn in place on a terminal
and updated after each resolve and install. Redirected output stays plain for
logs. Colors follow the terminal by default; `GPM_COLOR=always`,
`GPM_COLOR=never`, `NO_COLOR` and `FORCE_COLOR` override that choice.

When the lockfile and the package cache are already current, `gpm install`
reports `Lockfile is up to date` and `Already up to date`.

`gpm search` and `gpm info` are discovery commands and no longer require a
`gecko.json`; they work from any directory. They still use declared, locked and
cached packages as a local fallback when a project is present and the registry
is unavailable.

`gpm info` names the built-in registry as `registry: default` instead
of printing its endpoint, and registry/search/checksum/download errors
report the failure without the internal service URL. `GKPROXY=default`
and `GKSUMDB=default` select the built-in defaults explicitly.

Registry dependencies now build. `gecko build` recomputes every locked
checksum with the same algorithm `gpm` recorded it with — the module
dirhash for registry packages, the framed tree hash for source packages —
where it previously used the source framing for all of them and refused
every registry package with a checksum mismatch that `gpm verify` did
not reproduce. `gpm add`, `gpm install` and `gpm update` also close the
lockfile over the requirements of registry packages, recursively:
transitive packages are recorded in `gecko-lock.json` only, marked
`"indirect": true`, with minimal version selection, and `gpm remove`
prunes indirect entries nothing requires any more. A tampered cache
copy or lockfile sum is still refused at build time.

The build driver is now confined to that graph: fetching is `gpm`'s
job alone, so the driver always runs with the proxy and checksum
database off and `-mod=readonly`, whatever `GKPROXY`/`GKSUMDB` say
(those two variables configure `gpm`; `gecko env` prints them as
`gpm` sees them). A locked dependency that is not installed, a
manifest dependency outside the lockfile, and a transitive
requirement outside the lockfile all fail the build teaching
`gpm install` instead of downloading anything, and `GKFLAGS`
carrying `-mod` or `-modfile` is refused. Module mode is likewise
forced on for the driver, so imports never resolve outside the
generated module graph.

`gpm verify` verifies cached package checksums and shows the OSV vulnerability
report card. `gpm audit` audits locked registry versions against the OSV
advisory database and automatically applies available fixes, updating
`gecko.json`/`gecko-lock.json`. `gpm install` also accepts the `i` alias
(`gpm i`).

### Gecko command {#gecko-command}

`gecko.json` accepts a `"type"` field with value `"typed"` or `"common"`.
`"typed"` makes `gecko build` and `gecko run` require explicit types for
inferred local/top-level declarations and arrow parameters. `"common"`
preserves inference and is the default when the field is absent. An invalid
value fails with `invalid type %q in <manifest>: use "typed" or "common"` in
both `gecko` and `gpm`. `gpm init` writes `"type": "common"`.

`gecko fmt` is independent of this setting: it never expands shorthand array,
map or object literals, so formatting remains byte-for-byte idempotent in both
modes.

`gecko test` runs project tests written in `*.test.gk` files next to the
code they test, in the same package. A test file declares `Test<Name>`
functions; inside them, `describe`, `it`, `expect`, `beforeEach` and
`afterEach` from the new `gecko/test` package group cases and assert,
with `toBe`, `toContain`, `toBeNull`, `toThrow` and `.not` matchers.
`gecko test [paths...]` limits discovery, `-name` filters cases by
substring and `-timeout` bounds each test function. Test binaries
compile in parallel (bounded by `GKMAXPROCS`, else the machine width)
and then run sequentially in package order, so output and exit codes
are unchanged while multi-package suites build faster. A package that
fails to compile is reported in its position and the rest still run.
Failures report the expected and actual values with the original file and line, and the
exit code is non-zero on any failure, throw, timeout or empty match.
Test files no longer enter normal builds. See `doc/gecko-testing.md`.


`GKFLAGS` accepts quoted compound values: `-ldflags="-s -w"` and
`-ldflags='-s -w'` each stay one entry, and a malformed value fails
with a diagnostic naming `GKFLAGS`.

`gecko run -fast` and `gecko test -fast` select the dev-only fast tier
(most of the std without inlining, user/runtime/hot packages fully
optimized, optimization never off): 14.3% less cold-build CPU on the
measured program, runtime unchanged within noise. `gecko build`
rejects `-fast`. Details and trade-offs in `doc/gecko-testing.md`.

`gecko env` prints where Gecko is installed, the Gecko version and the
`GK*` variables in effect. Built-in package registry defaults print as
`(default)`; the registry endpoint and toolchain internals are not part
of the output.

Builds are reproducible and reuse the build cache for user code: the
driver now runs with `-trimpath` by default (an explicit
`GKFLAGS=-trimpath=false` opts out), so the random staging directory
no longer makes every build recompile and relink the program and
produce a different binary. Panic traces still name the original
files. An unchanged `gecko run` or `gecko test` also reuses its
linked executable from the cache instead of relinking. A native
distribution carries a prebuilt standard-library build cache and the
first build seeds the user's cache from it, so a cold build no longer
compiles the standard library before reaching user code; cross-built
distributions compile it on first use as before.

The lockfile is now version 2: it records `manifestSum` and package
paths relative to the project, so `gecko-lock.json` travels between
machines. Version 1 lockfiles are read and migrated on the next save;
a lockfile from a newer Gecko is refused with the regeneration path
named. `gpm` now validates `gecko.json` exactly like `gecko` does,
including unknown fields and `main`/`outDir` confinement.

`gecko test -name` counts filtered cases in one unit: a test function
whose cases were all filtered no longer counts itself on top of its
cases, so a filter matching nothing reports the real case total and
still exits non-zero.

### Bootstrap {#bootstrap}

Building from a clean checkout now fails fast with the way out named:
when the Go on PATH is not the pinned reference tree, `make build` /
`make dist` stop at a preflight that prints the `make bootstrap` and
`GKBOOTSTRAP` paths, before copying or deleting anything. The
distribution is also built in a staging directory and swapped into
`dist/gecko` only on success, so a failed build no longer destroys a
working distribution or leaves a partial tree with an empty `bin/`.

### cgo {#cgo}

A Gecko package can now import `"C"` with `CGO_ENABLED=1`: the driver
translates the `.gk` cgo file for the cgo tool, preserving the C
preamble, `#cgo` directives, `//export` functions and line numbers, so
diagnostics still name the `.gk` file. Classes, arrow functions,
try/catch, null-safety operators, named imports and inferred function
signatures are not supported inside the cgo file itself yet; the error
names the construct, and that code belongs in a non-cgo `.gk` file of
the same package. Migrated standard packages with cgo files (`net`,
`plugin`, and now `os/user`, which ships in the distribution) work with
cgo on and off. Builds still default to `CGO_ENABLED=0`, so no C
compiler is required unless a package opts in.

Large projects no longer fail before compiling with "argument list
too long": the driver's build metadata (package graph, exported
fields, package globals and import aliases) now travels in a file in
the staged tree instead of environment variables, whose single-string
size cap a project with enough packages crossed.

### Build cache and stripped binaries {#cache-strip}

`gecko cache info` shows how much disk each cache area holds (build,
direct toolchain, maintainer bootstrap and the distribution's
standard-library seed); `gecko cache clean` empties the build and
direct caches, reports what it freed and refuses unsafe targets.
Package modules stay with `gpm`, and the automatic five-day trim
means there is no prune command or size limit to manage.

`gecko build -strip` produces a binary without symbol and DWARF data
(about a third smaller). It is opt-in only: panic traces and
debuggers lose symbol names, so the default build keeps them and
`gecko run` rejects the flag.

### Audit hardening {#audit-hardening}

A security audit of the tools closed a set of confinement and
honesty gaps. `gecko test` counts now travel through a summary file
instead of stdout, so a test printing a fake summary and exiting
early cannot forge a pass; the counts are parsed strictly and must
agree with the exit code and the discovered test functions, the
test binary gets a global deadline derived from `-timeout` (a hang
in `init` no longer hangs the run), and captured output is capped.
`gecko cache clean` refuses a `GKCACHE` directory that does not look
like a build cache and succeeds when the cache does not exist yet;
cache seeding refuses a symlinked shard directory. `gpm clean`
refuses a symlinked `.gecko` instead of deleting its target,
credential-shaped source keys redact by containment and in URL
fragments (including in `gpm list`), and lockfiles share one 4 MiB
bound. Manifest `main`/`outDir` and the default build output are
confined after symlink resolution (an explicit `-o` stays the
operator's choice), `//go:embed` refuses patterns matching
credential or hidden files and parses quoted patterns with spaces,
and `gecko fmt -w` validates every file before writing any.

A second audit wave fixed the quiet divergences around that surface:
`GKMODCACHE` is honored on its own (it was overwritten by the
build-cache default when `GKCACHE` was unset), `gecko run`/`gecko
test` programs inherit the caller's environment instead of the
compiler driver's, `gpm run` appends its arguments quoted as literal
words and runs in the manifest directory, a `GKPROXY` gpm cannot
honor fails closed instead of silently using the default registry
(local sources still work), main-package detection ignores comments
and strings, test discovery treats a bare `windows.test.gk` as an
ordinary file, knows the `zos` suffix and `go1.28` release
constraints, and reports a malformed `//go:build` constraint instead
of silently skipping the file. The default build output lands beside
the manifest from any subdirectory, `gecko env` prints the forced
`GKENV`/`GKTOOLCHAIN`/`GKWORK` values the build actually runs with,
`-json`/`--json`/`-y` parse real booleans (`-json=1`, `-json=false`,
`-y=false`), `gpm help` writes to stdout with `-help`/`--version`
accepted, `gpm remove` finds `devDependencies` without `-D`, and
`gecko cache --help` with an extra argument is an error.
`gpm` now verifies checksum-database answers against the
transparency log before recording any registry sum: both pinned
signatures (ML-DSA-44 and Ed25519) must verify, the record must be
included in the signed Merkle tree, and the tree must be consistent
with the latest head accepted on the machine. A tampered or
unverifiable answer fails the install closed and is never cached;
TLS alone no longer authenticates sums. `GKSUMDB=off` stays the
explicit opt-out.

### Filesystem sandbox for scripts and tests {#sandbox}

`gecko test -sandbox` and `gpm run -sandbox <name>` (plus the
`start`/`dev`/`build` shorthands) confine the executed code to the
filesystem with a Landlock policy on Linux: the project, staging and a
declared temp directory stay writable, the system stays readable and
executable, and every other path is denied. `-sandbox-allow dir`
(repeatable) declares an extra writable root such as a cache. The
opt-in is never the default and preparation is strict — a kernel
without Landlock, or a non-Linux platform, refuses to run instead of
running unconfined. The network is not restricted: Landlock network
rules are per-port classic TCP and MPTCP crosses them, so this is
filesystem confinement, not network confinement.
