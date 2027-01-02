# Testing in Gecko

`gecko test` compiles and runs the project tests with the bundled
toolchain. No Go installation is involved, and test files never enter a
normal `gecko build` or `gecko run`.

## Writing a test

Tests live in `*.test.gk` files next to the code they test, in the same
package, so they can reach private declarations without exporting them
for the tests' sake. A test file declares `Test<Name>` functions with no
parameters and no result. Inside them, `describe`, `it` and `expect`
from `gecko/test` group cases and assert:

```gk
package main

import { describe, it, expect, beforeEach } from "gecko/test"

func TestCart() {
	var cart = new Cart()
	describe("cart", () => {
		beforeEach(() => {
			cart = new Cart()
			cart.add("book", 40)
		})

		it("totals items with tax", () => {
			cart.add("pen", 10)
			expect(cart.names()).toContain("pen")
			expect(cart.checkout()).toBe(55)
		})

		it("throws on an empty cart", () => {
			var empty = new Cart()
			expect(() => { empty.checkout() }).toThrow("empty")
		})
	})
}
```

A `Test<Name>` function without `it` cases is one case by itself, which
keeps small tests small:

```gk
package pricing

import { expect } from "gecko/test"

func TestWithTax() {
	expect(withTax(100)).toBe(110)
	expect(withTax(5)).not.toBe(6)
}
```

The expanded, runnable version of both examples is in
`examples/projects/testing/`; `gecko test` there reports:

```text
.
  ✓ TestCart > cart > starts with the items added in setup (…)
  ✓ TestCart > cart > adds items and totals them with tax (…)
  ✓ TestCart > cart > does not share state between cases (…)
  ✓ TestCart > checkout > throws on an empty cart (…)
pricing
  ✓ TestWithTax (…)
Tests: 5 passed, 0 failed, 0 filtered in …
```

## The API

`gecko/test` is deliberately small. There is one way to group, one way
to name a case and one assertion entry point:

| Name | What it does |
| --- | --- |
| `describe(name, body)` | Groups cases under a name; nests. |
| `it(name, body)` | One sentence-named case. |
| `beforeEach(body)` | Setup before every case in scope. |
| `afterEach(body)` | Teardown after every case in scope, even on failure. |
| `expect(value).toBe(expected)` | Value equality: scalars by value, slices, maps and shapes by content, `NaN` equal to `NaN`. |
| `expect(value).toContain(part)` | Substring, slice/array element or map key. |
| `expect(value).toBeNull()` | The value is `null`, including a typed null. |
| `expect(fn).toThrow()` / `.toThrow("text")` | Calling `fn` throws or panics; with text, the thrown message must contain it. |
| `expect(value).not.…` | Inverts any matcher. |

There is no separate deep-equal matcher because `toBe` already compares
by value, and no mocking or snapshot framework: a fake behind an
interface or a class is plain Gecko code and stays readable. Setup that
only one case needs belongs in the case; `defer` in a `Test<Name>`
function covers teardown for the whole group.

Hooks apply to the cases declared after them in the same `describe`
(cases run as they are declared, in order), and outer hooks run before
inner ones for setup and after them for teardown.

## Running

```sh
gecko test                          # every package in the project
gecko test pricing                  # one package directory
gecko test pricing/pricing.test.gk  # one test file
gecko test -name "empty cart"       # cases whose name contains the text
gecko test -timeout 30s             # per Test<Name> function (default 10s)
gecko test -fast                    # dev-only fast tier (see below)
gecko test -sandbox                 # confine test binaries to the project filesystem
gecko run -fast                     # same tier for running the program
```

`-fast` is the dev-only fast tier. It never turns optimization off:
most of the standard library compiles without inlining (`-l`), while
your code, the runtime, internal and vendored packages and a maintained
set of hot standard packages (JSON, sha256, gzip, `fmt`, `strings`,
`sync`, `time`, `os` and friends) stay fully optimized. On a real
program (13 local packages over `net/http`, `database/sql`,
`encoding/json`, sha256 and gzip) that measured 14.3% less cold-build
CPU (115.6s to 99.1s) with runtime unchanged within noise. Disabling
inlining everywhere was faster still to build (-24.3% cold CPU) but
cost +69% runtime on a std-heavy workload and +43% on user code, which
is why the tier is selective. The trade is incremental builds: a
leaf/core change can cost more than under `-l` everywhere, because the
optimized packages still recompile at full cost when invalidated. A
program whose hot loop lives in a standard package outside the hot set
(`net/http` and `regexp` are the obvious examples) still pays `-l`
there and can run slower under `-fast`.

Semantics do not change — bounds checks, checkptr, panic/recover and
try/catch/finally unwinding behave exactly as in the optimized tier,
so a fast run that passes means the same program. It exists only on
`gecko run` and `gecko test`: `gecko build` rejects `-fast` and always
produces the optimized binary, so the fast tier can never be shipped
by accident.

`-sandbox` confines each test binary to the filesystem with Landlock
(Linux only): the project, the staging directory and a declared temp
directory (`TMPDIR` points at it) stay writable, the system stays
readable and executable, and every other path — home, caches, sibling
projects — is denied. `-sandbox-allow dir` (repeatable) names an extra
writable directory, such as a declared cache. Preparation is strict: a
kernel without Landlock refuses the run instead of running the tests
unconfined, and outside Linux the flag is an error naming the platform.
The compiler that builds the binaries is not confined; only the test
binaries are. The network is not restricted — Landlock network rules
are per-port classic TCP and an MPTCP connection crosses them — so
this is filesystem confinement, never network confinement. The same
opt-in exists for manifest scripts: `gpm run -sandbox <name>` (and the
`start`/`dev`/`build` shorthands), with the project and a declared temp
directory writable. A sandboxed script that itself calls `gecko` also
needs `-sandbox-allow` for the distribution and for the build cache,
which live outside the project; for tests, prefer `gecko test -sandbox`,
which confines only the test binaries and leaves the compiler outside
the sandbox.

The test binaries compile in parallel (bounded by `GKMAXPROCS`, else
the machine width), then cases run sequentially, package by package,
in declaration order, each package in its own native binary with the
package directory as working directory (so `testdata/…` paths resolve
as written). Sequential execution is a choice, not a missing feature:
the binary is native and fast, and a run that always executes and
reports in the same order cannot flake on shared state. A package
that fails to compile is reported in its position in that order and
the packages that did compile still run.
Concurrency inside a case is ordinary Gecko — start goroutines, wait on
channels, then assert on the test goroutine.

The exit code is honest:

- `0` — every matched case passed.
- `1` — a case failed, threw, panicked or timed out; a test package did
  not compile; no `*.test.gk` files exist; or `-name` matched nothing.

A failed expectation reports the values and the original file and line:

```text
.
  ✗ TestMath > math > fails on purpose (…)
    /path/to/project/main.test.gk:8
    expected 5 to be 6
  ✓ TestMath > math > still runs after a failure (…)
Tests: 1 passed, 1 failed, 0 filtered in …
```

A `throw` or panic that no `expect` catches fails its case with the
thrown message and the user stack frames. A case that exceeds
`-timeout` fails the package run immediately: the goroutine it leaked
cannot be trusted to keep reporting. Failures outside an `it` — in a
`describe` body or directly in a `Test<Name>` function — fail that
function; with `-name`, enclosing functions still execute so their
cases can be discovered, exactly as a `describe` body executes during
collection in other runners.

Platform selection works as in the rest of the language: a
`_linux.test.gk` / `_windows_amd64.test.gk` name suffix or a
`//go:build` (inherited directive spelling) constraint keeps a file out of runs it does not apply to.
Hidden, `bin`, `node_modules` and `testdata` directories are not
searched for tests.

## Why this shape

The design was chosen against the runners Gecko users already know:

- **Vitest/Jest** (`describe`/`it`/`expect`, hooks, sentence names,
  filter by name) is the closest fit for Gecko's style — common/typed
  modes, template strings, `throw` — and is the surface adopted here.
  What does not transfer is registration by top-level call: Gecko has
  no top-level statements, so cases are discovered from `Test<Name>`
  functions instead of executing a file for its side effects. That also
  keeps `try`/`catch` and `defer` available in the test body, which a
  closure-only design would not.
- **Go** (`TestXxx(t *testing.T)`, `t.Errorf`) is the inherited shape
  and still drives the standard library's own `*_test.gk` suites
  through an internal harness. As the user-facing API it would make a
  Go habit into a Gecko design decision: identifier-only names, a
  context object threaded everywhere, and format-string assertions in a
  language with template strings. The discovery convention is the part
  worth keeping, and it is kept.
- **Cargo** (`#[test] fn`) and **Gleam** (`*_test` functions) confirm
  that name-based discovery is the honest mechanism in a compiled
  language without macros; neither has grouping or sentence names.
- **Zig** (`test "name" {}` blocks) needs grammar Gecko does not have
  and would duplicate what `it` already says.
- **Crystal spec** is `describe`/`it` again, with the same top-level
  registration problem as Vitest.
- **Deno** (`Deno.test` plus a separate asserts module) splits naming
  from asserting; one import with both reads better.
- **Kotlin/JUnit** annotations need an annotation system Gecko does
  not have, for the same discovery a name already provides.

The result is one mechanism, not two: `Test<Name>` discovers,
`describe`/`it` name and group, `expect` asserts. The inherited
`*_test.gk` files of the standard library keep their internal harness
(`src/gecko/scripts/std-test-check.sh`) because they test the library
from inside its own tree; they are not a second user-facing API, and
`*_test.gk` files in a user project are excluded from builds like
`*.test.gk` files but are not run by `gecko test`.

## Limits

- Tests are same-package only. There is no external `foo_test` package:
  testing the public surface is what importing the package from another
  package's tests already does.
- One process per package, sequential cases, no watch mode, no
  coverage report and no benchmark runner yet. Each is a separate
  decision, not a flag on this one.
- `expect` must run on the test goroutine; a failure raised inside a
  goroutine the case spawned crashes the package binary and is
  reported as such.
- The whole project is staged for a test run, so a package that does
  not parse fails the run even when its tests were not selected.
