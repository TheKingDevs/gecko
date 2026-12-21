#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# test-check.sh
#
# Fixtures for `gecko test`: a passing suite, a failing expectation, a
# throw, name filtering, timeout, no-tests honesty, the dev-only fast
# tier unwinding identically, test files staying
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

# 11. The dev-only fast tier (-fast on run/test) unwinds identically:
# try/catch/finally, throw in finally, defer+recover, rethrow and a
# goroutine panic must produce the same output as the optimized tier,
# and `gecko build -fast` is rejected so it can never ship.
proj="$tmp/fast"
new_project "$proj"
cat >"$proj/main.gk" <<'EOF'
package main

func withReturn(n) {
	try {
		if (n == 0) {
			throw error("zero")
		}
		return "ok"
	} catch (e) {
		println(`catch ${e}`)
		return "caught"
	} finally {
		println("finally-return")
	}
}

func throwInFinally() {
	try {
		try {
			return "inner"
		} finally {
			throw error("from-finally")
		}
	} catch (e) {
		println(`caught ${e}`)
		return "recovered"
	}
}

func deferRecover() {
	defer println("defer-1")
	defer func() {
		var r = recover()
		println(`recover ${r}`)
	}()
	defer println("defer-3")
	panic("boom")
}

func goroutinePanic() {
	var ch = make(chan string, 1)
	go func() {
		defer func() {
			var r = recover()
			ch <- `goroutine recover ${r}`
		}()
		panic("gboom")
	}()
	println(<-ch)
}

func unwind() {
	println(withReturn(1))
	println(withReturn(0))
	println(throwInFinally())
	deferRecover()
	println("after-defer")
	goroutinePanic()
	println("done")
}

func main() {
	unwind()
}
EOF
cat >"$proj/main.test.gk" <<'EOF'
package main

import { expect } from "gecko/test"

func TestUnwind() {
	expect(withReturn(1)).toBe("ok")
	expect(withReturn(0)).toBe("caught")
	expect(throwInFinally()).toBe("recovered")
}
EOF
expected="finally-return
ok
catch zero
finally-return
caught
caught from-finally
recovered
defer-3
recover boom
defer-1
after-defer
goroutine recover gboom
done"
out="$(run_gecko "$proj" run 2>&1)"
code=$?
check "unwind optimized" 0 "$code" "done" "$out"
if [[ "$out" != "$expected" ]]; then
	echo "FAIL: unwind optimized output differs" >&2
	echo "$out" >&2
	fail=1
fi
out="$(run_gecko "$proj" run -fast 2>&1)"
code=$?
check "unwind fast" 0 "$code" "done" "$out"
if [[ "$out" != "$expected" ]]; then
	echo "FAIL: unwind fast output differs from optimized" >&2
	echo "$out" >&2
	fail=1
else
	echo "ok: fast tier unwinds identically"
fi
out="$(run_gecko "$proj" test -fast 2>&1)"
code=$?
check "fast test" 0 "$code" "Tests: 1 passed, 0 failed" "$out"
out="$(run_gecko "$proj" build -fast 2>&1)"
code=$?
check "build rejects -fast" 1 "$code" "-fast is dev-only" "$out"


# 12. Help lists the command and its details.
out="$(run_gecko "$tmp" help 2>&1)"
code=$?
check "help lists test" 0 "$code" "Run the project tests" "$out"
out="$(run_gecko "$tmp" test --help 2>&1)"
code=$?
check "test help" 0 "$code" "gecko test — run the project tests" "$out"

# 13. Many packages: binaries compile in parallel, then run
# sequentially in package order. A package that does not compile and
# a package whose test fails are reported in their sorted positions,
# the packages around them still run, and labels whose sanitized
# binary names would collide (a-b and a/b) do not race. The same
# holds under -fast.
proj="$tmp/multi"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
for pkg in a-b a/b aaa ddd; do
	mkdir -p "$proj/$pkg"
	name="$(basename "$pkg" | tr -d -)"
	printf 'package %s\n\nfunc value() {\n\treturn 1\n}\n' "$name" >"$proj/$pkg/$name.gk"
	printf 'package %s\n\nimport { expect } from "gecko/test"\n\nfunc TestValue() {\n\texpect(value()).toBe(1)\n}\n' "$name" >"$proj/$pkg/$name.test.gk"
done
mkdir -p "$proj/bbb" "$proj/ccc"
printf 'package bbb\n\nfunc broken() {\n\treturn missingSymbol()\n}\n' >"$proj/bbb/bbb.gk"
printf 'package bbb\n\nimport { expect } from "gecko/test"\n\nfunc TestBroken() {\n\texpect(broken()).toBe(1)\n}\n' >"$proj/bbb/bbb.test.gk"
printf 'package ccc\n\nfunc value() {\n\treturn 2\n}\n' >"$proj/ccc/ccc.gk"
printf 'package ccc\n\nimport { expect } from "gecko/test"\n\nfunc TestValue() {\n\texpect(value()).toBe(1)\n}\n' >"$proj/ccc/ccc.test.gk"
for mode in "" "-fast"; do
	out="$(run_gecko "$proj" test $mode 2>&1)"
	code=$?
	check "multi-package counts $mode" 1 "$code" "Tests: 4 passed, 2 failed, 0 filtered" "$out"
	check "multi-package compile failure in place $mode" 1 "$code" "bbb: test package does not compile" "$out"
	# Label lines appear in sorted package order, whatever order
	# compilation finished in.
	positions=""
	for label in "a-b" "a/b" "aaa" "bbb" "ccc" "ddd"; do
		line="$(grep -n "^$label\$" <<<"$out" | head -1 | cut -d: -f1)"
		positions="$positions ${line:-0}"
	done
	ordered=1
	prev=0
	for line in $positions; do
		[[ "$line" -gt "$prev" ]] || ordered=0
		prev="$line"
	done
	if [[ "$ordered" == 1 ]]; then
		echo "ok: multi-package output order $mode"
	else
		echo "FAIL: multi-package output order $mode (label lines:$positions)" >&2
		echo "$out" >&2
		fail=1
	fi
done

# 14. Diagnostics battery: the evaluated error cases render the same
# headline in text and as one JSON object per diagnostic with -json
# (schemaVersion 1). The incompatible-types case carries the stable
# code GK1024 with expected/received/help in both forms.
proj="$tmp/diag"
new_project "$proj"
diag_case() { # diag_case <name> <source> <text-substring> <json-substring>
	printf '%s' "$2" >"$proj/main.gk"
	out="$(run_gecko "$proj" build 2>&1)"
	code=$?
	check "diag $1 text" 1 "$code" "$3" "$out"
	out="$(run_gecko "$proj" build -json 2>&1)"
	code=$?
	check "diag $1 json" 1 "$code" "$4" "$out"
}
diag_case type-print 'package main

func main() {
	var age: int = "twenty"
	println(age)
}
' 'error[GK1024]: incompatible types in age' '"code":"GK1024","message":"incompatible types in age","file":"main.gk","line":4,"column":17,"endColumn":25,"expected":"int","received":"string","help":"convert the value to an integer'
diag_case null 'package main

interface User { name: string }

func main() {
	var user: User? = null
	println(user.name)
}
' "use 'user?.name'" '"schemaVersion":1,"severity":"error","message":"\"user\" is always null here'
diag_case enum 'package main

enum Color { Red, Green, Blue }

func main() {
	var c: Color = Color.Red
	switch (c) {
	case Color.Red: { println("r") }
	case Color.Green: { println("g") }
	}
}
' 'missing Color.Blue' 'switch over Color is not exhaustive: missing Color.Blue'
diag_case loop-old 'package main

func main() {
	for () { break }
}
' "use 'for (true) { ... }'" 'for () is not an infinite loop'
diag_case boolean 'package main

func main() {
	var ok: boolean = true
	println(ok)
}
' 'boolean is not a type in Gecko: use bool' '"message":"boolean is not a type in Gecko: use bool"'
diag_case export 'package main

export { missing }

func main() {}
' 'cannot export "missing"' 'cannot export \"missing\"'
diag_case undefined 'package main

func main() {
	println(nope)
}
' 'undefined: nope' '"message":"undefined: nope'
diag_case span-string 'package main

func f(): int {
	return "twenty"
}

func main() { println(f()) }
' 'error[GK1024]: cannot use "twenty" as int' '"code":"GK1024"'
diag_case selector 'package main

class Dog {
	speak() { println("au") }
}

func main() {
	var d = new Dog()
	d.speek()
}
' 'has no field or method "speek"' 'has no field or method \"speek\"'
diag_case syntax-eof 'package main

func main( {
' 'missing function body' '"message":"missing function body"'
diag_case cannot-use 'package main

func take(n: int) {}

func main() {
	take("x")
}
' 'error[GK1024]: cannot use "x" as int' '"expected":"int","received":"string"'
# Multiple driver errors: JSON is one object per line.
printf 'package main\n\nfunc main() {\n\tprintln(nope)\n\tprintln(alsono)\n}\n' >"$proj/main.gk"
out="$(run_gecko "$proj" build -json 2>&1)"
code=$?
lines="$(grep -c '^{"schemaVersion":1' <<<"$out")"
if [[ "$code" == 1 && "$lines" -ge 2 ]]; then
	echo "ok: diag multiple json lines"
else
	echo "FAIL: diag multiple json lines (exit $code, $lines objects)" >&2
	echo "$out" >&2
	fail=1
fi
# gecko test -json: compile diagnostics as JSON, results stay text.
printf 'package main\n\nfunc main() {}\n' >"$proj/main.gk"
printf 'package main\n\nimport { expect } from "gecko/test"\n\nfunc TestBroken() {\n\texpect(missingSymbol()).toBe(1)\n}\n' >"$proj/main.test.gk"
out="$(run_gecko "$proj" test -json 2>&1)"
code=$?
check "diag test json" 1 "$code" '"schemaVersion":1,"severity":"error","message":"undefined: missingSymbol' "$out"
rm -f "$proj/main.test.gk"

if [[ "$fail" != 0 ]]; then
	echo "test-check: FAILED" >&2
	exit 1
fi
echo "test-check: ok"
