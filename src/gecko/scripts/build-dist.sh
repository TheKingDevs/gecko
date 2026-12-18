#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Build the self-contained Gecko distribution in dist/gecko.
#
# This is an internal bootstrap/packaging step: it may use the Go toolchain
# available to the release builder. The produced distribution is
# what end users install, and it needs neither: bin/gecko drives the bundled
# compiler driver in libexec/gecko, which compiles .gk sources directly to
# native executables and resolves Go module dependencies (.go packages)
# through the standard module proxy/cache.
#
# Target selection: GECKO_DIST_OS / GECKO_DIST_ARCH default to the host.
# A cross distribution (for example GECKO_DIST_OS=windows
# GECKO_DIST_ARCH=amd64) is built entirely from the host: the host tools
# compile bin/gecko, bin/gpm and bin/gecko-lsp for the target first, then
# the bundled
# driver and pkg/tool binaries are rebuilt for the target and swapped in.
# GECKO_DIST_DIR overrides the output directory (default dist/gecko).
#
# The distribution carries a SHA256SUMS manifest covering every shipped
# file; verify an unpacked distribution with `sha256sum -c SHA256SUMS`
# (or `shasum -a 256 -c SHA256SUMS`) from its root. Release archives and
# their checksums are produced by package-dist.sh.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
dist="${GECKO_DIST_DIR:-$root/dist/gecko}"
libexec="$dist/libexec/gecko"
goroot="$libexec/goroot"

command -v go >/dev/null || { echo "gecko: internal bootstrap Go toolchain not found on PATH" >&2; exit 1; }

base_goroot="$(go env GOROOT)"
host_os="$(go env GOHOSTOS)"
host_arch="$(go env GOHOSTARCH)"
host_triplet="${host_os}_${host_arch}"
target_os="${GECKO_DIST_OS:-$host_os}"
target_arch="${GECKO_DIST_ARCH:-$host_arch}"
target_triplet="${target_os}_${target_arch}"
host_exe=""; [[ "$host_os" == windows ]] && host_exe=".exe"
target_exe=""; [[ "$target_os" == windows ]] && target_exe=".exe"

rm -rf "$dist"
mkdir -p "$dist/bin" "$libexec" "$dist/.tmp"
# Packaging copies a whole toolchain root; keep build temporaries beside the
# distribution instead of assuming a large shared /tmp.
export TMPDIR="$dist/.tmp"

# Bundled compiler root: stdlib/runtime sources plus pkg/tool. This is the
# Gecko toolchain's own root; it is not a Go installation for the user and
# no `go` binary is shipped.
cp -a --no-preserve=ownership "$base_goroot" "$goroot"
chmod -R u+w "$goroot"
# Prune before building so packaging never needs a second full tree. The
# reference tree is a git checkout: its .git alone was 41 MB of the old
# 217 MB distribution, and none of the repository metadata, docs or test
# harness files are reachable from the shipped CLI. LICENSE and PATENTS
# stay for attribution; go.env stays because the driver reads its defaults.
rm -rf "$goroot/.git" "$goroot/.github" "$goroot/doc" "$goroot/misc" \
	"$goroot/test" "$goroot/api" "$goroot/lib/hg" \
	"$goroot/.gitattributes" "$goroot/.gitignore" "$goroot/CONTRIBUTING.md" \
	"$goroot/README.md" "$goroot/SECURITY.md" "$goroot/codereview.cfg" \
	"$goroot/VERSION.cache"
bash "$root/src/gecko/compiler/scripts/apply-overlay.sh" "$goroot" >/dev/null
# Devel reference trees have no VERSION file; stamp the pinned version so
# `gecko env` reports the real toolchain version.
if [[ ! -f "$goroot/VERSION" ]]; then
	# Must stay a parseable go version: it feeds the generated go.mod
	# directive. The exact devel pin lives in BOOTSTRAP_GO_VERSION.
	sed -E 's/^(go[0-9]+\.[0-9]+).*/\1/' "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION" > "$goroot/VERSION"
fi

# build_tool <cmd-name> <output> <os> <arch> rebuilds one bundled tool
# from the copied tree. -s -w drops the symbol table and DWARF (the Go
# pcln table stays, so runtime tracebacks keep working) and shrinks every
# shipped binary by roughly a third.
build_tool() {
	local name="$1" output="$2" os="$3" arch="$4"
	(
		cd "$goroot/src/cmd/$name"
		env GOROOT="$goroot" GO111MODULE=off GOOS="$os" GOARCH="$arch" \
			GOFLAGS= GOWORK= GOTOOLCHAIN=local GOENV=off CGO_ENABLED=0 \
			go build -trimpath -ldflags='-s -w' -o "$output" .
	)
}

# Rebuild every bundled tool now, while the tree is still stock: the
# stock package loader cannot read the .gk-only std packages materialized
# below. Host compile/driver compile the CLI/gpm even when the
# distribution targets another platform; target tools are built beside
# them (the target driver waits in .tmp when its name would collide with
# the host driver's) and swapped in after the CLI build.
mkdir -p "$goroot/pkg/tool/$host_triplet" "$goroot/pkg/tool/$target_triplet"
build_tool compile "$goroot/pkg/tool/$host_triplet/compile$host_exe" "$host_os" "$host_arch"
build_tool go "$goroot/bin/driver$host_exe" "$host_os" "$host_arch"
for tool in link asm cgo; do
	build_tool "$tool" "$goroot/pkg/tool/$target_triplet/$tool$target_exe" "$target_os" "$target_arch"
done
if [[ "$target_triplet" != "$host_triplet" ]]; then
	build_tool compile "$goroot/pkg/tool/$target_triplet/compile$target_exe" "$target_os" "$target_arch"
	build_tool go "$dist/.tmp/driver$target_exe" "$target_os" "$target_arch"
fi
chmod +x "$goroot/pkg/tool/$host_triplet/compile$host_exe" "$goroot/bin/driver$host_exe" \
	"$goroot/pkg/tool/$target_triplet"/*

# Materialize (after building compile/driver with the stock tree:
# the bootstrap compiler cannot read .gk-only std packages yet).
# Materialize standard packages migrated to native Gecko syntax: their
# .gk sources from src/<package> replace the stock .go sources, so the
# shipped stdlib is progressively written in Gecko itself.
while IFS= read -r pkg; do
	case "$pkg" in ''|'#'*) continue ;; esac
	# The renamed tree keeps go/* packages under src/gecko/*,
	# debug/gosym under src/debug/gksym, and the internal go*
	# packages under src/internal/gk*.
	src_pkg="$pkg"
	case "$pkg" in
		go/*) src_pkg="gecko/${pkg#go/}" ;;
		debug/gosym) src_pkg="debug/gksym" ;;
		internal/goarch) src_pkg="internal/gkarch" ;;
		internal/goos) src_pkg="internal/gkos" ;;
		internal/godebug) src_pkg="internal/gkdebug" ;;
		internal/godebugs) src_pkg="internal/gkdebugs" ;;
		internal/goroot) src_pkg="internal/gkroot" ;;
		internal/gover) src_pkg="internal/gkver" ;;
		internal/goexperiment) src_pkg="internal/gkexperiment" ;;
		crypto/internal/fips140deps/godebug) src_pkg="crypto/internal/fips140deps/gkdebug" ;;
	esac
	mkdir -p "$goroot/src/$pkg"
	rm -f "$goroot/src/$pkg"/*.go
	copied=0
	for src_file in "$root/src/$src_pkg"/*.gk; do
		case "$src_file" in *_test.gk) continue ;; esac
		cp "$src_file" "$goroot/src/$pkg/"
		copied=$((copied + 1))
	done
	if [[ "$copied" -eq 0 ]]; then
		echo "build-dist: migrated-std.txt lists $pkg but src/$src_pkg has no non-test .gk source" >&2
		exit 1
	fi
done < "$root/src/gecko/compiler/migrated-std.txt"

# CLI and package manager, written in Gecko (.gk) under cmd/. They are
# compiled by the toolchain just built above, directly from .gk: the
# distribution bootstraps its own tools, with no lowering step.
GKBOOTSTRAP="$dist" GK_OUTPUT_DIR="$dist/bin" \
	GKOS="$target_os" GKARCH="$target_arch" GK_OUTPUT_SUFFIX="$target_exe" \
	bash "$root/src/gecko/scripts/build-gecko.sh"

# Swap the bundled tools to the target platform (already built above).
if [[ "$target_triplet" != "$host_triplet" ]]; then
	rm -rf "$goroot/pkg/tool/$host_triplet"
	rm -f "$goroot/bin/driver$host_exe"
	mv "$dist/.tmp/driver$target_exe" "$goroot/bin/driver$target_exe"
fi
chmod +x "$goroot/pkg/tool/$target_triplet"/* "$goroot/bin/driver$target_exe"

# Prune everything a user build does not need. In particular, do not ship a
# `go`/`gofmt` binary: Gecko is the only user-facing toolchain.
# The driver lives in goroot/bin so it derives its root from its own
# position and the distribution stays relocatable; remove only the stock
# user-facing Go binaries beside it.
rm -f "$goroot/bin/go" "$goroot/bin/go.exe" "$goroot/bin/gofmt" "$goroot/bin/gofmt.exe"
rm -rf "$goroot/src/cmd" "$dist/.tmp"
find "$goroot/src" -name '*_test.go' -delete
find "$goroot/src" -name '*_test.gk' -delete
find "$goroot/src" -type d -name testdata -prune -exec rm -rf {} +
# Dead weight with no shipped entry point: the trace viewer only serves
# the removed trace command, the analysis suite and vendored x/tools only
# serve the removed vet command, jsontest only serves encoding/json tests,
# and _-prefixed directories are code generators the toolchain ignores.
rm -rf "$goroot/src/internal/trace/traceviewer" \
	"$goroot/src/internal/analysis" \
	"$goroot/src/vendor/golang.org/x/tools" \
	"$goroot/src/encoding/json/internal/jsontest"
find "$goroot/src" -type d -name '_*' -prune -exec rm -rf {} +
rm -f "$goroot/src"/*.bash "$goroot/src"/*.bat "$goroot/src/run.rc"

# Keep only the tools the driver invokes for builds. cover is gone: the
# CLI exposes no test/cover command and build flags are fixed, so nothing
# shipped can invoke it. buildid/pack were never shipped and builds work
# without them (archives and build IDs are handled in-process).
tool_dir="$goroot/pkg/tool/$target_triplet"
for tool in "$tool_dir"/*; do
	case "$(basename "$tool")" in
		compile|compile.exe|link|link.exe|asm|asm.exe|cgo|cgo.exe) ;;
		*) rm -rf "$tool" ;;
	esac
done

cat > "$dist/README.md" <<'EOF'
# Gecko distribution

Install by unpacking this directory anywhere and putting `bin/` on PATH.
No Go installation is required: `gecko build` compiles `.gk` sources
directly to a native executable with the bundled Gecko toolchain in
`libexec/gecko`, and Go module dependencies are resolved by `gpm` and the
bundled module driver. `bin/gecko-lsp` is the Gecko language server for
editors: it provides semantic-token syntax highlighting for `.gk` files
(it does not type-check; `gecko fmt` and `gecko build` do that). Point
your editor's LSP client at `bin/gecko-lsp` for the `gecko` language.

## Verify the download

Every shipped file is listed in `SHA256SUMS`. From this directory run:

    sha256sum -c SHA256SUMS        # Linux
    shasum -a 256 -c SHA256SUMS    # macOS

All lines must report `OK`. Release archives also carry a `.sha256`
file next to the archive and a build provenance attestation on GitHub;
verify the archive before unpacking with `sha256sum -c <archive>.sha256`.
EOF

# Stamp what this distribution is, for support reports.
printf 'target: %s/%s\nbootstrap: %s\n' "$target_os" "$target_arch" \
	"$(tr -d '[:space:]' < "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION")" \
	> "$dist/VERSION"

# Checksum manifest over every shipped file (itself excluded), in a stable
# order so identical trees produce identical manifests.
if command -v sha256sum >/dev/null; then sha256_cmd=(sha256sum);
else sha256_cmd=(shasum -a 256); fi
(
	cd "$dist"
	find . -type f ! -name SHA256SUMS -print0 | LC_ALL=C sort -z \
		| xargs -0 "${sha256_cmd[@]}" > SHA256SUMS
)

echo "gecko: distribution built in $dist ($target_os/$target_arch)"
du -sh "$dist"
