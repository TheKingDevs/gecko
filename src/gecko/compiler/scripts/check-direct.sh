#!/usr/bin/env bash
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

for config in "$root"/src/gecko/compiler/testdata/direct/*/gecko.json; do
	[[ -f "$config" ]] || continue
	project="$(dirname "$config")"
	name="$(basename "$project")"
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
	project="$root/src/gecko/examples/$name"
	if [[ "$name" == "alias-only" ]]; then
		tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-alias-only.XXXXXX")"
		cleanup_temps+=("$tmp")
		mkdir -p "$tmp/project/lib"
		cp -R "$project/." "$tmp/project/"
		cp "$root/src/gecko/examples/lib/greet.gk" "$tmp/project/lib/greet.gk"
		project="$tmp/project"
	fi
	printf '=== examples/%s/\n' "$name"
	if ! run_direct "$project" \
		"$root/src/gecko/examples/expected/$expected"; then
		fail=1
	fi
done

# A manifest without aliases must still resolve a declared dependency by its
# real name, proving alias precedence is not a general import rewrite.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-alias-control.XXXXXX")"
cleanup_temps+=("$tmp")
cp -R "$root/src/gecko/examples/alias-collision/." "$tmp/project/"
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
printf '=== alias control (no alias)\n'
if ! run_direct "$tmp/project" \
	"$root/src/gecko/examples/expected/alias_collision_plain.txt"; then
	fail=1
fi

# Named imports must also resolve in type positions, not only expressions.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-named-types.XXXXXX")"
cleanup_temps+=("$tmp")
cp -R "$root/src/gecko/examples/source-imports/." "$tmp/project/"
mkdir -p "$tmp/project/lib"
cp "$root/src/gecko/examples/lib/greet.gk" "$tmp/project/lib/greet.gk"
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
printf '=== named import types\n'
if ! run_direct "$tmp/project" \
	"$root/src/gecko/examples/expected/source_imports_dep.txt"; then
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
	"$root/src/gecko/examples/source-imports" || [[ ! -s "$tmp/cross.bin" ]]; then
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
