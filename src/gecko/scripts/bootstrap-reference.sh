#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Build the pinned bootstrap reference tree: the one recipe every
# contributor and CI job uses to go from a clean checkout to `make dist`.
#
#   bash src/gecko/scripts/bootstrap-reference.sh [target-dir]
#   export PATH="<target-dir>/bin:$PATH"
#   make dist
#
# The reference is the Go 1.28 release-candidate tree pinned in
# src/gecko/compiler/BOOTSTRAP_GO_VERSION; apply-overlay.sh refuses any
# other tree. Building it needs a stable Go on PATH (used only as
# GOROOT_BOOTSTRAP) plus git and network access to fetch the pinned
# commit. End users never run this: the distribution needs no Go.
#
# The script is idempotent: a target that already reports the pinned
# version is left untouched. Default target is .bootstrap/go-tip in the
# checkout (gitignored).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
target="${1:-$root/.bootstrap/go-tip}"
pinned="$(tr -d '[:space:]' < "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION")"
# Full commit behind the pin in BOOTSTRAP_GO_VERSION: the go1.28rc1
# tag on release-branch.go1.28. The exact-match check below makes a pin
# bump fail loudly here instead of silently fetching the old tree:
# update both together.
commit="adec0c0186b6e1afce883d96c91a82a1b8e61678"
expected="go1.28rc1"
if [[ "$pinned" != "$expected" ]]; then
	echo "gecko: BOOTSTRAP_GO_VERSION pin $pinned does not match bootstrap commit $commit ($expected); update bootstrap-reference.sh" >&2
	exit 2
fi

if [[ -x "$target/bin/go" ]] && [[ "$("$target/bin/go" version | awk '{print $3}')" == "$pinned" ]]; then
	echo "gecko: bootstrap reference $pinned already built in $target"
	echo "export PATH=\"$target/bin:\$PATH\""
	exit 0
fi

command -v git >/dev/null || { echo "gecko: git not found on PATH" >&2; exit 1; }
command -v go >/dev/null || {
	echo "gecko: a stable Go on PATH is required to build the pinned reference tree (contributors only; end users need no Go)" >&2
	exit 1
}
bootstrap_goroot="$(go env GOROOT)"

mkdir -p "$(dirname "$target")"
if [[ ! -d "$target/.git" ]]; then
	rm -rf "$target"
	git init -q "$target"
	git -C "$target" remote add origin https://github.com/golang/go.git
fi
git -C "$target" fetch -q --depth 1 origin "$commit"
git -C "$target" checkout -q FETCH_HEAD
(cd "$target/src" && GOROOT_BOOTSTRAP="$bootstrap_goroot" ./make.bash)

actual="$("$target/bin/go" version | awk '{print $3}')"
[[ "$actual" == "$pinned" ]] || {
	echo "gecko: built reference reports $actual, expected $pinned" >&2
	exit 1
}
echo "gecko: bootstrap reference $pinned built in $target"
echo "export PATH=\"$target/bin:\$PATH\""
