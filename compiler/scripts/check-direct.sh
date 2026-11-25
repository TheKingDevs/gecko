#!/usr/bin/env bash
# Run every direct Gecko fixture against the patched compiler toolchain.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cache="${GECKO_DIRECT_CACHE:-/tmp/opencode/gecko-direct}"
fail=0
cleanup_temps=()
cleanup() {
	if ((${#cleanup_temps[@]})); then
		rm -rf "${cleanup_temps[@]}"
	fi
}
trap cleanup EXIT

for src in "$root"/compiler/testdata/direct/*.gk; do
	out="${src%.gk}.out"
	printf '=== %s\n' "${src##*/}"
	if ! bash "$root/compiler/scripts/direct.sh" "$src" "$out"; then
		fail=1
	fi
done

for config in "$root"/compiler/testdata/direct/*/gecko.json; do
	[[ -f "$config" ]] || continue
	project="$(dirname "$config")"
	name="$(basename "$project")"
	out="$project/$name.out"
	printf '=== %s/\n' "$name"
	if ! bash "$root/compiler/scripts/direct.sh" "$project" "$out"; then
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
	project="$root/examples/$name"
	if [[ "$name" == "alias-only" ]]; then
		tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-alias-only.XXXXXX")"
		cleanup_temps+=("$tmp")
		mkdir -p "$tmp/project/lib"
		cp -R "$project/." "$tmp/project/"
		cp "$root/examples/lib/greet.gk" "$tmp/project/lib/greet.gk"
		project="$tmp/project"
	fi
	printf '=== examples/%s/\n' "$name"
	if ! bash "$root/compiler/scripts/direct.sh" "$project" \
		"$root/examples/expected/$expected"; then
		fail=1
	fi
done

# A manifest without aliases must still resolve a declared dependency by its
# real name, proving alias precedence is not a general import rewrite.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-alias-control.XXXXXX")"
cleanup_temps+=("$tmp")
cp -R "$root/examples/alias-collision/." "$tmp/project/"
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
if ! bash "$root/compiler/scripts/direct.sh" "$tmp/project" \
	"$root/examples/expected/alias_collision_plain.txt"; then
	fail=1
fi

# Named imports must also resolve in type positions, not only expressions.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-direct-named-types.XXXXXX")"
cleanup_temps+=("$tmp")
cp -R "$root/examples/source-imports/." "$tmp/project/"
mkdir -p "$tmp/project/lib"
cp "$root/examples/lib/greet.gk" "$tmp/project/lib/greet.gk"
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
if ! bash "$root/compiler/scripts/direct.sh" "$tmp/project" \
	"$root/examples/expected/source_imports_dep.txt"; then
	fail=1
fi

printf '=== -module override\n'
if ! bash "$root/compiler/scripts/direct.sh" -build-only \
	-module custom.example/app -o "$tmp/custom-module.bin" \
	"$root/compiler/testdata/direct/custom-module" || [[ ! -s "$tmp/custom-module.bin" ]]; then
	fail=1
fi

printf '=== -os/-arch override\n'
if ! bash "$root/compiler/scripts/direct.sh" -build-only \
	-os linux -arch arm64 -o "$tmp/cross.bin" \
	"$root/examples/source-imports" || [[ ! -s "$tmp/cross.bin" ]]; then
	fail=1
fi

fuzz_cases="${GK_FUZZ_CASES:-12}"
if [[ "$fuzz_cases" != "0" ]]; then
	printf '=== differential fuzz (%s cases)\n' "$fuzz_cases"
	if ! python3 "$root/compiler/scripts/fuzz-direct.py" "$fuzz_cases"; then
		fail=1
	fi
fi

printf 'FAIL=%d\n' "$fail"
exit "$fail"
