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

mkdir -p "$work_dir/cmd/gecko" "$work_dir/cmd/gpm" "$work_dir/tools/gksyntax" "$output_dir"
cp "$project_root"/cmd/gecko/*.gk "$work_dir/cmd/gecko/"
cp "$project_root"/cmd/gpm/*.gk "$work_dir/cmd/gpm/"
cp "$project_root/scripts/gksyntax.go" "$work_dir/tools/gksyntax/main.go"

shopt -s nullglob
for source in "$work_dir"/cmd/gecko/*.gk "$work_dir"/cmd/gpm/*.gk; do
	mv "$source" "${source%.gk}.go"
done
shopt -u nullglob

printf 'module gecko.local/bootstrap\n\ngo 1.26\n' > "$work_dir/go.mod"

cd "$work_dir"
go_binary="$(command -v go)"
gofmt_binary="$(dirname "$go_binary")/gofmt"
CGO_ENABLED=0 "$go_binary" build -o "$work_dir/gksyntax" ./tools/gksyntax
"$work_dir/gksyntax" cmd/gecko/*.go cmd/gpm/*.go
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
