#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Package a built distribution into a release archive with checksums.
#
#   bash src/gecko/scripts/package-dist.sh <version> <os> <arch> [dist-dir] [out-dir]
#   bash src/gecko/scripts/package-dist.sh --verify <archive.tar.gz>
#
# Produces <out-dir>/gecko-<version>-<os>-<arch>.tar.gz (top-level folder
# of the same name), a per-archive .sha256 file, and a combined
# SHA256SUMS over every archive in <out-dir>. The distribution inside
# also carries its own SHA256SUMS manifest (see build-dist.sh), so users
# can verify both the archive before unpacking and the unpacked tree.
#
# Archives are reproducible when GNU tar is available: sorted entries,
# zeroed ownership and a fixed mtime (SOURCE_DATE_EPOCH, defaulting to
# the HEAD commit time, else 0), gzip without a stored name/timestamp.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"

sha256() {
	if command -v sha256sum >/dev/null; then sha256sum "$@";
	else shasum -a 256 "$@"; fi
}

if [[ "${1:-}" == --verify ]]; then
	archive="${2:?usage: package-dist.sh --verify <archive.tar.gz>}"
	[[ -f "$archive.sha256" ]] || { echo "gecko: $archive.sha256 not found" >&2; exit 1; }
	(cd "$(dirname "$archive")" && sha256 -c "$(basename "$archive").sha256")
	exit 0
fi

version="${1:?usage: package-dist.sh <version> <os> <arch> [dist-dir] [out-dir]}"
os="${2:?usage: package-dist.sh <version> <os> <arch> [dist-dir] [out-dir]}"
arch="${3:?usage: package-dist.sh <version> <os> <arch> [dist-dir] [out-dir]}"
dist="${4:-$root/dist/gecko}"
out="${5:-$root/dist/release}"
name="gecko-${version}-${os}-${arch}"

[[ -f "$dist/SHA256SUMS" ]] || {
	echo "gecko: $dist is not a built distribution (no SHA256SUMS); run make dist first" >&2
	exit 1
}
# Refuse to package a tree that does not match its own manifest.
(cd "$dist" && sha256 -c SHA256SUMS >/dev/null) || {
	echo "gecko: $dist does not match its SHA256SUMS manifest; rebuild with make dist" >&2
	exit 1
}

mkdir -p "$out"
staging="$(mktemp -d "${TMPDIR:-/tmp}/gecko-package-XXXXXXXX")"
trap 'rm -rf "$staging"' EXIT
cp -R "$dist" "$staging/$name"

epoch="${SOURCE_DATE_EPOCH:-}"
if [[ -z "$epoch" ]]; then
	epoch="$(git -C "$root" log -1 --format=%ct 2>/dev/null || echo 0)"
fi
archive="$out/$name.tar.gz"
if tar --version 2>/dev/null | grep -q GNU; then
	tar --sort=name --owner=0 --group=0 --numeric-owner \
		--mtime="@$epoch" -cf - -C "$staging" "$name" | gzip -n > "$archive"
else
	# BSD tar (macOS contributors): no --sort/--mtime; archive is still
	# valid and checksummed, just not bit-reproducible.
	tar -cf - -C "$staging" "$name" | gzip -n > "$archive"
fi

(cd "$out" && sha256 "$name.tar.gz" > "$name.tar.gz.sha256")
# Combined manifest over every archive packaged so far.
(cd "$out" && sha256 ./*.tar.gz | sed 's| \./| |' | LC_ALL=C sort -k2 > SHA256SUMS)

echo "gecko: packaged $archive"
du -h "$archive"
cat "$archive.sha256"
