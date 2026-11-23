#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work_dir="${TMPDIR:-/tmp}/gecko-bootstrap-$$"
trap 'rm -rf "$work_dir"' EXIT
output_dir="${GK_OUTPUT_DIR:-$project_root/bin}"
output_suffix="${GK_OUTPUT_SUFFIX:-}"

mkdir -p "$work_dir/cmd" "$work_dir/tools/gksyntax" "$work_dir/tools/gkbuild" "$work_dir/scripts/bootstrap" "$output_dir"
cp -R "$project_root/cmd/gecko" "$work_dir/cmd/gecko"
cp -R "$project_root/cmd/gpm" "$work_dir/cmd/gpm"
cp "$project_root/scripts/gksyntax.go" "$work_dir/tools/gksyntax/main.go"
cp "$project_root/scripts/gkbuild.go" "$work_dir/tools/gkbuild/main.go"
cp -R "$project_root/scripts/bootstrap/frontend" "$work_dir/scripts/bootstrap/frontend"
cp -R "$project_root/scripts/bootstrap/syntax" "$work_dir/scripts/bootstrap/syntax"

printf 'module gecko.local/bootstrap\n\ngo 1.26\n' > "$work_dir/go.mod"

cd "$work_dir"
go_binary="$(command -v go)"
gofmt_binary="$(dirname "$go_binary")/gofmt"
CGO_ENABLED=0 "$go_binary" build -o "$work_dir/gksyntax" ./tools/gksyntax
CGO_ENABLED=0 "$go_binary" build -o "$work_dir/gkbuild" ./tools/gkbuild

# GPM is migrated one package at a time. Legacy files keep the gksyntax path;
# files already written in native Gecko syntax go through the frozen frontend.
native_gpm=()
legacy_gpm=()
while IFS= read -r -d '' source; do
	if grep -qE '^import[[:space:]]+[A-Za-z_][A-Za-z0-9_]*[[:space:]]+from[[:space:]]+"' "$source"; then
		native_gpm+=("$source")
	else
		mv "$source" "${source%.gk}.go"
		legacy_gpm+=("${source%.gk}.go")
	fi
done < <(find "$work_dir/cmd/gpm" -type f -name '*.gk' -print0)
if [[ "${#legacy_gpm[@]}" -gt 0 ]]; then
	"$work_dir/gksyntax" "${legacy_gpm[@]}"
fi
if [[ "${#native_gpm[@]}" -gt 0 ]]; then
	"$work_dir/gkbuild" "${native_gpm[@]}"
fi

# The compiler itself is now translated from genuine Gecko syntax by the
# frozen frontend seed, so class, interface, ES imports and inference all work.
mapfile -d '' gecko_sources < <(find cmd/gecko -type f -name '*.gk' -print0 | sort -z)
if [[ "${#gecko_sources[@]}" -eq 0 ]]; then
	echo "gecko: no .gk compiler sources found under cmd/gecko" >&2
	exit 1
fi
"$work_dir/gkbuild" "${gecko_sources[@]}"

if [[ -x "$gofmt_binary" ]]; then
	"$gofmt_binary" -w cmd/gecko cmd/gpm scripts/bootstrap
fi

# The translators always run on the host. Only the final tools are
# cross-compiled when GKOS/GKARCH are provided.
final_env=(CGO_ENABLED=0)
if [[ -n "${GKOS:-}" ]]; then
	final_env+=("GOOS=$GKOS")
fi
if [[ -n "${GKARCH:-}" ]]; then
	final_env+=("GOARCH=$GKARCH")
fi
env "${final_env[@]}" "$go_binary" build -trimpath -o "$output_dir/gecko$output_suffix" ./cmd/gecko
env "${final_env[@]}" "$go_binary" build -trimpath -o "$output_dir/gpm$output_suffix" ./cmd/gpm

echo "gecko: built $output_dir/gecko$output_suffix"
echo "gpm: built $output_dir/gpm$output_suffix"
