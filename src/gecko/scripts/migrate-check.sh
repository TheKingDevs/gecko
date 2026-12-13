#!/usr/bin/env bash
# migrate-check.sh [cmp|errors|all]
#
# Proves a migrated src/ package still behaves identically: copies the
# package sources into a throwaway user project outside the repo, adds it
# as a local library with gpm, exercises the public API from main.gk and
# compares the output with the expected text. Everything runs through the
# self-contained distribution with no Go on PATH.
#
# errors/wrap.gk imports internal/reflectlite, which only resolves inside
# the std tree, so the isolated errors project copies errors.gk+join.gk
# only; wrap.gk is reported as skipped here and must be proven by swapping
# the files into a copy of the distribution goroot (see migration notes).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
gecko="$root/dist/gecko/bin/gecko"
gpm="$root/dist/gecko/bin/gpm"
[[ -x "$gecko" && -x "$gpm" ]] || { echo "migrate-check: run 'make dist' first" >&2; exit 1; }

which="${1:-all}"
work="$(mktemp -d "${XDG_CACHE_HOME:-$HOME/.cache}/gecko-migrate-check.XXXXXX")"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home"
run_env() { env -i HOME="$work/home" PATH=/usr/bin:/bin "$@"; }

check_project() {
	local name="$1" expected="$2"
	local project="$work/$name"
	(cd "$project" && run_env "$gpm" init -y >/dev/null)
	(cd "$project" && run_env "$gpm" add "example.com/$name=./lib" >/dev/null)
	local actual
	actual="$(cd "$project" && run_env "$gecko" run 2>&1)" || {
		echo "migrate-check: $name failed to run:" >&2
		echo "$actual" >&2
		exit 1
	}
	if [[ "$actual" != "$expected" ]]; then
		echo "migrate-check: $name output mismatch" >&2
		diff -u <(printf '%s\n' "$expected") <(printf '%s\n' "$actual") >&2 || true
		exit 1
	fi
	echo "migrate-check: $name ok"
}

check_cmp() {
	local project="$work/cmp"
	mkdir -p "$project/lib"
	cp "$root/src/cmp/cmp.gk" "$project/lib/cmp.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import cmp from "example.com/cmp"
import math from "math"

func main() {
	println(cmp.Less(1, 2), cmp.Less("a", "aa"), cmp.Less(1.0, math.NaN()), cmp.Less(math.NaN(), 1.0))
	println(cmp.Compare(1, 2), cmp.Compare("a", "aa"), cmp.Compare(1.5, 1.5), cmp.Compare(math.NaN(), math.NaN()))
	println(cmp.Compare(math.Copysign(0, -1), 0.0), cmp.Compare(uintptr(3), uintptr(4)))
	println(cmp.Or("", "default"), cmp.Or(0, 0, 7), cmp.Or(0, 0))
}
EOF
	check_project cmp 'true true false true
-1 -1 0 0
0 -1
default 7 0'
}

check_errors() {
	local project="$work/errors"
	mkdir -p "$project/lib"
	cp "$root/src/errors/errors.gk" "$root/src/errors/join.gk" "$project/lib/"
	echo "migrate-check: errors/wrap.gk skipped in isolated project (imports internal/reflectlite)"
	cat >"$project/main.gk" <<'EOF'
package main

import errors from "example.com/errors"

func main() {
	var a = errors.New("boom")
	var b = errors.New("boom")
	println(a.Error(), a == b)
	println(errors.ErrUnsupported.Error())
	println(errors.Join(null, null) == null)
	println(errors.Join(null, a, null).Error())
	println(errors.Join(a, errors.New("bam")).Error())
}
EOF
	check_project errors 'boom false
unsupported operation
true
boom
boom
bam'
}

case "$which" in
cmp) check_cmp ;;
errors) check_errors ;;
all) check_cmp; check_errors ;;
*) echo "usage: migrate-check.sh [cmp|errors|all]" >&2; exit 2 ;;
esac
