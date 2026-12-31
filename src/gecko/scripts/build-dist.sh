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
dist_final="${GECKO_DIST_DIR:-$root/dist/gecko}"

# Preflight, before touching anything: the overlay only applies to the
# pinned reference tree, so a stable Go on PATH can never build the
# distribution. Say that first, with the exact way out, instead of
# copying a whole tree and failing inside apply-overlay.sh — and never
# delete a previous distribution to find out.
pinned="$(tr -d '[:space:]' < "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION")"
if ! command -v go >/dev/null; then
	cat >&2 <<EOF
gecko: no Go on PATH, and building the distribution from a clean
checkout needs the pinned reference tree ($pinned) once.
End users never need this: a Gecko distribution runs without Go.
To build from this checkout, either:
  1. make bootstrap
     export PATH="\$PWD/.bootstrap/go-tip/bin:\$PATH"
     make install      # builds the distribution and installs it into \$PREFIX (Termux) or ~/.local
     (needs a stable Go, git and network, once)
  2. GKBOOTSTRAP=/path/to/previous/gecko-distribution make build
EOF
	exit 2
fi
actual_go="$(go version | awk '{print $3}')"
if [[ "$actual_go" != "$pinned" ]]; then
	cat >&2 <<EOF
gecko: this checkout builds its toolchain from the pinned reference
tree $pinned, but the Go on PATH is $actual_go. A stable Go cannot
build the distribution; it is only the bootstrap for the pinned tree.
End users never need this: a Gecko distribution runs without Go.
To build from this checkout, either:
  1. make bootstrap
     export PATH="\$PWD/.bootstrap/go-tip/bin:\$PATH"
     make install      # builds the distribution and installs it into \$PREFIX (Termux) or ~/.local
     (uses your $actual_go plus git and network, once)
  2. GKBOOTSTRAP=/path/to/previous/gecko-distribution make build
EOF
	exit 2
fi

# Build into a staging sibling and swap only on success: a failed build
# must not destroy a working distribution or leave a half-copied tree
# with an empty bin/ behind.
case "$dist_final" in
	/|"$HOME"|"$root")
		echo "gecko: refusing GECKO_DIST_DIR=$dist_final" >&2
		exit 2
		;;
esac
mkdir -p "$(dirname "$dist_final")"
dist="$(dirname "$dist_final")/.gecko-dist-staging.$$"
trap 'rm -rf "$dist"' EXIT
libexec="$dist/libexec/gecko"
toolchain="$libexec"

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
mkdir -p "$dist/bin" "$(dirname "$libexec")" "$dist/.tmp"
# Packaging copies a whole toolchain root; keep build temporaries beside the
# distribution instead of assuming a large shared /tmp.
export TMPDIR="$dist/.tmp"

# Bundled compiler root: stdlib/runtime sources plus pkg/tool. This is the
# Gecko toolchain's own root; it is not a Go installation for the user and
# no `go` binary is shipped.
cp -a --no-preserve=ownership "$base_goroot" "$toolchain"
chmod -R u+w "$toolchain"
# Prune before building so packaging never needs a second full tree. The
# reference tree is a git checkout: its .git alone was 41 MB of the old
# 217 MB distribution, and none of the repository metadata, docs or test
# harness files are reachable from the shipped CLI. LICENSE and PATENTS
# stay for attribution; go.env stays because the driver reads its defaults.
rm -rf "$toolchain/.git" "$toolchain/.github" "$toolchain/doc" "$toolchain/misc" \
	"$toolchain/test" "$toolchain/api" "$toolchain/lib/hg" \
	"$toolchain/.gitattributes" "$toolchain/.gitignore" "$toolchain/CONTRIBUTING.md" \
	"$toolchain/README.md" "$toolchain/SECURITY.md" "$toolchain/codereview.cfg" \
	"$toolchain/VERSION.cache"
bash "$root/src/gecko/compiler/scripts/apply-overlay.sh" "$toolchain" >/dev/null
# The repository lib/ is the shipped lib/: the time zone archive the
# time package falls back to under GKROOT and the wasm host scripts
# (Gecko class and GK* variables, not the bootstrap tree's Go names).
# Replace the copied bootstrap copies so the two cannot drift apart;
# lib/fips140 has no repository counterpart and stays as copied.
rm -rf "$toolchain/lib/time" "$toolchain/lib/wasm"
cp -a --no-preserve=ownership "$root/lib/time" "$root/lib/wasm" "$toolchain/lib/"
# Only zoneinfo.zip is read at runtime ($GKROOT/lib/time/zoneinfo.zip);
# the archive's maintainer files stay in the repository, not the dist.
rm -f "$toolchain/lib/time/update.bash" "$toolchain/lib/time/mkzip.gk" \
	"$toolchain/lib/time/README"
# Devel reference trees have no VERSION file; stamp the pinned version so
# `gecko env` reports the real toolchain version.
if [[ ! -f "$toolchain/VERSION" ]]; then
	# Must stay a parseable go version: it feeds the generated go.mod
	# directive. The exact pin lives in BOOTSTRAP_GO_VERSION.
	sed -E 's/^(go[0-9]+\.[0-9]+).*/\1/' "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION" > "$toolchain/VERSION"
fi

# build_tool <cmd-name> <output> <os> <arch> rebuilds one bundled tool
# from the copied tree. -s -w drops the symbol table and DWARF (the Go
# pcln table stays, so runtime tracebacks keep working) and shrinks every
# shipped binary by roughly a third.
build_tool() {
	local name="$1" output="$2" os="$3" arch="$4"
	(
		cd "$toolchain/src/cmd/$name"
		env GOROOT="$toolchain" GO111MODULE=off GOOS="$os" GOARCH="$arch" \
			GOFLAGS= GOWORK= GOTOOLCHAIN=local GOENV=off CGO_ENABLED=0 \
			go build -trimpath -ldflags='-s -w' -o "$output" .
	)
}

# Rebuild every bundled tool now, while the tree is still stock: the
# stock package loader cannot read the .gk-only std packages materialized
# below. The compile tool built here is the stage0 bootstrap frontend;
# the shipped compile tool is rebuilt from the migrated syntax package
# right after. Host compile/driver compile the CLI/gpm even when the
# distribution targets another platform; target tools are built beside
# them (the target driver waits in .tmp when its name would collide with
# the host driver's) and swapped in after the CLI build.
mkdir -p "$toolchain/pkg/tool/$host_triplet" "$toolchain/pkg/tool/$target_triplet"
build_tool compile "$toolchain/pkg/tool/$host_triplet/compile$host_exe" "$host_os" "$host_arch"
build_tool go "$toolchain/bin/driver$host_exe" "$host_os" "$host_arch"
for tool in link asm cgo; do
	build_tool "$tool" "$toolchain/pkg/tool/$target_triplet/$tool$target_exe" "$target_os" "$target_arch"
done
if [[ "$target_triplet" != "$host_triplet" ]]; then
	build_tool compile "$toolchain/pkg/tool/$target_triplet/compile$target_exe" "$target_os" "$target_arch"
	build_tool go "$dist/.tmp/driver$target_exe" "$target_os" "$target_arch"
fi
chmod +x "$toolchain/pkg/tool/$host_triplet/compile$host_exe" "$toolchain/bin/driver$host_exe" \
	"$toolchain/pkg/tool/$target_triplet"/*

# Production frontend switch: the compile tool built above is only the
# stage0 bootstrap frontend (stock tree plus the syntax overlay, the
# one frontend the stock reference compiler can build). Use it, through
# the stage0 driver, to build the shipped compile tool from the
# migrated syntax package (src/cmd/compile/internal/syntax/*.gk,
# written in Gecko), then replace both the host and target compile
# tools with the migrated build. This happens before the migrated std
# is materialized below, so the tool links the stock runtime version
# the driver reports and internal/pkgbits is still its stock sources.
# The parity gate (check-migrated-frontend.sh) is what proves the
# migrated frontend accepts and rejects the same programs as stage0.
syntax_dir="$toolchain/src/cmd/compile/internal/syntax"
copied=0
for src_file in "$root"/src/cmd/compile/internal/syntax/*.gk; do
	case "$src_file" in *_test.gk) continue ;; esac
	cp "$src_file" "$syntax_dir/"
	rm -f "$syntax_dir/$(basename "${src_file%.gk}").go"
	copied=$((copied + 1))
done
if [[ "$copied" -eq 0 ]]; then
	echo "build-dist: no migrated syntax sources in src/cmd/compile/internal/syntax" >&2
	exit 1
fi
# The overlay-only lowering files are part of the migrated parser.gk;
# leaving them would duplicate every Gecko declaration.
rm -f "$syntax_dir"/gecko_enum.go "$syntax_dir"/gecko_graph.go \
	"$syntax_dir"/gecko_inherit.go "$syntax_dir"/gecko_lower.go
build_migrated_compile() {
	local output="$1" os="$2" arch="$3"
	(
		cd "$toolchain/src/cmd/compile"
		env GOROOT="$toolchain" GO111MODULE=off GOOS="$os" GOARCH="$arch" \
			GOFLAGS=-pgo=off GOWORK= GOTOOLCHAIN=local GOENV=off CGO_ENABLED=0 \
			"$toolchain/bin/driver$host_exe" build -trimpath -ldflags='-s -w' \
			-o "$output" .
	)
}
build_migrated_compile "$dist/.tmp/compile-migrated-host$host_exe" "$host_os" "$host_arch"
if [[ "$target_triplet" != "$host_triplet" ]]; then
	build_migrated_compile "$dist/.tmp/compile-migrated-target$target_exe" "$target_os" "$target_arch"
	mv "$dist/.tmp/compile-migrated-target$target_exe" \
		"$toolchain/pkg/tool/$target_triplet/compile$target_exe"
fi
mv "$dist/.tmp/compile-migrated-host$host_exe" \
	"$toolchain/pkg/tool/$host_triplet/compile$host_exe"
chmod +x "$toolchain/pkg/tool/$host_triplet/compile$host_exe" \
	"$toolchain/pkg/tool/$target_triplet"/*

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
	mkdir -p "$toolchain/src/$pkg"
	rm -f "$toolchain/src/$pkg"/*.go
	copied=0
	for src_file in "$root/src/$src_pkg"/*.gk; do
		case "$src_file" in *_test.gk) continue ;; esac
		cp "$src_file" "$toolchain/src/$pkg/"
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
	rm -rf "$toolchain/pkg/tool/$host_triplet"
	rm -f "$toolchain/bin/driver$host_exe"
	mv "$dist/.tmp/driver$target_exe" "$toolchain/bin/driver$target_exe"
fi
chmod +x "$toolchain/pkg/tool/$target_triplet"/* "$toolchain/bin/driver$target_exe"

# Prune everything a user build does not need. In particular, do not ship a
# `go`/`gofmt` binary: Gecko is the only user-facing toolchain.
# The driver lives in libexec/gecko/bin so it derives its root from its own
# position and the distribution stays relocatable; remove only the stock
# user-facing Go binaries beside it.
rm -f "$toolchain/bin/go" "$toolchain/bin/go.exe" "$toolchain/bin/gofmt" "$toolchain/bin/gofmt.exe"
rm -rf "$toolchain/src/cmd" "$dist/.tmp"
find "$toolchain/src" -name '*_test.go' -delete
find "$toolchain/src" -name '*_test.gk' -delete
find "$toolchain/src" -type d -name testdata -prune -exec rm -rf {} +
# Dead weight with no shipped entry point: the trace viewer only serves
# the removed trace command, the analysis suite and vendored x/tools only
# serve the removed vet command, jsontest only serves encoding/json tests,
# and _-prefixed directories are code generators the toolchain ignores.
rm -rf "$toolchain/src/internal/trace/traceviewer" \
	"$toolchain/src/internal/analysis" \
	"$toolchain/src/vendor/golang.org/x/tools" \
	"$toolchain/src/encoding/json/internal/jsontest"
find "$toolchain/src" -type d -name '_*' -prune -exec rm -rf {} +
rm -f "$toolchain/src"/*.bash "$toolchain/src"/*.bat "$toolchain/src/run.rc"

# Keep only the tools the driver invokes for builds. cover is gone: the
# CLI exposes no test/cover command and build flags are fixed, so nothing
# shipped can invoke it. buildid/pack were never shipped and builds work
# without them (archives and build IDs are handled in-process).
tool_dir="$toolchain/pkg/tool/$target_triplet"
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
editors: it publishes diagnostics from the same `gecko build -json`
check the CLI runs, plus hover, go-to-definition and semantic-token
highlighting for `.gk` files. Point
your editor's LSP client at `bin/gecko-lsp` for the `gecko` language.

A native distribution also carries a prebuilt standard-library build
cache in `libexec/gecko/build-cache`: the first build seeds your build
cache from it, so it does not spend its time compiling the standard
library before reaching your code. Cross-built distributions do not
carry one and compile the standard library on first use instead.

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

# Prebuilt standard-library cache, native distributions only. A cold
# build otherwise compiles the whole standard library before reaching
# user code; packaging compiles it once here, with the exact tools
# being shipped, and the CLI seeds the user's build cache from
# libexec/gecko/build-cache on first use. Entries are
# content-addressed by action id (tool identity, flags, sources), so
# a seeded entry only hits for the exact compilation that produced
# it. A cross distribution gets no seed: its tools cannot run on the
# packaging host, their identities differ from the host tools that
# would prebuild the cache, and no entry would ever hit on the
# target. The seed id names the shipped tools so a new distribution
# reseeds instead of trusting a previous one's marker.
if [[ "$target_triplet" == "$host_triplet" ]]; then
	seed_cache="$toolchain/build-cache"
	mkdir -p "$seed_cache" "$dist/.prewarm"
	(
		cd "$dist/.prewarm"
		env GOROOT="$toolchain" GOTOOLCHAIN=local GOENV=off GOWORK=off \
			CGO_ENABLED=0 GOFLAGS= GOCACHE="$seed_cache" TMPDIR="$dist/.prewarm" \
			GOPATH="$dist/.prewarm/gopath" GOMODCACHE="$dist/.prewarm/gopath/pkg/mod" \
			"$toolchain/bin/driver$target_exe" build -trimpath std
	)
	rm -rf "$dist/.prewarm"
	# Cache bookkeeping is per-machine state, not seed content: the
	# driver's trim/size accounting starts fresh in the user cache.
	rm -f "$seed_cache/README" "$seed_cache/trim.txt" \
		"$seed_cache/size.txt" "$seed_cache/cache.log"
	cat "$toolchain/bin/driver$target_exe" \
		"$tool_dir/compile$target_exe" "$tool_dir/link$target_exe" \
		"$tool_dir/asm$target_exe" "$tool_dir/cgo$target_exe" \
		| "${sha256_cmd[@]}" | cut -c1-32 > "$seed_cache/.gecko-seed-id"
fi
(
	cd "$dist"
	find . -type f ! -name SHA256SUMS -print0 | LC_ALL=C sort -z \
		| xargs -0 "${sha256_cmd[@]}" > SHA256SUMS
)

# Success: swap the staging tree into place, replacing any previous
# distribution (or partial tree from an older failed build) at once.
rm -rf "$dist_final"
mv "$dist" "$dist_final"
trap - EXIT
echo "gecko: distribution built in $dist_final ($target_os/$target_arch)"
du -sh "$dist_final"
