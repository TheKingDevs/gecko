#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Parity gate for the migrated compiler frontend
# (src/cmd/compile/internal/syntax/*.gk, written in Gecko), which is
# the production frontend: make dist builds the shipped compile tool
# from it with a stage0 toolchain (stock tree plus the overlay in
# src/gecko/compiler/overlay, kept only as the bootstrap frontend a
# clean checkout can build with the stock reference compiler).
#
# The migrated syntax package carries the whole language core:
# scanner and tokens, the while loop, typed declarations,
# parenthesized headers and ES imports with manifest alias and
# source-root short import resolution, null-safety lowering,
# templates and print/error/throw, try/catch/finally with its
# control-flow frame, bare loop variable scope resolution and
# common-mode type inference for untyped parameters and missing
# result lists, classes and inheritance with the package graph that
# carries a hierarchy across files and packages, nominal enums with
# switch exhaustiveness, and arrow functions.
# This gate rebuilds a compile tool whose syntax package is the
# migrated one and runs it and the shipped production compile over
# the same programs:
#
#   parity fixtures   both compilers accept the program
#   pending fixtures  production accepts; the rebuilt frontend must
#                     reject instead of silently compiling something
#                     else, with a clear "not yet supported" diagnostic
#                     where the parser can name the missing piece
#   invalid fixtures  both compilers reject with the same diagnostic
#
# There are no pending fixtures: every construct the stage0 overlay
# understands is parity here, which is what allows production to be
# the migrated frontend. A new language slice must land in both
# frontends (stage0 has to keep building the migrated one and the
# shipped std) and prove it with fixtures in this gate.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd)"
dist="${GECKO_DIST_DIR:-$root/dist/gecko}"
[[ -x "$dist/bin/gecko" ]] || { echo "check-migrated-frontend: run 'make dist' first" >&2; exit 1; }
command -v go >/dev/null || { echo "check-migrated-frontend: internal bootstrap Go toolchain not found on PATH" >&2; exit 1; }
stock="$(go env GOROOT)"
pinned="$(tr -d '[:space:]' < "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION")"
actual="$(go version | awk '{print $3}')"
[[ "$actual" == "$pinned" ]] || {
	echo "check-migrated-frontend: bootstrap is $actual, overlay pin is $pinned" >&2
	exit 1
}
host_triplet="$(go env GOHOSTOS)_$(go env GOHOSTARCH)"
production_compile="$dist/libexec/gecko/pkg/tool/$host_triplet/compile"
[[ -x "$production_compile" ]] || { echo "check-migrated-frontend: no production compile at $production_compile" >&2; exit 1; }

work="$(mktemp -d "${XDG_CACHE_HOME:-$HOME/.cache}/gecko-migrated-frontend.XXXXXX")"
trap 'rm -rf "$work"' EXIT
export TMPDIR="$work/tmp"
mkdir -p "$TMPDIR" "$work/home"

# Disposable distribution copy populated with the stock cmd tree; the
# migrated syntax sources replace their stock counterparts, exactly as
# migrated std packages replace theirs in build-dist.sh.
cp -a --no-preserve=ownership "$dist" "$work/dist"
goroot="$work/dist/libexec/gecko"
mkdir -p "$goroot/src/cmd"
cp -a --no-preserve=ownership \
	"$stock/src/cmd/compile" "$stock/src/cmd/internal" "$stock/src/cmd/vendor" \
	"$goroot/src/cmd/"
chmod -R u+w "$work/dist"
for src in "$root"/src/cmd/compile/internal/syntax/*.gk; do
	case "$src" in *_test.gk) continue ;; esac
	cp "$src" "$goroot/src/cmd/compile/internal/syntax/"
	rm -f "$goroot/src/cmd/compile/internal/syntax/$(basename "${src%.gk}").go"
done
# The migrated compile is built by the distribution driver, so its
# runtime reports the Gecko release version, while the driver passes
# the bootstrap version it was built with and the compile tool
# refuses the mismatch. The production compile is built before the
# migrated std is materialized and never sees this. Align the
# disposable copy's runtime version with the bootstrap so the
# migrated compile can also serve
# as the distribution's compile tool for the program proof below;
# nothing outside the disposable copy changes.
# A release tree carries its version in VERSION (go1.28rc1); a devel
# tree has none and reports the full devel string in `go version`.
if [[ -f "$stock/VERSION" ]]; then
	goversion="$(head -n 1 "$stock/VERSION" | tr -d '[:space:]')"
else
	goversion="$(go version | awk '{print $3, $4, $5, $6, $7, $8, $9}')"
fi
sed -i "s|const geckoVersion = \"gecko1.0.0\"|const geckoVersion = \"$goversion\"|" \
	"$goroot/src/runtime/extern.gk"
grep -Fq "const geckoVersion = \"$goversion\"" "$goroot/src/runtime/extern.gk" || {
	echo "check-migrated-frontend: could not align disposable runtime version" >&2
	exit 1
}

echo "check-migrated-frontend: building compile with migrated syntax"
(
	cd "$goroot/src/cmd/compile"
	env HOME="$work/home" GOROOT="$goroot" GO111MODULE=off GOTOOLCHAIN=local \
		GOENV=off GOWORK=off CGO_ENABLED=0 GOFLAGS=-pgo=off \
		"$goroot/bin/driver" build -o "$work/compile-migrated" .
)
migrated_compile="$work/compile-migrated"

# Gecko lowering injects imports (fmt for templates, reflect/strings
# for the runtime helpers, io/os/gecko/input for the native input
# family); give both compilers those archives from the distribution
# so a direct compile can resolve them.
dist_goroot="$dist/libexec/gecko"
: > "$work/importcfg"
for pkg in fmt bufio io os reflect strings embed gecko/input; do
	archive="$work/$(printf '%s' "$pkg" | tr / _).a"
	env HOME="$work/home" GOROOT="$dist_goroot" GO111MODULE=off GOTOOLCHAIN=local \
		GOENV=off GOWORK=off CGO_ENABLED=0 \
		"$dist_goroot/bin/driver" build -o "$archive" "$pkg"
	printf 'packagefile %s=%s\n' "$pkg" "$archive" >> "$work/importcfg"
done

fixtures="$work/fixtures"
mkdir -p "$fixtures"
cat > "$fixtures/plain.gk" <<'EOF'
package main

var total int

func main() {
	for i := 0; i < 3; i++ {
		total += i
	}
}
EOF
cat > "$fixtures/lex-names.gk" <<'EOF'
package main

func find(ok bool) *int {
	if ok {
		var n int = 7
		return &n
	}
	return null
}

var ratio number = 1.5
var found bool = find(true) != null && find(false) == null
EOF
cat > "$fixtures/while.gk" <<'EOF'
package main

var total int

func main() {
	var i int = 0
	while (i < 10) {
		i++
		if i == 3 {
			continue
		}
		if i == 8 {
			break
		}
		total += i
	}
}
EOF
cat > "$fixtures/raw-string.gk" <<'EOF'
package main

var empty string = ``
var braces string = `a } b { c`
var plain string = `no interpolation here`
EOF
cat > "$fixtures/typed-decls.gk" <<'EOF'
package main

var count: int = 3
var ratio: number
var ready: bool = true
var left, right: int = 1, 2

const limit: int = 10

var (
	name: string = "gecko"
	size: int
)

const (
	first: int = iota
	second
)

func main() {
	var local: string = name
	var zero: int
	count = left + right + limit + first + second + size + zero + len(local)
	ratio = 1.5
	ready = count > 0 && ratio > 0
	_ = ready
}
EOF
cat > "$fixtures/typed-func.gk" <<'EOF'
package main

func sum(a: int, b: int): int {
	return a + b
}

func split(n: int): (int, int) {
	return n / 2, n % 2
}

func classify(n: int): (label: string, ok: bool) {
	if (n > 0) {
		label = "positive"
		ok = true
	}
	return
}

func join(parts: ...string): string {
	var out: string = ""
	var part: string = ""
	for (part of parts) {
		out += part
	}
	return out
}

func trace(name: string): void {
	_ = name
}

var handler: func(n: int): int = sum2
var total: int = sum(1, 2)

func sum2(n: int): int {
	return n * 2
}

func main() {
	var q, r: int = split(7)
	var label, ok = classify(q)
	trace(join(label, "x"))
	total = handler(r)
	_ = ok
}
EOF
cat > "$fixtures/interface-shape.gk" <<'EOF'
package main

interface Point {
	X: int,
	Y: number
}

interface NamedPoint {
	Point
	label: string
}

interface Box[T: any] {
	value: T
}

func (p: *Point) move(dx: int, dy: number) {
	p.X += dx
	p.Y += dy
}

func (p: Point) sum(): number {
	return number(p.X) + p.Y
}

var origin = Point{X: 1, Y: 2.5}
var named = NamedPoint{Point: origin, label: "home"}
var boxed = Box[int]{value: 7}
var moved: number = named.sum() + number(boxed.value)

func main() {
	origin.move(1, 0.5)
	moved += origin.Y
}
EOF
cat > "$fixtures/headers.gk" <<'EOF'
package main

var total: int

func classify(n: int): int {
	if (n > 10) {
		return 2
	} else if (n > 0) {
		return 1
	} else {
		return 0
	}
}

func main() {
	if (var x = classify(20); x == 2) {
		total += x
	}
	var i: int = 0
	for (i = 0; i < 3; i++) {
		total += i
	}
	for (var j: int = 0; j < 3; j++) {
		total += j
	}
	for (true) {
		break
	}
	switch (var x = classify(1); x) {
	case 1: {
		total += x
	}
	default {
		total += 100
	}
	}
	switch () {
	case total > 0: {
		total++
	}
	default {
		total--
	}
	}
	var ch: chan int = make(chan int, 1)
	ch <- 5
	var v: int = 0
	select {
	case v = <-ch: {
		total += v
	}
	default {
		total += 100
	}
	}
}
EOF
cat > "$fixtures/loop-in-of.gk" <<'EOF'
package main

var total: int
var xs: []int = []int{10, 20, 30}
var scores: map[string]int = map[string]int{"a": 1, "b": 2}

func main() {
	for (var v of xs) {
		total += v
	}
	for (var k in xs) {
		total += xs[k]
	}
	var v: int = 0
	for (v of xs) {
		total += v
	}
	for (var key in scores) {
		total += scores[key]
	}
	for (var value of scores) {
		total += value
	}
	for (var i, value of xs) {
		total += i + value
	}
	var i: int = 0
	for (i, v of xs) {
		total += i + v
	}
}
EOF
cat > "$fixtures/imports.gk" <<'EOF'
package main

import f, { Sprintf } from "fmt"
import { Contains, Builder } from "strings"
import { Repeat as rep } from "strings"

var greeting: string = Sprintf("hello %s", "gecko")
var viaDefault: string = f.Sprintf("%d", 42)
var has: bool = Contains(greeting, "gecko")
var repeated: string = rep("ab", 2)
var builder: Builder

func main() {
	builder.WriteString(greeting)
	builder.WriteString(viaDefault)
	builder.WriteString(repeated)
	if (has) {
		_ = builder.String()
	}
}
EOF
cat > "$fixtures/ternary.gk" <<'EOF'
package main

var label = 1 > 0 ? "pos" : "neg"
EOF
cat > "$fixtures/coalesce.gk" <<'EOF'
package main

func find() *int { return null }

var value = find() ?? 7
EOF
cat > "$fixtures/template.gk" <<'EOF'
package main

var name string = "Gecko"
var greeting string = `hello ${name}`
EOF
cat > "$fixtures/template-first.gk" <<'EOF'
package main

var greeting string = `${`nested`} first`
EOF
cat > "$fixtures/optchain.gk" <<'EOF'
package main

type point struct{ x int }

func find() *point { return null }

var value = find()?.x
EOF
cat > "$fixtures/while-noparens.gk" <<'EOF'
package main

func main() {
	var i int = 0
	while i < 3 {
		i++
	}
}
EOF
cat > "$fixtures/while-empty.gk" <<'EOF'
package main

func main() {
	while () {
	}
}
EOF
cat > "$fixtures/while-literal.gk" <<'EOF'
package main

func main() {
	while (1) {
	}
}
EOF
cat > "$fixtures/question.go" <<'EOF'
package main

var label = 1 > 0 ? "pos" : "neg"
EOF
cat > "$fixtures/null.go" <<'EOF'
package main

func find() *int { return null }
EOF

cat > "$fixtures/null-safety.gk" <<'EOF'
package main

interface Point {
	X: int
}

func find(): Point? {
	return null
}

var p: Point? = find()
var optX = p?.X
var forcedX = p!.X
var forced = (p!)
var fallback = find() ?? Point{X: 1}
var fromNull = null ?? 7
var label = p == null ? "none" : "some"

var xs: []int = []int{10, 20}
var first = xs?.[0]
var scores: map[string]int = map[string]int{"a": 1}
var score = scores?.["a"]

var fn: func(): int = func(): int { return 7 }
var called = fn?.()
var chained = find()?.X ?? 0

func main() {
	_ = optX
	_ = forcedX
	_ = forced
	_ = fallback
	_ = fromNull
	_ = label
	_ = first
	_ = score
	_ = called
	_ = chained
}
EOF
cat > "$fixtures/ternary-missing-colon.gk" <<'EOF'
package main

var label = 1 > 0 ? "pos" "neg"
EOF
cat > "$fixtures/optchain-bad.gk" <<'EOF'
package main

func find() *int { return null }

var value = find()?. + 1
EOF
cat > "$fixtures/print.gk" <<'EOF'
package main

import os from "os"

var name: string = "gecko"
var msg = println("hello", name)
var text: string = print("value=", 42)
var explicit: string = print(string, "x", 1)
var quoted: string = quote(name)
var answer: string = input("Name: ")

func greet(): string {
	return print("hi ", name)
}

func main() {
	println("hello", name, 42, null)
	print("a", "b")
	println(os.Stdout, "to writer")
	_ = msg
	_ = text
	_ = explicit
	_ = quoted
	_ = answer
	_ = greet()
}
EOF
cat > "$fixtures/error-throw.gk" <<'EOF'
package main

var cause: error = error("root cause")
var wrapped: error = error(`failed: ${cause}`)
var plain: error = error("plain", cause)
var converted: error = error(cause)

func risky(n: int) {
	if (n == 0) {
		throw "zero"
	}
	if (n < 0) {
		throw `negative: ${n}`
	}
	if (n == 42) {
		throw cause
	}
	if (n == 43) {
		throw error("constructed", cause)
	}
}

func main() {
	_ = wrapped
	_ = plain
	_ = converted
	risky(1)
}
EOF
cat > "$fixtures/template-spec.gk" <<'EOF'
package main

var price: number = 3.14159
var width: int = 8
var padded: string = `price=${price:.2f}`
var zero: string = `n=${42:05d}`
var dynamic: string = `price=${price:*.*f, width, 3}`
var nested: string = `outer ${`inner ${price:.1f}`}`
EOF
cat > "$fixtures/try-catch.gk" <<'EOF'
package main

func main() {
	try {
		throw "zero"
	} catch (e) {
		println(`erro: ${e}`)
	}
}
EOF
cat > "$fixtures/try-catch-blank.gk" <<'EOF'
package main

var total: int

func main() {
	try {
		throw "zero"
	} catch (_) {
		total++
	} finally {
		total++
	}
	try {
		total++
	} finally {
		total++
	}
}
EOF
cat > "$fixtures/try-return.gk" <<'EOF'
package main

func fromTry(): int {
	try {
		return 1
	} finally {
		println("try finally")
	}
}

func fromCatch(): int {
	try {
		throw "boom"
	} catch (e) {
		println(e)
		return 2
	} finally {
		println("catch finally")
	}
}

func fromFinally(): int {
	try {
		throw "boom"
	} finally {
		return 3
	}
}

func pair(): (int, string) {
	try {
		return 7, "seven"
	} finally {
		println("pair finally")
	}
}

func named(): (out: int) {
	try {
		throw "boom"
	} catch (e) {
		out = 4
		return
	} finally {
		println("named finally")
	}
}

func trace(n: int): void {
	try {
		if (n == 0) {
			return
		}
		println(n)
	} finally {
		println("trace finally")
	}
}

var literal = func(): int {
	try {
		return 5
	} finally {
		println("literal finally")
	}
}

func main() {
	var n, s = pair()
	println(fromTry(), fromCatch(), fromFinally(), n, s, named(), literal())
	trace(0)
}
EOF
cat > "$fixtures/try-loop.gk" <<'EOF'
package main

var total: int

func main() {
	var i: int = 0
	for (i = 0; i < 5; i++) {
		try {
			if (i == 1) {
				continue
			}
			if (i == 3) {
				break
			}
			total += i
		} catch (e) {
			println(e)
		} finally {
			total++
		}
	}
outer:
	for (i = 0; i < 3; i++) {
		var j: int = 0
		for (j = 0; j < 3; j++) {
			try {
				if (j == 1) {
					break outer
				}
				total += j
			} finally {
				total++
			}
		}
	}
	switch (2) {
	case 2: {
		try {
			total++
			break
		} finally {
			total++
		}
		total += 100
	}
	default {
		total += 100
	}
	}
	try {
		switch (1) {
		case 1: {
			total++
			fallthrough
		}
		case 2: {
			total++
		}
		default {
			total += 100
		}
		}
	} finally {
		total++
	}
}
EOF
cat > "$fixtures/try-nested.gk" <<'EOF'
package main

func nested(): string {
	try {
		try {
			throw "inner"
		} catch (e) {
			if (e != null) {
				throw `again: ${e}`
			}
			return "unreachable"
		} finally {
			println("inner finally")
		}
	} catch (e) {
		println(e)
		return "outer-catch"
	} finally {
		println("outer finally")
	}
}

var total: int

func main() {
	println(nested())
	try {
		try {
			println("inner")
		} finally {
			if (total == 0) {
				throw "from-finally"
			}
		}
	} catch (e) {
		println(e)
	}
}
EOF
cat > "$fixtures/try-goto.gk" <<'EOF'
package main

var total: int

func main() {
	try {
		goto inside
		total += 100
	inside:
		total++
	} finally {
		total++
	}
	try {
		goto done
	} finally {
		total++
	}
	total += 100
done:
	total++
}
EOF
cat > "$fixtures/try-terminating.gk" <<'EOF'
package main

func rethrow(): int {
	try {
		throw "boom"
	} catch (e) {
		throw e
	}
}

func rethrowFinally(): int {
	try {
		throw "boom"
	} finally {
		throw "cleanup"
	}
}

func main() {
	println(rethrow(), rethrowFinally())
}
EOF
cat > "$fixtures/try-goto-cross.gk" <<'EOF'
package main

func main() {
	try {
		goto done
	} catch (e) {
		println(e)
	done:
		println("done")
	}
}
EOF
cat > "$fixtures/try-fallthrough.gk" <<'EOF'
package main

func main() {
	switch (1) {
	case 1: {
		try {
			fallthrough
		} finally {
			println("finally")
		}
	}
	default {
		println("default")
	}
	}
}
EOF
cat > "$fixtures/try-void-return.gk" <<'EOF'
package main

func f(): void {
	try {
		return 1
	} finally {
		println("finally")
	}
}

func main() {
	f()
}
EOF
cat > "$fixtures/template-empty.gk" <<'EOF'
package main

var s: string = `value=${}`
EOF
cat > "$fixtures/template-bad-spec.gk" <<'EOF'
package main

var x: int = 1
var s: string = `value=${x:zz}`
EOF
cat > "$fixtures/template-verb-type.gk" <<'EOF'
package main

var s: string = `value=${"abc":05d}`
EOF
cat > "$fixtures/print-error-context.gk" <<'EOF'
package main

var err: error = print("failed")
EOF
cat > "$fixtures/throw-print.gk" <<'EOF'
package main

func main() {
	throw print("failed")
}
EOF
cat > "$fixtures/error-no-message.gk" <<'EOF'
package main

var err: error = error()
EOF
cat > "$fixtures/error-cause-type.gk" <<'EOF'
package main

var err: error = error("failed", 42)
EOF
cat > "$fixtures/default-colon.gk" <<'EOF'
package main

func f(n: int): int {
	switch (n) {
	case 1: {
		return 1
	}
	default: {
		return 0
	}
	}
}
EOF
cat > "$fixtures/untyped-param.gk" <<'EOF'
package main

func greet(name) {
	_ = name
}

func double(n) {
	return n * 2
}

func hello(name) {
	return "hello " + name
}

func show(value) {
	println(value)
}

func pair(n) {
	return n, "x"
}

func bump(n) {
	n += 1
	return n
}

func total(xs) {
	var sum: int = 0
	for (var x of xs) {
		sum += x
	}
	return sum
}

func find(id: int) {
	return id * 2
}

var handler = func(n) {
	return n + 1
}

const handler2 = func(s) {
	return s + "!"
}

func main() {
	greet("gecko")
	show("shown")
	var n, label = pair(7)
	println(double(21), hello("gecko"), bump(1), total([]int{1, 2}), find(3), handler(1), handler2("a"), n, label)
}
EOF
cat > "$fixtures/class.gk" <<'EOF'
package main

class Person {
	label: string
}

var p = new Person()
var label: string = p.label
EOF
cat > "$fixtures/export.gk" <<'EOF'
package main

export var answer: int = 42
EOF
cat > "$fixtures/export-forms.gk" <<'EOF'
package main

export func getId(): int { return 7 }
export const nome: string = "Gecko"
export var contador: int = 0
export interface User { name: string, age: int }
export type Ids = []int
export var (
	first: int = 1
	second: int = 2
)

var hidden: string = "legacy"
export hidden

var token: string = "block"
export { token }

func main() {
	var u: User = {name: "ana", age: 20}
	println(getId(), nome, contador, u.name, u.age, Ids{1, 2}, first, second, hidden, token)
}
EOF
cat > "$fixtures/export-class.gk" <<'EOF'
package main

export class Person {
	label: string
}
EOF
cat > "$fixtures/export-empty.gk" <<'EOF'
package main

export { }
EOF
cat > "$fixtures/bare-loop-var.gk" <<'EOF'
package main

var total: int
var scores: map[string]int = map[string]int{"a": 1, "b": 2}

func main() {
	for (i = 0; i < 3; i++) {
		total += i
	}
	for (v of []int{1, 2}) {
		total += v
	}
	for (k in []int{10, 20}) {
		total += k
	}
	var i: int = 99
	for (i = 0; i < 3; i++) {
		total += i
	}
	total += i
	var v: int = 0
	for (v of []int{1, 2}) {
		total += v
	}
	total += v
	for (key in scores) {
		total += scores[key]
	}
	for (value of scores) {
		total += value
	}
	for (index, item of []int{5, 6}) {
		total += index + item
	}
	var index: int = 0
	var item: int = 0
	for (index, item of []int{7, 8}) {
		total += index + item
	}
	total += index + item
	try {
		for (i = 0; i < 2; i++) {
			total += i
		}
	} catch (e) {
		println(e)
	}
	total += i
}
EOF
cat > "$fixtures/unnamed-map-result.gk" <<'EOF'
package main

func load(): (map[string]int, error) {
	return map[string]int{"a": 1}, null
}

func take(map: int): int {
	return map
}

var scores, loadErr = load()
var taken: int = take(scores["a"])

func main() {
	println(taken, loadErr)
}
EOF
cat > "$fixtures/nullable-var.gk" <<'EOF'
package main

var maybe: int?

func main() {
	var local: int?
	println(maybe, local)
	var three: int = 3
	local = &three
	println(local!)
}
EOF
cat > "$fixtures/func-literal-result.gk" <<'EOF'
package main

func main() {
	var f = func() { return 42 }
	var pair = func() { return 7, "seven" }
	var typed = func(n: int) { return n + 1 }
	var n, label = pair()
	println(f(), n, label, typed(1))
}
EOF
cat > "$fixtures/error-cause-global.gk" <<'EOF'
package main

func wrap(): error {
	return error("wrap", errBase)
}

var errBase = error("base")

func main() {
	println(wrap())
}
EOF
cat > "$fixtures/try-rethrow.gk" <<'EOF'
package main

func main() {
	try {
		try {
			throw "inner"
		} catch (e) {
			throw e
		}
	} catch (e) {
		println(e)
	}
}
EOF
cat > "$fixtures/bare-loop-mixed.gk" <<'EOF'
package main

func main() {
	var i: int = 0
	for (i, v of []int{1, 2}) {
		println(i, v)
	}
}
EOF
cat > "$fixtures/bare-loop-const.gk" <<'EOF'
package main

const limit: int = 3

func main() {
	for (limit = 0; limit < 3; limit++) {
		println(limit)
	}
}
EOF
cat > "$fixtures/bare-loop-created-scope.gk" <<'EOF'
package main

var total: int

func main() {
	for (i = 0; i < 3; i++) {
		total += i
	}
	total += i
}
EOF
cat > "$fixtures/import-grouped.gk" <<'EOF'
package main

import (
	fmt from "fmt"
)

var _ = fmt.Sprint
EOF
cat > "$fixtures/import-bare.gk" <<'EOF'
package main

import "fmt"

var _ = fmt.Sprint
EOF
cat > "$fixtures/header-const.gk" <<'EOF'
package main

func main() {
	for (const i = 0; i < 3; i++) {
		_ = i
	}
}
EOF
cat > "$fixtures/if-empty.gk" <<'EOF'
package main

func main() {
	if () {
	}
}
EOF
cat > "$fixtures/inof-list.gk" <<'EOF'
package main

func main() {
	var xs: []int = []int{1, 2}
	var k: int = 0
	var v: int = 0
	for (k, v of xs) {
		_ = k
		_ = v
	}
}
EOF
cat > "$fixtures/for-empty.gk" <<'EOF'
package main

func main() {
	for () {
		break
	}
}
EOF
cat > "$fixtures/for-semisemi.gk" <<'EOF'
package main

func main() {
	for (;;) {
		break
	}
}
EOF
cat > "$fixtures/for-range-pair.gk" <<'EOF'
package main

func main() {
	var xs: []int = []int{1, 2}
	for (k, v = range xs) {
		println(k, v)
	}
}
EOF
cat > "$fixtures/for-range-pair-var.gk" <<'EOF'
package main

func main() {
	var xs: []int = []int{1, 2}
	for (var k, v = range xs) {
		println(k, v)
	}
}
EOF
cat > "$fixtures/inof-pair-in.gk" <<'EOF'
package main

func main() {
	var xs: []int = []int{1, 2}
	for (k, v in xs) {
		println(k, v)
	}
}
EOF
cat > "$fixtures/typed-var-missing-type.gk" <<'EOF'
package main

var x: = 3
EOF

cat > "$fixtures/block-return.gk" <<'EOF'
package main

func f(): int {
	try {
		throw error("x")
	} catch (e) {
		_ = e
	} return 7
}

func g(): int {
	if (true) {
	} return 8
}

var total: int = f() + g()
EOF

cat > "$fixtures/enum.gk" <<'EOF'
package main

enum Color {
	Red
	Green
	Blue
}

func label(color: Color): string {
	switch (color) {
	case Color.Red: {
		return "red"
	}
	case Color.Green, Color.Blue: {
		return "other"
	}
	}
	return "unreachable"
}

var current: Color = Color.Red
var zero: Color
var same: bool = current == Color.Red && current != Color.Blue
var colors: []Color = []Color{Color.Red, Color.Green}
var text: string = label(colors[1])
var inferred = Color.Blue

func pick(flag: bool) {
	if (flag) {
		return Color.Red
	}
	return Color.Green
}

func main() {
	println(current, zero, label(current), same, text, inferred, pick(true))
	switch (pick(false)) {
	case Color.Red: {
		println("red")
	}
	default {
		println("other")
	}
	}
}
EOF

cat > "$fixtures/enum-export.gk" <<'EOF'
package main

export enum Status {
	Active,
	Paused,
	Done,
}

enum Hidden {
	Secret
}

export { Hidden }

var current: Status = Status.Paused
var secret: Hidden = Hidden.Secret

func main() {
	println(current, secret)
}
EOF

cat > "$fixtures/enum-variant.gk" <<'EOF'
package main

enum Color {
	Red
	Green
}

var current: Color = Color.Purple
EOF

cat > "$fixtures/enum-int.gk" <<'EOF'
package main

enum Color {
	Red
	Green
}

var current: Color = 1
EOF

cat > "$fixtures/enum-duplicate.gk" <<'EOF'
package main

enum Color {
	Red
	Green
	Red
}

var current: Color = Color.Red
EOF

cat > "$fixtures/enum-nonexhaustive.gk" <<'EOF'
package main

enum Color {
	Red
	Green
	Blue
}

func label(color: Color): string {
	switch (color) {
	case Color.Red: {
		return "red"
	}
	}
	return "other"
}
EOF

cat > "$fixtures/enum-convert.gk" <<'EOF'
package main

enum Color {
	Red
	Green
}

var current: Color = Color(1)
EOF

cat > "$fixtures/enum-value.gk" <<'EOF'
package main

enum Color {
	Red = 1
	Green
}

var current: Color = Color.Red
EOF

cat > "$fixtures/enum-assign.gk" <<'EOF'
package main

enum Color {
	Red
	Green
}

func main() {
	Color.Red = Color.Green
}
EOF

cat > "$fixtures/arrow.gk" <<'EOF'
package main

var double = (n: int): int => { return n * 2 }
var inc = (n) => { return n + 1 }
var greet = (): string => { return "oi" }
var pair = (n: int): (int, string) => { return n, "x" }
var shout = (s: string): void => { println(s) }
var square = (n: int) => n * n

func apply(f: func(n: int): int, n: int): int {
	return f(n)
}

func main() {
	println(double(2), inc(2), greet(), square(3), apply((n: int): int => { return n + 10 }, 1))
	var a, b = pair(7)
	println(a, b)
	shout("ola")
	var xs: []int = []int{1, 2, 3}
	var i: int = 1
	println(xs[(i):])
	switch (i) {
	case (1): {
		println("um")
	}
	default {
		println("outro")
	}
	}
	var m: map[string]int = map[string]int{"a": 1}
	println(m["a"])
}
EOF

cat > "$fixtures/arrow-join.gk" <<'EOF'
package main

class Animal {
	speak(): string {
		return "som"
	}
}

class Dog extends Animal {
	speak(): string {
		return "au"
	}
}

class Cat extends Animal {
	speak(): string {
		return "miau"
	}
}

var pick = (flag: bool) => {
	if (flag) {
		return new Dog()
	}
	return new Cat()
}

func main() {
	println(pick(true).speak(), pick(false).speak())
}
EOF

cat > "$fixtures/arrow-invalid.gk" <<'EOF'
package main

var f = (n: int): int { return n }
EOF

cat > "$fixtures/ctor-field.gk" <<'EOF'
package main

class Counter {
	constructor() {
		this.n = 0
		this.label = "count"
	}

	inc(): int {
		this.n++
		return this.n
	}
}

func main() {
	var c = new Counter()
	println(c.inc(), c.label)
}
EOF

cat > "$fixtures/range-builtin.gk" <<'EOF'
package main

func main() {
	var total: int = 0
	for (var i of range(5)) {
		total += i
	}
	var xs: []int = range(2, 8, 2)
	var down: []int = range(3, 0, -1)
	println(total, len(xs), xs[1], down[0], down[2])
}
EOF

cat > "$fixtures/range-invalid.gk" <<'EOF'
package main

var xs: []int = range()
EOF

cat > "$fixtures/const-runtime.gk" <<'EOF'
package main

const double = (n: int): int => { return n * 2 }
const names: []string = []string{"a", "b"}
const limit: int = 10
const doubledLimit: int = limit * 2

var counter: int = 1
const snapshot: int = counter

func main() {
	const local = (s: string): string => { return s + "!" }
	println(double(3), names[1], doubledLimit, snapshot, local("oi"))
}
EOF

cat > "$fixtures/const-invalid.gk" <<'EOF'
package main

const double = (n: int): int => { return n * 2 }

func main() {
	double = (n: int): int => { return n }
}
EOF

mkdir -p "$fixtures/assets"
printf 'logo-bytes' > "$fixtures/assets/logo.txt"
printf 'home-page' > "$fixtures/assets/home.html"
cat > "$fixtures/embed-include.gk" <<'EOF'
package main

import embed, { include } from "embed"

const logo: []byte = include("assets/logo.txt")
const home: string = include("assets/home.html")
const assets: embed.FS = include("assets", "assets/*.html")

func main() {
	println(string(logo), home, assets.exists("assets/logo.txt"), assets.exists("nope"))
}
EOF

cat > "$fixtures/embed-include-invalid.gk" <<'EOF'
package main

import embed, { include } from "embed"

var logo: []byte = include("assets/logo.txt")

func main() {
	println(string(logo))
}
EOF

cat > "$fixtures/embed-include-type.gk" <<'EOF'
package main

import embed, { include } from "embed"

const logo: int = include("assets/logo.txt")

func main() {
	println(logo)
}
EOF

cat > "$fixtures/shorthand.gk" <<'EOF'
package main

enum Color {
	Red
	Blue
}

class Animal {
	speak(): string {
		return "som"
	}
}

class Dog extends Animal {
	speak(): string {
		return "au"
	}
}

class Cat extends Animal {
	speak(): string {
		return "miau"
	}
}

type Option struct {
	Name: string
	Feature: *bool
}

func main() {
	var xs: []int = [1, 2, 3]
	var names = ["a", "b"]
	var m: map[string]int = {"a": 1, "b": 2}
	var inferred = {"x": 10}
	var point = {x: 1, y: 2}
	var empty: []string = []
	var single = [42]
	var colors = [Color.Red, Color.Blue]
	var pets = [new Dog(), new Cat()]
	var nested: [][]int = [[1, 2], [3]]
	var flag: bool = true
	var options: []Option = []Option{
		{Name: "adx", Feature: &flag},
	}
	println(xs[2], names[0], m["b"], inferred["x"], point.x + point.y, len(empty), single[0], colors[1], pets[0].speak(), pets[1].speak(), nested[1][0], options[0].Name)
}
EOF

cat > "$fixtures/shorthand-expected.gk" <<'EOF'
package main

interface User {
	name: string
	age: int
}

interface Holder {
	user: *User
	users: []User
	byName: map[string]User
}

class Person {
	friend: *User

	constructor(public name: string, public age: int) {}

	label(): string {
		return this.name
	}

	adopt() {
		this.friend = {name: "friend", age: 40}
	}
}

func makeUser(): *User {
	return {name: "ana", age: 20}
}

func makeUsers(): []User {
	return [{name: "bia", age: 25}]
}

func makePerson(): *Person {
	return {name: "cid", age: 30}
}

func makePair(): (*User, error) {
	return {name: "duda", age: 22}, null
}

func reassign(u: *User): *User {
	u = {name: "eva", age: 28}
	return u
}

func main() {
	var u: *User
	u = {name: "fabio", age: 31}
	*u = {name: "fabio2", age: 32}
	var users: []User
	users = [{name: "gabi", age: 26}]
	users[0] = {name: "lara", age: 27}
	var byName: map[string]User
	byName = {"ana": {name: "ana", age: 20}}
	byName["ana"] = {name: "ana2", age: 21}
	var nums: [3]int
	nums = [4, 5, 6]
	var p: *Person
	p = {name: "helo", age: 33}
	p.adopt()
	var h: Holder
	h.user = {name: "igor", age: 35}
	h.users = [{name: "julia", age: 24}]
	h.byName = {"kai": {name: "kai", age: 29}}
	var a: *User
	var b: []User
	a, b = {name: "maria", age: 36}, [{name: "nina", age: 23}]
	var shadow: *User = {name: "outer", age: 50}
	{
		var shadow: []User
		shadow = [{name: "inner", age: 18}]
		println(shadow[0].name, shadow[0].age)
	}
	shadow = {name: "outer2", age: 51}
	var pair: *User
	var err: error
	pair, err = makePair()
	println(u.name, u.age, users[0].name, byName["ana"].name, nums[0], nums[2])
	println(p.label(), p.age, p.friend.name, h.user.name, h.users[0].name, h.byName["kai"].age)
	println(a.name, b[0].name, shadow.name, shadow.age)
	println(makeUser().name, makeUsers()[0].name, makePerson().label(), pair.name, err == null, reassign(u).name)
}
EOF

cat > "$fixtures/class-basic.gk" <<'EOF'
package main

class Person {
	age: int

	constructor(public name: string, age: int) {
		this.age = age
	}

	greet(): string {
		return `hello ${this.name}`
	}

	describe() {
		try {
			if (this.age < 0) {
				throw "negative age"
			}
			return this.greet()
		} catch (e) {
			println(e)
			return "unknown"
		}
	}
}

class Empty {
	constructor(label) {
		this.label = label
	}
}

var p = new Person("Ana", 30)
var label: string = p.name
var greeting: string = p.greet()
var described = p.describe()
var e = new Empty("")

func main() {
	e.label = "livre"
	println(label, greeting, described, e.label, p.age)
}
EOF
cat > "$fixtures/class-inherit.gk" <<'EOF'
package main

class Animal {
	constructor(public kind: string) {
		println(this.speak())
	}

	speak(): string {
		return this.kind + " faz som"
	}

	announce(): string {
		return this.speak()
	}
}

class Dog extends Animal {
	constructor() {
		super("cachorro")
	}

	speak(): string {
		return super.speak() + " e late"
	}
}

class Cat extends Animal {
	constructor() {
		super("gato")
	}
}

func makeDog(): *Animal {
	return new Dog()
}

func pick(dog: bool) {
	if (dog) {
		return new Dog()
	}
	return new Cat()
}

func labelOf(animal: *Animal): string {
	return animal.kind
}

var rex = new Dog()
var asAnimal: *Animal = rex
var animals: []*Animal = []*Animal{new Dog(), new Cat()}
var byKind: map[string]*Animal = map[string]*Animal{"dog": new Dog()}
var picked = pick(true)

func main() {
	animals = append(animals, new Cat())
	var item: *Animal
	for (item of animals) {
		println(item.announce())
	}
	println(asAnimal.speak(), makeDog().speak(), byKind["dog"].speak(), picked.speak(), labelOf(new Dog()), labelOf(new Cat()))
}
EOF
cat > "$fixtures/class-export.gk" <<'EOF'
package main

export class Animal {
	constructor(public kind: string) {}

	speak(): string {
		return this.kind
	}
}

export class Dog extends Animal {
	constructor() {
		super("cachorro")
	}

	speak(): string {
		return "au"
	}
}

class Cat extends Animal {
	constructor() {
		super("gato")
	}
}

export { speak, kind }

var rex: *Animal = new Dog()
var tom = new Cat()

func main() {
	println(rex.speak(), tom.speak())
}
EOF
cat > "$fixtures/class-unknown-parent.gk" <<'EOF'
package main

class Dog extends Wolf {
}
EOF
cat > "$fixtures/class-shape-parent.gk" <<'EOF'
package main

interface Point {
	X: int
}

class Dot extends Point {
}
EOF
cat > "$fixtures/class-std-parent.gk" <<'EOF'
package main

import strings from "strings"

class Text extends strings.Builder {
}
EOF
cat > "$fixtures/class-downcast.gk" <<'EOF'
package main

class Animal {
	speak() { return "som" }
}

class Dog extends Animal {
	speak() { return "au" }
}

func main() {
	var a: *Animal = new Dog()
	var d: *Dog = a
	println(d.speak())
}
EOF
cat > "$fixtures/class-override-sig.gk" <<'EOF'
package main

class Animal {
	speak(): string { return "som" }
}

class Dog extends Animal {
	speak(volume: int): string { return "au" }
}
EOF
cat > "$fixtures/class-field-redeclare.gk" <<'EOF'
package main

class Animal {
	kind: string
}

class Dog extends Animal {
	kind: string
}
EOF
cat > "$fixtures/class-super-no-parent.gk" <<'EOF'
package main

class Animal {
	constructor() {
		super()
	}
}
EOF
cat > "$fixtures/class-ctor-return.gk" <<'EOF'
package main

class Animal {
	constructor() {
		return 42
	}
}
EOF

fail=0
checked=0

# Language contract fixtures: escapes and multiline templates, loop
# closure capture, switch init scope, address escape, const binding
# mutation, numeric literal types, bare function types in callbacks,
# a verified override, contextual keyword names, an unbound method,
# a literal converting to a class under an annotation, the throw
# contract and left-to-right evaluation. The invalid twins pin the
# diagnostics both compilers must agree on.
cat > "$fixtures/language-contract.gk" <<'EOF'
package main

import strings from "strings"

class Animal {
	constructor(public kind: string) {}

	speak(): string {
		return this.kind
	}
}

class Dog extends Animal {
	constructor() {
		super("cao")
	}

	override speak(): string {
		return super.speak() + " late"
	}
}

class Person {
	constructor(public name: string, public age: int) {}
}

func apply(f: func(int): func(int): int, x: int): func(int): int {
	return f(x)
}

func make(): *int {
	var n = 41
	return &n
}

var counter: int = 0

func next(): int {
	counter++
	return counter
}

func main() {
	print("first\nsecond\n")
	println(`template
spans lines`)
	var fs: []func(): int = []
	for (i of range(3)) {
		fs = append(fs, (): int => { return i })
	}
	println(fs[0](), fs[1](), fs[2]())
	var v = 100
	switch (var v = 2; v) {
	case 2: {
		var v = 3
		println(v)
	}
	default {
		println("other")
	}
	}
	println(v)
	var p = make()
	var xs: []int = []
	for (i of range(1000)) {
		xs = append(xs, i)
	}
	*p = *p + 1
	println(*p, len(xs))
	const scores = [1, 2]
	scores[0] = 99
	println(scores, 1/2, 1.0/2)
	var add: func(int): int = apply((x: int): func(int): int => {
		return (y: int): int => { return x + y }
	}, 10)
	println(add(5))
	var map = 1
	var type = "tipo"
	var class = 2
	var get = 3
	var set = 4
	var from = 5
	println(map, type, class, get, set, from)
	var dog = new Dog()
	var speak = dog.speak
	println(speak())
	var person: *Person = {name: "ana", age: 20}
	println(person.name, person.age)
	try {
		throw error("outer", error("inner"))
	} catch (e) {
		println(e)
	}
	println(next(), next(), next())
	println(strings.Join(["a", "b"], "-"))
}
EOF

cat > "$fixtures/boolean-type.gk" <<'EOF'
package main

func main() {
	var ready: boolean = true
	println(ready)
}
EOF

cat > "$fixtures/override-typo.gk" <<'EOF'
package main

class Animal {
	speak(): string {
		return "som"
	}
}

class Dog extends Animal {
	override speek(): string {
		return "au"
	}
}

func main() {
	println(new Dog().speak())
}
EOF

cat > "$fixtures/override-near-miss.gk" <<'EOF'
package main

class Animal {
	speak(): string {
		return "som"
	}
}

class Dog extends Animal {
	speek(): string {
		return "au"
	}
}

func main() {
	println(new Dog().speak())
}
EOF

cat > "$fixtures/override-no-parent.gk" <<'EOF'
package main

class Dog {
	override speak(): string {
		return "au"
	}
}

func main() {
	println(new Dog().speak())
}
EOF

cat > "$fixtures/export-as.gk" <<'EOF'
package main

var x = 1

export { x as y }

func main() {
	println(x)
}
EOF

cat > "$fixtures/export-from.gk" <<'EOF'
package main

export { Join } from "strings"

func main() {
	println(1)
}
EOF

cat > "$fixtures/shorthand-entry.gk" <<'EOF'
package main

func main() {
	var name = "ana"
	var age = 20
	var person = {name, age}
	println(person)
}
EOF

cat > "$fixtures/shorthand-positional.gk" <<'EOF'
package main

func main() {
	var nums: [3]int
	nums = {1, 2, 3}
	println(nums)
}
EOF

cat > "$fixtures/void-value.gk" <<'EOF'
package main

func announce() {
	println("ok")
}

func main() {
	var x = announce()
	println(x)
}
EOF

cat > "$fixtures/keyword-member.gk" <<'EOF'
package main

class Box {
	map(): int {
		return 1
	}
}

func main() {
	println(new Box())
}
EOF

cat > "$fixtures/join-arity.gk" <<'EOF'
package main

import strings from "strings"

func main() {
	println(strings.Join(["a", "b"]))
}
EOF

cat > "$fixtures/arrow-type.gk" <<'EOF'
package main

func run(cb: (msg: string) => void) {
	cb("callback ok")
}

func twice(n) {
	return n * 2
}

func apply(v, f) {
	return f(v)
}

var quad: (x: int) => int = (x: int) => { return x * 4 }
var pair: (int, string) => bool = (n: int, s: string) => { return n > 0 && s != "" }
var none: () => int = () => { return 7 }
var multi: (int) => (int, error) = (n: int): (int, error) => { return n, null }
var rest: (...string) => int = (parts: ...string) => { return len(parts) }
var plain: (int) = 3

func main() {
	run((msg: string) => { println(msg) })
	println(apply(4, twice), quad(2), pair(1, "x"), none(), rest("a", "b"), plain)
	var value, err = multi(5)
	println(value, err == null)
}
EOF

cat > "$fixtures/compound-fold.gk" <<'EOF'
package main

var calls: int = 0

func key(): string {
	calls = calls + 1
	return "a"
}

func main() {
	var m: map[string]int = map[string]int{}
	m["a"] = 3
	var k: string = "a"
	m[k] = m[k] + 4
	println(m["a"])
	m[key()] = m[key()] + 5
	println(m["a"], calls)
}
EOF

cat > "$fixtures/keywords.gk" <<'EOF'
package main

func map(xs: []int): int {
	var total: int = 0
	var x: int
	for (x of xs) {
		total += x
	}
	return total
}

var type: string = "tipo"

func main() {
	println(map([]int{1, 2, 3}))
	var class: string = "turma"
	var string: string = "texto"
	println(type, string, class)
}
EOF

cat > "$fixtures/keyed-array.gk" <<'EOF'
package main

const (
	Flags = iota
	Names
	Methods
	numFields
)

var introduced: [numFields]int = {
	Flags: 1,
	Names: 2,
	Methods: 3,
}

var sparse: [4]string = {1: "um", 3: "tres"}

func main() {
	println(introduced[Flags], introduced[Methods], sparse[1], sparse[3])
}
EOF

cat > "$fixtures/arrow-type-invalid.gk" <<'EOF'
package main

var bad: (msg: string) void
EOF

cat > "$fixtures/input-family.gk" <<'EOF'
package main

func main() {
	var line, err = readLine("nome? ")
	if (err == null) {
		println(line)
	}
	var n = inputInt("idade? ")
	var parsed, parseErr = parseInt("42")
	if (parseErr == null) {
		println(n + parsed)
	}
	println(input("cidade? "))
}
EOF

cat > "$fixtures/parseint-arity.gk" <<'EOF'
package main

func main() {
	var value, err = parseInt("1", "2")
	println(value, err)
}
EOF

cat > "$fixtures/switch-pre-case.gk" <<'EOF'
package main

func main() {
	switch (2) {
		var label = "dois"
		println("antes")
	case 1: {
		println("um")
	}
	case 2: {
		println(label)
	}
	default {
		println("outro")
	}
	}
}
EOF

# Hostile shapes are bounded in the compiler itself, not only in
# the frontend: deep nesting and one long operator chain are a
# diagnostic, never a hang.
python3 - "$fixtures" <<'PY'
import pathlib
import sys

fixtures = pathlib.Path(sys.argv[1])
(fixtures / "deep-nesting.gk").write_text(
    "package main\nfunc main() { var x = " + "[" * 300 + "1" + "]" * 300 + "; println(x) }\n"
)
(fixtures / "operator-chain.gk").write_text(
    "package main\nfunc main() { println(" + "+".join(["1"] * 400) + ") }\n"
)
PY

cat > "$fixtures/fallthrough-case.gk" <<'EOF'
package main

func main() {
	switch (1) {
	case 1: {
		println("one")
		fallthrough
	}
	default {
		println("other")
	}
	}
}
EOF

parity_count=0
pending_count=0
invalid_count=0

# compile_one <compiler> <fixture> prints diagnostics; status is the
# compiler exit code.
printf '{"Patterns":{"assets":["assets/home.html","assets/logo.txt"],"assets/*.html":["assets/home.html"],"assets/home.html":["assets/home.html"],"assets/logo.txt":["assets/logo.txt"]},"Files":{"assets/home.html":"%s","assets/logo.txt":"%s"}}' "$fixtures/assets/home.html" "$fixtures/assets/logo.txt" > "$work/embedcfg"
compile_one() {
	"$1" -p main -importcfg "$work/importcfg" -embedcfg "$work/embedcfg" -o "$work/out.a" "$2" 2>&1
}

expect_parity() {
	local fixture="$1"
	checked=$((checked + 1))
	parity_count=$((parity_count + 1))
	local prod_out mig_out
	if ! prod_out="$(compile_one "$production_compile" "$fixtures/$fixture")"; then
		echo "check-migrated-frontend: $fixture: production compiler rejected a parity fixture:" >&2
		echo "$prod_out" >&2
		fail=1
		return
	fi
	if ! mig_out="$(compile_one "$migrated_compile" "$fixtures/$fixture")"; then
		echo "check-migrated-frontend: $fixture: migrated frontend rejected a parity fixture:" >&2
		echo "$mig_out" >&2
		fail=1
		return
	fi
	echo "check-migrated-frontend: $fixture parity ok"
}

expect_pending() {
	local fixture="$1" pattern="$2"
	checked=$((checked + 1))
	pending_count=$((pending_count + 1))
	local prod_out mig_out
	if ! prod_out="$(compile_one "$production_compile" "$fixtures/$fixture")"; then
		echo "check-migrated-frontend: $fixture: production compiler rejected a pending fixture:" >&2
		echo "$prod_out" >&2
		fail=1
		return
	fi
	if mig_out="$(compile_one "$migrated_compile" "$fixtures/$fixture")"; then
		echo "check-migrated-frontend: $fixture: migrated frontend accepted a pending fixture; move it to parity" >&2
		fail=1
		return
	fi
	if ! grep -Fq "$pattern" <<<"$mig_out"; then
		echo "check-migrated-frontend: $fixture: migrated rejection lacks '$pattern':" >&2
		echo "$mig_out" >&2
		fail=1
		return
	fi
	echo "check-migrated-frontend: $fixture pending ok"
}

expect_invalid() {
	local fixture="$1" pattern="$2"
	checked=$((checked + 1))
	invalid_count=$((invalid_count + 1))
	local prod_out mig_out
	if prod_out="$(compile_one "$production_compile" "$fixtures/$fixture")"; then
		echo "check-migrated-frontend: $fixture: production compiler accepted an invalid fixture" >&2
		fail=1
		return
	fi
	if mig_out="$(compile_one "$migrated_compile" "$fixtures/$fixture")"; then
		echo "check-migrated-frontend: $fixture: migrated frontend accepted an invalid fixture" >&2
		fail=1
		return
	fi
	if ! grep -Fq "$pattern" <<<"$prod_out" || ! grep -Fq "$pattern" <<<"$mig_out"; then
		echo "check-migrated-frontend: $fixture: diagnostic mismatch, want '$pattern' from both:" >&2
		echo "production: $prod_out" >&2
		echo "migrated:   $mig_out" >&2
		fail=1
		return
	fi
	echo "check-migrated-frontend: $fixture invalid ok"
}

expect_parity plain.gk
expect_parity lex-names.gk
expect_parity while.gk
expect_parity raw-string.gk
expect_parity typed-decls.gk
expect_parity typed-func.gk
expect_parity interface-shape.gk
expect_parity headers.gk
expect_parity loop-in-of.gk
expect_parity imports.gk
expect_parity ternary.gk
expect_parity coalesce.gk
expect_parity optchain.gk
expect_parity null-safety.gk
expect_parity template.gk
expect_parity template-first.gk
expect_parity print.gk
expect_parity error-throw.gk
expect_parity template-spec.gk
expect_parity try-catch.gk
expect_parity try-catch-blank.gk
expect_parity try-return.gk
expect_parity try-loop.gk
expect_parity try-nested.gk
expect_parity try-goto.gk
expect_parity try-terminating.gk
expect_parity untyped-param.gk
expect_parity bare-loop-var.gk
expect_parity unnamed-map-result.gk
expect_parity nullable-var.gk
expect_parity func-literal-result.gk
expect_parity error-cause-global.gk
expect_parity try-rethrow.gk

expect_parity export.gk
expect_parity export-forms.gk
expect_parity block-return.gk

expect_parity class.gk
expect_parity export-class.gk
expect_parity class-basic.gk
expect_parity class-inherit.gk
expect_parity class-export.gk

expect_invalid while-noparens.gk 'while requires parentheses'
expect_invalid while-empty.gk 'while requires a condition'
expect_invalid while-literal.gk 'while condition must be boolean'
expect_invalid question.go "invalid character U+003F '?'"
expect_invalid null.go 'undefined: null'
expect_invalid import-grouped.gk 'grouped imports are not supported'
expect_invalid import-bare.gk 'invalid import syntax: use import name from "module"'
expect_invalid header-const.gk 'const cannot be a for loop variable'
expect_invalid if-empty.gk 'missing condition in if statement'
expect_parity inof-list.gk
expect_invalid for-empty.gk 'for () is not an infinite loop'
expect_invalid for-semisemi.gk 'for (;;) is not an infinite loop'
expect_invalid for-range-pair.gk 'for (key, value = range xs) is not Gecko syntax'
expect_invalid for-range-pair-var.gk 'for (var key, value = range xs) is not Gecko syntax'
expect_invalid inof-pair-in.gk 'for (key, value in xs) is not Gecko syntax'
expect_invalid typed-var-missing-type.gk 'expected type'
expect_invalid ternary-missing-colon.gk 'expected : in ternary expression'
expect_invalid optchain-bad.gk 'expected name, [ or ( after ?.'
expect_invalid template-empty.gk 'empty template expression'
expect_invalid template-bad-spec.gk 'invalid template format spec'
expect_invalid template-verb-type.gk 'does not accept string'
expect_invalid print-error-context.gk 'does not build an error'
expect_invalid throw-print.gk 'throw print(...) is not supported'
expect_invalid error-no-message.gk 'error(...) requires a message'
expect_invalid error-cause-type.gk 'cause must be an error'
expect_invalid default-colon.gk "'default:' is not Gecko syntax"
expect_invalid try-goto-cross.gk 'goto done crosses a try clause boundary'
expect_invalid try-fallthrough.gk 'fallthrough inside try is not supported'
expect_invalid try-void-return.gk 'too many return values'
expect_invalid bare-loop-mixed.gk 'for loop variable "v" is not declared'
expect_invalid bare-loop-const.gk 'cannot assign to const "limit"'
expect_invalid bare-loop-created-scope.gk 'undefined: i'
expect_invalid export-empty.gk 'export list cannot be empty'
expect_parity enum.gk
expect_parity enum-export.gk
expect_invalid enum-variant.gk 'Color has no variant Purple: variants are Red, Green'
expect_invalid enum-int.gk 'cannot use 1 (untyped int constant) as color value'
expect_invalid enum-duplicate.gk 'duplicate variant Red in enum Color'
expect_invalid enum-nonexhaustive.gk 'switch over Color is not exhaustive: missing Color.Green, Color.Blue'
expect_invalid enum-convert.gk 'cannot convert to enum Color: use a variant such as Color.Red'
expect_invalid enum-value.gk 'enum variants cannot carry an integral value'
expect_invalid enum-assign.gk 'cannot assign to enum variant Color.Red'
expect_parity arrow.gk
expect_parity arrow-join.gk
expect_invalid arrow-invalid.gk 'expected => after arrow parameters'
expect_parity ctor-field.gk
expect_parity range-builtin.gk
expect_invalid range-invalid.gk 'range(...) takes 1 to 3 arguments'
expect_parity const-runtime.gk
expect_invalid const-invalid.gk 'cannot assign to const "double"'
expect_parity embed-include.gk
expect_invalid embed-include-invalid.gk 'include is only valid as a typed package-level const'
expect_invalid embed-include-type.gk 'include requires an annotated type'
expect_parity shorthand.gk
expect_parity shorthand-expected.gk
expect_invalid class-unknown-parent.gk 'is not declared in this package'
expect_invalid class-shape-parent.gk 'is not declared in this package'
expect_invalid class-std-parent.gk 'is not an exported Gecko class the build can see'
expect_invalid class-downcast.gk 'cannot use a (variable of type *animal) as *dog value'
expect_invalid class-override-sig.gk 'overrides Animal.speak with an incompatible signature'
expect_invalid class-field-redeclare.gk 'redeclares field kind inherited from Animal'
expect_invalid class-super-no-parent.gk 'super(...) is only valid in a constructor of a class with extends'
expect_invalid class-ctor-return.gk 'as *animal value in return statement'
expect_parity language-contract.gk
expect_invalid boolean-type.gk 'boolean is not a type in Gecko: use bool'
expect_invalid override-typo.gk 'has no method speek'
expect_invalid override-near-miss.gk 'did you mean speak?'
expect_invalid override-no-parent.gk 'has no parent class'
expect_invalid export-as.gk 'export rename is not supported'
expect_invalid export-from.gk 're-export is not supported'
expect_invalid shorthand-entry.gk "shorthand literal entries are keyed: use 'name: name'"
expect_invalid shorthand-positional.gk "shorthand literal entries are keyed: use 'name: value', positional values are not a shorthand literal"
expect_invalid void-value.gk 'used as value'
expect_invalid keyword-member.gk 'map is a keyword and cannot be a field or method name'
expect_invalid join-arity.gk 'not enough arguments'
expect_invalid fallthrough-case.gk 'fallthrough statement out of place'
expect_parity arrow-type.gk
expect_parity keyed-array.gk
expect_parity keywords.gk
expect_parity compound-fold.gk
expect_invalid arrow-type-invalid.gk 'expected => after arrow type parameters'
expect_parity input-family.gk
expect_invalid parseint-arity.gk 'parseInt(...) requires exactly one argument'
expect_parity switch-pre-case.gk
expect_invalid deep-nesting.gk 'expression is nested too deeply'
expect_invalid operator-chain.gk 'expression chain is too long'


# Single-file fixtures cannot prove the package graph: a hierarchy
# split across files, or extended from another package, only lowers
# through the graph the driver hands the compiler. Install the
# migrated compile as the disposable distribution's compile tool and
# run real projects through it, comparing the exact output. The
# programs avoid shorthand literals, which are a later slice.
cp "$migrated_compile" "$goroot/pkg/tool/$host_triplet/compile"
programs="$work/programs"
mkdir -p "$programs/cross-file" "$programs/cross-package/lib" "$programs/cross-package/mid"
cat > "$programs/cross-file/gecko.json" <<'EOF'
{"name":"migrated-cross-file","version":"1.0.0","main":"main.gk","type":"common","scripts":{}}
EOF
cat > "$programs/cross-file/animal.gk" <<'EOF'
package main

class Animal {
	constructor(public kind: string) {}

	speak(): string {
		return this.kind + " faz som"
	}

	describe(): string {
		return this.speak() + "!"
	}
}

func announce(animal: *Animal): string {
	return animal.speak()
}

enum Mood {
	Calm
	Happy
}
EOF
cat > "$programs/cross-file/dog.gk" <<'EOF'
package main

class Dog extends Animal {
	constructor() {
		super("cachorro")
		println(this.speak())
	}

	speak(): string {
		return super.speak() + " e late"
	}
}

class Cat extends Animal {
	constructor() {
		super("gato")
	}
}
EOF
cat > "$programs/cross-file/main.gk" <<'EOF'
package main

func makeDog(): *Animal {
	return new Dog()
}

func main() {
	var pets: []*Animal = []*Animal{new Dog(), new Cat()}
	for (item of pets) {
		println(item.describe())
	}
	println(announce(new Cat()))
	println(makeDog().speak())
	var rex: *Animal = new Dog()
	println(rex.kind)
	var mood: Mood = Mood.Happy
	switch (mood) {
	case Mood.Calm: {
		println("calmo")
	}
	case Mood.Happy: {
		println(mood)
	}
	}
}
EOF
cat > "$programs/cross-package/gecko.json" <<'EOF'
{"name":"migrated-cross-package","version":"1.0.0","main":"main.gk","type":"common","scripts":{}}
EOF
cat > "$programs/cross-package/lib/animal.gk" <<'EOF'
package lib

export class Animal {
	constructor(public kind: string) {}

	speak(): string {
		return this.kind + " faz som"
	}

	describe(): string {
		return this.speak() + "!"
	}
}

export { kind, speak, describe }

export func announce(animal: *Animal): string {
	return animal.speak()
}

export enum Mood {
	Calm
	Happy
}

export func currentMood(): Mood {
	return Mood.Happy
}
EOF
cat > "$programs/cross-package/mid/mammal.gk" <<'EOF'
package mid

import lib from "gecko.local/migrated-cross-package/lib"

class Warm extends lib.Animal {
	constructor(kind: string) {
		super(kind)
	}

	speak(): string {
		return this.kind + " quente"
	}
}

export class Mammal extends Warm {
	constructor(kind: string) {
		super(kind)
	}

	nurse(): string {
		return this.kind + " mama"
	}
}

export { speak, nurse }
EOF
cat > "$programs/cross-package/main.gk" <<'EOF'
package main

import lib from "gecko.local/migrated-cross-package/lib"
import mid from "gecko.local/migrated-cross-package/mid"
import { Mammal } from "gecko.local/migrated-cross-package/mid"
import { Mood } from "gecko.local/migrated-cross-package/lib"

class Dog extends mid.Mammal {
	constructor() {
		super("cachorro")
		println(this.speak())
	}

	speak(): string {
		return super.speak() + " e late"
	}
}

class Cat extends lib.Animal {
	constructor() {
		super("gato")
	}

	speak(): string {
		return this.kind + " mia"
	}
}

class Puppy extends Mammal {
	constructor(public name: string) {
		super("filhote")
	}

	speak(): string {
		return this.name + " chora"
	}
}

func main() {
	var pets: []*lib.Animal = []*lib.Animal{new Dog(), new Cat(), new Puppy("bob")}
	for (item of pets) {
		println(item.describe())
	}
	println(lib.announce(new Cat()))
	var mammal: *mid.Mammal = new Dog()
	println(mammal.nurse())
	var rex: *lib.Animal = new Dog()
	println(rex.kind)
	var mood: lib.Mood = lib.currentMood()
	switch (mood) {
	case lib.Mood.Calm: {
		println("calmo")
	}
	case Mood.Happy: {
		println(mood, Mood.Calm)
	}
	}
}
EOF

expect_program() {
	local name="$1" expected="$2"
	local output
	# A fresh build cache per program: a warm cache can mask a
	# frontend bug that only fires when the standard library itself
	# is compiled under the user project's environment context.
	if ! output="$(cd "$programs/$name" && env HOME="$work/home" GOCACHE="$work/gocache-$name" "$work/dist/bin/gecko" run . 2>&1)"; then
		echo "check-migrated-frontend: program $name failed with the migrated frontend:" >&2
		echo "$output" >&2
		fail=1
		return
	fi
	if [[ "$output" != "$expected" ]]; then
		echo "check-migrated-frontend: program $name produced unexpected output:" >&2
		diff <(printf '%s\n' "$expected") <(printf '%s\n' "$output") >&2 || true
		fail=1
		return
	fi
	echo "check-migrated-frontend: program $name ok"
}

expect_program cross-file 'cachorro faz som e late
cachorro faz som e late!
gato faz som!
gato faz som
cachorro faz som e late
cachorro faz som e late
cachorro faz som e late
cachorro
Happy'
expect_program cross-package 'cachorro quente e late
cachorro quente e late!
gato mia!
bob chora!
gato mia
cachorro quente e late
cachorro mama
cachorro quente e late
cachorro
Happy Calm'

# Manifest aliases and source-root short imports resolve in the
# migrated frontend through the same shared alias package the loader
# uses: default, named and suffixed alias imports, a parent class
# reached through an alias, an alias shadowing a std package name in
# user code only, and short imports under source.root.
mkdir -p "$programs/manifest-alias/lib/sub" "$programs/manifest-alias/localstrings" \
	"$programs/source-short/src/lib"
cat > "$programs/manifest-alias/gecko.json" <<'EOF'
{"name":"migrated-manifest-alias","version":"1.0.0","main":"main.gk","type":"common","alias":{"@lib":["$root/lib"],"strings":["$root/localstrings"]},"scripts":{}}
EOF
cat > "$programs/manifest-alias/lib/animal.gk" <<'EOF'
package lib

export class Animal {
	constructor(public kind: string) {}

	speak(): string {
		return this.kind + " faz som"
	}
}

export { kind, speak }
EOF
cat > "$programs/manifest-alias/lib/sub/sub.gk" <<'EOF'
package sub

export func Label(): string {
	return "sub"
}
EOF
cat > "$programs/manifest-alias/localstrings/strings.gk" <<'EOF'
package strings

export func Shout(text: string): string {
	return "local:" + text
}
EOF
cat > "$programs/manifest-alias/main.gk" <<'EOF'
package main

import fmt from "fmt"
import lib from "@lib"
import { Animal } from "@lib"
import sub from "@lib/sub"
import strings from "strings"

class Dog extends Animal {
	constructor() {
		super("cachorro")
	}

	speak(): string {
		return super.speak() + " e late"
	}
}

class Cat extends lib.Animal {
	constructor() {
		super("gato")
	}
}

func main() {
	var pets: []*Animal = []*Animal{new Dog(), new Cat()}
	for (item of pets) {
		println(item.speak())
	}
	println(sub.Label(), strings.Shout("ok"), fmt.Sprintf("%s", "std"))
}
EOF
expect_program manifest-alias 'cachorro faz som e late
gato faz som
sub local:ok std'

cat > "$programs/source-short/gecko.json" <<'EOF'
{"name":"migrated-source-short","version":"1.0.0","main":"src/main.gk","type":"common","source":{"root":"src"},"scripts":{}}
EOF
cat > "$programs/source-short/src/lib/animal.gk" <<'EOF'
package lib

export class Animal {
	constructor(public kind: string) {}

	speak(): string {
		return this.kind + " faz som"
	}
}

export { kind, speak }
EOF
cat > "$programs/source-short/src/main.gk" <<'EOF'
package main

import lib from "lib"
import { Animal } from "lib"

class Dog extends Animal {
	constructor() {
		super("cachorro")
	}

	speak(): string {
		return super.speak() + " e late"
	}
}

func main() {
	var rex: *lib.Animal = new Dog()
	println(rex.speak())
}
EOF
expect_program source-short 'cachorro faz som e late'

# A parent the other package does not export is a clear diagnostic
# through the same graph, never a silent lowering.
cp -a --no-preserve=ownership "$programs/cross-package" "$programs/unexported-parent"
cat >> "$programs/unexported-parent/lib/animal.gk" <<'EOF'

class Hidden {
	constructor() {}
}
EOF
cat >> "$programs/unexported-parent/main.gk" <<'EOF'

class Sneaky extends lib.Hidden {
	constructor() {
		super()
	}
}
EOF
if bad_out="$(cd "$programs/unexported-parent" && env HOME="$work/home" "$work/dist/bin/gecko" run . 2>&1)"; then
	echo "check-migrated-frontend: program unexported-parent was accepted by the migrated frontend" >&2
	fail=1
elif ! grep -Fq 'Hidden is not exported by its package' <<<"$bad_out"; then
	echo "check-migrated-frontend: program unexported-parent diagnostic mismatch:" >&2
	echo "$bad_out" >&2
	fail=1
else
	echo "check-migrated-frontend: program unexported-parent invalid ok"
fi

if [[ "$fail" -ne 0 ]]; then
	echo "check-migrated-frontend: FAILED ($checked fixtures checked)" >&2
	exit 1
fi
echo "check-migrated-frontend: $checked fixtures ok ($parity_count parity, $pending_count pending, $invalid_count invalid)"
