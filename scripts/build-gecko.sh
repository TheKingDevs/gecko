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

mkdir -p "$work_dir/cmd" "$work_dir/tools/gksyntax" "$output_dir"
cp -R "$project_root/cmd/gecko" "$work_dir/cmd/gecko"
cp -R "$project_root/cmd/gpm" "$work_dir/cmd/gpm"
cp "$project_root/scripts/gksyntax.go" "$work_dir/tools/gksyntax/main.go"

# Everything under cmd/ is bootstrap Go source, including subpackages.
# Translate the whole tree: a new internal/ package would otherwise reach
# go build with untranslated parenthesized control headers.
gk_sources=0
while IFS= read -r -d '' source; do
	mv "$source" "${source%.gk}.go"
	gk_sources=$((gk_sources + 1))
done < <(find "$work_dir/cmd" -type f -name '*.gk' -print0)
if [[ "$gk_sources" -eq 0 ]]; then
	echo "gecko: no .gk bootstrap sources found under cmd/" >&2
	exit 1
fi

printf 'module gecko.local/bootstrap\n\ngo 1.26\n' > "$work_dir/go.mod"

cd "$work_dir"
go_binary="$(command -v go)"
gofmt_binary="$(dirname "$go_binary")/gofmt"
CGO_ENABLED=0 "$go_binary" build -o "$work_dir/gksyntax" ./tools/gksyntax
mapfile -d '' gecko_go_sources < <(find cmd -type f -name '*.go' -print0 | sort -z)
"$work_dir/gksyntax" "${gecko_go_sources[@]}"
if [[ -x "$gofmt_binary" ]]; then
	"$gofmt_binary" -w cmd/gecko cmd/gpm
fi

# The translator itself always runs on the host. Only the final tools are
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
