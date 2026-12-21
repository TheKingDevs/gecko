#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Validate a Gecko project with Gecko tools only.
#
# Usage:
#   scripts/validate-gecko-project.sh [project-root]
#
# Environment:
#   GECKO_BIN           gecko binary to use (default: gecko)
#   GECKO_BUILD_TARGET  optional build path (default: gecko build with manifest main)
#
# The script checks for Go build files and Go sources, parses every project .gk
# file with `gecko fmt`, then runs `gecko build`. It never invokes Go tooling.
set -euo pipefail

root="${1:-.}"
if [[ ! -d "$root" ]]; then
	echo "validate: directory not found: $root" >&2
	exit 2
fi
cd "$root"

gecko_bin="${GECKO_BIN:-gecko}"
if ! command -v "$gecko_bin" >/dev/null 2>&1; then
	echo "validate: gecko binary not found: $gecko_bin" >&2
	echo "validate: set GECKO_BIN to the built bin/gecko, or run 'make build'" >&2
	exit 2
fi

if [[ ! -f gecko.json ]]; then
	echo "validate: gecko.json not found in $PWD; run 'gpm init' first" >&2
	exit 1
fi

for forbidden in go.mod go.sum go.work vendor; do
	if [[ -e "$forbidden" ]]; then
		echo "validate: found $forbidden; Gecko projects use gecko.json and gpm, not Go build files" >&2
		exit 1
	fi
done

mapfile -t go_files < <(
	find . -type f -name '*.go' \
		-not -path './.gecko/*' \
		-not -path './.deps/*' \
		-not -path './.git/*' \
		-not -path './bin/*' |
		sort
)
if [[ ${#go_files[@]} -gt 0 ]]; then
	echo "validate: found .go sources in a Gecko project:" >&2
	printf '  %s\n' "${go_files[@]}" >&2
	echo "validate: Gecko sources must use the .gk extension and Gecko syntax" >&2
	exit 1
fi

mapfile -t sources < <(
	find . -type f -name '*.gk' \
		-not -path './.gecko/*' \
		-not -path './.deps/*' \
		-not -path './.git/*' \
		-not -path './bin/*' |
		sort
)
if [[ ${#sources[@]} -eq 0 ]]; then
	echo "validate: no .gk sources found in $PWD" >&2
	exit 1
fi

# Catch the Go habits that most often leak into a transcription before the
# parser reports them. `gecko fmt` remains the authoritative syntax check.
mapfile -t goisms < <(
	grep -nHE ':=|\bstruct\b|\bboolean\b|for[[:space:]]*\(;;\)|,[[:space:]]*[A-Za-z_][A-Za-z0-9_]*[[:space:]]*=[[:space:]]*range\b|^[[:space:]]*(if|for|while|switch)[[:space:]]+[^({]|[[:space:]]*case[^:]*:[[:space:]]*[^({[:space:]]|^[[:space:]]*default:' "${sources[@]}" || true
)
if [[ ${#goisms[@]} -gt 0 ]]; then
	echo "validate: possible Go syntax in Gecko sources:" >&2
	printf '  %s\n' "${goisms[@]}" >&2
	echo "validate: rewrite with Gecko syntax before building (see SKILL.md hard gate)" >&2
	exit 1
fi

# `gecko fmt` without -w parses with the Gecko frontend and prints the result;
# discarding stdout keeps this a syntax check.
for source in "${sources[@]}"; do
	if ! "$gecko_bin" fmt "$source" >/dev/null; then
		echo "validate: Gecko syntax check failed for $source" >&2
		exit 1
	fi
done

target="${GECKO_BUILD_TARGET:-}"
if [[ -n "$target" ]]; then
	"$gecko_bin" build "$target"
else
	"$gecko_bin" build
fi

echo "validate: ok (${#sources[@]} .gk source files)"
