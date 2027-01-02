#!/usr/bin/env bash

# Runs every Gecko example and validates output, formatting and diagnostics.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
root="$(cd .. && pwd)"
gecko="$root/bin/gecko"
gpm="$root/bin/gpm"
lsp="$root/bin/gecko-lsp"

die() {
	printf 'examples: %s\n' "$*" >&2
	exit 1
}

[[ -x "$gecko" ]] || die "run 'make build' first"
[[ -x "$gpm" ]] || die "run 'make build' first"
[[ -x "$lsp" ]] || die "run 'make build' first (bin/gecko-lsp missing)"

tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/gecko-examples-XXXXXX")"
trap 'rm -rf "$tmpdir"' EXIT

new_project() {
	mkdir -p "$1"
	local type="${2:-common}"
	cat > "$1/gecko.json" <<JSON
{
  "name": "example",
  "version": "1.0.0",
  "description": "Gecko example.",
  "main": "main.gk",
  "type": "$type",
  "scripts": {}
}
JSON
}

# The embed example and its invalid siblings embed files by paths relative
# to the package directory, so their fixture tree travels with the copy.
copy_embed_assets() {
	cp -R assets templates "$1/"
}

check_example() {
	local src="$1"
	local name="${src##*/}"
	local stem="${name%.gk}"
	local mode="${2:-}"
	local expected_stem="${3:-$stem}"
	if [[ -z "$mode" ]]; then
		mode="${src%/*}"
		mode="${mode##*/}"
	fi
	local project="$tmpdir/$mode-$stem"

	new_project "$project" "$mode"
	cp "$src" "$project/main.gk"
	if [[ "$stem" == "embed" ]]; then
		copy_embed_assets "$project"
	fi

	local actual
	if [[ "$stem" == "input" ]]; then
		actual="$(printf 'Ana\n30\n' | (cd "$project" && "$gecko" run 2>&1))"
	else
		actual="$(cd "$project" && "$gecko" run 2>&1)"
	fi
	diff -u "expected/$expected_stem.txt" <(printf '%s\n' "$actual") ||
		die "$name produced unexpected output"

	"$gecko" fmt "$project/main.gk" > "$project/formatted.txt"
	diff -u "$project/main.gk" "$project/formatted.txt" ||
		die "$name is not formatted"
}

check_local_package() {
	local project="$tmpdir/local-package"
	mkdir -p "$project/lib"
	(cd "$project" && "$gpm" init -y >/dev/null)
	cp "projects/local-package/main.gk" "$project/main.gk"
	cp "projects/local-package/lib/greet.gk" "$project/lib/greet.gk"

	(
		cd "$project"
		"$gpm" add "example.com/greet=./lib" >/dev/null
		test -f gecko-lock.json
		"$gecko" run > actual.txt
	)
	diff -u "expected/local_package.txt" <(cat "$project/actual.txt") ||
		die "projects/local-package produced unexpected output"

	"$gecko" fmt "$project/lib/greet.gk" > "$tmpdir/greet.formatted.txt"
	diff -u "$project/lib/greet.gk" "$tmpdir/greet.formatted.txt" ||
		die "projects/local-package/lib/greet.gk is not formatted"
}

check_source_imports() {
	local project="$tmpdir/source-imports"
	mkdir -p "$project"
	cp -R projects/source-imports/. "$project/"

	local actual
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "source-imports project failed to run: $actual"
	diff -u "expected/source_imports.txt" <(printf '%s\n' "$actual") ||
		die "source-imports project produced unexpected output"

	# source.root is resolved from gecko.json, not from the current directory.
	actual="$(cd "$project/src" && "$gecko" run 2>&1)" ||
		die "source-imports project failed to run from a subdirectory: $actual"
	diff -u "expected/source_imports.txt" <(printf '%s\n' "$actual") ||
		die "source-imports project produced unexpected output from a subdirectory"

	local file formatted
	for file in src/config.gk src/models/user.gk src/model/user/user.gk src/cmd/app/main.gk dep_main.gk module_main.gk; do
		formatted="$tmpdir/source-imports-$(printf '%s' "$file" | tr / -).formatted"
		"$gecko" fmt "$project/$file" > "$formatted" ||
			die "$file is not valid Gecko"
		diff -u "$project/$file" "$formatted" ||
			die "$file is not formatted"
	done

	# gpm rewrites gecko.json after dependency changes; source, alias and their
	# $root targets must survive verbatim.
	mkdir -p "$project/lib"
	cp projects/local-package/lib/greet.gk "$project/lib/greet.gk"
	(cd "$project" && "$gpm" add "example.com/greet=./lib" >/dev/null)
	python3 - "$project/gecko.json" <<'PY'
import json, sys
with open(sys.argv[1]) as f:
    data = json.load(f)
assert data["source"]["root"] == "src", data
assert data["alias"]["@root"] == ["$root"], data
assert data["alias"]["@models"] == ["$root/legacy", "$root/models"], data
PY

	# A module dependency keeps its own path beside the local short imports.
	cp "$project/dep_main.gk" "$project/src/cmd/app/main.gk"
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "source-imports project with a module import failed to run: $actual"
	diff -u "expected/source_imports_dep.txt" <(printf '%s\n' "$actual") ||
		die "source-imports project with a module import produced unexpected output"

	# -module changes the generated module path and local import resolution.
	cp "$project/module_main.gk" "$project/src/cmd/app/main.gk"
	actual="$(cd "$project" && "$gecko" run -module custom 2>&1)" ||
		die "source-imports project with -module failed to run: $actual"
	diff -u "expected/source_imports_module.txt" <(printf '%s\n' "$actual") ||
		die "source-imports project with -module produced unexpected output"

	# The same program written in Go must produce the same result.
	if command -v go >/dev/null 2>&1; then
		local reference="$tmpdir/source-imports-reference"
		mkdir -p "$reference"
		cp -R projects/source-imports/reference/. "$reference/"
		actual="$(cd "$reference" && go run ./cmd/app 2>&1)" ||
			die "Go reference failed to run: $actual"
		diff -u "expected/source_imports.txt" <(printf '%s\n' "$actual") ||
			die "Gecko and Go syntax produced different results"
	fi
}

# Pure source.root without aliases: short local imports resolve from src/.
check_source_root() {
	local project="$tmpdir/source-root"
	mkdir -p "$project"
	cp -R projects/source-root/. "$project/"

	local actual
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "source-root project failed to run: $actual"
	diff -u "expected/source_root.txt" <(printf '%s\n' "$actual") ||
		die "source-root project produced unexpected output"

	local file formatted
	for file in src/config.gk src/models/user.gk src/cmd/app/main.gk dep_main.gk; do
		formatted="$tmpdir/source-root-$(printf '%s' "$file" | tr / -).formatted"
		"$gecko" fmt "$project/$file" > "$formatted" ||
			die "$file is not valid Gecko"
		diff -u "$project/$file" "$formatted" ||
			die "$file is not formatted"
	done

	mkdir -p "$project/lib"
	cp projects/local-package/lib/greet.gk "$project/lib/greet.gk"
	(cd "$project" && "$gpm" add "example.com/greet=./lib" >/dev/null)
	cp "$project/dep_main.gk" "$project/src/cmd/app/main.gk"
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "source-root project with a module import failed to run: $actual"
	diff -u "expected/source_root_dep.txt" <(printf '%s\n' "$actual") ||
		die "source-root project with a module import produced unexpected output"
}

check_alias_without_root() {
	local project="$tmpdir/alias-only"
	mkdir -p "$project/lib"
	cp -R projects/alias-only/. "$project/"
	cp projects/local-package/lib/greet.gk "$project/lib/greet.gk"

	local actual
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "alias-only project failed to run: $actual"
	diff -u "expected/alias_only.txt" <(printf '%s\n' "$actual") ||
		die "alias-only project produced unexpected output"

	"$gecko" fmt "$project/main.gk" > "$tmpdir/alias-only.formatted" ||
		die "alias-only/main.gk is not valid Gecko"
	diff -u "$project/main.gk" "$tmpdir/alias-only.formatted" ||
		die "alias-only/main.gk is not formatted"
}

check_alias_collisions() {
	local project="$tmpdir/alias-collision"
	mkdir -p "$project"
	cp -R projects/alias-collision/. "$project/"

	local file formatted
	for file in main.gk localstrings/strings.gk localgreet/greet.gk dep/greet.gk; do
		formatted="$tmpdir/alias-collision-$(printf '%s' "$file" | tr / -).formatted"
		"$gecko" fmt "$project/$file" > "$formatted" ||
			die "$file is not valid Gecko"
		diff -u "$project/$file" "$formatted" ||
			die "$file is not formatted"
	done

	(cd "$project" && "$gpm" add "greet=./dep" >/dev/null)
	python3 - "$project/gecko.json" <<'PY'
import json, sys
with open(sys.argv[1]) as f:
    data = json.load(f)
assert data["alias"]["strings"] == ["$root/localstrings"], data
assert data["alias"]["greet"] == ["$root/localgreet"], data
PY

	local actual
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "alias-collision project failed to run: $actual"
	diff -u "expected/alias_collision.txt" <(printf '%s\n' "$actual") ||
		die "aliases did not take precedence over stdlib and dependency names"

	python3 - "$project/gecko.json" <<'PY'
import json, sys
with open(sys.argv[1]) as f:
    data = json.load(f)
del data["alias"]
with open(sys.argv[1], "w") as f:
    json.dump(data, f, indent=2)
PY
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "alias-collision project failed to run without aliases: $actual"
	diff -u "expected/alias_collision_plain.txt" <(printf '%s\n' "$actual") ||
		die "stdlib and dependency names changed without aliases"
}

check_testing_example() {
	local project="$tmpdir/testing"
	mkdir -p "$project"
	cp -R projects/testing/. "$project/"

	local file formatted
	for file in main.gk cart.gk cart.test.gk pricing/pricing.gk pricing/pricing.test.gk; do
		formatted="$tmpdir/testing-$(printf '%s' "$file" | tr / -).formatted"
		"$gecko" fmt "$project/$file" > "$formatted" ||
			die "$file is not valid Gecko"
		diff -u "$project/$file" "$formatted" ||
			die "$file is not formatted"
	done

	local actual
	actual="$(cd "$project" && "$gecko" run . 2>&1)" ||
		die "testing example failed to run: $actual"
	diff -u <(printf 'total: 55\n') <(printf '%s\n' "$actual") ||
		die "testing example produced unexpected output"

	actual="$(cd "$project" && "$gecko" test 2>&1)" ||
		die "testing example tests failed: $actual"
	printf '%s\n' "$actual" | grep -q 'TestCart > cart > adds items and totals them with tax' ||
		die "testing example did not report the cart case: $actual"
	printf '%s\n' "$actual" | grep -q 'Tests: 5 passed, 0 failed, 0 filtered' ||
		die "testing example summary mismatch: $actual"

	actual="$(cd "$project" && "$gecko" test -name 'empty cart' 2>&1)" ||
		die "testing example filter failed: $actual"
	printf '%s\n' "$actual" | grep -q 'Tests: 1 passed, 0 failed' ||
		die "testing example filter summary mismatch: $actual"
}

check_multiple_main_packages() {
	local project="$tmpdir/multiple-main"
	mkdir -p "$project/src/cmd/app" "$project/src/cmd/other"
	cat > "$project/gecko.json" <<'JSON'
{
  "name": "multiple-main",
  "version": "1.0.0",
  "description": "Two main packages.",
  "main": "src/cmd/app/main.gk",
  "type": "common",
  "source": { "root": "src" },
  "scripts": {}
}
JSON
	cat > "$project/src/cmd/app/main.gk" <<'EOF'
package main

func main() {
	println("a")
}
EOF
	cat > "$project/src/cmd/other/main.gk" <<'EOF'
package main

func main() {
	println("b")
}
EOF

	local stdout status
	set +e
	stdout="$(cd "$project" && "$gecko" build 2>"$tmpdir/multiple-main.stderr")"
	status=$?
	set -e
	[[ $status -ne 0 ]] || die "gecko accepted two main packages"
	[[ -z "$stdout" ]] || die "gecko wrote two-main failure to stdout: $stdout"
	grep -Fq "found 2 main packages" "$tmpdir/multiple-main.stderr" ||
		die "gecko did not report two main packages: $(cat "$tmpdir/multiple-main.stderr")"
}

check_invalid_import_specifiers() {
	local label spec
	for label in dot dot-dot absolute escape backslash; do
		case "$label" in
		dot)
			spec="./config"
			;;
		dot-dot)
			spec="../config"
			;;
		absolute)
			spec="/tmp/config"
			;;
		escape)
			spec="model/../config"
			;;
		backslash)
			spec='model\\user'
			;;
		esac
		local project="$tmpdir/invalid-import-$label"
		new_project "$project"
		printf 'package main\n\nimport x from "%s"\n\nfunc main() {\n\tprintln("x")\n}\n' "$spec" > "$project/main.gk"

		local stdout status
		set +e
		stdout="$(cd "$project" && "$gecko" build 2>"$tmpdir/invalid-import.stderr")"
		status=$?
		set -e
		[[ $status -ne 0 ]] || die "gecko accepted import $spec"
		[[ -z "$stdout" ]] || die "gecko wrote import $spec failure to stdout: $stdout"
		grep -Fq "is not allowed" "$tmpdir/invalid-import.stderr" ||
			die "gecko did not reject import $spec: $(cat "$tmpdir/invalid-import.stderr")"
	done
}

check_invalid_import_config() {
	local label field config expected
	for label in \
		source-empty source-absolute source-escape \
		alias-empty-targets alias-absolute-target alias-escape-target alias-key-path \
		alias-duplicate-key; do
		case "$label" in
		source-empty)
			field=source
			config='{}'
			expected='use a relative directory'
			;;
		source-absolute)
			field=source
			config="{\"root\": \"$tmpdir/outside\"}"
			expected='use a relative directory'
			;;
		source-escape)
			field=source
			config='{"root": "../outside"}'
			expected='path escapes the project'
			;;
		alias-empty-targets)
			field=alias
			config='{"@x": []}'
			expected='provide at least one target'
			;;
		alias-absolute-target)
			field=alias
			config="{\"@x\": [\"$tmpdir/outside\"]}"
			expected='use a relative directory'
			;;
		alias-escape-target)
			field=alias
			config='{"@x": ["$root/../outside"]}'
			expected='path escapes the project'
			;;
		alias-key-path)
			field=alias
			config='{"@x/y": ["$root"]}'
			expected='short key without path separators'
			;;
		alias-duplicate-key)
			field=alias
			config='{"@x": ["$root"], " @x ": ["$root"]}'
			expected='duplicate alias'
			;;
		esac
		local project="$tmpdir/invalid-import-config-$label"
		new_project "$project"
		python3 - "$project/gecko.json" "$field" "$config" <<'PY'
import json, sys
path, field, value = sys.argv[1:]
with open(path) as f:
    data = json.load(f)
data[field] = json.loads(value)
with open(path, "w") as f:
    json.dump(data, f, indent=2)
PY
		printf 'package main\n\nfunc main() { println("x") }\n' > "$project/main.gk"

		local tool stdout status
		for tool in gecko gpm; do
			set +e
			if [[ "$tool" == gecko ]]; then
				stdout="$(cd "$project" && "$gecko" build 2>"$tmpdir/invalid-import-config.stderr")"
			else
				stdout="$(cd "$project" && "$gpm" verify 2>"$tmpdir/invalid-import-config.stderr")"
			fi
			status=$?
			set -e
			local stderr
			stderr="$(cat "$tmpdir/invalid-import-config.stderr")"
			[[ $status -ne 0 ]] || die "$tool accepted invalid $field config $config"
			[[ -z "$stdout" ]] || die "$tool wrote invalid config to stdout: $stdout"
			grep -Fq "$expected" <<<"$stderr" ||
				die "$tool did not reject $field config $config: $stderr"
		done
	done
}

check_invalid() {
	local label="$1"
	local spec="$2"
	local src="$3"
	local location="${spec%% *}"
	local pattern="${spec#* }"
	location="${location%:}"
	local project="$tmpdir/invalid-$label"
	local mode=common
	[[ "${src##*/}" == typed_* ]] && mode=typed
	local stem="${src##*/}"
	stem="${stem%.gk}"

	new_project "$project" "$mode"
	cp "$src" "$project/main.gk"
	if [[ "$stem" == embed_* ]]; then
		copy_embed_assets "$project"
	fi
	local output
	output="$(cd "$project" && "$gecko" build 2>&1 || true)"
	grep -Fq "$pattern" <<<"$output" ||
		die "$label was not rejected with '$pattern': $output"
	grep -Fq "  --> main.gk:${location#main.gk:}" <<<"$output" ||
		die "$label did not point at $location: $output"
	grep -Eq '^> [0-9]+ \|' <<<"$output" ||
		die "$label did not print a numbered source frame: $output"
	grep -Eq '^ *\| +[\\^]+$' <<<"$output" ||
		die "$label did not underline the offending span: $output"
	grep -Eq '^gecko: (error(\[GK[0-9]+\])?|SyntaxError): ' <<<"$output" ||
		die "$label did not print a single diagnostic headline: $output"
	if [[ "$(grep -Fc 'main.gk' <<<"$output")" -ne 1 ]]; then
		die "$label repeated the source path: $output"
	fi
	if [[ "$(grep -Fc -- "$pattern" <<<"$output")" -ne 1 ]]; then
		die "$label repeated the error message: $output"
	fi
	if grep -q '^  = ' <<<"$output"; then
		die "$label printed a repeated exception trailer: $output"
	fi
	if grep -q $'\x1b\[' <<<"$output"; then
		die "$label was colored without a color override: $output"
	fi
}

# A pattern matching no files is rejected by the driver with a single
# unframed line naming the pattern and the declaring file by absolute
# path, so it cannot go through check_invalid's frame assertions. Lock
# that exact shape here; once the diagnostic gains a source frame, fold
# this back into check_invalid like the other embed_* examples.
check_invalid_embed_missing() {
	local src="$1"
	local project="$tmpdir/invalid-embed-missing"

	new_project "$project" common
	cp "$src" "$project/main.gk"
	copy_embed_assets "$project"
	local output
	output="$(cd "$project" && "$gecko" build 2>&1 || true)"
	[[ "$output" != *$'\n'* ]] ||
		die "embed-missing printed more than one diagnostic line: $output"
	grep -Eq '^gecko: embed pattern "assets/missing\.txt" in .+/main\.gk matched no files$' <<<"$output" ||
		die "embed-missing was not rejected with the driver diagnostic: $output"
}

check_backend_failure() {
	local label="$1"
	local pattern="$2"
	local src="$3"
	local project="$tmpdir/backend-$label"

	new_project "$project" common
	cp "$src" "$project/main.gk"
	local output
	output="$(cd "$project" && "$gecko" build 2>&1 || true)"
	grep -Fq "$pattern" <<<"$output" ||
		die "$label was not rejected by the compiler with '$pattern': $output"
	# Compiler errors are framed on the original source in written
	# names, exactly like frontend errors: no raw backend output, no
	# exit-status line, no generated names.
	grep -Fq '  --> main.gk:' <<<"$output" ||
		die "$label did not report the compiler failure with a source frame: $output"
	if grep -Eq 'gecko: exit status|_gecko|gecko-build-' <<<"$output"; then
		die "$label leaked raw backend output: $output"
	fi
}

# Direct access on a guarded or reassigned optional is valid Gecko and
# must keep compiling; only a provably null local is rejected.
check_null_deref_guard() {
	local project="$tmpdir/null-deref-guard"
	new_project "$project" typed
	cat > "$project/main.gk" <<'GK'
package main

class User {
	constructor(public name: string) {}
}

func main() {
	var account: User? = null
	account = new User("bia")
	println(account.name)
	if (account != null) {
		println(account.name)
	}
	var other: User? = new User("ana")
	println(other.name)
}
GK
	local actual
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "guarded optional access failed to run: $actual"
	[[ "$actual" == $'bia\nbia\nana' ]] ||
		die "guarded optional access produced unexpected output: $actual"
}

check_type_error_diagnostic() {
	local project="$tmpdir/invalid-type-error"
	local output
	output="$(cd "$project" && "$gecko" build 2>&1 || true)"
	grep -Fxq 'gecko: error[GK1024]: incompatible types in x' <<<"$output" ||
		die "type mismatch did not print one coded headline: $output"
	grep -Fxq 'expected: string' <<<"$output" ||
		die "type mismatch did not name the expected type: $output"
	grep -Fxq 'received: int' <<<"$output" ||
		die "type mismatch did not name the received type: $output"
	grep -Fq 'help: convert the value to a string' <<<"$output" ||
		die "type mismatch did not teach the conversion: $output"
	grep -Fxq '  --> main.gk:4:18' <<<"$output" ||
		die "type mismatch did not show the source location: $output"
	grep -Fq '  03 | func main() {' <<<"$output" ||
		die "type mismatch did not show the preceding numbered line: $output"
	grep -Fq '> 04 |     var x: string = 19;' <<<"$output" ||
		die "type mismatch did not show the numbered source line: $output"
	grep -Fq '|                     ^^' <<<"$output" ||
		die "type mismatch did not underline the value: $output"
	grep -Fq '  05 |     println(x)' <<<"$output" ||
		die "type mismatch did not show the following numbered line: $output"
	if grep -q '^  = ' <<<"$output"; then
		die "type mismatch repeated the exception: $output"
	fi
	if [[ "$(grep -Fc 'main.gk' <<<"$output")" -ne 1 ]]; then
		die "type mismatch repeated the source path: $output"
	fi
	if [[ "$(grep -Fc 'incompatible types in x' <<<"$output")" -ne 1 ]]; then
		die "type mismatch repeated the error message: $output"
	fi
	if grep -q $'\x1b\[' <<<"$output"; then
		die "type mismatch was colored without a color override: $output"
	fi

	output="$(cd "$project" && GECKO_COLOR=always "$gecko" build 2>&1 || true)"
	grep -Fq $'\x1b[1m\x1b[31mgecko:\x1b[0m' <<<"$output" ||
		die "forced color did not paint the CLI prefix: $output"
	grep -Fq $'\x1b[1m\x1b[91merror[GK1024]\x1b[0m' <<<"$output" ||
		die "forced color did not paint the coded error label: $output"
	grep -Fq $'\x1b[96m-->\x1b[0m' <<<"$output" ||
		die "forced color did not paint the source pointer: $output"
	grep -Fq $'\x1b[4m\x1b[36mmain.gk\x1b[0m' <<<"$output" ||
		die "forced color did not underline the source path: $output"
	grep -Fq $'\x1b[2m06\x1b[0m' <<<"$output" ||
		die "forced color did not paint context line numbers: $output"
	grep -Fq $'\x1b[1m\x1b[91m04\x1b[0m' <<<"$output" ||
		die "forced color did not paint the offending line number: $output"
	grep -Fq $'\x1b[1m\x1b[91m> \x1b[0m' <<<"$output" ||
		die "forced color did not paint the line marker: $output"
	grep -Fq $'\x1b[94mvar\x1b[0m' <<<"$output" ||
		die "forced color did not paint Gecko keywords: $output"
	grep -Fq $'\x1b[96mstring\x1b[0m' <<<"$output" ||
		die "forced color did not paint Gecko types: $output"
	grep -Fq $'\x1b[90m:\x1b[0m' <<<"$output" ||
		die "forced color did not paint punctuation: $output"
	grep -Fq $'\x1b[1m\x1b[31m19\x1b[0m' <<<"$output" ||
		die "forced color did not paint the offending value: $output"
	grep -Fq $'\x1b[1m\x1b[91m^^\x1b[0m' <<<"$output" ||
		die "forced color did not paint the carets: $output"

	local hint_project="$tmpdir/invalid-hint-color"
	new_project "$hint_project" common
	cp "$root/examples/invalid/missing_parens.gk" "$hint_project/main.gk"
	local hint_output
	hint_output="$(cd "$hint_project" && GECKO_COLOR=always "$gecko" build 2>&1 || true)"
	grep -Fq $'\x1b[92muse if (...) { ... }\x1b[0m' <<<"$hint_output" ||
		die "forced color did not paint the actionable hint green: $hint_output"

	output="$(cd "$project" && GECKO_COLOR=never "$gecko" build 2>&1 || true)"
	if grep -q $'\x1b\[' <<<"$output"; then
		die "GECKO_COLOR=never still produced color: $output"
	fi

	output="$(cd "$project" && NO_COLOR=1 FORCE_COLOR=1 "$gecko" build 2>&1 || true)"
	if grep -q $'\x1b\[' <<<"$output"; then
		die "NO_COLOR did not override FORCE_COLOR: $output"
	fi
}

check_gkdoc_hint() {
	local project="$tmpdir/gkdoc-hint-common"
	new_project "$project" common
	cat > "$project/main.gk" <<'EOF'
package main

import strings from "strings"

/**
 * Auth is a function for authtentication users
 * @param { String } name - username for login
 */
func Auth(name) {
	println(strings.ToUpper(name))
}

func main() {
	Auth("gecko")
}
EOF
	local output
	output="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "GkDoc did not type an untyped common-mode parameter: $output"
	grep -Fxq 'GECKO' <<<"$output" ||
		die "GkDoc common-mode hint produced unexpected output: $output"

	project="$tmpdir/gkdoc-hint-typed"
	new_project "$project" typed
	cat > "$project/main.gk" <<'EOF'
package main

import strings from "strings"

/**
 * Auth is a function for authtentication users
 * @param { String } name - username for login
 */
func Auth(name: string): void {
	println(strings.ToUpper(name))
}

func main() {
	Auth("gecko")
}
EOF
	output="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "GkDoc broke a typed-mode parameter: $output"
	grep -Fxq 'GECKO' <<<"$output" ||
		die "GkDoc typed-mode hint produced unexpected output: $output"
}

check_null_value_return() {
	local project="$tmpdir/null-value-return"
	new_project "$project" common
	cat > "$project/main.gk" <<'EOF'
package main

func maybe(ok) {
  if (ok) {
    return 1
  }
  return null
}

func main() {
  println(maybe(true))
  println(maybe(false) == null)
}
EOF
	local output
	output="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "a null return did not stay compatible with an inferred value result: $output"
	[[ "$output" == $'1\ntrue' ]] ||
		die "null/value result inference produced unexpected output: $output"
	"$gecko" fmt "$project/main.gk" > "$project/formatted.gk"
	diff -u "$project/main.gk" "$project/formatted.gk" ||
		die 'the null/value inference fixture is not formatted'
}

check_missing_type_default() {
	local project="$tmpdir/missing-type"
	mkdir -p "$project"
	cat > "$project/gecko.json" <<'JSON'
{
  "name": "example",
  "version": "1.0.0",
  "description": "Gecko example.",
  "main": "main.gk",
  "scripts": {}
}
JSON
	printf 'package main\n\nfunc main() { var name = "bia"; println(name) }\n' > "$project/main.gk"

	local output
	output="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "missing manifest type was not accepted: $output"
	grep -Fxq 'bia' <<<"$output" ||
		die "missing manifest type did not default to common: $output"
	(cd "$project" && "$gpm" verify >/dev/null 2>&1) ||
		die 'gpm rejected a manifest without type'
}

check_common_style() {
	local typed
	typed="$(grep -nE '^[[:space:]]*(var|const)[[:space:]]+[A-Za-z_][A-Za-z0-9_]*[[:space:]]*:' common/*.gk || true)"
	[[ -z "$typed" ]] || die "common examples still annotate declarations: $typed"
	grep -Fq 'var label = makeLabel("one")' common/switch_scope.gk ||
		die 'common switch_scope.gk must infer the switch-shared variable'
	grep -Fq 'var label: string = makeLabel("one")' typed/switch_scope.gk ||
		die 'typed switch_scope.gk must type the switch-shared variable'
	grep -Fq 'var local = "first"' common/switch_scope.gk ||
		die 'common switch_scope.gk must isolate case-local declarations'
	grep -Fq 'var local = "second"' common/switch_scope.gk ||
		die 'common switch_scope.gk must isolate case-local declarations'
	typed="$(grep -RnE '(public|private) case' common typed || true)"
	[[ -z "$typed" ]] || die "examples still use public/private case: $typed"
	typed="$(grep -nE '(map\[[^]]+\]|\[\][A-Za-z_][A-Za-z0-9_]*|\[[0-9]+\]\[[^]]+\])\{[^}]' common/*.gk || true)"
	[[ -z "$typed" ]] || die "common examples still use verbose typed literals: $typed"
	typed="$(grep -nE 'constructor\([^)]*:|^\t[A-Za-z_][A-Za-z0-9_]*\([^)]*\):' common/*.gk || true)"
	[[ -z "$typed" ]] || die "common examples still annotate class declarations: $typed"
	typed="$(grep -nE ': *(int|string|bool|boolean|float64|void|error|any|number|\[\]|map\[)|interface |make\(chan|\bnew\(' common/*.gk | grep -v '@param' || true)"
	[[ -z "$typed" ]] || die "common examples still contain type syntax: $typed"
	hints="$(grep -Rn '@param' common/*.gk || true)"
	[[ -z "$hints" ]] || die "common examples still use GkDoc @param hints: $hints"
	grep -Fq 'func run(cb) {' common/callbacks.gk ||
		die 'common callbacks.gk must infer the callback parameter type'
	grep -Fq 'run((msg) => { println(msg) })' common/callbacks.gk ||
		die 'common callbacks.gk must pass an arrow callback'
	grep -Fq 'func run(cb: (msg: string) => void) {' typed/callbacks.gk ||
		die 'typed callbacks.gk must type the callback parameter'
	typed="$(grep -nE '^func [A-Za-z_][A-Za-z0-9_]*\([^)]*:|^func [A-Za-z_][A-Za-z0-9_]*\([^)]*\): ' common/callbacks.gk common/functions.gk common/keywords.gk common/semicolons.gk common/try_catch.gk common/void.gk || true)"
	[[ -z "$typed" ]] || die "common examples still annotate function signatures: $typed"
	grep -Fq 'var name: string = "bia"' annotated/explicit_types.gk ||
		die 'annotated/explicit_types.gk must show explicit annotations in common mode'
	grep -Fq 'return new User(name)' annotated/pointers.gk ||
		die 'annotated/pointers.gk must infer a pointer result from new'
	grep -Fq 'return &Point{x: n, y: n + 1}' annotated/pointers.gk ||
		die 'annotated/pointers.gk must infer a pointer result from an address-of literal'
	grep -Fq 'func deref(p) {' annotated/pointers.gk ||
		die 'annotated/pointers.gk must infer a pointer parameter from dereference'
	grep -Fq 'show(&age)' annotated/pointers.gk ||
		die 'annotated/pointers.gk must infer a pointer parameter from an address-of local'
	grep -Fq 'var getter = c.get' annotated/pointers.gk ||
		die 'annotated/pointers.gk must exercise pointer receiver method values'
	grep -Fq 'return null' annotated/pointers.gk ||
		die 'annotated/pointers.gk must mix null with an inferred pointer result'
	typed="$(grep -nF 'User?' annotated/null_safety.gk || true)"
	[[ -z "$typed" ]] || die "annotated/null_safety.gk still annotates an inferred optional pointer: $typed"
	grep -Fq 'func find(id: int) {' annotated/null_safety.gk ||
		die 'annotated/null_safety.gk must infer the optional result from new/null returns'
	grep -Fq 'var user = find(1)' annotated/null_safety.gk ||
		die 'annotated/null_safety.gk must infer the optional local from the call'
	grep -Fq ': User?' typed/null_safety.gk ||
		die 'typed null_safety.gk must keep the explicit optional type'
	grep -Fq 'func (p: *Point) move(dx: int, dy: int)' annotated/interfaces.gk ||
		die 'annotated/interfaces.gk must keep its explicit pointer receiver'
	grep -Fq 'func (e: *ValidationError) Error(): string' annotated/errors.gk ||
		die 'annotated/errors.gk must keep its explicit pointer receiver'
	grep -Fq 'export { User }' annotated/native_interface.gk ||
		die 'annotated/native_interface.gk must export the whole interface'
	grep -Fq 'export { User }' typed/native_interface.gk ||
		die 'typed/native_interface.gk must export the whole interface'
	grep -Fq 'export { Point, String }' annotated/interfaces.gk ||
		die 'annotated/interfaces.gk must export the whole interface'
	grep -Fq 'export { Point, String }' typed/interfaces.gk ||
		die 'typed/interfaces.gk must export the whole interface'
	grep -Fq 'export { ValidationError, Error }' annotated/errors.gk ||
		die 'annotated/errors.gk must export the whole interface'
	grep -Fq 'export { ValidationError, Error }' typed/errors.gk ||
		die 'typed/errors.gk must export the whole interface'
	fields="$(grep -nE '^export (name|age|X|Y|field)$' annotated/native_interface.gk typed/native_interface.gk annotated/interfaces.gk typed/interfaces.gk annotated/errors.gk typed/errors.gk || true)"
	[[ -z "$fields" ]] || die "interface fields cannot be exported directly: $fields"
	grep -Fq 'func auth(name, pass) {' common/auth.gk ||
		die 'common auth.gk must omit function parameter and result annotations'
	grep -Fq 'func label(user) {' common/auth.gk ||
		die 'common auth.gk must omit the function result annotation'
	grep -Fq 'func auth(name: string, pass: string): (ok: bool, reason: string) {' typed/auth.gk ||
		die 'typed auth.gk must keep explicit function annotations'
	grep -Fq 'func announce(message) {' common/void.gk ||
		die 'common void.gk must infer the result'
	grep -Fq 'func announce(message: string): void {' typed/void.gk ||
		die 'typed void.gk must keep the explicit void result'
	local mode src
	for mode in common typed; do
		src="$mode/auth.gk"
		grep -Fq ' * Auth authenticates a user.' "$src" ||
			die "$src must include a GkDoc block"
		src="$mode/inheritance.gk"
		grep -Fq ' * Animal creates an animal' "$src" ||
			die "$src must include a GkDoc block"
	done
	grep -Fq ' * @param { string } name - username for login' typed/auth.gk ||
		die 'typed/auth.gk must document auth parameters with GkDoc'
	grep -Fq ' * @param { String } kind - animal kind' typed/inheritance.gk ||
		die 'typed/inheritance.gk must document a constructor parameter with GkDoc'
}

check_invalid_manifest_type() {
	local project="$tmpdir/invalid-manifest-type"
	new_project "$project"
	python3 - "$project/gecko.json" <<'PY'
import json, sys
path = sys.argv[1]
with open(path) as f:
    data = json.load(f)
data["type"] = "strict"
with open(path, "w") as f:
    json.dump(data, f, indent=2)
PY
	printf 'package main\n\nfunc main() { println("x") }\n' > "$project/main.gk"

	local tool output
	for tool in gecko gpm; do
		if [[ "$tool" == gecko ]]; then
			output="$(cd "$project" && "$gecko" build 2>&1 || true)"
		else
			output="$(cd "$project" && "$gpm" verify 2>&1 || true)"
		fi
		grep -Fq 'invalid type "strict"' <<<"$output" ||
			die "$tool did not reject an invalid manifest type: $output"
		grep -Fq 'use "typed" or "common"' <<<"$output" ||
			die "$tool did not explain valid manifest types: $output"
	done
}

version_output="$("$gecko" version)"
grep -q '^gecko v1.0.0 (' <<<"$version_output" || die 'unexpected gecko version'
version_output="$("$gpm" version)"
grep -Eq '^gpm v1\.0\.0 \([a-z0-9]+/[a-z0-9]+\)$' <<<"$version_output" || die 'unexpected gpm version'
env_output="$("$gecko" env)"
grep -q '^GKPROXY=' <<<"$env_output" || die 'gecko env is missing GKPROXY'
help_output="$("$gecko" help 2>&1)"
grep -q '^Commands:' <<<"$help_output" || die 'gecko help is missing commands'

check_parity_benchmark() {
	command -v go >/dev/null 2>&1 || return 0
	local project="$tmpdir/parity-gecko"
	local reference="$tmpdir/parity-go"
	mkdir -p "$project" "$reference"
	new_project "$project"
	cp projects/parity/gecko/main.gk "$project/main.gk"
	cp projects/parity/go/main.go "$reference/main.go"

	(cd "$project" && "$gecko" build -o gecko-bin >/dev/null 2>&1) ||
		die 'parity: gecko build failed'
	(cd "$reference" && go build -o go-bin main.go) ||
		die 'parity: go build failed'

	"$gecko" fmt "$project/main.gk" > "$tmpdir/parity.formatted" ||
		die 'parity: gecko source is not valid Gecko'
	diff -u "$project/main.gk" "$tmpdir/parity.formatted" ||
		die 'parity: gecko source is not formatted'

	local reps="${GK_PARITY_REPS:-51}"
	local report status
	set +e
	report="$(python3 - "$project/gecko-bin" "$reference/go-bin" "$reps" <<'PY'
import resource
import subprocess
import sys

gecko_bin, go_bin = sys.argv[1:3]
reps = int(sys.argv[3])
times = {"gecko": [], "go": []}
outputs = {}

def run(name, path):
	# Measure the child's CPU time, not wall time: scheduler preemption and
	# page-cache warmup otherwise dominate this short deterministic workload.
	before = resource.getrusage(resource.RUSAGE_CHILDREN)
	result = subprocess.run([path], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
	after = resource.getrusage(resource.RUSAGE_CHILDREN)
	cpu = (after.ru_utime - before.ru_utime) + (after.ru_stime - before.ru_stime)
	elapsed = int(cpu * 1e9)
	if result.returncode != 0:
		print("parity: %s exited %d: %s" % (name, result.returncode, result.stderr.decode(errors="replace")), file=sys.stderr)
		sys.exit(1)
	return elapsed, result.stdout

# Warm both binaries repeatedly so page-cache and linker-relocation work is excluded.
for _ in range(3):
	run("gecko", gecko_bin)
	run("go", go_bin)
for i in range(reps):
	order = (("gecko", gecko_bin), ("go", go_bin))
	if i % 2:
		order = tuple(reversed(order))
	for name, path in order:
		elapsed, output = run(name, path)
		times[name].append(elapsed)
		outputs[name] = output
if outputs["gecko"] != outputs["go"]:
	print("parity: Gecko and Go produced different output", file=sys.stderr)
	sys.exit(1)
gecko_best = min(times["gecko"])
go_best = min(times["go"])
print("parity: gecko=%.3fms go=%.3fms output=%s" % (gecko_best / 1e6, go_best / 1e6, outputs["gecko"].decode().strip()))
sys.exit(0 if gecko_best <= go_best else 1)
PY
)"
	status=$?
	set -e
	[[ -z "$report" ]] || printf '%s\n' "$report"
	[[ $status -eq 0 ]] || die "gecko is slower than go in the parity benchmark"
}

# The shipped language server answers initialize with semantic-token,
# hover and definition providers, returns tokens for an opened
# document, rejects unknown methods with -32601 and terminates on the
# exit notification. Notifications (publishDiagnostics) may interleave
# with responses, so recv skips them when waiting for an id.
check_lsp() {
	python3 - "$lsp" <<'PYEOF' || die "gecko-lsp JSON-RPC smoke failed"
import json
import subprocess
import sys

proc = subprocess.Popen([sys.argv[1]], stdin=subprocess.PIPE, stdout=subprocess.PIPE)

def send(obj):
    body = json.dumps(obj).encode()
    proc.stdin.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
    proc.stdin.flush()

def recv(want_id=None):
    while True:
        headers = {}
        while True:
            line = proc.stdout.readline().decode().strip()
            if not line:
                break
            key, value = line.split(":", 1)
            headers[key.strip().lower()] = value.strip()
        msg = json.loads(proc.stdout.read(int(headers["content-length"])))
        if want_id is None or msg.get("id") == want_id:
            return msg

send({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}})
init = recv(1)
caps = init["result"]["capabilities"]
assert init["result"]["serverInfo"]["name"] == "gecko-lsp", init
assert caps["semanticTokensProvider"]["full"] is True, caps
assert "keyword" in caps["semanticTokensProvider"]["legend"]["tokenTypes"], caps

send({"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": {
    "textDocument": {"uri": "file:///tmp/main.gk",
                     "text": "package main\n\nfunc main() {\n\tprintln(\"oi\")\n}\n"}}})
send({"jsonrpc": "2.0", "id": 2, "method": "textDocument/semanticTokens/full",
      "params": {"textDocument": {"uri": "file:///tmp/main.gk"}}})
tokens = recv(2)["result"]["data"]
assert len(tokens) >= 5 and len(tokens) % 5 == 0, tokens
# First token is the `package` keyword: deltaLine 0, deltaCol 0, len 7, type 15.
assert tokens[:5] == [0, 0, 7, 15, 0], tokens[:5]

assert caps["hoverProvider"] is True, caps
assert caps["definitionProvider"] is True, caps
send({"jsonrpc": "2.0", "id": 3, "method": "textDocument/completion", "params": {}})
unknown = recv(3)
assert unknown["error"]["code"] == -32601, unknown

send({"jsonrpc": "2.0", "id": 4, "method": "shutdown", "params": None})
assert recv(4)["result"] is None
send({"jsonrpc": "2.0", "method": "exit"})
# The exit notification alone must terminate the server (no EOF needed).
assert proc.wait(timeout=10) == 0
PYEOF
}


# A user panic keeps its message and user frames, exit code 2, and never
# leaks lowered helper names (_gecko*), the runtime panic machinery or
# toolchain source paths -- through `gecko run` and in the built binary.
check_panic_scrub() {
	local project="$tmpdir/panic-scrub"
	new_project "$project"
	cat > "$project/main.gk" <<'EOF'
package main

func main() {
	var step = 0
	for (i of range(0, 10, step)) {
		println(i)
	}
}
EOF
	local out status
	set +e
	out="$(cd "$project" && "$gecko" run 2>&1)"
	status=$?
	set -e
	[[ $status -eq 2 ]] || die "range panic exit $status, want 2: $out"
	[[ "$out" == *"panic: range(...) step cannot be zero"* ]] ||
		die "range panic message lost: $out"
	[[ "$out" == *"main.main()"* ]] || die "range panic user frame lost: $out"
	local leak
	for leak in "_gecko" "libexec" "gecko/src/runtime"; do
		[[ "$out" != *"$leak"* ]] || die "range panic leaked $leak: $out"
	done

	(cd "$project" && "$gecko" build -o panic-bin >/dev/null 2>&1)
	set +e
	out="$("$project/panic-bin" 2>&1)"
	status=$?
	set -e
	[[ $status -eq 2 ]] || die "built range panic exit $status, want 2: $out"
	[[ "$out" == *"panic: range(...) step cannot be zero"* ]] ||
		die "built range panic message lost: $out"
	for leak in "_gecko" "libexec" "gecko/src/runtime"; do
		[[ "$out" != *"$leak"* ]] || die "built range panic leaked $leak: $out"
	done

	# A repanicked throw must not surface runtime.gopanic or its path.
	cat > "$project/main.gk" <<'EOF'
package main

func main() {
	try {
		throw error("inner")
	} catch (e) {
		throw e
	}
}
EOF
	set +e
	out="$(cd "$project" && "$gecko" run 2>&1)"
	status=$?
	set -e
	[[ $status -eq 2 ]] || die "rethrow panic exit $status, want 2: $out"
	[[ "$out" == *"panic: inner"* ]] || die "rethrow panic message lost: $out"
	for leak in "_gecko" "libexec" "gecko/src/runtime" "runtime.gopanic" "panic({"; do
		[[ "$out" != *"$leak"* ]] || die "rethrow panic leaked $leak: $out"
	done
}


# A statement terminated by a block needs no semicolon before the next
# statement on the same line: "} return x" after try/if/while/switch.
check_block_return() {
	local project="$tmpdir/block-return"
	new_project "$project"
	cat > "$project/main.gk" <<'EOF'
package main

func f(): int {
	try {
		throw error("x")
	} catch (e) {
		println(e)
	} return 7
}

func g(): int {
	if (true) {
		println("a")
	} return 8
}

func main() {
	println(f() + g())
}
EOF
	local actual
	actual="$(cd "$project" && "$gecko" run 2>&1)" ||
		die "block-return program failed: $actual"
	[[ "$actual" == $'x\na\n15' ]] || die "block-return output mismatch: $actual"
}


# Coverage guard: every invalid example and every expected output must be
# exercised by this script, so a new file cannot pass untested.
check_coverage() {
	local f stem
	for f in invalid/*.gk; do
		grep -Fq "'$f'" check.sh ||
			die "$f is not exercised by check.sh"
	done
	for f in common/*.gk typed/*.gk annotated/*.gk; do
		stem="${f##*/}"; stem="${stem%.gk}"
		[[ -f "expected/$stem.txt" ]] ||
			die "$f has no expected/$stem.txt"
	done
}
check_coverage

# Paired examples live in typed/ (explicit types) and common/ (inference);
# examples with mandatory type syntax in common mode live in annotated/.
# Expected output is shared in expected/.
for src in typed/*.gk common/*.gk; do
	check_example "$src"
done
for src in annotated/*.gk; do
	check_example "$src" common
done
check_common_style
check_null_value_return
check_local_package
check_source_imports
check_source_root
check_parity_benchmark
check_alias_without_root
check_alias_collisions
check_testing_example
check_multiple_main_packages
check_invalid_import_specifiers
check_invalid_import_config

# build, explicit output and cross compilation.
(
	cd "$tmpdir/common-hello_world"
	"$gecko" build -o hello >/dev/null 2>&1
	test -x hello
	GKOS=linux GKARCH=arm64 "$gecko" build -o hello-arm64 >/dev/null 2>&1
	test -f hello-arm64
) || die 'build or cross build failed'

check_invalid missing-parens 'main.gk:4:2 if requires parentheses: use if (...) { ... }' 'invalid/missing_parens.gk'
check_invalid case-block 'main.gk:6:3 case clause requires a braced block: use case <expr>: { ... }' 'invalid/case_block.gk'
check_invalid public-case 'main.gk:5:2 public case is not supported: use case <expr>: { ... }' 'invalid/public_case.gk'
check_invalid private-case 'main.gk:5:2 private case is not supported: use case <expr>: { ... }' 'invalid/private_case.gk'
check_invalid switch-decl 'main.gk:5:2 switch declarations must be var statements: use '\''var name = value'\'' before the first case' 'invalid/switch_decl.gk'
check_invalid switch-duplicate 'main.gk:6:6 switch variable "label" is already declared in this switch' 'invalid/switch_duplicate.gk'
check_invalid typed-switch-var 'main.gk:5:15 typed mode requires explicit types: use '\''label: Type'\''' 'invalid/typed_switch_var.gk'
check_backend_failure switch-shared-scope 'undefined: label' 'invalid/switch_shared_scope.gk'
check_invalid nil "main.gk:4:10 'nil' is not Gecko syntax: use 'null'" 'invalid/nil.gk'
check_invalid null-deref "main.gk:9:10 \"user\" is always null here: use 'user?.name' or assign a value first" 'invalid/null_deref.gk'
check_null_deref_guard
check_invalid short-decl "main.gk:4:4 ':=' is not Gecko syntax: use 'var name = value'" 'invalid/short_decl.gk'
check_invalid super 'main.gk:6:3 super requires a class with extends' 'invalid/super.gk'
check_invalid interface-field "main.gk:4:7 expected ':' after field \"name\"" 'invalid/interface_field.gk'
check_invalid interface-name "main.gk:3:11 interface name must be PascalCase: use 'interface User'" 'invalid/interface_name.gk'
check_invalid class-name "main.gk:3:7 class name must be PascalCase: use 'class Person'" 'invalid/class_name.gk'
check_invalid parent-name "main.gk:3:19 parent class name must be PascalCase: use 'class Animal'" 'invalid/parent_class_name.gk'
check_invalid export-list 'main.gk:3:10 export list cannot be empty' 'invalid/export.gk'
check_invalid export-interface-field 'main.gk:7:8 cannot export interface field "name" directly: use '\''export { User }'\''' 'invalid/export_interface_field.gk'
check_invalid func-literal 'main.gk:5:3 if requires parentheses: use if (...) { ... }' 'invalid/func_literal.gk'
check_invalid method 'main.gk:5:3 while requires parentheses: use while (...) { ... }' 'invalid/method.gk'
check_invalid range-short-decl "main.gk:5:12 ':=' is not Gecko syntax: use 'var name = value'" 'invalid/range_short_decl.gk'
check_invalid default-block 'main.gk:9:3 default clause requires a braced block: use default { ... }' 'invalid/default_block.gk'
check_invalid default-colon "main.gk:8:9 'default:' is not Gecko syntax: use 'default { ... }'" 'invalid/default_colon.gk'
check_invalid default-colon-select "main.gk:10:9 'default:' is not Gecko syntax: use 'default { ... }'" 'invalid/default_colon_select.gk'
check_invalid var-type "main.gk:4:8 variable types require ':': use 'n: Type'" 'invalid/var_type.gk'
check_invalid param-type "main.gk:3:13 parameter requires ':': use 'name: Type'" 'invalid/param_type.gk'
check_invalid result-type "main.gk:3:15 function results require ':': use '): Type'" 'invalid/result_type.gk'
check_invalid struct "main.gk:3:12 'struct' is not Gecko syntax: use 'interface Name { Field: Type }'" 'invalid/struct.gk'
check_invalid template-expr 'main.gk:4:13 empty template expression' 'invalid/template_expr.gk'
check_invalid template-format 'main.gk:4:16 invalid template format spec "z": unknown verb "z"' 'invalid/template_format.gk'
check_invalid template-format-args 'main.gk:4:18 invalid template format spec "*.*f": requires 2 dynamic arguments after the spec, found 1' 'invalid/template_format_args.gk'
check_invalid var-no-value "main.gk:4:6 var x requires a type or a value: use 'var x: Type' or 'var x = value'" 'invalid/var_no_value.gk'
check_invalid const-no-value "main.gk:4:8 const x requires a value: use 'const x = value'" 'invalid/const_no_value.gk'
check_invalid export-nonexistent 'main.gk:3:8 cannot export "naoExiste": no declaration named "naoExiste" in this package' 'invalid/export_nonexistent.gk'
check_invalid export-duplicate 'main.gk:7:8 duplicate export "x": "x" is already exported in this file' 'invalid/export_duplicate.gk'
check_invalid export-duplicate-prefix 'main.gk:6:10 duplicate export "f": "f" is already exported in this file' 'invalid/export_duplicate_prefix.gk'
check_invalid const-for 'main.gk:4:7 const cannot be a for loop variable' 'invalid/const_for.gk'
check_invalid for-literal 'main.gk:4:7 for loop variable must be a name' 'invalid/for_literal.gk'
check_invalid for-empty "main.gk:4:2 for () is not an infinite loop: use 'for (true) { ... }'" 'invalid/for_empty.gk'
check_invalid for-range-pair "main.gk:5:12 for (key, value = range xs) is not Gecko syntax: use 'for (key, value of xs)'" 'invalid/for_range_pair.gk'
check_invalid while-nonbool 'main.gk:5:9 while condition must be bool' 'invalid/while_nonbool.gk'
check_invalid range-arity 'main.gk:4:10 range(...) takes 1 to 3 arguments' 'invalid/range_arity.gk'
check_invalid bare-catch 'main.gk:4:2 catch is only valid after try' 'invalid/catch.gk'
check_invalid throw-print 'main.gk:4:8 throw print(...) is not supported: print does not build an error; use throw `message: ${err}` or throw error(...) instead' 'invalid/throw_print.gk'
check_invalid print-error 'main.gk:4:9 print(error, ...) is not supported: print does not build an error; use error(...) instead' 'invalid/print_error.gk'
check_invalid try-no-catch 'main.gk:4:2 try requires catch or finally' 'invalid/try.gk'
check_invalid arrow-block 'main.gk:4:19 arrow requires a braced block: use => { ... }' 'invalid/arrow.gk'
check_invalid import-empty 'main.gk:3:8 import name list cannot be empty' 'invalid/import.gk'
check_invalid import-syntax 'main.gk:3:8 invalid import syntax' 'invalid/import_no_from.gk'
check_invalid import-go 'main.gk:3:8 go-style imports are not supported: use import name from "module"' 'invalid/go_import.gk'
check_invalid import-grouped 'main.gk:3:8 grouped imports are not supported: use import name from "module"' 'invalid/grouped_import.gk'
check_invalid shorthand-object "main.gk:4:13 shorthand object entries are keyed: use 'name: value', positional values are not a shorthand object" 'invalid/shorthand_object.gk'
check_invalid shorthand-positional "main.gk:9:19 shorthand object entries are keyed: use 'name: value', positional values are not a shorthand object" 'invalid/shorthand_positional.gk'
check_invalid typed-var "main.gk:4:12 typed mode requires explicit types: use 'name: Type'" 'invalid/typed_var.gk'
check_invalid typed-arrow "main.gk:4:5 typed mode requires explicit types: use 'v: Type'" 'invalid/typed_arrow.gk'
check_invalid typed-ctor-param "main.gk:4:15 typed mode requires explicit types: use 'name: Type'" 'invalid/typed_ctor_param.gk'
check_invalid typed-method-param "main.gk:4:9 typed mode requires explicit types: use 'value: Type'" 'invalid/typed_method_param.gk'
check_invalid typed-method-result "main.gk:4:3 typed mode requires explicit types: use '): Type'" 'invalid/typed_method_result.gk'
check_invalid typed-func-param "main.gk:3:11 typed mode requires explicit types: use 'name: Type'" 'invalid/typed_func_param.gk'
check_invalid typed-func-result "main.gk:3:1 typed mode requires explicit types: use '): Type'" 'invalid/typed_func_result.gk'
check_invalid type-error 'main.gk:4:18 incompatible types in x' 'invalid/type_error.gk'
check_invalid gkdoc 'main.gk:4:22 GkDoc @param "wrong" does not match a parameter in Auth' 'invalid/gkdoc.gk'
check_invalid gkdoc-type 'main.gk:4:13 GkDoc @param type "Bogus" is not a valid Gecko type' 'invalid/gkdoc_type.gk'
check_invalid gkdoc-mismatch 'main.gk:4:13 GkDoc @param "name" type does not match Auth: expected string, got float64' 'invalid/gkdoc_mismatch.gk'
check_type_error_diagnostic
check_gkdoc_hint
check_missing_type_default
check_invalid throw-null 'main.gk:4:8 throw null is not supported: throw an error value, as in throw error("message") or throw `message: ${err}`' 'invalid/throw_null.gk'
check_invalid string-int 'main.gk:5:17 string(code) does not turn an int into text: use strconv.Itoa(code) for the decimal text (import strconv from "strconv"), or string(rune(code)) for the character it names' 'invalid/string_int.gk'
check_invalid slice-compare 'main.gk:6:11 cannot compare a == b: slice values can only be compared to null; compare their contents or length instead' 'invalid/slice_compare.gk'
check_invalid missing-method 'main.gk:11:12 *A has no field or method "nope" (in a.nope): check the spelling, or declare nope on A' 'invalid/missing_method.gk'
check_invalid enum 'main.gk:6:2 duplicate variant Red in enum Color' 'invalid/enum.gk'
check_invalid_embed_missing 'invalid/embed_missing.gk'
check_invalid embed-escape 'main.gk:5:32 invalid include pattern "../secret.txt" in secret: use a canonical relative path like "assets/logo.png" or "assets/*.png", with no leading or trailing slash, no "." or ".." element and no backslash' 'invalid/embed_escape.gk'
check_invalid embed-nonliteral 'main.gk:6:30 include patterns must be string literals written in the declaration: write include("assets/logo.png"), not a variable, template or expression' 'invalid/embed_nonliteral.gk'
check_invalid embed-wrong-type 'main.gk:5:19 include requires an annotated type of []byte, string or embed.FS: write const logo: []byte = include("assets/logo.png"), const logo: string = include("templates/home.html") or const logo: embed.FS = include("assets")' 'invalid/embed_wrong_type.gk'
check_invalid_manifest_type
check_lsp
check_panic_scrub
check_block_return

echo "examples: ok"
