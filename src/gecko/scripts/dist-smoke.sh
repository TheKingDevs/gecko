#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Smoke test a built distribution with no Go on PATH: run and build a
# hello program through the distribution binary in a clean environment
# (env -i, minimal PATH), then run the built executable.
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
[[ -x "$gecko" ]] || { echo "dist-smoke: no executable $gecko" >&2; exit 1; }

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT
mkdir -p "$tmpdir/home"
cat > "$tmpdir/gecko.json" <<'JSON'
{"name":"hello","version":"1.0.0","description":"","main":"main.gk","scripts":{}}
JSON
printf 'package main\n\nfunc main() {\n\tprintln("dist-ok")\n}\n' > "$tmpdir/main.gk"
cd "$tmpdir"
env -i HOME="$tmpdir/home" PATH=/usr/bin:/bin "$gecko" run | grep -q dist-ok
env -i HOME="$tmpdir/home" PATH=/usr/bin:/bin "$gecko" build
./bin/hello | grep -q dist-ok
