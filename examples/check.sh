#!/usr/bin/env bash
# Executa todos os exemplos Gecko e valida saída, formatação e diagnósticos.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
root="$(cd .. && pwd)"
gecko="$root/bin/gecko"
gpm="$root/bin/gpm"

die() {
	printf 'examples: %s\n' "$*" >&2
	exit 1
}

[[ -x "$gecko" ]] || die "run 'make build' first"
[[ -x "$gpm" ]] || die "run 'make build' first"

tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/gecko-examples-XXXXXX")"
trap 'rm -rf "$tmpdir"' EXIT

new_project() {
	mkdir -p "$1"
	cat > "$1/gecko.json" <<'JSON'
{
  "name": "example",
  "version": "1.0.0",
  "description": "Gecko example.",
  "main": "main.gk",
  "scripts": {}
}
JSON
}

check_example() {
	local src="$1"
	local name="${src##*/}"
	local stem="${name%.gk}"
	local project="$tmpdir/$stem"

	new_project "$project"
	cp "$src" "$project/main.gk"

	local actual
	if [[ "$stem" == "input" ]]; then
		actual="$(printf 'Ana\n30\n' | (cd "$project" && "$gecko" run 2>&1))"
	else
		actual="$(cd "$project" && "$gecko" run 2>&1)"
	fi
	diff -u "expected/$stem.txt" <(printf '%s\n' "$actual") ||
		die "$name produced unexpected output"

	"$gecko" fmt "$project/main.gk" > "$project/formatted.txt"
	diff -u "$project/main.gk" "$project/formatted.txt" ||
		die "$name is not formatted"
}

check_local_package() {
	local project="$tmpdir/local-package"
	mkdir -p "$project/lib"
	(cd "$project" && "$gpm" init -y >/dev/null)
	cp "local_package.gk" "$project/main.gk"
	cp "lib/greet.gk" "$project/lib/greet.gk"

	(
		cd "$project"
		"$gpm" add "example.com/greet=./lib" >/dev/null
		test -f gecko-lock.json
		"$gecko" run > actual.txt
	)
	diff -u "expected/local_package.txt" <(cat "$project/actual.txt") ||
		die "local_package.gk produced unexpected output"

	"$gecko" fmt "$project/lib/greet.gk" > "$tmpdir/greet.formatted.txt"
	diff -u "$project/lib/greet.gk" "$tmpdir/greet.formatted.txt" ||
		die "lib/greet.gk is not formatted"
}

check_invalid() {
	local label="$1"
	local pattern="$2"
	local src="$3"
	local project="$tmpdir/invalid-$label"

	new_project "$project"
	cp "$src" "$project/main.gk"
	local output
	output="$(cd "$project" && "$gecko" build 2>&1 || true)"
	grep -Fq "$pattern" <<<"$output" ||
		die "$label was not rejected with '$pattern': $output"
}

version_output="$("$gecko" version)"
grep -q '^gecko v1.0.0 (' <<<"$version_output" || die 'unexpected gecko version'
version_output="$("$gpm" version)"
grep -q '^gpm 1.0.0$' <<<"$version_output" || die 'unexpected gpm version'
env_output="$("$gecko" env)"
grep -q '^GKPROXY=' <<<"$env_output" || die 'gecko env is missing GKPROXY'
help_output="$("$gecko" help 2>&1)"
grep -q '^Commands:' <<<"$help_output" || die 'gecko help is missing commands'

for src in *.gk; do
	case "$src" in
		invalid_*.gk|local_package.gk) continue ;;
	esac
	check_example "$src"
done
check_local_package

# build, explicit output and cross compilation.
(
	cd "$tmpdir/00_hello"
	"$gecko" build -o hello >/dev/null 2>&1
	test -x hello
	GKOS=linux GKARCH=arm64 "$gecko" build -o hello-arm64 >/dev/null 2>&1
	test -f hello-arm64
) || die 'build or cross build failed'

check_invalid missing-parens 'main.gk:4:2: if requires parentheses' 'invalid_missing_parens.gk'
check_invalid case-block 'main.gk:6:3: case clause requires a braced block' 'invalid_case_block.gk'
check_invalid short-decl "main.gk:4:4: ':=' is not Gecko syntax: use 'var name = value'" 'invalid_short_decl.gk'
check_invalid super 'main.gk:6:3: super requires a class with extends' 'invalid_super.gk'
check_invalid interface-field "main.gk:4:7: expected ':' after field" 'invalid_interface_field.gk'
check_invalid export-list 'main.gk:3:10: export list cannot be empty' 'invalid_export.gk'
check_invalid func-literal 'main.gk:5:3: if requires parentheses' 'invalid_func_literal.gk'
check_invalid method 'main.gk:5:3: while requires parentheses' 'invalid_method.gk'
check_invalid range-short-decl "main.gk:5:12: ':=' is not Gecko syntax: use 'var name = value'" 'invalid_range_short_decl.gk'
check_invalid default-block 'main.gk:9:3: default clause requires a braced block' 'invalid_default_block.gk'
check_invalid var-type "main.gk:4:8: variable types require ':': use 'n: Type'" 'invalid_var_type.gk'
check_invalid param-type "main.gk:3:13: parameter requires ':': use 'name: Type'" 'invalid_param_type.gk'
check_invalid result-type "main.gk:3:15: function results require ':': use '): Type'" 'invalid_result_type.gk'
check_invalid struct "main.gk:3:12: 'struct' is not Gecko syntax" 'invalid_struct.gk'
check_invalid template-expr "main.gk:4:13: empty template expression" 'invalid_template_expr.gk'
check_invalid bare-catch 'main.gk:4:2: catch is only valid after try' 'invalid_catch.gk'
check_invalid try-no-catch 'main.gk:4:2: try requires catch or finally' 'invalid_try.gk'
check_invalid arrow-block 'main.gk:4:19: arrow requires a braced block' 'invalid_arrow.gk'
check_invalid import-empty 'main.gk:3:8: import name list cannot be empty' 'invalid_import.gk'
check_invalid import-syntax 'main.gk:3:8: invalid import syntax' 'invalid_import_no_from.gk'

echo "examples: ok"
