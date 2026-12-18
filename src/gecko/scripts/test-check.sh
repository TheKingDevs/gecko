#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# test-check.sh
#
# Fixtures for `gecko test`: a passing suite, a failing expectation, a
# throw, name filtering, timeout, no-tests honesty, test files staying
# out of normal builds, and a typed project. Everything runs through
# the built distribution with no Go on PATH; exit codes are asserted,
# not just output. Run via `make test-check` after `make dist`.
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
gecko="$root/dist/gecko/bin/gecko"
[[ -x "$gecko" ]] || { echo "test-check: run 'make dist' first" >&2; exit 1; }

tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-test-check-XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/home"
fail=0

run_gecko() { # run_gecko <dir> <args...>; prints output, returns exit code
	local dir="$1"
	shift
	(cd "$dir" && env -i HOME="$tmp/home" PATH=/usr/bin:/bin TMPDIR="$tmp" "$gecko" "$@")
}

check() { # check <name> <expected-code> <actual-code> <substring> <output>
	if [[ "$2" != "$3" ]]; then
		echo "FAIL: $1 (want exit $2, got $3)" >&2
		echo "$5" >&2
		fail=1
	elif [[ "$5" != *"$4"* ]]; then
		echo "FAIL: $1 (want substring: $4)" >&2
		echo "$5" >&2
		fail=1
	else
		echo "ok: $1"
	fi
}

new_project() { # new_project <dir> [type]
	mkdir -p "$1"
	cat >"$1/gecko.json" <<JSON
{"name":"fixture","version":"1.0.0","description":"","main":"main.gk","type":"${2:-common}","scripts":{}}
JSON
}

# 1. Passing suite: describe/it/expect, hooks, toThrow, toContain,
#    toBeNull, not, a library package and a main package.
proj="$tmp/pass"
new_project "$proj"
mkdir -p "$proj/calc"
cat >"$proj/main.gk" <<'EOF'
package main

func divide(a, b) {
	if (b == 0) {
		throw "division by zero"
	}
	return a / b
}

func main() {
	println(divide(6, 2))
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

import { describe, it, expect, beforeEach, afterEach } from "gecko/test"

func TestDivide() {
	var calls = 0
	describe("divide", () => {
		beforeEach(() => {
			calls = calls + 1
		})
		afterEach(() => {
			expect(calls).not.toBe(0)
		})

		it("divides numbers", () => {
			expect(divide(6, 2)).toBe(3)
			expect([1, 2, 3]).toContain(2)
			expect("gecko").toContain("eck")
		})

		it("throws on zero", () => {
			expect(() => { divide(1, 0) }).toThrow("zero")
			var p: *int = null
			expect(p).toBeNull()
		})
	})
}
EOF
cat >"$proj/calc/calc.gk" <<'EOF'
package calc

func sum(a: int, b: int): int {
	return a + b
}

export sum
EOF
cat >"$proj/calc/calc.test.gk" <<'EOF'
package calc

import { expect } from "gecko/test"

func TestSum() {
	expect(sum(2, 3)).toBe(5)
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "passing suite" 0 "$code" "Tests: 3 passed, 0 failed, 0 filtered" "$out"
check "passing suite names cases" 0 "$code" "TestDivide > divide > throws on zero" "$out"

# 2. Filter by substring of the full case name; a filter that matches
#    nothing is a failure, not a silent pass.
out="$(run_gecko "$proj" test -name "throws on zero" 2>&1)"
code=$?
check "name filter" 0 "$code" "Tests: 1 passed, 0 failed" "$out"
out="$(run_gecko "$proj" test -name "no such case" 2>&1)"
code=$?
check "filter matching nothing fails" 1 "$code" "no tests matched" "$out"
# The filtered count is cases, one unit everywhere: the two `it`
# cases plus the plain TestSum, not the test functions on top.
check "filter counts cases once" 1 "$code" "Tests: 0 passed, 0 failed, 3 filtered" "$out"

# 3. Path arguments limit discovery to one package.
out="$(run_gecko "$proj" test calc 2>&1)"
code=$?
check "path limits discovery" 0 "$code" "Tests: 1 passed, 0 failed" "$out"

# 4. Failing expectation: message, original location, exit 1, and the
#    next case still runs.
proj="$tmp/fail"
new_project "$proj"
cat >"$proj/main.gk" <<'EOF'
package main

func main() {
	println("fixture")
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

import { describe, it, expect } from "gecko/test"

func TestMath() {
	describe("math", () => {
		it("fails on purpose", () => {
			expect(2 + 3).toBe(6)
		})
		it("still runs after a failure", () => {
			expect(2 + 3).toBe(5)
		})
	})
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "failing expectation exits 1" 1 "$code" "expected 5 to be 6" "$out"
check "failure names the original file" 1 "$code" "main.test.gk:8" "$out"
check "next case still runs" 1 "$code" "Tests: 1 passed, 1 failed" "$out"

# 5. A throw outside expect fails the case with the thrown message and
#    a user stack frame.
proj="$tmp/throw"
new_project "$proj"
cat >"$proj/main.gk" <<'EOF'
package main

func risky() {
	throw "kaboom"
}

func main() {
	println("fixture")
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

func TestRisky() {
	risky()
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "throw fails the case" 1 "$code" "thrown: kaboom" "$out"
check "throw shows a user frame" 1 "$code" "main.gk:4" "$out"

# 6. Timeout: a hanging case fails fast instead of hanging the run.
proj="$tmp/timeout"
new_project "$proj"
cat >"$proj/main.gk" <<'EOF'
package main

func main() {
	println("fixture")
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

import time from "time"

func TestSlow() {
	time.Sleep(30 * time.Second)
}
EOF
out="$(run_gecko "$proj" test -timeout 200ms 2>&1)"
code=$?
check "timeout fails the case" 1 "$code" "timeout after 200ms" "$out"

# 6b. describe at the top level teaches the Test<Name> wrapper
#     instead of only reporting that no test functions exist.
proj="$tmp/toplevel"
new_project "$proj"
cat >"$proj/main.gk" <<'EOF'
package main

func main() {
	println("fixture")
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

import { describe, it, expect } from "gecko/test"

describe("math", () => {
	it("adds", () => {
		expect(1 + 1).toBe(2)
	})
})
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "top-level describe teaches wrapper" 1 "$code" "wrap them in func TestSomething" "$out"

# 7. No test files is an honest failure.
proj="$tmp/empty"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "no tests fails" 1 "$code" "no *.test.gk files found" "$out"

# 8. Test files never enter a normal build: their init must not run
#    and a broken test file must not break `gecko run`.
proj="$tmp/excluded"
new_project "$proj"
cat >"$proj/main.gk" <<'EOF'
package main

func main() {
	println("clean")
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

func init() {
	println("test-init-leaked")
}

func TestNothing() {
}
EOF
cat >"$proj/legacy_test.gk" <<'EOF'
package main

func init() {
	println("legacy-test-init-leaked")
}
EOF
out="$(run_gecko "$proj" run . 2>&1)"
code=$?
check "build excludes test files" 0 "$code" "clean" "$out"
if [[ "$out" == *"leaked"* ]]; then
	echo "FAIL: test file init ran during gecko run" >&2
	echo "$out" >&2
	fail=1
else
	echo "ok: test init does not leak into run"
fi

# 9. Typed projects test with explicit types.
proj="$tmp/typed"
new_project "$proj" typed
cat >"$proj/main.gk" <<'EOF'
package main

func sum(a: int, b: int): int {
	return a + b
}

func main() {
	println(sum(2, 3))
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

import { describe, it, expect } from "gecko/test"

func TestSum() {
	describe("add", () => {
		it("adds numbers", () => {
			var total: int = sum(2, 3)
			expect(total).toBe(5)
		})
	})
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "typed project" 0 "$code" "Tests: 1 passed, 0 failed" "$out"

# 10. A test function with the wrong shape is reported, not run.
proj="$tmp/shape"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
cat >"$proj/main.test.gk" <<'EOF'
package main

func TestWrong(n: int) {
	println(n)
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "wrong test shape reported" 1 "$code" "takes no parameters" "$out"

# 11. Help lists the command and its details.
out="$(run_gecko "$tmp" help 2>&1)"
code=$?
check "help lists test" 0 "$code" "Run the project tests" "$out"
out="$(run_gecko "$tmp" test --help 2>&1)"
code=$?
check "test help" 0 "$code" "gecko test — run the project tests" "$out"

if [[ "$fail" != 0 ]]; then
	echo "test-check: FAILED" >&2
	exit 1
fi
echo "test-check: ok"
