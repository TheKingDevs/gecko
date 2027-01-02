#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Smoke test a built distribution with no Go on PATH, exactly as a
# user who downloaded a release archive would: version, gpm init,
# run, build, test and an LSP initialize round-trip, all in a clean
# environment (env -i, minimal PATH). This is the gate a release
# archive must pass before anyone is told to download it.
#
# Usage: dist-smoke.sh <distribution-dir>
# The directory is the distribution root (the one holding bin/gecko),
# for example dist/gecko or dist/linux-amd64/gecko.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	echo "usage: dist-smoke.sh <distribution-dir>" >&2
	exit 2
fi
dist="$(cd "$1" && pwd)"
gecko="$dist/bin/gecko"
gpm="$dist/bin/gpm"
lsp="$dist/bin/gecko-lsp"
for bin in "$gecko" "$gpm" "$lsp"; do
	[[ -x "$bin" ]] || { echo "dist-smoke: no executable $bin" >&2; exit 1; }
done
# The distribution must not smuggle a Go toolchain to the user.
for stray in "$dist/libexec/gecko/bin/go" "$dist/libexec/gecko/bin/gofmt" \
	"$dist/bin/go" "$dist/bin/gofmt"; do
	[[ ! -e "$stray" ]] || { echo "dist-smoke: unexpected Go binary $stray" >&2; exit 1; }
done

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT
mkdir -p "$tmpdir/home" "$tmpdir/hello"
clean() { env -i HOME="$tmpdir/home" PATH=/usr/bin:/bin "$@"; }

clean "$gecko" version >/dev/null
clean "$gpm" version >/dev/null

cd "$tmpdir/hello"
clean "$gpm" init -y >/dev/null
[[ -f gecko.json && -f main.gk ]] || { echo "dist-smoke: gpm init -y created no project" >&2; exit 1; }
printf 'package main\n\nfunc main() {\n\tprintln("dist-ok")\n}\n' > main.gk
cat > main.test.gk <<'GK'
package main

import { expect } from "gecko/test"

func TestDist() {
	expect(1 + 1).toBe(2)
}
GK
clean "$gecko" run | grep -q dist-ok
clean "$gecko" build
./bin/hello | grep -q dist-ok
clean "$gecko" test >/dev/null

# LSP: one initialize request over stdio, capabilities must answer.
request='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"processId":null,"rootUri":null,"capabilities":{}}}'
response="$(printf 'Content-Length: %s\r\n\r\n%s' "${#request}" "$request" |
	clean timeout 30 "$lsp" 2>/dev/null || true)"
case "$response" in
*hoverProvider*) ;;
*) echo "dist-smoke: gecko-lsp initialize did not answer capabilities" >&2; exit 1 ;;
esac

echo "dist-smoke: ok (version, gpm init, run, build, test, lsp; no Go)"
