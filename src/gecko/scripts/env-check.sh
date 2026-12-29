#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Exercise every user-facing GK* environment variable against the built
# distribution: listing visibility (gecko env), behavioral effect on a real
# build, forced values (GKENV/GKTOOLCHAIN/GKWORK), ignored checksum-bypass
# variables (GKPRIVATE/GKNOPROXY/GKNOSUMDB/GKINSECURE) and stray GO*
# variables losing to their GK* counterparts.
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
dist="${GECKO_DIST_DIR:-$root/dist/gecko}"
gecko="$dist/bin/gecko"
[[ -x "$gecko" ]] || { echo "env-check: run 'make dist' first" >&2; exit 1; }

tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-env-XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
proj="$tmp/proj"
mkdir -p "$proj"
cat > "$proj/gecko.json" <<'JSON'
{"name":"envtest","version":"1.0.0","description":"","main":"main.gk","type":"common","scripts":{}}
JSON
cat > "$proj/main.gk" <<'GK'
package main

func main() {
	println("env ok")
}
GK

fail=0
ok()   { printf 'ok: %s\n' "$1"; }
bad()  { printf 'FAIL: %s\n' "$1"; fail=1; }
# run_build <name> <expect: ok|fail> [VAR=value ...]
run_build() {
	local name="$1" expect="$2"; shift 2
	rm -f "$proj/app"
	# A hung build must fail the gate, not hang it.
	if (cd "$proj" && timeout 180 env -i HOME="$tmp/home" PATH=/usr/bin:/bin TMPDIR="$tmp" "$@" "$gecko" build -o app >/dev/null 2>&1); then
		[[ "$expect" == ok ]] && ok "$name" || bad "$name (build succeeded, expected failure)"
	else
		[[ "$expect" == fail ]] && ok "$name" || bad "$name (build failed, expected success)"
	fi
}
mkdir -p "$tmp/home"

# --- listing visibility: every GK* the user set shows in `gecko env`,
# --- with no backing-tool names or registry endpoints leaking ---
mapped="GKOS GKARCH GKPATH GKBIN GKPROXY GKSUMDB GKCACHE GKMODCACHE GKFLAGS
GKWORK GKENV GKTOOLCHAIN GK111MODULE GKAUTH GKVCS GKEXPERIMENT GKDEBUG
GKTMPDIR GKCACHEPROG GKGCCFLAGS
GKHOSTOS GKHOSTARCH GKAMD64 GK386 GKARM GKARM64 GKPPC64 GKRISCV64 GKMIPS
GKMIPS64 GKWASM GKMAXPROCS GKTRACEBACK GKMEMLIMIT GKGC"
env_args=()
for v in $mapped; do env_args+=("$v=probe-$v"); done
listing="$(env -i HOME="$tmp/home" PATH=/usr/bin:/bin "${env_args[@]}" "$gecko" env)"
for v in $mapped; do
	case "$v" in
	# Forced values print what the build actually runs with, never
	# the probe the user set.
	GKENV|GKWORK) grep -qx "$v=off" <<<"$listing" && ok "env forces $v" || bad "env forces $v" ;;
	GKTOOLCHAIN) grep -qx "$v=local" <<<"$listing" && ok "env forces $v" || bad "env forces $v" ;;
	GK111MODULE) grep -qx "$v=on" <<<"$listing" && ok "env forces $v" || bad "env forces $v" ;;
	*) grep -q "^$v=probe-$v$" <<<"$listing" && ok "env lists $v" || bad "env lists $v" ;;
	esac
done
grep -q '^GKROOT=' <<<"$listing" && ok "env lists GKROOT" || bad "env lists GKROOT"
grep -q '^GKVERSION=1.0.0$' <<<"$listing" && ok "env lists GKVERSION" || bad "env lists GKVERSION"
grep -q ' -> GO' <<<"$listing" && bad "env must not expose backing names" || ok "env hides backing names"
# defaults: registry endpoints stay internal, no driver path is printed
listing="$(env -i HOME="$tmp/home" PATH=/usr/bin:/bin "$gecko" env)"
grep -q '^GKPROXY=(default)$' <<<"$listing" && ok "env default GKPROXY" || bad "env default GKPROXY"
grep -q '^GKSUMDB=(default)$' <<<"$listing" && ok "env default GKSUMDB" || bad "env default GKSUMDB"
grep -q 'golang.org' <<<"$listing" && bad "env must not expose registry endpoint" || ok "env hides registry endpoint"
grep -q 'goroot' <<<"$listing" && bad "env must not expose toolchain root internals" || ok "env hides toolchain root internals"
grep -qx 'GKTOOLCHAIN=local' <<<"$listing" && ok "env prints forced GKTOOLCHAIN" || bad "env prints forced GKTOOLCHAIN"
grep -qx 'GKENV=off' <<<"$listing" && ok "env prints forced GKENV" || bad "env prints forced GKENV"
grep -qx 'GKWORK=off' <<<"$listing" && ok "env prints forced GKWORK" || bad "env prints forced GKWORK"
# checksum-bypass variables are deliberately not part of the surface
listing="$(env -i HOME="$tmp/home" PATH=/usr/bin:/bin GKPRIVATE=x GKNOPROXY=x GKNOSUMDB=x GKINSECURE=x "$gecko" env)"
for v in GKPRIVATE GKNOPROXY GKNOSUMDB GKINSECURE; do
	grep -q "^$v=" <<<"$listing" && bad "$v must be ignored" || ok "$v ignored"
done

# --- GKROOT / GECKO_HOME ---
run_build "GKROOT=toolchain-root" ok "GKROOT=$dist/libexec/gecko"
run_build "GKROOT=dist" ok "GKROOT=$dist"
run_build "GKROOT=invalid fails" fail "GKROOT=$tmp/nope"
run_build "GECKO_HOME=dist" ok "GECKO_HOME=$dist"
run_build "GECKO_HOME=invalid fails" fail "GECKO_HOME=$tmp/nope"

# --- bare binaries find a standard install with no variable set ---
# The Termux failure: gecko/gpm copied alone into $PREFIX/bin, the
# distribution installed under ~/.local, GECKO_HOME empty. Discovery
# must cover the standard locations, and gpm scripts must resolve the
# sibling gecko even when its directory is not on PATH.
bare="$tmp/bare"
mkdir -p "$bare/prefix/bin" "$bare/home/.local" "$bare/proj"
cp "$dist/bin/gecko" "$dist/bin/gpm" "$bare/prefix/bin/"
ln -s "$dist/libexec" "$bare/home/.local/libexec"
if (cd "$bare/proj" && env -i HOME="$bare/home" PATH=/usr/bin:/bin TMPDIR="$tmp" \
	"$bare/prefix/bin/gpm" init -y --entry src/main.gk >/dev/null && \
	grep -q '"start": "gecko run src/main.gk"' gecko.json && \
	grep -q '"test": "gecko test"' gecko.json && \
	env -i HOME="$bare/home" PATH=/usr/bin:/bin TMPDIR="$tmp" \
		"$bare/prefix/bin/gpm" start | grep -qx 'Hello, Gecko!' && \
	env -i HOME="$bare/home" PATH=/usr/bin:/bin TMPDIR="$tmp" \
		"$bare/prefix/bin/gecko" run src/main.gk | grep -qx 'Hello, Gecko!'); then
	ok "bare binaries discover ~/.local install, init scripts run"
else
	bad "bare binaries discover ~/.local install, init scripts run"
fi

# --- target selection ---
run_build "GKOS/GKARCH cross linux/arm64" ok GKOS=linux GKARCH=arm64
if file "$proj/app" 2>/dev/null | grep -qi 'aarch64\|ARM'; then ok "cross binary is arm64"; else bad "cross binary is arm64"; fi
run_build "GKOS invalid fails" fail GKOS=nopeos
run_build "stray GOOS loses to GKOS" ok GOOS=nopeos GKOS=linux GKARCH=amd64
run_build "GKAMD64=v2" ok GKAMD64=v2
run_build "GKARM=7 cross arm" ok GKOS=linux GKARCH=arm GKARM=7
run_build "GK386=softfloat cross 386" ok GKOS=linux GKARCH=386 GK386=softfloat

# --- caches and paths actually used ---
run_build "GKCACHE" ok "GKCACHE=$tmp/gkcache"
[[ -d "$tmp/gkcache" ]] && ok "GKCACHE dir populated" || bad "GKCACHE dir populated"
run_build "GKMODCACHE+GKPATH" ok "GKMODCACHE=$tmp/gkmodcache" "GKPATH=$tmp/gkpath"
# A locked dependency that was never installed fails closed
# teaching 'gpm install': the driver never fetches, whatever
# GKPROXY says, so no module cache is consulted at build time.
# (GKMODCACHE is still listed above and passed to the driver; it
# just cannot turn a build into a download.)
modproj="$tmp/modproj"
mkdir -p "$modproj"
cat > "$modproj/gecko.json" <<'JSON'
{"name":"modtest","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/dep":"v1.0.0"}}
JSON
cat > "$modproj/gecko-lock.json" <<'JSON'
{"name":"modtest","lockfileVersion":2,"generatedFrom":[],"dependencies":{"example.com/dep":{"version":"v1.0.0","sum":"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","manifestSum":"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}},"devDependencies":{}}
JSON
printf 'package main\n\nimport dep from "example.com/dep"\n\nfunc main() { println(dep.Hello()) }\n' > "$modproj/main.gk"
out="$(cd "$modproj" && timeout 180 env -i HOME="$tmp/home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKPROXY=direct "$gecko" build -o app 2>&1 || true)"
if [[ "$out" == *"is in gecko-lock.json but is not installed"* && "$out" == *"gpm install"* && "$out" != *"downloading"* ]]; then
	ok "uninstalled dependency fails closed under GKPROXY=direct"
else
	bad "uninstalled dependency fails closed under GKPROXY=direct"
	printf '%s\n' "$out" >&2
fi
run_build "GKBIN" ok "GKBIN=$tmp/gkbin"
mkdir -p "$tmp/gktmp"
run_build "GKTMPDIR" ok "GKTMPDIR=$tmp/gktmp"

# --- module behavior ---
run_build "GKPROXY=off local build" ok GKPROXY=off
run_build "GKSUMDB=off" ok GKSUMDB=off
run_build "GK111MODULE=on" ok GK111MODULE=on
run_build "GKAUTH=off" ok GKAUTH=off
run_build "GKVCS=git:all" ok GKVCS=git:all

# --- flags / experiment / debug reach the driver ---
run_build "GKFLAGS=-trimpath" ok GKFLAGS=-trimpath
run_build "GKFLAGS invalid fails" fail GKFLAGS=-no-such-flag-xyz
# compound values: quotes group a value with spaces into one entry,
# in either quote form, alone or beside other entries
run_build "GKFLAGS compound double quotes" ok 'GKFLAGS=-ldflags="-s -w"'
run_build "GKFLAGS compound single quotes" ok "GKFLAGS=-ldflags='-s -w'"
run_build "GKFLAGS compound gcflags" ok 'GKFLAGS=-gcflags="-N -l"'
run_build "GKFLAGS compound beside other flags" ok "GKFLAGS=-trimpath -ldflags='-s -w'"
# diagnostics name GKFLAGS, never the backing variable or driver usage
gkflags_diag() { # gkflags_diag <name> <GKFLAGS value> <substring>
	local out
	out="$(cd "$proj" && timeout 180 env -i HOME="$tmp/home" PATH=/usr/bin:/bin TMPDIR="$tmp" GKFLAGS="$2" "$gecko" build -o app 2>&1)"
	if [[ "$out" == *"$3"* && "$out" != *"GOFLAGS"* && "$out" != *"usage: go"* ]]; then
		ok "$1"
	else
		bad "$1"
		printf '%s\n' "$out" >&2
	fi
}
gkflags_diag "GKFLAGS unknown flag diagnostic" "-no-such-flag-xyz" "parsing GKFLAGS: unknown flag -no-such-flag-xyz"
gkflags_diag "GKFLAGS non-flag diagnostic" "notflag" "parsing GKFLAGS:"
gkflags_diag "GKFLAGS unterminated quote diagnostic" '-ldflags="-s' "parsing GKFLAGS: unterminated double quote"
gkflags_diag "GKFLAGS invalid value diagnostic" "-ldflags=broken" "parsing GKFLAGS: invalid value"
run_build "GKEXPERIMENT invalid fails" fail GKEXPERIMENT=no-such-experiment-xyz
run_build "GKDEBUG=http2client=0" ok GKDEBUG=http2client=0

# --- forced values cannot be overridden ---
run_build "GKENV forced off" ok "GKENV=$tmp/nope.env"
run_build "GKTOOLCHAIN forced local" ok GKTOOLCHAIN=go1.0.0
run_build "GKWORK forced off" ok "GKWORK=$tmp/nope.work"
run_build "GK111MODULE forced on" ok GK111MODULE=off
# the graph is the lockfile: GKFLAGS cannot rewrite it
run_build "GKFLAGS -mod=mod refused" fail GKFLAGS=-mod=mod
run_build "GKFLAGS --modfile refused" fail GKFLAGS=--modfile=evil.mod

# --- runtime knobs are accepted ---
run_build "GKMAXPROCS/GKGC/GKMEMLIMIT/GKTRACEBACK" ok GKMAXPROCS=2 GKGC=50 GKMEMLIMIT=512MiB GKTRACEBACK=single
run_build "GKGCCFLAGS" ok GKGCCFLAGS=-O2

printf 'env-check: %s\n' "$([[ $fail == 0 ]] && echo ok || echo FAILED)"
exit "$fail"
