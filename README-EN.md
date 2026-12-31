<p align="center">
  <img src="doc/assets/gecko-emblem.png" alt="Oscar, the Gecko mascot: a green gecko over the letter G" width="180">
</p>

<p align="center"><sub>Oscar, the language's official mascot.</sub></p>

<h1 align="center">Gecko</h1>

<p align="center">
  <strong>An easy, fast, multiplatform backend language.</strong><br>
  A <code>.gk</code> program compiles to a native executable — no
  interpreter, no runtime to install, and no Go on the machine of
  whoever builds or runs it.
</p>

<p align="center">
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml/badge.svg?branch=master" alt="Test"></a>
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml/badge.svg?branch=master" alt="Performance regression"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--style-green" alt="BSD-style license"></a>
</p>

Gecko was born from the Go compiler and is leaving the Go ecosystem
toward independence: its own syntax with classes, inheritance, ES-style
imports, type inference, flow-based null-safety, nominal enums with
exhaustive switch, and errors as values. Go module compatibility is a
bridge — `.go` dependencies compile next to your `.gk` — not the
destination.

- **Backend-ready standard library.** 332 packages written in Gecko,
  including `net/http`, `crypto/tls` and `encoding/json`, plus
  `gecko/test` ([list](src/gecko/compiler/migrated-std.txt)). Deployment
  is a single binary.
- **Two typing modes.** `common` infers types; `typed` requires explicit
  annotation (`: Type`). Both produce the same output.
- **Verified dependencies.** `gpm add` installs modules through the
  public proxy, checking the Ed25519 and ML-DSA-44 signatures of the
  checksum log and its inclusion proof; builds never fetch the network.
- **Cross-compile by environment variable.** `GKOS`/`GKARCH` produce
  binaries for Windows, macOS, Linux, BSD, plan9, js/wasm and other
  targets (cgo dependencies need a C compiler for the target).
- **Tooling in the same distribution.** `gecko build/run/test/fmt/cache`,
  diagnostics with stable codes and JSON output, and `gecko-lsp` with
  editor diagnostics, hover and go-to-definition.

[Versão em português](README.md) ·
[Examples](examples) ·
[Syntax](doc/gecko-syntax.md) ·
[Testing](doc/gecko-testing.md) ·
[Architecture](doc/gecko-toolchain.md)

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

## Installation

No release has been published yet: today Gecko is installed from
source. When the first release ships, this section will point to it.

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko
make bootstrap                 # once: pinned reference tree (stable Go 1.26.0+ + git + network)
export PATH="$PWD/.bootstrap/go-tip/bin:$PATH"
make dist                      # self-contained distribution in dist/gecko
export PATH="$PWD/dist/gecko/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # creates gecko.json + main.gk
# replace main.gk with the program above
gecko run                      # compile and run
gecko build -o hello           # native binary, no Go on the machine
GKOS=windows GKARCH=amd64 gecko build -o hello.exe   # cross-compile
```

Go only enters the internal bootstrap: `make bootstrap` uses a stable
Go 1.26.0 or newer to build the pinned tree, and a stable Go alone
cannot build the distribution (the preflight says so before touching
any file). With a previous Gecko distribution,
`GKBOOTSTRAP=/path/to/distribution make build` needs neither. Whoever
receives the distribution — `bin/gecko`, `bin/gpm`, `bin/gecko-lsp` and
`libexec/gecko` — needs no Go, Python or bash to build.

## Performance

Measured numbers only, with methodology: CI fixtures
([`bench/baseline.json`](bench/baseline.json), 60 runs, median,
identical SHA256 output across all three modes, reproducible with
`python3 bench/perf.py`).

| Fixture | Go | Gecko common | Gecko typed | Peak RSS (common) |
| --- | ---: | ---: | ---: | ---: |
| http-loopback | 3.81 ms | **3.32 ms** | 3.34 ms | 6.8 MB |
| map-heavy | 2.70 ms | **2.35 ms** | 2.37 ms | 2.0 MB |

## Examples

[`examples`](examples) has pairs in [`common/`](examples/common)
(inferred) and [`typed/`](examples/typed) (explicit),
mandatory-annotation variants in [`annotated/`](examples/annotated),
complete projects in [`projects/`](examples/projects), and documented
invalid diagnostics in `invalid/` — the whole suite is validated by
`check.sh`. Architecture, build and bootstrap diagrams live in
[`diagrams/`](diagrams).

## Project status

Working today: build/run/test/fmt/cache/env/version, `gpm` with a
3-question init and `@latest` resolved to the concrete version in the
manifest, the `-fast` tier in run/test only, cross-compile, native
stdlib, Go modules, and CI with a performance gate.

No sugar-coating: the production frontend is already the migrated
Gecko one, but bootstrapping a clean checkout still uses the stage0
overlay — deleting it requires bootstrapping from a previous release,
and no release has been published. The inherited stdlib tests that run
are a representative subset, not the whole suite; there is no coverage
report; and the reference is `go1.28rc1` (pinned in
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — when Go 1.28 final ships,
the pin moves up.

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

## Security

Vulnerabilities are reported privately, never in a public issue: see
[SECURITY.md](SECURITY.md). Until the first release, only `master`
receives fixes.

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
