#!/usr/bin/env bash
# Validates the Gecko native frontend and Go module compatibility.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
root="$(cd ../.. && pwd)"
gecko="$root/bin/gecko"

if [[ ! -x "$gecko" ]]; then
	echo "gecko: run 'make build' first" >&2
	exit 1
fi

# The committed source must already be in native frontend form.
"$gecko" fmt main.gk | diff -u main.gk -

"$gecko" build
test -x dist/native-frontend

output="$(dist/native-frontend)"
expected_forms="$(printf 'less than two\nfound two\ngreater than two\nloop 0\nloop 1\nwhile 2\nwhile 3\ncase-hello')"
expected_func="$(printf 'x\nok')"
if [[ "$output" != "$expected_forms" && "$output" != "$expected_func" ]]; then
	printf 'native-frontend: unexpected output\n%s\n' "$output" >&2
	exit 1
fi

output="$("$gecko" build bad/main.gk 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q 'bad/main.gk:4:2: if requires parentheses'; then
	printf 'native-frontend: old syntax was not rejected\n%s\n' "$output" >&2
	exit 1
fi

# Function literals are opaque token regions in the parser, but they must
# still follow Gecko's control syntax and be lowered by the AST emitter.
tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/gecko-native-func-XXXXXX")"
trap 'rm -rf "$tmpdir"' EXIT
printf '{"name":"native-func","version":"1.0.0","description":"t","main":"main.gk","scripts":{}}\n' > "$tmpdir/gecko.json"
cat > "$tmpdir/main.gk" <<'GK'
package main

import "fmt"

func main() {
	var f = func() {
		var i = 0
		for (i = 0; i < 2; i++) {
			if (i == 1) {
				fmt.Println("func-ok")
			}
		}
	}
	f()
}
GK
output="$(cd "$tmpdir" && "$gecko" run 2>&1)"
if [[ "$output" != "func-ok" ]]; then
	printf 'native-frontend: function literal was not lowered\n%s\n' "$output" >&2
	exit 1
fi

cat > "$tmpdir/main.gk" <<'GK'
package main

import "fmt"

func main() {
	var f = func() {
		if true {
			fmt.Println("bad")
		}
	}
	f()
}
GK
output="$("$gecko" fmt "$tmpdir/main.gk" 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q 'if requires parentheses'; then
	printf 'native-frontend: old syntax inside function literal was not rejected by fmt\n%s\n' "$output" >&2
	exit 1
fi
output="$(cd "$tmpdir" && "$gecko" build 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q 'if requires parentheses'; then
	printf 'native-frontend: old syntax inside function literal was not rejected by build\n%s\n' "$output" >&2
	exit 1
fi

# Declaration headers contain interface/struct type literals and generic
# constraints; their braces must not be mistaken for a function body.
cat > "$tmpdir/main.gk" <<'GK'
package main

import "fmt"

type stringer interface {
	String() string
}

type box struct {
	V int
}

func describe(b box) interface{ String() string } {
	return nil
}

var fn = func() int {
	if (true) {
		return 9
	}
	return 0
}

func Map[T interface{ ~int | ~string }](xs []T) []T {
	var out = make([]T, 0, len(xs))
	var x T
	for (_, x = range xs) {
		if (len(out) < 2) {
			out = append(out, x)
		}
	}
	return out
}

func main() {
	fmt.Println(fn(), Map([]int{1, 2, 3}))
	_ = describe(box{})
	_ = stringer(nil)
	switch (fn()) {
	case 9: {
		fmt.Println("switch-ok")
	}
	default: {
		fmt.Println("unexpected")
	}
	}
}
GK
output="$(cd "$tmpdir" && "$gecko" run 2>&1)"
expected_edge="$(printf '9 [1 2]\nswitch-ok')"
if [[ "$output" != "$expected_edge" ]]; then
	printf 'native-frontend: declaration headers were not parsed correctly\n%s\n' "$output" >&2
	exit 1
fi

# The colon belongs to the case expression, not directly to the keyword.
cat > "$tmpdir/main.gk" <<'GK'
package main

func main() {
	var f = func() {
		switch (1) {
		case 1:
			println("bad")
		}
	}
	f()
}
GK
output="$("$gecko" fmt "$tmpdir/main.gk" 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q 'case clause requires a braced block'; then
	printf 'native-frontend: case without a braced block was not rejected\n%s\n' "$output" >&2
	exit 1
fi

# ':=' is never valid Gecko syntax, including inside a range header.
cat > "$tmpdir/main.gk" <<'GK'
package main

func main() {
	x := 1
	_ = x
}
GK
output="$(cd "$tmpdir" && "$gecko" build 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q "':=' is not Gecko syntax: use 'var name = value'"; then
	printf 'native-frontend: short declaration was not rejected\n%s\n' "$output" >&2
	exit 1
fi

cat > "$tmpdir/main.gk" <<'GK'
package main

func main() {
	var xs = []int{1}
	for (_, x := range xs) {
		_ = x
	}
}
GK
output="$(cd "$tmpdir" && "$gecko" build 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q "':=' is not Gecko syntax: use 'var name = value'"; then
	printf 'native-frontend: range short declaration was not rejected\n%s\n' "$output" >&2
	exit 1
fi

# print, println and input are native and need no fmt import.
cat > "$tmpdir/main.gk" <<'GK'
package main

func main() {
	var name = input("name: ")
	print("hello ")
	println(name)
}
GK
output="$(printf 'gecko\n' | (cd "$tmpdir" && "$gecko" run 2>&1))"
expected_builtin='name: hello gecko'
if [[ "$output" != "$expected_builtin" ]]; then
	printf 'native-frontend: builtins were not lowered\n%s\n' "$output" >&2
	exit 1
fi

# Declarations are private until exported. An export in one file must rename
# the declaration and every reference in every file of the same package.
cat > "$tmpdir/api.gk" <<'GK'
package main

func helper() {
	println("helper")
}

interface User {
	name: String,
	age: Number
}

class Animal {
	name: String
	constructor(name: String) {
		this.name = name
	}
	speak() {
		println(this.name)
	}
}

class Dog extends Animal {
	constructor(name: String) {
		super(name)
	}
}

export { helper, User, Animal, Dog }
GK
cat > "$tmpdir/main.gk" <<'GK'
package main

var banner = "banner"

func main() {
	helper()
	var u = User{name: "Ana", age: 30}
	println(u.name, u.age)
	var d = Dog("Bidu")
	d.speak()
	println(banner)
}
GK
output="$(cd "$tmpdir" && "$gecko" run . 2>&1)"
expected_decl="$(
	printf 'helper\nAna 30\nBidu\nbanner'
)"
if [[ "$output" != "$expected_decl" ]]; then
	printf 'native-frontend: visibility or class lowering failed\n%s\n' "$output" >&2
	exit 1
fi

# The formatter keeps the new declarations verbatim and is idempotent.
formatted="$("$gecko" fmt "$tmpdir/api.gk")"
printf '%s\n' "$formatted" > "$tmpdir/api.formatted.gk"
formatted_again="$("$gecko" fmt "$tmpdir/api.formatted.gk")"
if [[ "$formatted" != "$formatted_again" ]]; then
	printf 'native-frontend: format is not idempotent for new syntax\n' >&2
	exit 1
fi

check_decl_error() {
	local label="$1"
	local pattern="$2"
	local code="$3"
	cat > "$tmpdir/main.gk" <<GK
package main

$code
GK
	output="$(cd "$tmpdir" && "$gecko" build 2>&1 || true)"
	if ! printf '%s\n' "$output" | grep -q "$pattern"; then
		printf 'native-frontend: %s was not rejected\n%s\n' "$label" "$output" >&2
		exit 1
	fi
}

check_decl_error 'super without extends' 'super requires a class with extends' 'class A {
	constructor() {
		super()
	}
}'
check_decl_error 'super outside a constructor' 'super is only valid in a constructor' 'class A {
	greet() {
		super()
	}
}'
check_decl_error 'duplicate constructor' 'already has a constructor' 'class A {
	constructor() {}
	constructor() {}
}'
check_decl_error 'old control syntax in a method' 'if requires parentheses' 'class A {
	greet() {
		if true {
			println("bad")
		}
	}
}'
check_decl_error 'field without a type' "expected ':' after field" 'interface User {
	name String
}'
check_decl_error 'empty export list' 'export list cannot be empty' 'export {}'

echo "native-frontend: ok"
