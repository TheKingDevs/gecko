# Direct Gecko-to-binary compiler

`compiler/` is the direct frontend integrated into the Gecko CLI. On the
supported path, `gecko build` and `gecko run` compile the real `.gk` sources
with a patched Go toolchain and produce a binary. No intermediate `.go` file,
overlay, or virtual `.go` path is generated or passed to the compiler for the
user program.

## CLI behavior

The direct frontend is the default. It discovers
`compiler/scripts/direct.sh` relative to the running `bin/gecko` executable;
`GECKO_DIRECT_SCRIPT` can override the path. To keep the legacy bridge for a
build, set `GKDIRECT=0`:

```sh
GKDIRECT=0 bin/gecko build -o /tmp/app .
```

Manifest aliases, `-module`, `-os` and `-arch` are passed through to the direct
script; they do not trigger the bridge by themselves. The CLI falls back only
when the direct script is unavailable or the direct build actually fails. Set
`GKDEBUG=direct` to print that failure and the compiler log on stderr before
the fallback runs. The fallback is silent by default. When the direct frontend
handles a build, it runs the script in `-build-only` mode and then executes the
resulting binary for `gecko run`.

Before invoking the direct script, the CLI runs the frontend validator in
memory so invalid sources produce native Gecko diagnostics. Its lowered text
is discarded; it is never written to disk or passed to the toolchain. This
covers forbidden relative imports, empty template expressions and shorthand
object entries without a colon, with the same numbered source frame used by
the bridge.

## Direct script

`compiler/scripts/direct.sh` compiles either a single `.gk` source file or a
`gecko.json` project directory. It copies the installed Go toolchain once,
applies versioned patches to the scanner, parser, `go/build` and `cmd/go`,
rebuilds `compile` and `cmd/go`, then invokes `go build` on the real `.gk`
sources.

```sh
# Single file
GECKO_DIRECT_CACHE=/tmp/opencode/gecko-direct \
  bash compiler/scripts/direct.sh compiler/testdata/direct/http.gk compiler/testdata/direct/http.out

# Multi-file project with a local package dependency
GECKO_DIRECT_CACHE=/tmp/opencode/gecko-direct \
  bash compiler/scripts/direct.sh compiler/testdata/direct/local-package \
    compiler/testdata/direct/local-package/local-package.out
```

The first invocation builds the patched toolchain; later invocations reuse it.
The cache key is derived from `compiler/patches/apply.py`, so patch changes
invalidate it automatically. `compiler/scripts/check-direct.sh` runs every file
and project fixture, compares stdout, and then runs a deterministic differential
fuzz pass that builds each generated program with both frontends and compares
stdout:

```sh
GECKO_DIRECT_CACHE=/tmp/opencode/gecko-direct \
  bash compiler/scripts/check-direct.sh
```

Set `GK_FUZZ_CASES=0` to skip the fuzz pass, or raise it for a longer run. The
latest fixture run, including alias/source-root/module/cross/named-import-type
projects and 12 fuzz cases, reported `FAIL=0` in 14s.

## Covered language surface

The patched frontend currently passes the direct fixtures for:

- typed and common declarations, parameters, results, constants and `var`,
  including unnamed result lists such as `(int, int)`;
- parenthesized control flow, `while`, `switch` with braced cases;
- native `print`/`println`, template strings, `${expr:spec}`, `quote(x)` and
  template ternaries;
- ES-style default, named and combined imports, including stdlib and local
  packages through `gecko.json` dependencies, with named imports resolving in
  type positions as well as expressions;
- `interface` data shapes and composite literals, with fields of exported
  declarations renamed to Go's exported spelling across package boundaries;
- shorthand arrays, maps and objects, including nested and annotated values;
- null safety (`?.`, `??`, `!`) through parser AST lowering and runtime helpers;
- classes, parameter properties, methods, `extends` and `super(...)`;
- `try`/`catch`/`finally` and generic functions/constraints;
- native `throw`, export visibility, pointers and callbacks;
- compound assignment on call-free names, selectors and map indexes, with a
  fixture that proves call-bearing indexes still evaluate the key twice;
- decimal, hexadecimal, fixed-point, width and quoted template specs;
- a deterministic HTTP request/response program using `net`, `net/http`, `io`,
  goroutines and a server composite literal.

All direct fixtures produce the same stdout as the current Gecko frontend.

## Measured parity

The HTTP loopback fixture was built and run against the stock Go toolchain and
the direct compiler with 5 warm-ups and 200 interleaved runs per mode. Stdout
matched at
`988d27b61063b8648588cc569fd2c61cd2df897ead395ae50e493556e8476bfc`, and peak
RSS was identical. Median build time was 406.645ms (Go) and 183.86ms (direct);
median wall time was 9.088ms (Go) and 9.217ms (direct); median CPU time was
5.806ms (Go) and 5.927ms (direct), within the noise of this IO-bound fixture.

The strict no-regression gate remains `bash examples/check.sh`, with the
map-heavy workload and no timing tolerance. It reported
`parity: gecko=334.342ms go=384.475ms output=49999995000000` and
`parity: gecko=336.189ms go=388.577ms output=49999995000000` in the final
validation. The full suite:

```sh
make build && bash examples/check.sh && make test && make build-cross && git diff --check
```

finished with `RC=0 SECONDS=170`.

## Real-project sweep

Ten of the twelve workspace roots with a manifest and `.gk` sources build
through the direct path with `GKDEBUG=direct` and no bridge fallback. The two
exceptions fail identically with `GKDIRECT=0`: swindler still uses Go-style and
grouped imports, and the Gecko repository root includes the intentionally
invalid `examples/invalid_arrow.gk`. They are source-level grammar
incompatibilities, not direct-path regressions, and no `.gk` file outside this
fork was rewritten. The ten valid projects also passed the common/typed
comparison with 5 warm-ups and 60 runs per mode: every mode produced the same
SHA256 output as its Go reference.

## Regression gate

`compiler/bench-baseline.json` records those 5-warmup/60-run common and typed
results. `make bench` rebuilds the tools, reruns the harness and fails on any
SHA256 change, any output that differs from the Go reference, a median or mean
regression above 10% + 0.25ms, or a peak RSS regression above 25% + 1MB. The
paired projects live outside this repository, so set
`BENCH_PROJECTS=/path/to/projects` when running on another machine. Each run
writes `compiler/bench-report.json`. Timing uses a tolerance because process
timing is noisy; `examples/check.sh` remains the zero-tolerance
no-slower-than-Go gate. Generating the checked-in baseline took `RC=0
SECONDS=48`.

A deliberately tampered copy of the baseline exited 1 with `BENCH_FAIL`, so the
gate is not a no-op.

`make check-direct` is the complementary fixture/fuzz gate for the direct path.

## How the patch works

`compiler/patches/apply.py` contains exact-text patches with assertions keyed to
the installed Go 1.26.11 sources. It patches the scanner/parser to read Gecko
tokens and constructs Go compiler `syntax` AST nodes directly for Gecko-only
semantics. Named imports are captured in parser state; runtime helpers are
parsed into the user file with a real file base so compiler positions remain
valid. `direct.sh` passes the fields of exported declarations through
`GECKO_EXPORTED_FIELDS`, and the lowering hook applies the bridge's capitalization
to cross-package literals and selectors. No native Gecko → `syntax` AST
converter is needed.

The lowering hook also folds `x = x + y` into the compiler's compound
assignment form when `x` is a call-free name, selector, or index expression.
For map indexes this evaluates the key and performs the lookup once instead of
twice, which is required for parity with the hand-written Go reference. The
bridge's source-level fold applies the same call-free restriction; differential
fuzzing found that an earlier bridge fold evaluated a call-bearing index key
only once, unlike Go.

`cmd/go` is rebuilt as well because the stock binary misses the injected
`fmt`/`reflect` imports and cannot discover ES-style imports. `go/build`,
`cmd/go/internal/imports`, `cmd/go/internal/fsys`, `cmd/go/internal/load`,
`cmd/go/internal/modload` and `cmd/go/internal/work` are patched so module
loading discovers real `.gk` files and ES-style imports. For directories with
Gecko sources, `load` bypasses the `.go`-only module index and uses the patched
`build.ImportDir` directly.

## Toolchain notes

The installed Go 1.26.11 toolchain is patched in place by `direct.sh`; a
separate checked-out compiler source tree is not required. Go 1.28 is not
published in this environment, so no 1.28 bootstrap is assumed. An earlier
in-memory AST spike was kept in the development fork as
`compiler/bridge/bridge_test.go`; that file is not part of this tree and only
demonstrated that the compiler frontend accepts a programmatically built AST.

## Remaining gaps

- diagnostic parity for frontend errors not yet covered by the in-memory
  validator;
- additional language coverage and fuzzing beyond the verified fixture set;
- broader end-to-end coverage before removing the bridge fallback entirely.
