# Gecko

**Syntax you already know. Native binary. No Go installed.**

Gecko is a compiled language with a TypeScript/Python feel — classes, ES
imports, type inference — that compiles `.gk` straight to a native
executable with the compiler shipped alongside. The standard library is
already Gecko: **278 packages** written in native Gecko syntax and shipped
in the distribution. And until there is a registry of its own, any Go
module works as a dependency, compiled next to your code.

[Versão em português](README.md) ·
[Examples](src/gecko/examples) ·
[Diagrams](diagrams) ·
[Architecture](doc/gecko-toolchain.md) ·
[Syntax](doc/gecko-syntax.md)

```gk
package main

import http from "net/http"
import fmt from "fmt"

class Greeter {
	constructor(name) {
		this.name = name
	}

	hello() {
		return fmt.Sprintf("Hello, %s!", this.name)
	}
}

func main() {
	var g = new Greeter("Gecko")
	println(g.hello())

	var scores = {"Ana": 30, "Bia": 25}
	println("Ana:", scores["Ana"], "Bia:", scores["Bia"])

	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		fmt.Fprintln(w, g.hello())
	})
	println("listening on :8080")
	http.ListenAndServe(":8080", null)
}
```

## Get started in 1 minute

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko && make dist          # self-contained distribution in dist/gecko
export PATH="$PWD/dist/gecko/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # creates gecko.json
# write the main.gk above
gecko run                      # compile and run
gecko build -o hello           # native binary, no Go on the machine
GKOS=windows GKARCH=amd64 gecko build -o hello.exe   # cross-compile
```

`make dist` is the only step that uses Go (internal bootstrap, pinned
reference tree). Whoever receives the distribution — `bin/gecko`,
`bin/gpm` and `libexec/gecko/goroot` — needs no Go, Python or bash to build.

## Why Gecko

- **`.gk` → executable, directly.** No intermediate Go, no fallback, no
  external toolchain. The patched compiler ships in the distribution.
- **Stdlib in native Gecko.** 278 shipped packages — practically the whole
  public std and all of `internal/*` — written in the language itself
  ([list](src/gecko/compiler/migrated-std.txt)).
- **Two modes, one compiler.** `common` infers everything; `typed`
  requires explicit `: Type`. Same output, you pick the rigor.
- **Go modules work today.** `gpm add github.com/...` resolves through the
  public module proxy, actually verifies checksums, and compiles `.go`
  dependencies next to your `.gk` sources.
- **Cross-compile out of the box.** `GKOS`/`GKARCH` (or `-os`/`-arch`) for
  Windows, macOS, Linux, BSD, plan9, js/wasm and more — 38 mapped and
  tested `GK*` variables (`gecko env`, `make env-check`).
- **Verified packages.** `gpm verify` re-hashes the cache and checks OSV
  vulnerabilities; `gpm audit` applies the fixes.

## Performance

No invented numbers: both charts below come from real measurement, with
the methodology next to them.

**Against Go** — CI fixtures ([`bench/baseline.json`](bench/baseline.json),
60 runs, median, identical SHA256 output across all three modes):

```mermaid
xychart-beta
    title "Median per CI fixture (ms, lower is better)"
    x-axis ["http-loopback", "map-heavy"]
    y-axis "ms" 0 --> 4.5
    bar "Go" [3.81, 2.70]
    bar "Gecko common" [3.32, 2.35]
    bar "Gecko typed" [3.34, 2.37]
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
on the CI fixtures. Run it yourself: `python3 bench/perf.py`.

## Examples

[`src/gecko/examples`](src/gecko/examples) — every example exists in
[`common/`](src/gecko/examples/common) (inferred) and
[`typed/`](src/gecko/examples/typed) (explicit), with expected output in
`expected/` and the whole suite validated by `check.sh`:

- **Language:** classes, inheritance, interfaces, generics, closures,
  try/catch, null-safety, template strings, switch, loops
- **Stdlib:** HTTP, JSON, files, concurrency, collections, strings
- **Errors:** documented invalid diagnostics (`invalid_*.gk`)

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

Working today: build/run/fmt/env, complete gpm, cross-compile, native
stdlib (278 packages), Go modules, CI with a performance gate.

In progress, no sugar-coating: migrating `cmd/*` to native Gecko
(compile, link, cgo…), stdlib `*_test.gk` tests not migrated yet,
`os/user` not shipped (the cgo tool only accepts `.go` filenames), struct
tags have no spelling in shapes, `-cover` does not parse the syntax yet,
and the reference is Go 1.28 in freeze (pinned in
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — when 1.28 final ships, the
pin moves up.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). Bugs and proposals in
[issues](https://github.com/TheKingDevs/gecko/issues), questions in
[discussions](https://github.com/TheKingDevs/gecko/discussions).

Gecko is derived from Go upstream — credit to The Go Authors and Google
LLC. BSD-style license in [LICENSE](LICENSE); see also [PATENTS](PATENTS).
[TheKingDevs](https://github.com/TheKingDevs) organization, author alisson farias.
