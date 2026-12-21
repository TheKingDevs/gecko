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
# other tree. Building it needs a stable Go 1.26.0 or newer on PATH
# (used only as GOROOT_BOOTSTRAP: the 1.28 tree refuses an older
# bootstrap) plus git and network access to fetch the pinned commit.
# End users never run this: the distribution needs no Go.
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

# Preflight, before fetching anything: the pinned 1.28 tree only
# bootstraps from Go 1.26.0 or newer, so an older stable Go would
# fetch the whole tree and fail inside its make.bash. Say that first,
# with the exact way out, instead of finding out after the download.
if ! command -v go >/dev/null; then
	cat >&2 <<EOF
gecko: no Go on PATH, and building the pinned reference tree
($pinned) needs a stable Go 1.26.0 or newer once, as its bootstrap.
End users never need this: a Gecko distribution runs without Go.
To build from this checkout, install Go 1.26.0 or newer, put it on
PATH, then run:
  make bootstrap
  export PATH="\$PWD/.bootstrap/go-tip/bin:\$PATH"
  make dist
EOF
	exit 1
fi
bootstrap_version="$(go version | sed -n 's/.*\(go[0-9][0-9.]*[a-z0-9_-]*\).*/\1/p' | head -n 1)"
bootstrap_numbers="${bootstrap_version#go}"
bootstrap_major="${bootstrap_numbers%%.*}"
bootstrap_rest="${bootstrap_numbers#*.}"
bootstrap_minor="${bootstrap_rest%%[^0-9]*}"
bootstrap_patch=0
bootstrap_suffix=""
if [[ "$bootstrap_rest" == *.* ]]; then
	bootstrap_patch_and_suffix="${bootstrap_rest#*.}"
	bootstrap_patch="${bootstrap_patch_and_suffix%%[^0-9]*}"
	bootstrap_suffix="${bootstrap_patch_and_suffix#"$bootstrap_patch"}"
else
	bootstrap_suffix="${bootstrap_rest#"$bootstrap_minor"}"
fi
[[ "$bootstrap_major" =~ ^[0-9]+$ ]] || bootstrap_major=0
[[ "$bootstrap_minor" =~ ^[0-9]+$ ]] || bootstrap_minor=0
[[ "$bootstrap_patch" =~ ^[0-9]+$ ]] || bootstrap_patch=0
# A prerelease of 1.26 itself (go1.26rc1) predates 1.26.0 and does not
# count; a prerelease of anything newer does.
bootstrap_too_old=0
if ((bootstrap_major < 1 || (bootstrap_major == 1 && bootstrap_minor < 26))); then
	bootstrap_too_old=1
fi
if ((bootstrap_major == 1 && bootstrap_minor == 26 && bootstrap_patch == 0)) &&
	[[ -n "$bootstrap_suffix" ]]; then
	bootstrap_too_old=1
fi
if ((bootstrap_too_old)); then
	cat >&2 <<EOF
gecko: building the pinned reference tree ($pinned) needs a stable
Go 1.26.0 or newer as its bootstrap, but the Go on PATH is
${bootstrap_version:-unknown}. The 1.28 tree refuses an older
bootstrap, so this would only fail after fetching it.
End users never need this: a Gecko distribution runs without Go.
To build from this checkout, install Go 1.26.0 or newer, put it on
PATH ahead of ${bootstrap_version:-the current Go}, then run:
  make bootstrap
  export PATH="\$PWD/.bootstrap/go-tip/bin:\$PATH"
  make dist
EOF
	exit 1
fi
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
