#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.
#
# Internal bootstrap build for the Gecko CLI and gpm. Their sources live in
# src/cmd/... and are written in Gecko (.gk). Building them from a source
# checkout may use the release builder's Go toolchain and the frozen
# frontend seed in src/cmd/gkbuild; end users receive the self-contained
# distribution (see build-dist.sh) and need no Go installation.

set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
# mktemp -d creates a private (0700) directory with an unpredictable name;
# a predictable $$-based path in a shared /tmp can be pre-planted with
# symlinks that the copies below would follow.
work_dir="$(mktemp -d "${TMPDIR:-/tmp}/gecko-bootstrap-XXXXXXXX")"
trap 'rm -rf "$work_dir"' EXIT
output_dir="${GK_OUTPUT_DIR:-$project_root/bin}"
output_suffix="${GK_OUTPUT_SUFFIX:-}"
case "$output_suffix" in
  *[!A-Za-z0-9._-]*)
    echo "gecko: invalid GK_OUTPUT_SUFFIX: $output_suffix" >&2
    exit 2
    ;;
esac

mkdir -p "$work_dir/cmd/gecko/internal" "$output_dir"
cp -R "$project_root/src/cmd/gecko/gkmain" "$work_dir/cmd/gecko/gkmain"
for pkg in gkcli gkfrontend gksyntax gktranslate gktoolchain project sourcefs; do
	cp -R "$project_root/src/cmd/gecko/internal/$pkg" "$work_dir/cmd/gecko/internal/$pkg"
done
cp -R "$project_root/src/cmd/gpm" "$work_dir/cmd/gpm"
cp -R "$project_root/src/cmd/gkbuild" "$work_dir/cmd/gkbuild"

# Bootstrap module prefix is gecko/; package directories mirror src/cmd/.
printf 'module gecko\n\ngo 1.26\n' > "$work_dir/go.mod"

cd "$work_dir"
go_binary="$(command -v go)"
gofmt_binary="$(dirname "$go_binary")/gofmt"
CGO_ENABLED=0 "$go_binary" build -o "$work_dir/gkbuild" ./cmd/gkbuild

# Both tools are written in native Gecko syntax. The frozen frontend seed
# lowers each package for the bootstrap compiler; this generated code exists
# only in this temporary bootstrap tree, never in a user build.
mapfile -d '' gk_sources < <(find cmd/gecko cmd/gpm -type f -name '*.gk' -print0 | sort -z)
if [[ "${#gk_sources[@]}" -eq 0 ]]; then
	echo "gecko: no .gk sources found under src/cmd" >&2
	exit 1
fi
"$work_dir/gkbuild" "${gk_sources[@]}"

if [[ -x "$gofmt_binary" ]]; then
	"$gofmt_binary" -w cmd/gecko cmd/gpm cmd/gkbuild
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
env "${final_env[@]}" "$go_binary" build -trimpath -o "$output_dir/gecko$output_suffix" ./cmd/gecko/gkmain
env "${final_env[@]}" "$go_binary" build -trimpath -o "$output_dir/gpm$output_suffix" ./cmd/gpm

echo "gecko: built $output_dir/gecko$output_suffix"
echo "gpm: built $output_dir/gpm$output_suffix"
