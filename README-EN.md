<p align="center">
  <img src="doc/assets/gecko-emblem.png" alt="Oscar, the Gecko mascot: a green gecko over the letter G" width="180">
</p>

<p align="center"><sub>Oscar, the language's official mascot.</sub></p>

<h1 align="center">Gecko</h1>

<p align="center">
  <strong>An easy, fast, multiplatform backend language.</strong>
</p>

<p align="center">
  <a href="#get-started">Get started</a> ·
  <a href="#examples">Examples</a> ·
  <a href="doc/gecko-syntax.md">Syntax</a> ·
  <a href="doc/gecko-testing.md">Testing</a> ·
  <a href="doc/gecko-toolchain.md">Architecture</a>
</p>

<p align="center">
  <a href="README.md">Português</a> · English
</p>

<p align="center">
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml/badge.svg?branch=master" alt="Test"></a>
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml/badge.svg?branch=master" alt="Performance regression"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--style-green" alt="BSD-style license"></a>
</p>

> [!WARNING]
> **A test prerelease is published:
> [`v1.0.0-beta.1`](https://github.com/TheKingDevs/gecko/releases/tag/v1.0.0-beta.1).**
> Download the ready-made executable for your platform and test
> without compiling anything and without Go on the machine. The
> internal reference is still a release candidate (`go1.28rc1`), only
> `master` receives fixes, and compatibility may still change before
> `v1.0.0`.

A `.gk` program compiles to a native executable — no interpreter, no
runtime to install, and no Go on the machine of whoever builds or runs
it. Gecko was born from the Go compiler and is leaving the Go
ecosystem toward independence: Go module compatibility is a bridge —
`.go` dependencies compile next to your `.gk` — not the destination.

- **Its own syntax, two typing modes.** Classes with inheritance,
  ES-style imports, flow-based null-safety, nominal enums with
  exhaustive switch, and errors as values. In `common` mode types are
  inferred; in `typed` mode annotation (`: Type`) is explicit. Both
  produce the same output.
- **Backend-ready standard library.** 332 packages written in Gecko,
  including `net/http`, `crypto/tls` and `encoding/json`, plus
  `gecko/test` ([list](src/gecko/compiler/migrated-std.txt)).
  Deployment is a single binary.
- **Verified dependencies, offline builds.** `gpm add` installs
  modules through the public proxy, checking the Ed25519 and ML-DSA-44
  signatures of the checksum log and its inclusion proof; after that,
  builds consume only what was already installed and verified.
- **Diagnostics that teach.** Stable codes (`GK1001`…), context with
  the offending line, and JSON output for tools — the same model feeds
  the terminal and the editor.
- **Cross-compile by environment variable.** `GKOS`/`GKARCH` produce
  binaries for Windows, macOS, Linux, BSD, plan9, js/wasm and other
  targets (cgo dependencies need a C compiler for the target).
- **Typed embedded files.** `const logo: []byte =
  include("assets/logo.png")` (or `string`, or `embed.FS` for a tree)
  embeds templates and assets into the binary, with credential and
  symlink guards ([guide](doc/gecko-syntax.md#embedded-files)).
- **Tooling in the same distribution.** `gecko build/run/test/fmt/
  cache`, the `gpm` package manager, and `gecko-lsp` with editor
  diagnostics, hover and go-to-definition.

## Get started

### Download ready-made (recommended for testing)

Get the archive for your platform from the
[`v1.0.0-beta.1` prerelease](https://github.com/TheKingDevs/gecko/releases/tag/v1.0.0-beta.1)
— Linux, macOS and Windows on amd64/arm64, plus Android arm64 for
Termux. Each archive is self-contained: `bin/gecko`, `bin/gpm`,
`bin/gecko-lsp` and the bundled toolchain, with no Go on the machine.
Linux x86_64 example:

```sh
curl -LO https://github.com/TheKingDevs/gecko/releases/download/v1.0.0-beta.1/gecko-v1.0.0-beta.1-linux-amd64.tar.gz
curl -LO https://github.com/TheKingDevs/gecko/releases/download/v1.0.0-beta.1/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing   # verify before unpacking
tar -xzf gecko-v1.0.0-beta.1-linux-amd64.tar.gz
export PATH="$PWD/gecko-v1.0.0-beta.1-linux-amd64/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # creates gecko.json + main.gk
gecko run                      # compile and run
gecko build -o hello           # native binary, no Go on the machine
```

Replace `linux-amd64` with your target (`linux-arm64`,
`darwin-amd64`, `darwin-arm64`, `windows-amd64`, `windows-arm64`,
`android-arm64`). On Windows, unpack with the built-in `tar` and put
the `bin` folder on `PATH`. Verify provenance with
`gh attestation verify <archive> --repo TheKingDevs/gecko`.

### Build from source

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko
make bootstrap                 # once: pinned reference tree
export PATH="$PWD/.bootstrap/go-tip/bin:$PATH"
make dist                      # self-contained distribution in dist/gecko
export PATH="$PWD/dist/gecko/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # creates gecko.json + main.gk
# replace main.gk with the first example below
gecko run                      # compile and run
gecko build -o hello           # native binary, no Go on the machine
GKOS=windows GKARCH=amd64 gecko build -o hello.exe   # cross-compile
```

| Step | Needs |
| --- | --- |
| `make bootstrap` (once) | stable Go 1.26.0+, git and network |
| `make dist` | the pinned tree from the previous step |
| Using the distribution (`bin/gecko`, `bin/gpm`, `bin/gecko-lsp`, `libexec/gecko`) | nothing: no Go, Python or bash |
| Cross-compile | `GKOS`/`GKARCH`; a C compiler for the target only if a dependency uses cgo |

Go only enters the internal bootstrap: a stable Go alone cannot build
the distribution, and the preflight says so before touching any file.
With a previous Gecko distribution,
`GKBOOTSTRAP=/path/to/distribution make build` needs neither.
Downloading the prerelease needs none of these steps: they are only
for building from source.

## Examples

Paste an example into `main.gk` in the project created above and run
`gecko run`. The full suite, validated by `check.sh`, lives in
[`examples`](examples): pairs in [`common/`](examples/common)
(inferred) and [`typed/`](examples/typed) (explicit),
mandatory-annotation variants in [`annotated/`](examples/annotated),
complete projects in [`projects/`](examples/projects), and documented
invalid diagnostics in `invalid/`.

### A server in a single binary

```gk
package main

import http from "net/http"

class Greeter {
	constructor(name) {
		this.name = name
	}

	hello() {
		return `Hello, ${this.name}!`
	}
}

func main() {
	var g = new Greeter("Gecko")
	println(g.hello())

	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		println(w, g.hello())
	})
	println("listening on :8080")
	http.ListenAndServe(":8080", null)
}
```

### An enum the switch checks whole

`enum` is nominal: it is neither `int` nor `string`, and a `switch`
missing a variant does not compile — the diagnostic names the missing
one.

```gk
package main

enum Status {
	Active
	Paused
	Closed
}

func label(current) {
	switch (current) {
		case Status.Active: {
			return "active"
		}
		case Status.Paused: {
			return "paused"
		}
		case Status.Closed: {
			return "closed"
		}
	}
}

func main() {
	println(Status.Active, label(Status.Paused))
}
```

### Absence without panic

`User?` is the safe contract: `?.` walks through absence and `??`
supplies the default, with no manual check at every use.

```gk
package main

class User {
	constructor(public name: string) {}
}

func find(id: int): User? {
	if (id == 1) {
		return new User("bia")
	}
	return null
}

func main() {
	println(find(1)?.name ?? "no user")
	println(find(2)?.name ?? "no user")
}
```

## A standard library ready for backends

The standard library lives in this repository, written in Gecko, and
travels inside the distribution — there is no package to download
before the first server.

| Area | Packages |
| --- | --- |
| Networking and HTTP | `net/http`, `net`, `net/url`, `net/smtp` |
| Cryptography and TLS | `crypto/tls`, `crypto/x509`, `crypto/sha256`, `crypto/ed25519` |
| Data | `encoding/json`, `encoding/xml`, `database/sql`, `encoding/csv` |
| Text and files | `strings`, `regexp`, `os`, `io/fs`, `path/filepath` |
| Concurrency | language goroutines and channels, `sync`, `context` |
| Testing | `gecko/test` — `describe`/`it`/`expect` in `*.test.gk` |

### Tools

| Command | What it does |
| --- | --- |
| `gecko build` / `run` / `test` | compile, run and test; `-fast` is a dev-only tier in run/test |
| `gecko fmt` | format code in the canonical style |
| `gecko cache info` / `clean` | show and clear the build caches |
| `gpm init` / `add` / `install` | create the project and install verified dependencies |
| `gpm run <script>` | run the manifest scripts |
| `gecko-lsp` | editor diagnostics, hover and go-to-definition |

### Performance

Measured numbers only, with methodology: CI fixtures
([`bench/baseline.json`](bench/baseline.json), 60 runs, median,
identical SHA256 output across all three modes, reproducible with
`python3 bench/perf.py`).

| Fixture | Go | Gecko common | Gecko typed | Peak RSS (common) |
| --- | ---: | ---: | ---: | ---: |
| http-loopback | 3.81 ms | **3.32 ms** | 3.34 ms | 6.8 MB |
| map-heavy | 2.70 ms | **2.35 ms** | 2.37 ms | 2.0 MB |

## Security, without promising what does not close

- **Verified downloads, offline builds.** `gpm` checks both checksum
  log signatures and the inclusion proof on every download; builds
  never fetch the network and fail closed if a locked dependency is
  not installed.
- **Opt-in filesystem sandbox.** `gecko test -sandbox` and
  `gpm run -sandbox <name>` confine the process to the project via
  Landlock (Linux), failing closed where the kernel does not support
  it. It confines files, **not the network**: Landlock network rules
  are classic TCP by port and MPTCP walks through them, so no network
  promise is made here. A script that calls `gecko` itself inside the
  sandbox needs `-sandbox-allow` for the distribution and the build
  cache; for tests, prefer `gecko test -sandbox`, which confines only
  the test binaries.
- **Vulnerabilities** are reported privately, never in a public issue:
  see [SECURITY.md](SECURITY.md).

## Project status

Working today: build/run/test/fmt/cache/env/version, `gpm` with a
3-question init and `@latest` resolved to the concrete version in the
manifest, the `-fast` tier in run/test only, cross-compile, native
stdlib, Go modules, and CI with a performance gate.

No sugar-coating: the production frontend is already the migrated
Gecko one, but bootstrapping a clean checkout still uses the stage0
overlay — deleting it requires bootstrapping from a previous release;
the `v1.0.0-beta.1` prerelease is the first step on that path. The inherited stdlib tests that run
are a representative subset, not the whole suite; there is no coverage
report; and the reference is `go1.28rc1` (pinned in
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — when Go 1.28 final ships,
the pin moves up.

## Repository

| Directory | Contents |
| --- | --- |
| [`examples/`](examples) | small programs and complete projects, validated by `check.sh` |
| [`doc/`](doc) | syntax, testing, diagnostics, toolchain and next-release notes |
| [`src/`](src) | CLI, `gpm`, compiler and standard library in Gecko |
| [`tools/gecko-lsp/`](tools/gecko-lsp) | language server for editors |
| [`bench/`](bench) | fixtures and baseline for the performance gate |
| [`diagrams/`](diagrams) | architecture, build and bootstrap diagrams |

## Documentation

- [Language syntax](doc/gecko-syntax.md)
- [Testing](doc/gecko-testing.md) — `*.test.gk`, `describe`/`it`/`expect`
- [Diagnostics](doc/gecko-diagnostics.md) — stable codes and JSON output
- [Toolchain and distribution](doc/gecko-toolchain.md) — build,
  bootstrap, `GK*` variables, validation gates
- [Next release notes](doc/next)

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). Bugs and proposals in
[issues](https://github.com/TheKingDevs/gecko/issues), questions in
[discussions](https://github.com/TheKingDevs/gecko/discussions).

## License and trademark

Copyright 2026 The Gecko Authors (alisson farias and TheKingDevs) —
"The Gecko Authors" is the collective name for the Gecko copyright
holders, alisson farias and the
[TheKingDevs](https://github.com/TheKingDevs) organization.

Code written for Gecko is distributed under the BSD-style three-clause
license in [LICENSE](LICENSE). Portions derived from the Go project
(https://github.com/golang/go), Copyright 2009 The Go Authors and
Google LLC, remain under the same license, with the patent notice in
[PATENTS](PATENTS). Vendored and third-party components keep their own
holders and licenses. Per-file attribution by origin is detailed in
[LICENSE](LICENSE) and [NOTICE](NOTICE).

The Gecko name, the logo and Oscar, the language mascot, are reserved
to the project and are not covered by the code license.
