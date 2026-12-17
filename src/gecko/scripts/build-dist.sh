#!/usr/bin/env bash
# Build the self-contained Gecko distribution in dist/gecko.
#
# This is an internal bootstrap/packaging step: it may use the Go toolchain
# available to the release builder. The produced distribution is
# what end users install, and it needs neither: bin/gecko drives the bundled
# compiler driver in libexec/gecko, which compiles .gk sources directly to
# native executables and resolves Go module dependencies (.go packages)
# through the standard module proxy/cache.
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
# Prune before building so packaging never needs a second full tree.
rm -rf "$goroot/doc" "$goroot/misc" "$goroot/test" "$goroot/api"
bash "$root/src/gecko/compiler/scripts/apply-overlay.sh" "$goroot" >/dev/null
# Devel reference trees have no VERSION file; stamp the pinned version so
# `gecko env` reports the real toolchain version.
if [[ ! -f "$goroot/VERSION" ]]; then
	# Must stay a parseable go version: it feeds the generated go.mod
	# directive. The exact devel pin lives in BOOTSTRAP_GO_VERSION.
	sed -E 's/^(go[0-9]+\.[0-9]+).*/\1/' "$root/src/gecko/compiler/BOOTSTRAP_GO_VERSION" > "$goroot/VERSION"
fi


# Rebuild the patched compiler frontend and module driver for the host.
(
	cd "$goroot/src/cmd/compile"
	env GOROOT="$goroot" GO111MODULE=off GOOS="$host_os" GOARCH="$host_arch" \
		GOFLAGS= GOWORK= GOTOOLCHAIN=local GOENV=off \
		go build -trimpath -o "$libexec/compile" .
)
(
	cd "$goroot/src/cmd/go"
	env GOROOT="$goroot" GO111MODULE=off GOOS="$host_os" GOARCH="$host_arch" \
		GOFLAGS= GOWORK= GOTOOLCHAIN=local GOENV=off \
		go build -trimpath -o "$goroot/bin/driver" .
)
mkdir -p "$goroot/pkg/tool/$host_triplet"
cp "$libexec/compile" "$goroot/pkg/tool/$host_triplet/compile"
chmod +x "$goroot/pkg/tool/$host_triplet/compile" "$goroot/bin/driver"
rm -f "$libexec/compile"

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
	for src_file in "$root/src/$src_pkg"/*.gk; do
		case "$src_file" in *_test.gk) continue ;; esac
		cp "$src_file" "$goroot/src/$pkg/"
	done
done < "$root/src/gecko/compiler/migrated-std.txt"

# CLI and package manager, written in Gecko (.gk) under cmd/. They are
# compiled by the toolchain just built above, directly from .gk: the
# distribution bootstraps its own tools, with no lowering step.
GKBOOTSTRAP="$dist" GK_OUTPUT_DIR="$dist/bin" bash "$root/src/gecko/scripts/build-gecko.sh"

# Prune everything a user build does not need. In particular, do not ship a
# `go`/`gofmt` binary: Gecko is the only user-facing toolchain.
# The driver lives in goroot/bin so it derives its root from its own
# position and the distribution stays relocatable; remove only the stock
# user-facing Go binaries beside it.
rm -f "$goroot/bin/go" "$goroot/bin/gofmt"
rm -rf "$goroot/src/cmd" "$dist/.tmp"
find "$goroot/src" -name '*_test.go' -delete
find "$goroot/src" -type d -name testdata -prune -exec rm -rf {} +

# Keep only the tools the driver invokes for builds.
tool_dir="$goroot/pkg/tool/$host_triplet"
for tool in "$tool_dir"/*; do
	case "$(basename "$tool")" in
		compile|link|asm|cgo|cover|buildid|pack) ;;
		*) rm -rf "$tool" ;;
	esac
done

cat > "$dist/README.md" <<'EOF'
# Gecko distribution

Install by unpacking this directory anywhere and putting `bin/` on PATH.
No Go installation is required: `gecko build` compiles `.gk` sources
directly to a native executable with the bundled Gecko toolchain in
`libexec/gecko`, and Go module dependencies are resolved by `gpm` and the
bundled module driver.
EOF

echo "gecko: distribution built in $dist"
du -sh "$dist"
