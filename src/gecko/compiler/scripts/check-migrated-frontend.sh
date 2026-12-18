#!/usr/bin/env bash
# Parity gate between the production compiler frontend (stock tree plus
# the overlay in src/gecko/compiler/overlay) and the migrated frontend
# (src/cmd/compile/internal/syntax/*.gk, written in Gecko).
#
# The migrated syntax package is the first slice of the language core
# moving out of the overlay: scanner, tokens and the while loop. This
# gate builds a compile tool whose syntax package is the migrated one
# and runs both compilers over the same programs:
#
#   parity fixtures   both compilers accept the program
#   pending fixtures  production accepts; the migrated frontend must
#                     reject with a clear "not yet supported" diagnostic
#                     instead of silently compiling something else
#   invalid fixtures  both compilers reject with the same diagnostic
#
# A pending fixture moving to parity is how a later slice proves it
# landed. The production path (make dist) does not use the migrated
# frontend until every pending fixture is parity.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd)"
dist="$root/dist/gecko"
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
production_compile="$dist/libexec/gecko/goroot/pkg/tool/$host_triplet/compile"
[[ -x "$production_compile" ]] || { echo "check-migrated-frontend: no production compile at $production_compile" >&2; exit 1; }

work="$(mktemp -d "${XDG_CACHE_HOME:-$HOME/.cache}/gecko-migrated-frontend.XXXXXX")"
trap 'rm -rf "$work"' EXIT
export TMPDIR="$work/tmp"
mkdir -p "$TMPDIR" "$work/home"

# Disposable distribution copy populated with the stock cmd tree; the
# migrated syntax sources replace their stock counterparts, exactly as
# migrated std packages replace theirs in build-dist.sh.
cp -a --no-preserve=ownership "$dist" "$work/dist"
goroot="$work/dist/libexec/gecko/goroot"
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
# Known residue outside this slice: the migrated internal/pkgbits in the
# shipped std uses shorthand literals the stock-syntax compile cannot
# read back when the tool itself imports it. Swap in the stock sources
# so the gate measures the syntax package, not that residue.
rm -f "$goroot/src/internal/pkgbits"/*.gk
cp -a --no-preserve=ownership "$stock/src/internal/pkgbits"/*.go "$goroot/src/internal/pkgbits/"

echo "check-migrated-frontend: building compile with migrated syntax"
(
	cd "$goroot/src/cmd/compile"
	env HOME="$work/home" GOROOT="$goroot" GO111MODULE=off GOTOOLCHAIN=local \
		GOENV=off GOWORK=off CGO_ENABLED=0 GOFLAGS=-pgo=off \
		"$goroot/bin/driver" build -o "$work/compile-migrated" .
)
migrated_compile="$work/compile-migrated"

# Gecko lowering injects imports (fmt for templates, bufio/os/reflect/
# strings for the runtime helpers); give both compilers those archives
# from the distribution so a direct compile can resolve them.
dist_goroot="$dist/libexec/gecko/goroot"
: > "$work/importcfg"
for pkg in fmt bufio os reflect strings; do
	env HOME="$work/home" GOROOT="$dist_goroot" GO111MODULE=off GOTOOLCHAIN=local \
		GOENV=off GOWORK=off CGO_ENABLED=0 \
		"$dist_goroot/bin/driver" build -o "$work/$pkg.a" "$pkg"
	printf 'packagefile %s=%s/%s.a\n' "$pkg" "$work" "$pkg" >> "$work/importcfg"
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

func find(ok boolean) *int {
	if ok {
		var n int = 7
		return &n
	}
	return null
}

var ratio number = 1.5
var found boolean = find(true) != null && find(false) == null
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

fail=0
checked=0

# compile_one <compiler> <fixture> prints diagnostics; status is the
# compiler exit code.
compile_one() {
	"$1" -p main -importcfg "$work/importcfg" -o "$work/out.a" "$2" 2>&1
}

expect_parity() {
	local fixture="$1"
	checked=$((checked + 1))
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

expect_pending ternary.gk 'the ? operator is not yet supported by this compiler frontend'
expect_pending coalesce.gk 'the ?? operator is not yet supported by this compiler frontend'
expect_pending template.gk 'template interpolation is not yet supported by this compiler frontend'
expect_pending template-first.gk 'template interpolation is not yet supported by this compiler frontend'
expect_pending optchain.gk 'syntax error'

expect_invalid while-noparens.gk 'while requires parentheses'
expect_invalid while-empty.gk 'while requires a condition'
expect_invalid while-literal.gk 'while condition must be boolean'
expect_invalid question.go "invalid character U+003F '?'"
expect_invalid null.go 'undefined: null'

if [[ "$fail" -ne 0 ]]; then
	echo "check-migrated-frontend: FAILED ($checked fixtures checked)" >&2
	exit 1
fi
echo "check-migrated-frontend: $checked fixtures ok (4 parity, 5 pending, 5 invalid)"
