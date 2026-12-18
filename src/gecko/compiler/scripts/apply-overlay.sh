#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Materialize the Gecko compiler into a stock Go tree copy.
#
# The compiler source of truth is the overlay tree in
# src/gecko/compiler/overlay: real, reviewable files mirroring GOROOT paths
# (scanner, parser, lowering, loader). Packaging copies them over a stock
# tree of the pinned bootstrap version; there is no patch script and no
# embedded source strings. Rebase = update the overlay files against the
# new upstream tree and bump BOOTSTRAP_GO_VERSION.
set -euo pipefail

compiler_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
overlay="$compiler_dir/overlay"
target="${1:?usage: apply-overlay.sh GOROOT_COPY}"
pinned="$(tr -d '[:space:]' < "$compiler_dir/BOOTSTRAP_GO_VERSION")"
if [[ -f "$target/VERSION" ]]; then
	actual="$(head -n 1 "$target/VERSION" | tr -d '[:space:]')"
else
	# Devel trees (pre-release reference) have no VERSION file; the built
	# bootstrap binary reports e.g. go1.28-devel_<commit>.
	actual="$("$target/bin/go" version | awk '{print $3}')"
fi
if [[ "$actual" != "$pinned" ]]; then
	echo "gecko: compiler overlay targets $pinned, tree is $actual; rebase the overlay first" >&2
	exit 2
fi
# Refuse to patch anything that is not a disposable copy: the overlay
# overwrites upstream files in place.
[[ -f "$target/src/cmd/compile/internal/syntax/parser.go" ]] || {
	echo "gecko: not a Go tree copy: $target" >&2
	exit 2
}
cp -a "$overlay/." "$target/"
# Stamp = content hash of the overlay, for cache keys.
(cd "$overlay" && find . -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -c1-16)
