<p align="center">
  <img src="doc/assets/gecko-logo.jpg" alt="Gecko logo: a green gecko over the letter G" width="240">
</p>

<h1 align="center">Gecko</h1>

<p align="center"><strong>Write. Run. Create.</strong></p>

<p align="center">
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml/badge.svg?branch=master" alt="Test"></a>
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml/badge.svg?branch=master" alt="Performance regression"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--style-green" alt="BSD-style license"></a>
</p>

Gecko is a compiled, general-purpose programming language with classes,
ES-style imports and type inference. A `.gk` program compiles to a native
executable: no interpreter, no runtime to install, and no Go on the
machine of whoever builds or runs it.

- **Compiler and standard library in the distribution.** `gecko build`
  uses the compiler that ships with Gecko. The stdlib has 332 packages
  written in Gecko — `net/http`, `crypto/tls`, `encoding/json` and the
  rest of the public std and `internal/*`, plus `gecko/test`
  ([list](src/gecko/compiler/migrated-std.txt), 333 entries).
- **Dependencies from the Go ecosystem.** `gpm add` installs Go modules
  through the public proxy, verifying the Ed25519 and ML-DSA-44
  signatures of the checksum log and its inclusion proof, and compiles the
  `.go` code next to your `.gk`. `gpm verify` re-hashes the cache and
  checks OSV.
- **Two typing modes.** `common` infers types; `typed` requires explicit
  annotation (`: Type`). Both produce the same output.
- **Cross-compile by environment variable.** `GKOS`/`GKARCH` produce
  binaries for Windows, macOS, Linux, BSD, plan9, js/wasm and other
  targets, from any machine with the distribution installed
  (cgo dependencies need a C compiler for the target).

[Versão em português](README.md) ·
[Examples](examples) ·
[Diagrams](diagrams) ·
[Architecture](doc/gecko-toolchain.md) ·
[Syntax](doc/gecko-syntax.md) ·
[Testing](doc/gecko-testing.md)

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

	var scores = {"Ana": 30, "Bia": 25}
	println("Ana:", scores["Ana"], "Bia:", scores["Bia"])

	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		println(w, g.hello())
	})
	println("listening on :8080")
	http.ListenAndServe(":8080", null)
}
```

## Installation

No release has been published yet: today Gecko is installed from
source, with the commands below. When the first release ships, this
section will point to it.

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

Go only enters the internal bootstrap/packaging: `make bootstrap` uses
a stable Go 1.26.0 or newer to build the pinned tree and `make dist` uses only that
tree — a stable Go alone cannot build the distribution (the preflight
says so before touching any file). With a previous Gecko distribution,
`make build` needs neither: `GKBOOTSTRAP=/path/to/distribution make build`. Whoever receives the distribution — `bin/gecko`,
`bin/gpm`, `bin/gecko-lsp` (editor diagnostics, hover, go-to-definition and highlighting) and
`libexec/gecko` — needs no Go, Python or bash to build.

## Performance

No invented numbers: both charts below come from real measurement, with
the methodology next to them.

**Against Go** — CI fixtures ([`bench/baseline.json`](bench/baseline.json),
60 runs, median, identical SHA256 output across all three modes):

```mermaid
%%{init: {"themeVariables": {"xyChart": {"plotColorPalette": "#2563eb, #16a34a, #dc2626"}}}}%%
xychart-beta
    title "Median per CI fixture (ms, lower is better)"
    x-axis ["http Go", "http common", "http typed", "map Go", "map common", "map typed"]
    y-axis "ms" 0 --> 4.5
    bar "Go" [3.81, 0, 0, 2.70, 0, 0]
    bar "Gecko common" [0, 3.32, 0, 0, 2.35, 0]
    bar "Gecko typed" [0, 0, 3.34, 0, 0, 2.37]
```

| Fixture | Go | Gecko common | Gecko typed | Peak RSS (common) |
| --- | ---: | ---: | ---: | ---: |
| http-loopback | 3.81 ms | **3.32 ms** | 3.34 ms | 6.8 MB |
| map-heavy | 2.70 ms | **2.35 ms** | 2.37 ms | 2.0 MB |

**Against interpreters** — the same deterministic workload in all three
languages (sieve to 300k + 100k map inserts, identical output), measured
locally on 2026-12-16: process CPU time (startup included), median of 21
interleaved runs, shared Linux x86_64 VM under load — hence CPU time, not
wall clock. Gecko v1.0.0 (native binary), Node.js v24.22.1, Python 3.12.3.

```mermaid
xychart-beta
    title "Median CPU time, same workload (ms, lower is better)"
    x-axis ["Gecko native", "Node.js 24", "Python 3.12"]
    y-axis "CPU ms" 0 --> 200
    bar [7.9, 165.3, 182.8]
```

Honest caveat: this is a short workload and interpreter startup weighs on
it. The point is not “23× faster than Python” — it is that Gecko delivers
a native binary with scripting-language ergonomics, and sits in Go's range
on the CI fixtures. The CI fixtures reproduce with
`python3 bench/perf.py`; the interpreter workload was measured locally
and its script is not in the repo.

## Examples

[`examples`](examples) — pairs in [`common/`](examples/common) (inferred) and
[`typed/`](examples/typed) (explicit), mandatory-annotation variants in
[`annotated/`](examples/annotated), complete projects in
[`projects/`](examples/projects), expected output in `expected/` and the
whole suite validated by `check.sh`:

- **Language:** classes, inheritance (including cross-package), nominal
  enums, interfaces, generics, closures, try/catch, null-safety,
  template strings, exhaustive switch, loops
- **Stdlib:** HTTP, JSON, files, concurrency, collections, strings
- **Errors:** documented invalid diagnostics (`invalid/`)

## How it works

```mermaid
flowchart LR
    A[".gk sources + gecko.json"] --> B["bin/gecko<br/>staging + validation"]
    B --> C["bundled driver"]
    C --> D["patched Gecko compiler<br/>native stdlib + Go deps"]
    D --> E["linker"]
    E --> F["native executable"]
```

Full diagrams in [`diagrams/`](diagrams): architecture, build, run,
bootstrap and the `gpm` flows. Details in
[`doc/gecko-toolchain.md`](doc/gecko-toolchain.md).

## Project status

Working today: build/run/test/fmt/cache/env/version, `gpm` with a 3-question
init and `@latest` resolved to the concrete version in the manifest,
the `-fast` tier in run/test only, cross-compile, native stdlib
(332 packages + `gecko/test`), Go modules, CI with a performance gate.

In progress, no sugar-coating: the production frontend is already the
migrated Gecko one, but bootstrapping a clean checkout still uses the
stage0 overlay (deleting it requires bootstrapping from a previous
release, and no release has been published); the inherited stdlib tests
that run are a representative subset, not the whole suite; there is no
coverage report (no `-cover` flag); and the reference is `go1.28rc1`,
the Go 1.28 release candidate in freeze (pinned in
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — when 1.28 final ships, the
pin moves up.

## Documentation

- [Language syntax](doc/gecko-syntax.md)
- [Testing](doc/gecko-testing.md) — `*.test.gk`, `describe`/`it`/`expect`
- [Diagnostics](doc/gecko-diagnostics.md) — stable codes and JSON output
- [Toolchain and distribution](doc/gecko-toolchain.md) — build, bootstrap,
  `GK*` variables, validation gates
- [Examples](examples) and [diagrams](diagrams)
- [Next release notes](doc/next)

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). Bugs and proposals in
[issues](https://github.com/TheKingDevs/gecko/issues), questions in
[discussions](https://github.com/TheKingDevs/gecko/discussions).

## Security

Vulnerabilities are reported privately, never in a public issue: see
[SECURITY.md](SECURITY.md). Until the first release, only `master`
receives fixes.

## License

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
