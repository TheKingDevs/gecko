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

mkdir -p "$work_dir/cmd" "$work_dir/tools/gkbuild" "$work_dir/scripts/bootstrap" "$output_dir"
cp -R "$project_root/cmd/gecko" "$work_dir/cmd/gecko"
cp -R "$project_root/cmd/gpm" "$work_dir/cmd/gpm"
cp "$project_root/scripts/gkbuild.go" "$work_dir/tools/gkbuild/main.go"
cp -R "$project_root/scripts/bootstrap/frontend" "$work_dir/scripts/bootstrap/frontend"
cp -R "$project_root/scripts/bootstrap/syntax" "$work_dir/scripts/bootstrap/syntax"

printf 'module gecko.local/bootstrap\n\ngo 1.26\n' > "$work_dir/go.mod"

cd "$work_dir"
go_binary="$(command -v go)"
gofmt_binary="$(dirname "$go_binary")/gofmt"
CGO_ENABLED=0 "$go_binary" build -o "$work_dir/gkbuild" ./tools/gkbuild

# Both CLI packages are written in native Gecko syntax. The frozen frontend
# seed lowers each package to Go before the backing compiler builds it.
mapfile -d '' gpm_sources < <(find cmd/gpm -type f -name '*.gk' -print0 | sort -z)
if [[ "${#gpm_sources[@]}" -eq 0 ]]; then
	echo "gecko: no .gk sources found under cmd/gpm" >&2
	exit 1
fi
"$work_dir/gkbuild" "${gpm_sources[@]}"

mapfile -d '' gecko_sources < <(find cmd/gecko -type f -name '*.gk' -print0 | sort -z)
if [[ "${#gecko_sources[@]}" -eq 0 ]]; then
	echo "gecko: no .gk compiler sources found under cmd/gecko" >&2
	exit 1
fi
"$work_dir/gkbuild" "${gecko_sources[@]}"

if [[ -x "$gofmt_binary" ]]; then
	"$gofmt_binary" -w cmd/gecko cmd/gpm scripts/bootstrap
fi

# The translator runs on the host. Only the final tools are cross-compiled when
# GKOS/GKARCH are provided.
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
