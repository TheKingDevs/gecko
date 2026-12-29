#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Run every direct Gecko fixture against the patched compiler toolchain.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd)"
fail=0
# Every fixture runs under a timeout: a parser loop must fail the gate,
# not hang it (regression: expression keys in shorthand literals).
run_direct() {
	timeout 120 bash "$root/src/gecko/compiler/scripts/direct.sh" "$@"
}
cleanup_temps=()
cleanup() {
	if ((${#cleanup_temps[@]})); then
		rm -rf "${cleanup_temps[@]}"
	fi
}
trap cleanup EXIT

for src in "$root"/src/gecko/compiler/testdata/direct/*.gk; do
	out="${src%.gk}.out"
	printf '=== %s\n' "${src##*/}"
	if ! run_direct "$src" "$out"; then
		fail=1
	fi
done

# The removed print error idioms must be rejected by the compiler itself
# (these fixtures bypass the frontend) with a diagnostic teaching the
# error constructor, not a type error or a silent build.
check_invalid_direct() {
	local src="$1"
	local pattern="$2"
	printf '=== invalid/%s\n' "${src##*/}"
	local output
	if output="$(run_direct -build-only "$src" 2>&1)"; then
		printf 'invalid fixture %s compiled successfully\n' "${src##*/}" >&2
		fail=1
		return
	fi
	if ! grep -Fq "$pattern" <<<"$output"; then
		printf 'invalid fixture %s was not rejected with %s:\n%s\n' \
			"${src##*/}" "'$pattern'" "$output" >&2
		fail=1
	fi
}

invalid_dir="$root/src/gecko/compiler/testdata/direct/invalid"
check_invalid_direct "$invalid_dir/throw-print.gk" \
	'throw print(...) is not supported: print does not build an error; use throw `message: ${err}` or throw error(...) instead'
check_invalid_direct "$invalid_dir/print-error.gk" \
	'print(error, ...) is not supported: print does not build an error; use error(...) instead'
check_invalid_direct "$invalid_dir/print-error-context.gk" \
	'print(...) does not build an error; use error(...) instead'
check_invalid_direct "$invalid_dir/template-bad-expr.gk" \
	'invalid template expression: syntax error: unexpected EOF, expected expression'
check_invalid_direct "$invalid_dir/template-trailing.gk" \
	'invalid template expression: unexpected "2" after expression'
check_invalid_direct "$invalid_dir/template-format-type.gk" \
	'invalid template format spec "05d": verb d does not accept string'
check_invalid_direct "$invalid_dir/quote-arity.gk" \
	'quote(...) requires exactly one argument: use quote(value)'
check_invalid_direct "$invalid_dir/quote-type.gk" \
	'quote(...) requires a string argument, not int'
check_invalid_direct "$invalid_dir/error-cause-type.gk" \
	'error(...) cause must be an error, not int: interpolate it into the message or pass an error value'
check_invalid_direct "$invalid_dir/try-void-return.gk" \
	'too many return values'
# Embedded types in a shape promote like the anonymous field they
# lower to: ambiguity and duplication are errors, and a member that
# is neither a named field nor a bare embedded type is rejected with
# both spellings named.
check_invalid_direct "$invalid_dir/embedding-ambiguous.gk" \
	'ambiguous selector b.Name'
check_invalid_direct "$invalid_dir/embedding-duplicate.gk" \
	'Point redeclared'
check_invalid_direct "$invalid_dir/embedding-slice.gk" \
	'expected interface field name or embedded type'
check_invalid_direct "$invalid_dir/embedding-syntax.gk" \
	"expected : after interface field name, or a bare type name to embed it"
# A method only the subclass defines is not callable through the base
# reference, and an override must keep the base signature (a covariant
# class-pointer result aside); both are diagnosed in source names.
check_invalid_direct "$invalid_dir/inheritance-child-method.gk" \
	'method bark is defined on Dog, not on Animal'
check_invalid_direct "$invalid_dir/inheritance-override-signature.gk" \
	'Dog.speak overrides Animal.speak with an incompatible signature'
# while is its own loop, in binds the key and of the value, a const
# loop variable and a literal loop target are rejected, range(...)
# takes 1 to 3 arguments, and a const binding cannot be reassigned.
check_invalid_direct "$invalid_dir/const-for.gk" \
	'const cannot be a for loop variable'
check_invalid_direct "$invalid_dir/for-literal-in.gk" \
	'for loop variable must be a name'
# The compatibility spellings are gone: an empty header and the pair
# range clause are rejected teaching for (true) and the pair form.
check_invalid_direct "$invalid_dir/for-empty.gk" \
	"for () is not an infinite loop: use 'for (true) { ... }'"
check_invalid_direct "$invalid_dir/for-semisemi.gk" \
	"for (;;) is not an infinite loop: use 'for (true) { ... }'"
check_invalid_direct "$invalid_dir/for-range-pair.gk" \
	"for (key, value = range xs) is not Gecko syntax: use 'for (key, value of xs)'"
check_invalid_direct "$invalid_dir/for-range-pair-var.gk" \
	"for (var key, value = range xs) is not Gecko syntax: use 'for (var key, value of xs)'"
check_invalid_direct "$invalid_dir/inof-pair-in.gk" \
	"for (key, value in xs) is not Gecko syntax" 
check_invalid_direct "$invalid_dir/while-no-parens.gk" \
	'while requires parentheses: use while (cond) { ... }'
check_invalid_direct "$invalid_dir/while-non-bool.gk" \
	'while condition must be boolean'
check_invalid_direct "$invalid_dir/range-arity.gk" \
	'range(...) takes 1 to 3 arguments'
check_invalid_direct "$invalid_dir/const-assign.gk" \
	'cannot assign to const "Tts"'
# default takes no colon, in switch or select: the compiler itself
# rejects the colon spelling and teaches 'default { ... }'.
check_invalid_direct "$invalid_dir/default-colon.gk" \
	"'default:' is not Gecko syntax: use 'default { ... }'"
check_invalid_direct "$invalid_dir/default-colon-select.gk" \
	"'default:' is not Gecko syntax: use 'default { ... }'"

# The language contract: bool is the only boolean type name, an
# override is verified against the parent (and a near-miss method
# name is not a silent new method), export has no rename form,
# shorthand entries are keyed (never positional), a void call is not a value and map
# stays a keyword in member position.
check_invalid_direct "$invalid_dir/boolean-type.gk" \
	'boolean is not a type in Gecko: use bool'
check_invalid_direct "$invalid_dir/override-typo.gk" \
	'has no method speek'
check_invalid_direct "$invalid_dir/override-near-miss.gk" \
	'did you mean speak?'
check_invalid_direct "$invalid_dir/export-as.gk" \
	'export rename is not supported'
check_invalid_direct "$invalid_dir/shorthand-entry.gk" \
	"shorthand literal entries are keyed: use 'name: name'"
check_invalid_direct "$invalid_dir/shorthand-positional.gk" \
	"shorthand literal entries are keyed: use 'name: value', positional values are not a shorthand literal"
check_invalid_direct "$invalid_dir/void-value.gk" \
	'used as value'
check_invalid_direct "$invalid_dir/keyword-member.gk" \
	'map is a keyword and cannot be a field or method name'


# Null safety lives in the frontend, which the direct fixtures above
# bypass, so its fixtures go through a real gecko build and run: the
# valid flow fixture must compile and print its expected output, and
# each invalid fixture must be rejected with the diagnostic teaching
# the correction.
check_frontend_project() {
	local src="$1"
	local project
	project="$(mktemp -d "${TMPDIR:-/tmp}/gecko-null-frontend.XXXXXX")"
	cleanup_temps+=("$project")
	cp "$src" "$project/main.gk"
	printf '{"name":"null-fixture","version":"1.0.0","main":"main.gk","type":"common","scripts":{}}' \
		> "$project/gecko.json"
	printf '%s' "$project"
}

check_valid_frontend() {
	local src="$1"
	local expected="$2"
	printf '=== frontend/%s\n' "${src##*/}"
	if [[ ! -x "$root/bin/gecko" ]]; then
		printf 'bin/gecko missing: run make build first\n' >&2
		fail=1
		return
	fi
	local project
	project="$(check_frontend_project "$src")"
	local output
	if ! output="$(cd "$project" && "$root/bin/gecko" run 2>&1)"; then
		printf 'valid fixture %s failed through the frontend: %s\n' \
			"${src##*/}" "$output" >&2
		fail=1
		return
	fi
	if ! diff -u "$expected" <(printf '%s\n' "$output"); then
		printf 'valid fixture %s produced unexpected output\n' "${src##*/}" >&2
		fail=1
	fi
}

check_invalid_frontend() {
	local src="$1"
	local pattern="$2"
	printf '=== invalid/%s (frontend)\n' "${src##*/}"
	if [[ ! -x "$root/bin/gecko" ]]; then
		printf 'bin/gecko missing: run make build first\n' >&2
		fail=1
		return
	fi
	local project
	project="$(check_frontend_project "$src")"
	local output
	if output="$(cd "$project" && "$root/bin/gecko" build 2>&1)"; then
		printf 'invalid fixture %s compiled successfully\n' "${src##*/}" >&2
		fail=1
		return
	fi
	if ! grep -Fq "$pattern" <<<"$output"; then
		printf 'invalid fixture %s was not rejected with %s:\n%s\n' \
			"${src##*/}" "'$pattern'" "$output" >&2
		fail=1
	fi
}

direct_dir="$root/src/gecko/compiler/testdata/direct"
# The compiler regressions also run through the frontend: the package
# graph it computes is what classified an inferred error global as a
# string cause when the global was declared after the function.
check_valid_frontend "$direct_dir/compiler-regressions.gk" "$direct_dir/compiler-regressions.out"
check_valid_frontend "$direct_dir/null-safety.gk" "$direct_dir/null-safety.out"
check_valid_frontend "$direct_dir/null-flow.gk" "$direct_dir/null-flow.out"
check_invalid_frontend "$invalid_dir/null-optional-access.gk" \
	'"user" may be null here: use '"'"'user?.name'"'"', check '"'"'if (user != null)'"'"' first, or assert '"'"'user!.name'"'"''
check_invalid_frontend "$invalid_dir/null-param.gk" \
	'"user" may be null here: use '"'"'user?.name'"'"', check '"'"'if (user != null)'"'"' first, or assert '"'"'user!.name'"'"''
check_invalid_frontend "$invalid_dir/null-field-access.gk" \
	'"team.leader" may be null here: fields and globals do not narrow like locals'
check_invalid_frontend "$invalid_dir/null-closure-capture.gk" \
	'a check outside the closure does not carry into it, so check inside the closure'
check_invalid_frontend "$invalid_dir/null-reassigned.gk" \
	'"user" may be null here: use '"'"'user?.name'"'"''
check_invalid_frontend "$invalid_dir/null-index.gk" \
	'"scores" may be null here: use '"'"'scores?.[...]'"'"', check '"'"'if (scores != null)'"'"' first, or assert '"'"'scores![...]'"'"''
check_invalid_frontend "$invalid_dir/null-call-result.gk" \
	'"find(...)" may be null here: use '"'"'find(...)?.name'"'"' or assign it to a variable and check that first'
# The nil-receiver allowance is only for method calls on a raw pointer
# local (the Go interop contract, proven valid in null-flow.gk): a
# declared optional still rejects a plain method call, and a raw
# pointer still rejects field access, which has no nil contract.
check_invalid_frontend "$invalid_dir/null-optional-method.gk" \
	'"user" is always null here: use '"'"'user?.greet'"'"' or assign a value first'
check_invalid_frontend "$invalid_dir/null-raw-field.gk" \
	'"empty" is always null here: use '"'"'empty?.Value'"'"' or assign a value first'

# Member modifiers and statement forms live in the frontend, like
# null safety: private and readonly constructor properties are
# enforced, boolean teaches bool, and ++ is a statement.
check_invalid_frontend "$invalid_dir/private-access.gk" \
	'name is private to class Person'
check_invalid_frontend "$invalid_dir/readonly-assign.gk" \
	'name is readonly in class Person'
check_invalid_frontend "$invalid_dir/boolean-type.gk" \
	'boolean is not a type in Gecko: use bool'
check_invalid_frontend "$invalid_dir/export-as.gk" \
	'export rename is not supported'
check_invalid_frontend "$invalid_dir/increment-expression.gk" \
	'i++ is a statement, not an expression'
check_invalid_frontend "$invalid_dir/crossed-index.gk" \
	'use ana.name instead'
check_invalid_frontend "$invalid_dir/crossed-dot.gk" \
	'use scores["ana"] instead'
check_invalid_frontend "$invalid_dir/literal-class-arg.gk" \
	'construct it with new Person(...) instead of a literal'

# Cross-file contracts go through the real driver, which is what
# computes the package graph and validates null safety across files:
# inheritance dispatch/conversion with base, child and use in three
# files, optional contracts declared in another file, and an imported
# class constructed through its package and by named import.
check_frontend_project_dir() {
	local project="$1"
	local expected="$2"
	printf '=== frontend/%s/\n' "${project##*/}"
	if [[ ! -x "$root/bin/gecko" ]]; then
		printf 'bin/gecko missing: run make build first\n' >&2
		fail=1
		return
	fi
	local output
	if ! output="$(cd "$project" && "$root/bin/gecko" run 2>&1)"; then
		printf 'valid project %s failed through the frontend: %s\n' \
			"${project##*/}" "$output" >&2
		fail=1
		return
	fi
	if ! diff -u "$expected" <(printf '%s\n' "$output"); then
		printf 'valid project %s produced unexpected output\n' "${project##*/}" >&2
		fail=1
	fi
}

check_frontend_project_dir "$direct_dir/cross-file-inheritance" \
	"$direct_dir/cross-file-inheritance/cross-file-inheritance.out"
check_frontend_project_dir "$direct_dir/cross-file-null" \
	"$direct_dir/cross-file-null/cross-file-null.out"
check_frontend_project_dir "$direct_dir/imported-class" \
	"$direct_dir/imported-class/imported-class.out"
check_frontend_project_dir "$direct_dir/cross-package-inheritance" \
	"$direct_dir/cross-package-inheritance/cross-package-inheritance.out"
check_frontend_project_dir "$direct_dir/import-alias-common" \
	"$direct_dir/import-alias-common/import-alias-common.out"

# Diagnostics speak in written names: a compiler error never shows a
# lowered type, a generated constructor or helper, a staged path or
# Go vocabulary. Each case must teach the correction and pass the
# negative grep.
check_diagnostic() {
	local name="$1"
	local pattern="$2"
	local main_src="$3"
	local extra_name="${4:-}"
	local extra_src="${5:-}"
	printf '=== diagnostic/%s\n' "$name"
	if [[ ! -x "$root/bin/gecko" ]]; then
		printf 'bin/gecko missing: run make build first\n' >&2
		fail=1
		return
	fi
	local project
	project="$(mktemp -d "${TMPDIR:-/tmp}/gecko-diagnostic.XXXXXX")"
	cleanup_temps+=("$project")
	printf '%s\n' "$main_src" > "$project/main.gk"
	if [[ -n "$extra_name" ]]; then
		mkdir -p "$project/$(dirname "$extra_name")"
		printf '%s\n' "$extra_src" > "$project/$extra_name"
	fi
	printf '{"name":"diagnostic","version":"1.0.0","main":"main.gk","type":"common","scripts":{}}' \
		> "$project/gecko.json"
	local output
	if output="$(cd "$project" && "$root/bin/gecko" build 2>&1)"; then
		printf 'diagnostic case %s compiled successfully\n' "$name" >&2
		fail=1
		return
	fi
	if ! grep -Fq "$pattern" <<<"$output"; then
		printf 'diagnostic case %s was not rejected with %s:\n%s\n' \
			"$name" "'$pattern'" "$output" >&2
		fail=1
	fi
	if grep -Eq '_gecko|__gk|New[A-Z]|\*(animal|dog|cat|user)\b|gecko-build-|go get|struct literal|untyped .* constant|interface type any' <<<"$output"; then
		printf 'diagnostic case %s leaked an internal name:\n%s\n' "$name" "$output" >&2
		fail=1
	fi
}

check_diagnostic "child-method" \
	'method bark is defined on Dog, not on Animal' \
	'package main
class Animal { constructor(public kind: string) {} speak(): string { return this.kind } }
class Dog extends Animal { constructor() { super("cao") } bark(): string { return "au" } }
func main() { var a: *Animal = new Dog(); println(a.bark()) }'
check_diagnostic "cannot-use-class" \
	'cannot use new Dog() as int: it has type *Dog' \
	'package main
class Dog { constructor() {} }
func main() { var n: int = new Dog(); println(n) }'
check_diagnostic "unknown-class" \
	'undefined: Cat: check the class name' \
	'package main
func main() { println(new Cat()) }'
check_diagnostic "extends-unknown" \
	'class Dog extends Animal: Animal is not declared in this package' \
	'package main
class Dog extends Animal { constructor() {} }
func main() { println(new Dog()) }'
check_diagnostic "extends-shape" \
	'class Dog extends Point: Point is a shape, and extends requires a class' \
	'package main
interface Point { x: int }
class Dog extends Point { constructor() {} }
func main() { println(new Dog()) }'
check_diagnostic "extends-cycle" \
	'forms an inheritance cycle' \
	'package main
class A extends B { constructor() {} }
class B extends A { constructor() {} }
func main() { println(new A()) }'
check_diagnostic "null-cross-file" \
	'"u" may be null here' \
	'package main
func main() { var u = findUser(); println(u.name) }' \
	'user.gk' \
	'package main
class User { constructor(public name: string) {} }
func findUser(): User? { return null }'
check_diagnostic "template-field-type" \
	'verb d does not accept string' \
	'package main
class Dog { constructor(public name: string) {} }
func main() { var d = new Dog("rex"); println(`${d.name:05d}`) }'
check_diagnostic "generic-constraint" \
	'does not satisfy the type constraint' \
	'package main
func first[T: interface{ ~int | ~string }](xs: []T): T { return xs[0] }
func main() { println(first([true])) }'
check_diagnostic "import-missing-package" \
	'cannot find package "gecko.local/diagnostic/nope" in this project' \
	'package main
import nope from "gecko.local/diagnostic/nope"
func main() { println(nope.X) }'
check_diagnostic "exported-class-private-member" \
	'is not exported by its package' \
	'package main
import lib from "gecko.local/diagnostic/lib"
func main() { var a = lib.make(); println(a?.kind ?? "x") }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} }
export func make(): Animal? { return new Animal("cao") }'

check_diagnostic "extends-unexported" \
	'class Dog extends lib.Animal: Animal is not exported by its package' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Animal { constructor() { super("cao") } }
func main() { println(new Dog()) }' \
	'lib/animal.gk' \
	'package lib
class Animal { constructor(public kind: string) {} }'
check_diagnostic "extends-imported-shape" \
	'class Dog extends lib.Point: Point is a shape, and extends requires a class' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Point { constructor() {} }
func main() { println(new Dog()) }' \
	'lib/point.gk' \
	'package lib
export interface Point { x: int }'
check_diagnostic "extends-imported-unknown" \
	'that package does not export a class Animal' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Animal { constructor() {} }
func main() { println(new Dog()) }' \
	'lib/other.gk' \
	'package lib
export func ping(): string { return "pong" }'
check_diagnostic "override-private-imported" \
	'cannot override Animal.speak' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Animal { constructor() { super("cao") } speak(): string { return "au" } }
func main() { var a: *lib.Animal = new Dog(); println(a) }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} speak(): string { return this.kind } }
export { kind }'
check_diagnostic "override-incompatible-imported" \
	'overrides Animal.speak with an incompatible signature' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Animal { constructor() { super("cao") } speak(): int { return 1 } }
func main() { var a: *lib.Animal = new Dog(); println(a.speak()) }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} speak(): string { return this.kind } }
export { kind, speak }'
check_diagnostic "extends-missing-super" \
	'the Animal constructor takes 1 argument(s), so the Dog constructor must call super(...)' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Animal { constructor() {} }
func main() { println(new Dog()) }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} }
export { kind }'
check_diagnostic "extends-field-redeclared" \
	'class Dog redeclares field kind inherited from Animal' \
	'package main
import lib from "gecko.local/diagnostic/lib"
class Dog extends lib.Animal { constructor(public kind: string) { super(kind) } }
func main() { println(new Dog("cao")) }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} }
export { kind }'

check_diagnostic "import-alias-missing" \
	'import alias requires an identifier after' \
	'package main
import { Animal as } from "gecko.local/diagnostic/lib"
func main() { println(1) }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} }'
check_diagnostic "import-alias-duplicate" \
	'duplicate import name "Bicho"' \
	'package main
import { Animal as Bicho, make as Bicho } from "gecko.local/diagnostic/lib"
func main() { println(1) }' \
	'lib/animal.gk' \
	'package lib
export class Animal { constructor(public kind: string) {} }
export func make(): *Animal { return new Animal("cao") }'

check_diagnostic "fallthrough-case" \
	'fallthrough is not supported: a case does not fall into the next one' \
	'package main
func main() { switch (1) { case 1: { println("one"); fallthrough } default { println("other") } } }'
check_diagnostic "range-step-zero" \
	'range(...) step cannot be zero' \
	'package main
func main() { for (i of range(0, 10, 0)) { println(i) } }'
check_diagnostic "in-of-channel" \
	'a channel receives with' \
	'package main
func main() { var ch = make(chan int, 1); ch <- 1; close(ch); for (v of ch) { println(v) } }'
check_diagnostic "duplicate-class-cross-file" \
	'"A" is already declared in this package' \
	'package main
class A { constructor() {} }
func main() { println(new A()) }' \
	'other.gk' \
	'package main
class A { constructor() {} }'

# Hostile shapes are rejected in bounded time with the correction,
# never by hanging the frontend or the compiler: a long operator
# chain, deep nesting and a selector chain.
check_hostile() {
	local name="$1"
	local pattern="$2"
	local generator="$3"
	printf '=== hostile/%s\n' "$name"
	local project
	project="$(mktemp -d "${TMPDIR:-/tmp}/gecko-hostile.XXXXXX")"
	cleanup_temps+=("$project")
	python3 -c "$generator" > "$project/main.gk"
	printf '{"name":"hostile","version":"1.0.0","main":"main.gk","type":"common","scripts":{}}' \
		> "$project/gecko.json"
	local start=$SECONDS
	local output
	if output="$(cd "$project" && timeout 15 "$root/bin/gecko" build 2>&1)"; then
		printf 'hostile case %s compiled successfully\n' "$name" >&2
		fail=1
		return
	fi
	if (( SECONDS - start >= 15 )); then
		printf 'hostile case %s was not rejected in bounded time\n' "$name" >&2
		fail=1
	fi
	if ! grep -Fq "$pattern" <<<"$output"; then
		printf 'hostile case %s was not rejected with %s:\n%s\n' \
			"$name" "'$pattern'" "$output" >&2
		fail=1
	fi
}
check_hostile "operator-chain" \
	'expression chain is too long' \
	'print("package main\nfunc main() { println(" + "+".join(["1"]*20000) + ") }")'
check_hostile "deep-nesting" \
	'expression is nested too deeply' \
	'print("package main\nfunc main() { var x = " + "["*5000 + "1" + "]"*5000 + "; println(x) }")'
check_hostile "deep-object" \
	'expression is nested too deeply' \
	'print("package main\nfunc main() { var x = " + "{a: "*2000 + "1" + "}"*2000 + "; println(x) }")'
check_hostile "unary-chain" \
	'expression chain is too long' \
	'print("package main\nfunc main() { println(" + "-"*5000 + "1) }")'
check_hostile "selector-chain" \
	'expression chain is too long' \
	'print("package main\nclass A { constructor(public next: *A) {} }\nfunc main() { var a = new A(null); println(a" + ".next"*5000 + ") }")'

for config in "$root"/src/gecko/compiler/testdata/direct/*/gecko.json; do
	[[ -f "$config" ]] || continue
	project="$(dirname "$config")"
	name="$(basename "$project")"
	# The cross-file hierarchy fixture needs the package graph only
	# the real driver computes; it already ran through bin/gecko
	# above. The direct compiler gate is same-file by design.
	if [[ "$name" == "cross-file-inheritance" || "$name" == "cross-package-inheritance" || "$name" == "import-alias-common" ]]; then
		continue
	fi
	out="$project/$name.out"
	printf '=== %s/\n' "$name"
	if ! run_direct "$project" "$out"; then
		fail=1
	fi
done

# Alias, source-root and flag cases from examples/ are part of the direct
# gate too. The CLI derives the module path from the manifest; direct.sh now
# uses the same rule when -module is omitted.
examples=(
	"alias-collision:alias_collision.txt"
	"alias-only:alias_only.txt"
	"source-imports:source_imports.txt"
)
for spec in "${examples[@]}"; do
	name="${spec%%:*}"
	expected="${spec#*:}"
	project="$root/examples/projects/$name"
	if [[ "$name" == "alias-only" ]]; then
		tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-alias-only.XXXXXX")"
		cleanup_temps+=("$tmp")
		mkdir -p "$tmp/project/lib"
		cp -R "$project/." "$tmp/project/"
		cp "$root/examples/projects/local-package/lib/greet.gk" "$tmp/project/lib/greet.gk"
		project="$tmp/project"
	fi
	printf '=== examples/projects/%s/\n' "$name"
	if ! run_direct "$project" \
		"$root/examples/expected/$expected"; then
		fail=1
	fi
done

# A manifest without aliases must still resolve a declared dependency by its
# real name, proving alias precedence is not a general import rewrite.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-alias-control.XXXXXX")"
cleanup_temps+=("$tmp")
cp -R "$root/examples/projects/alias-collision/." "$tmp/project/"
python3 - "$tmp/project/gecko.json" <<'PY'
import json
import sys

path = sys.argv[1]
config = json.load(open(path, encoding="utf-8"))
config.pop("alias", None)
config["dependencies"] = {"greet": "./dep"}
with open(path, "w", encoding="utf-8") as out:
    json.dump(config, out, indent=2)
PY
(cd "$tmp/project" && "$root/bin/gpm" add greet=./dep >/dev/null)
printf '=== alias control (no alias)\n'
if ! run_direct "$tmp/project" \
	"$root/examples/expected/alias_collision_plain.txt"; then
	fail=1
fi

# Named imports must also resolve in type positions, not only expressions.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-named-types.XXXXXX")"
cleanup_temps+=("$tmp")
cp -R "$root/examples/projects/source-imports/." "$tmp/project/"
mkdir -p "$tmp/project/lib"
cp "$root/examples/projects/local-package/lib/greet.gk" "$tmp/project/lib/greet.gk"
cp "$tmp/project/dep_main.gk" "$tmp/project/src/cmd/app/main.gk"
python3 - "$tmp/project/gecko.json" <<'PY'
import json
import sys

path = sys.argv[1]
config = json.load(open(path, encoding="utf-8"))
config["dependencies"] = {"example.com/greet": "./lib"}
with open(path, "w", encoding="utf-8") as out:
    json.dump(config, out, indent=2)
PY
(cd "$tmp/project" && "$root/bin/gpm" add example.com/greet=./lib >/dev/null)
printf '=== named import types\n'
if ! run_direct "$tmp/project" \
	"$root/examples/expected/source_imports_dep.txt"; then
	fail=1
fi

printf '=== -module override\n'
if ! run_direct -build-only \
	-module custom.example/app -o "$tmp/custom-module.bin" \
	"$root/src/gecko/compiler/testdata/direct/custom-module" || [[ ! -s "$tmp/custom-module.bin" ]]; then
	fail=1
fi

printf '=== -os/-arch override\n'
if ! run_direct -build-only \
	-os linux -arch arm64 -o "$tmp/cross.bin" \
	"$root/examples/projects/source-imports" || [[ ! -s "$tmp/cross.bin" ]]; then
	fail=1
fi

fuzz_cases="${GK_FUZZ_CASES:-12}"
if [[ "$fuzz_cases" != "0" ]]; then
	printf '=== fuzz (python oracle) (%s cases)\n' "$fuzz_cases"
	if ! python3 "$root/src/gecko/compiler/scripts/fuzz-direct.py" "$fuzz_cases"; then
		fail=1
	fi
fi

printf 'FAIL=%d\n' "$fail"
exit "$fail"
