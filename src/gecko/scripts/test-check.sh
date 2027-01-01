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

# 6a. A forged summary on stdout does not count: counts travel
#     through the summary file, so printing one and exiting early is
#     a failure, never 99 passes.
proj="$tmp/forged"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
cat >"$proj/main.test.gk" <<'EOF'
package main

import os from "os"

func TestFake() {
	println("gecko-test: passed=99 failed=0 filtered=0 time=1ms")
	os.Exit(0)
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "forged stdout summary rejected" 1 "$code" "before reporting" "$out"
check "forged stdout summary not counted" 1 "$code" "Tests: 0 passed, 1 failed" "$out"

# 6a2. Even a summary written to the channel must agree with the
#      exit code and parse strictly: a non-zero exit reporting zero
#      failures, and a non-numeric count, are both failures.
proj="$tmp/inconsistent"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
cat >"$proj/main.test.gk" <<'EOF'
package main

import os from "os"

func TestFake() {
	os.WriteFile(os.Getenv("GECKO_TEST_SUMMARY_FILE"), []byte("gecko-test: passed=1 failed=0 filtered=0 time=1ms\n"), 0o600)
	os.Exit(1)
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "exit 1 with zero failures rejected" 1 "$code" "reported no failures" "$out"
cat >"$proj/main.test.gk" <<'EOF'
package main

import os from "os"

func TestFake() {
	os.WriteFile(os.Getenv("GECKO_TEST_SUMMARY_FILE"), []byte("gecko-test: passed=abc failed=0 filtered=0 time=1ms\n"), 0o600)
	os.Exit(0)
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "non-numeric count rejected, not zero" 1 "$code" "before reporting" "$out"
check "non-numeric count not counted as pass" 1 "$code" "Tests: 0 passed, 1 failed" "$out"

# 6a3. A binary stuck outside any Test function (here: init) is
#      killed by the CLI's global deadline instead of hanging the
#      run past -timeout forever.
proj="$tmp/inithang"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
cat >"$proj/main.test.gk" <<'EOF'
package main

import time from "time"

func init() {
	time.Sleep(30 * time.Second)
}

func TestOk() {
}
EOF
start_s=$SECONDS
out="$(run_gecko "$proj" test -timeout 200ms 2>&1)"
code=$?
elapsed=$((SECONDS - start_s))
check "init hang killed by global deadline" 1 "$code" "timed out after" "$out"
if [[ "$elapsed" -lt 25 ]]; then
	echo "ok: init hang bounded (${elapsed}s)"
else
	echo "FAIL: init hang bounded (${elapsed}s)" >&2
	fail=1
fi

# 6a4. Flooding output is capped, not buffered without bound, and
#      the counts stay exact through the summary channel.
proj="$tmp/flood"
new_project "$proj"
printf 'package main\n\nfunc main() {\n\tprintln("fixture")\n}\n' >"$proj/main.gk"
cat >"$proj/main.test.gk" <<'EOF'
package main

import strings from "strings"

func TestFlood() {
	println(strings.Repeat("x", 20000000))
}
EOF
out="$(run_gecko "$proj" test 2>&1)"
code=$?
check "flood output truncated" 0 "$code" "output truncated at 8388608 bytes" "$out"
check "flood counts stay exact" 0 "$code" "Tests: 1 passed, 0 failed" "$out"
if [[ "${#out}" -lt 10000000 ]]; then
	echo "ok: flood output bounded (${#out} bytes)"
else
	echo "FAIL: flood output bounded (${#out} bytes)" >&2
	fail=1
fi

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
# (schemaVersion 1). Every catalog code (doc/gecko-diagnostics.md)
# is proved in both forms here: error[GKxxxx] in the text headline
# and "code":"GKxxxx" in the JSON object. The incompatible-types
# case also carries expected/received/help in both forms, and the
# span cases pin the underlined token (string literal, selector
# member) through the caret run and endColumn.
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
' 'error[GK1003]: "user" is always null here' '"code":"GK1003","message":"\"user\" is always null here'
diag_case enum 'package main

enum Color { Red, Green, Blue }

func main() {
	var c: Color = Color.Red
	switch (c) {
	case Color.Red: { println("r") }
	case Color.Green: { println("g") }
	}
}
' 'error[GK1004]: switch over Color is not exhaustive: missing Color.Blue' '"code":"GK1004","message":"switch over Color is not exhaustive: missing Color.Blue'
diag_case loop-old 'package main

func main() {
	for () { break }
}
' 'error[GK1009]: for () is not an infinite loop' '"code":"GK1009","message":"for () is not an infinite loop'
diag_case boolean 'package main

func main() {
	var ok: boolean = true
	println(ok)
}
' 'error[GK1008]: boolean is not a type in Gecko: use bool' '"code":"GK1008","message":"boolean is not a type in Gecko: use bool"'
diag_case export 'package main

export { missing }

func main() {}
' 'error[GK1005]: cannot export "missing"' '"code":"GK1005","message":"cannot export \"missing\"'
diag_case undefined 'package main

func main() {
	println(nope)
}
' 'error[GK1002]: undefined: nope' '"code":"GK1002","message":"undefined: nope'
diag_case span-string 'package main

func f(): int {
	return "twenty"
}

func main() { println(f()) }
' '^^^^^^^^' '"code":"GK1024","message":"cannot use \"twenty\" as int: it has type string; return a int or change the declared result type","file":"main.gk","line":4,"column":9,"endColumn":17'
diag_case selector 'package main

class Dog {
	speak() { println("au") }
}

func main() {
	var d = new Dog()
	d.speek()
}
' 'error[GK1007]: *Dog has no field or method "speek"' '"code":"GK1007","message":"*Dog has no field or method \"speek\" (in d.speek): check the spelling, or declare speek on Dog","file":"main.gk","line":9,"column":3,"endColumn":9'
diag_case syntax-eof 'package main

func main( {
' 'error[GK1001]: missing function body' '"code":"GK1001","message":"missing function body"'
diag_case cannot-use 'package main

func take(n: int) {}

func main() {
	take("x")
}
' 'error[GK1024]: cannot use "x" as int' '"expected":"int","received":"string"'
diag_case arity 'package main

func take(n: int) {}

func main() {
	take(1, 2)
}
' 'error[GK1006]: take expects 1 argument' '"code":"GK1006","message":"take expects 1 argument'
diag_case import-missing 'package main

import nope from "nope/nope"

func main() {
	println(nope.X)
}
' 'error[GK1010]: cannot find package "nope/nope"' '"code":"GK1010","message":"cannot find package \"nope/nope\"'
diag_case redeclared 'package main

func f() {}
func f() {}

func main() { f() }
' 'error[GK1011]: "f" is already declared' '"code":"GK1011","message":"\"f\" is already declared'
diag_case const-assign 'package main

const limit = 3

func main() {
	limit = 4
	println(limit)
}
' 'error[GK1012]: syntax error: cannot assign to const "limit"' '"code":"GK1012","message":"syntax error: cannot assign to const \"limit\"'
diag_case readonly-assign 'package main

class Person {
	constructor(readonly name: string) {}
}

func main() {
	var p = new Person("Ana")
	p.name = "Bia"
	println(p.name)
}
' 'error[GK1012]: name is readonly in class Person' '"code":"GK1012","message":"name is readonly in class Person'
diag_case conversion 'package main

func main() {
	var xs = []int{1}
	var n = int(xs)
	println(n)
}
' 'error[GK1013]: cannot convert xs to int' '"code":"GK1013","message":"cannot convert xs to int'
diag_case missing-return 'package main

func f(n: int): int {
	if (n > 0) { return n }
}

func main() { println(f(1)) }
' 'error[GK1014]: missing return' '"code":"GK1014","message":"missing return'
diag_case void-value 'package main

func noop(): void { println("x") }

func main() {
	var x = noop()
	println(x)
}
' 'error[GK1015]: noop() (no value) used as value' '"code":"GK1015","message":"noop() (no value) used as value'
diag_case enum-variant 'package main

enum Color { Red, Green, Blue }

func main() {
	var c: Color = Color.Purple
	println(c)
}
' 'error[GK1004]: Color has no variant Purple' '"code":"GK1004","message":"Color has no variant Purple'
diag_case loop-range-old 'package main

func main() {
	var xs = []int{1, 2}
	for (var i, v = range xs) { println(i, v) }
}
' 'error[GK1009]: for (var key, value = range xs) is not Gecko syntax' '"code":"GK1009","message":"for (var key, value = range xs) is not Gecko syntax'
diag_case syntax-short-decl 'package main

func main() {
	x := 1
	println(x)
}
' "error[GK1001]: ':=' is not Gecko syntax" '"code":"GK1001","message":"'"'"':='"'"' is not Gecko syntax'
diag_case any-unresolved 'package main

func pick(flag) {
	if (flag) { return 1 }
	return "um"
}

func main() { println(pick(true) + 1) }
' 'error[GK1024]: cannot combine any and int in pick(true) + 1: one side is any, so its type was never declared or resolved; annotate the parameter or result it comes from' '"code":"GK1024","message":"cannot combine any and int in pick(true) + 1: one side is any'
diag_case include-form 'package main

import embed, { include } from "embed"

var logo: []byte = include("assets/logo.txt")

func main() { println(string(logo)) }
' 'error[GK1001]: include is only valid as a typed package-level const' '"code":"GK1001","message":"include is only valid as a typed package-level const'
diag_case include-type 'package main

import embed, { include } from "embed"

const logo: int = include("assets/logo.txt")

func main() { println(logo) }
' 'error[GK1024]: include requires an annotated type of []byte, string or embed.FS' '"code":"GK1024","message":"include requires an annotated type of []byte, string or embed.FS'
diag_case include-cardinality 'package main

import embed, { include } from "embed"

const logo: string = include("a.txt", "b.txt")

func main() { println(logo) }
' 'error[GK1006]: include for logo takes exactly one pattern' '"code":"GK1006","message":"include for logo takes exactly one pattern'
diag_case include-pattern 'package main

import embed, { include } from "embed"

const logo: []byte = include("../secret.txt")

func main() { println(string(logo)) }
' 'error[GK1001]: invalid include pattern "../secret.txt" in logo' '"code":"GK1001","message":"invalid include pattern \"../secret.txt\" in logo'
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
check "diag test json" 1 "$code" '"schemaVersion":1,"severity":"error","code":"GK1002","message":"undefined: missingSymbol' "$out"
rm -f "$proj/main.test.gk"

# 15. Cache info/clean and opt-in strip.
cache_home="$tmp/cachehome"
mkdir -p "$cache_home/.cache/gecko/build/ab" "$cache_home/.cache/gecko/direct/x" \
	"$cache_home/.cache/gecko/modules/pkg" "$cache_home/.cache/gecko/bootstrap-build"
head -c 2000000 /dev/zero >"$cache_home/.cache/gecko/build/ab/entry"
head -c 500000 /dev/zero >"$cache_home/.cache/gecko/direct/x/tool"
head -c 700000 /dev/zero >"$cache_home/.cache/gecko/modules/pkg/mod"
head -c 300000 /dev/zero >"$cache_home/.cache/gecko/bootstrap-build/b"
ln -s /etc "$cache_home/.cache/gecko/build/link-out"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" "$gecko" cache info 2>&1)"
code=$?
check "cache info" 0 "$code" "build         1.9 MiB" "$out"
check "cache info seed" 0 "$code" "seed" "$out"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean" 0 "$code" "Freed 2.4 MiB" "$out"
if [[ -f "$cache_home/.cache/gecko/modules/pkg/mod" && -f "$cache_home/.cache/gecko/bootstrap-build/b" \
	&& ! -e "$cache_home/.cache/gecko/build/ab/entry" && ! -e "$cache_home/.cache/gecko/direct/x/tool" ]]; then
	echo "ok: cache clean leaves modules and bootstrap"
else
	echo "FAIL: cache clean leaves modules and bootstrap" >&2
	fail=1
fi
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean empty" 0 "$code" "already empty" "$out"
out="$(env -i HOME="$tmp/nohome" PATH=/usr/bin:/bin TMPDIR="$tmp" "$gecko" cache info 2>&1)"
code=$?
check "cache info missing" 0 "$code" "total             0 B" "$out"
for unsafe in "/" "$cache_home" "relative/path"; do
	out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$unsafe" "$gecko" cache clean 2>&1)"
	code=$?
	check "cache clean refuses $unsafe" 1 "$code" "refusing to clean build cache" "$out"
done
mkdir -p "$tmp/realcache"
ln -s "$tmp/realcache" "$tmp/linkcache"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$tmp/linkcache" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean refuses symlink" 1 "$code" "it is a symlink" "$out"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE=off "$gecko" cache clean 2>&1)"
code=$?
check "cache clean off" 0 "$code" "disabled by GKCACHE=off" "$out"
# GKCACHE naming an arbitrary directory is refused, not emptied.
mkdir -p "$tmp/docs"
printf 'keep\n' >"$tmp/docs/keep.txt"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$tmp/docs" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean refuses arbitrary GKCACHE" 1 "$code" "does not look like a Gecko build cache" "$out"
if [[ -f "$tmp/docs/keep.txt" ]]; then
	echo "ok: arbitrary GKCACHE left untouched"
else
	echo "FAIL: arbitrary GKCACHE left untouched" >&2
	fail=1
fi
# A bare "gecko" directory name (a checkout) is not a cache shape.
mkdir -p "$tmp/gecko"
printf 'keep\n' >"$tmp/gecko/keep.txt"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$tmp/gecko" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean refuses bare gecko directory" 1 "$code" "does not look like a Gecko build cache" "$out"
if [[ -f "$tmp/gecko/keep.txt" ]]; then
	echo "ok: bare gecko directory left untouched"
else
	echo "FAIL: bare gecko directory left untouched" >&2
	fail=1
fi
# A cache that does not exist yet cleans successfully.
out="$(env -i HOME="$tmp/nohome2" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$tmp/missing/cache-gecko" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean missing cache succeeds" 0 "$code" "already empty" "$out"
# A GKCACHE named for the cache, and one carrying the driver's
# marker files, both clean normally.
mkdir -p "$tmp/custom/cache-gecko" "$tmp/plaincache"
head -c 1000 /dev/zero >"$tmp/custom/cache-gecko/entry"
head -c 1000 /dev/zero >"$tmp/plaincache/entry"
printf 'trim\n' >"$tmp/plaincache/trim.txt"
printf 'cache\n' >"$tmp/plaincache/README"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$tmp/custom/cache-gecko" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean cache-gecko segment" 0 "$code" "freed" "$out"
out="$(env -i HOME="$cache_home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKCACHE="$tmp/plaincache" "$gecko" cache clean 2>&1)"
code=$?
check "cache clean marker files" 0 "$code" "freed" "$out"
if [[ ! -e "$tmp/custom/cache-gecko/entry" && ! -e "$tmp/plaincache/entry" ]]; then
	echo "ok: named and marked caches emptied"
else
	echo "FAIL: named and marked caches emptied" >&2
	fail=1
fi
out="$(run_gecko "$tmp" cache bogus 2>&1)"
code=$?
check "cache unknown action" 1 "$code" "unknown cache action" "$out"

strip_proj="$tmp/stripproj"
new_project "$strip_proj"
cat >"$strip_proj/main.gk" <<'EOF'
package main

import http from "net/http"
import json from "encoding/json"

func main() {
	var data, _ = json.Marshal(map[string]string{"hello": "gecko"})
	println(string(data))
	println(http.MethodGet)
}
EOF
out="$(run_gecko "$strip_proj" build -o "$tmp/plain" 2>&1)"; code=$?
check "strip plain build" 0 "$code" "built" "$out"
out="$(run_gecko "$strip_proj" build -o "$tmp/plain2" 2>&1)"; code=$?
check "strip plain rebuild" 0 "$code" "built" "$out"
out="$(run_gecko "$strip_proj" build -strip -o "$tmp/stripped" 2>&1)"; code=$?
check "strip build" 0 "$code" "built" "$out"
plain_size="$(stat -c%s "$tmp/plain")"
stripped_size="$(stat -c%s "$tmp/stripped")"
if [[ "$stripped_size" -lt "$plain_size" ]]; then
	echo "ok: strip smaller ($plain_size -> $stripped_size)"
else
	echo "FAIL: strip smaller ($plain_size -> $stripped_size)" >&2
	fail=1
fi
if cmp -s "$tmp/plain" "$tmp/plain2"; then
	echo "ok: plain build deterministic"
else
	echo "FAIL: plain build deterministic" >&2
	fail=1
fi
out="$("$tmp/stripped" 2>&1)"; code=$?
check "stripped binary runs" 0 "$code" '{"hello":"gecko"}' "$out"
out="$(run_gecko "$strip_proj" run -strip 2>&1)"; code=$?
check "run rejects strip" 1 "$code" "-strip is for the shipped binary" "$out"

# Test discovery selection: a bare platform name is not a suffix
# (windows.test.gk runs everywhere), _windows/_zos suffixes select
# their platform (zos is a known GOOS), release constraints hold up
# to the pinned go1.28 and skip later ones, and a malformed
# constraint is an error naming the file instead of a silent skip.
disc="$tmp/discovery"
new_project "$disc"
printf 'package main\n\nfunc main() { println("disc") }\n' >"$disc/main.gk"
for spec in "windows:TestWindowsName:1" "x_windows:TestWindowsOnly:2" \
		"x_zos:TestZosOnly:2" "future:TestFuture:2"; do
	name="${spec%%:*}"; rest="${spec#*:}"; fn="${rest%%:*}"; want="${rest##*:}"
	mkdir -p "$disc/$name"
	printf 'package %s\n' "$name" >"$disc/$name/lib.gk"
	if [[ "$name" == "future" ]]; then
		printf '//go:build go1.99\n' >"$disc/$name/$name.test.gk"
	else
		: >"$disc/$name/$name.test.gk"
	fi
	cat >>"$disc/$name/$name.test.gk" <<EOF
package $name

import { expect } from "gecko/test"

func $fn() { expect(1).toBe($want) }
EOF
done
mkdir -p "$disc/rel"
printf 'package rel\n' >"$disc/rel/lib.gk"
cat >"$disc/rel/rel.test.gk" <<'EOF'
//go:build go1.28
package rel

import { expect } from "gecko/test"

func TestRelease() { expect(1).toBe(1) }
EOF
out="$(run_gecko "$disc" test 2>&1)"; code=$?
check "discovery suffix and release selection" 0 "$code" "Tests: 2 passed, 0 failed" "$out"
mkdir -p "$disc/bad"
printf 'package bad\n' >"$disc/bad/lib.gk"
cat >"$disc/bad/bad.test.gk" <<'EOF'
//go:build linux &&
package bad

import { expect } from "gecko/test"

func TestBad() { expect(1).toBe(1) }
EOF
out="$(run_gecko "$disc" test 2>&1)"; code=$?
check "malformed build constraint errors" 1 "$code" "malformed //go:build constraint" "$out"

# A main package mentioned in a comment or string is not a second
# main package; the default output lands beside the manifest even
# when building from a subdirectory; and the run/test programs
# inherit the caller's environment, not the compiler driver's.
env_proj="$tmp/runenv"
new_project "$env_proj"
mkdir -p "$env_proj/sub"
cat >"$env_proj/main.gk" <<'EOF'
package main

import os from "os"

// package main with func main() is documented here, not declared.
var doc = "package main func main() in a string"

func main() {
	println("GOROOT=[" + os.Getenv("GOROOT") + "] GOFLAGS=[" + os.Getenv("GOFLAGS") + "] " + doc)
}
EOF
cat >"$env_proj/main.test.gk" <<'EOF'
package main

import osenv from "os"
import { expect } from "gecko/test"

func TestNoDriverEnv() {
	expect(osenv.Getenv("GOROOT")).toBe("")
	expect(osenv.Getenv("GOFLAGS")).toBe("")
}
EOF
out="$(cd "$env_proj" && env -i HOME="$tmp/home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKFLAGS=-trimpath "$gecko" run 2>&1)"; code=$?
check "run inherits caller env only" 0 "$code" "GOROOT=[] GOFLAGS=[]" "$out"
out="$(cd "$env_proj" && env -i HOME="$tmp/home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKFLAGS=-trimpath "$gecko" test 2>&1)"; code=$?
check "test inherits caller env only" 0 "$code" "Tests: 1 passed, 0 failed" "$out"
out="$(run_gecko "$env_proj/sub" build 2>&1)"; code=$?
check "subdir build succeeds" 0 "$code" "built" "$out"
if [[ -x "$env_proj/bin/fixture" && ! -e "$env_proj/sub/bin" ]]; then
	echo "ok: default output beside the manifest"
else
	echo "FAIL: default output beside the manifest" >&2
	fail=1
fi

# -json parses as a real boolean: =1 enables, a later =false wins.
out="$(run_gecko "$tmp" test -json=1 2>&1)"; code=$?
check "-json=1 renders JSON" 1 "$code" '"schemaVersion":1' "$out"
out="$(run_gecko "$tmp" test -json -json=false 2>&1)"; code=$?
check "-json=false renders text" 1 "$code" "gecko: gecko.json is required" "$out"

# cache help with an extra argument is an error, not help.
out="$(run_gecko "$tmp" cache --help extra 2>&1)"; code=$?
check "cache --help extra errors" 1 "$code" "cache help takes no extra argument" "$out"


if [[ "$fail" != 0 ]]; then
	echo "test-check: FAILED" >&2
	exit 1
fi
echo "test-check: ok"
