#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.
#
# Build the Gecko CLI, gpm and gecko-lsp with Gecko itself. Their sources
# live in src/cmd/... and tools/gecko-lsp and are written in Gecko (.gk);
# the bootstrap toolchain's
# bundled driver compiles them directly to native executables. No Go
# source is generated and no Go installation is used in this step.
#
# Bootstrap resolution, in order:
#   1. GKBOOTSTRAP: a Gecko distribution directory, a toolchain root
#      (libexec/gecko), or the driver binary itself. Point it at a previous
#      Gecko release to build from a clean checkout.
#   2. dist/gecko in this checkout, when already built.
#   3. Otherwise build-dist.sh runs first: it builds the bundled
#      toolchain from the pinned reference tree (the one step that
#      still needs the reference compiler) and then calls back here
#      with GKBOOTSTRAP set to the fresh distribution.
# End users receive the self-contained distribution (see build-dist.sh)
# and need neither a bootstrap nor Go.

set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
# mktemp -d creates a private (0700) directory with an unpredictable name;
# a predictable $$-based path in a shared /tmp can be pre-planted with
# symlinks that the copies below would follow.
work_dir="$(mktemp -d "${TMPDIR:-/tmp}/gecko-bootstrap-XXXXXXXX")"
trap 'rm -rf "$work_dir"' EXIT
output_dir="${GK_OUTPUT_DIR:-$project_root/bin}"
# A relative output directory names a place beside the caller, not
# beside the staging tree the compile runs in: absolutize it (and the
# bootstrap below) before the cd, or the tools land in the staging
# directory and vanish with it. Paths may hold spaces throughout.
mkdir -p "$output_dir"
output_dir="$(cd "$output_dir" && pwd)"
output_suffix="${GK_OUTPUT_SUFFIX:-}"
case "$output_suffix" in
  *[!A-Za-z0-9._-]*)
    echo "gecko: invalid GK_OUTPUT_SUFFIX: $output_suffix" >&2
    exit 2
    ;;
esac

# resolve_driver sets driver/toolchain_root for a bootstrap candidate:
# a distribution directory, a toolchain root, or a driver binary. The
# pre-flattening libexec/gecko/goroot layout is still accepted so a
# previous release can bootstrap this one. Results travel in variables,
# never in a space-separated line a path with spaces would corrupt.
driver=""
toolchain_root=""
resolve_driver() {
  local candidate="$1"
  if [[ -x "$candidate/libexec/gecko/bin/driver" ]]; then
    driver="$candidate/libexec/gecko/bin/driver"
    toolchain_root="$candidate/libexec/gecko"
  elif [[ -x "$candidate/libexec/gecko/goroot/bin/driver" ]]; then
    driver="$candidate/libexec/gecko/goroot/bin/driver"
    toolchain_root="$candidate/libexec/gecko/goroot"
  elif [[ -x "$candidate/bin/driver" ]]; then
    driver="$candidate/bin/driver"
    toolchain_root="$candidate"
  elif [[ -x "$candidate" && "$(basename "$candidate")" == "driver" ]]; then
    driver="$candidate"
    toolchain_root="$(cd "$(dirname "$candidate")/.." && pwd)"
  else
    return 1
  fi
}

# absolutize_path prints the absolute form of an existing file or
# directory, resolved beside the caller.
absolutize_path() {
  if [[ -d "$1" ]]; then
    (cd "$1" && pwd)
  else
    echo "$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
  fi
}

bootstrap="${GKBOOTSTRAP:-}"
if [[ -z "$bootstrap" && ( -x "$project_root/dist/gecko/libexec/gecko/bin/driver" || -x "$project_root/dist/gecko/libexec/gecko/goroot/bin/driver" ) ]]; then
  bootstrap="$project_root/dist/gecko"
fi
if [[ -z "$bootstrap" ]]; then
  if [[ -n "${GK_BOOTSTRAP_BUILDING_DIST:-}" ]]; then
    echo "gecko: no bootstrap toolchain available and distribution build is already running" >&2
    exit 1
  fi
  if [[ -d "$project_root/dist/gecko" ]]; then
    echo "gecko: dist/gecko is incomplete (no bundled driver; left by a failed build) and is ignored" >&2
  fi
  echo "gecko: no bootstrap Gecko found; building the distribution toolchain first" >&2
  GK_BOOTSTRAP_BUILDING_DIST=1 bash "$project_root/src/gecko/scripts/build-dist.sh" >&2
  bootstrap="$project_root/dist/gecko"
fi
if [[ -e "$bootstrap" ]]; then
  bootstrap="$(absolutize_path "$bootstrap")"
fi
if ! resolve_driver "$bootstrap"; then
  echo "gecko: GKBOOTSTRAP=$bootstrap is not a Gecko distribution, toolchain root or driver binary" >&2
  exit 1
fi

mkdir -p "$work_dir/cmd/gecko/internal" "$work_dir/cmd/internal"
cp -R "$project_root/src/cmd/gecko/gkmain" "$work_dir/cmd/gecko/gkmain"
cp -R "$project_root/src/cmd/internal/gkhelp" "$work_dir/cmd/internal/gkhelp"
cp -R "$project_root/src/cmd/internal/gkmanifest" "$work_dir/cmd/internal/gkmanifest"
cp -R "$project_root/src/cmd/internal/gksandbox" "$work_dir/cmd/internal/gksandbox"
cp -R "$project_root/src/cmd/internal/gkembed" "$work_dir/cmd/internal/gkembed"
for pkg in gkcli gkfrontend gktoolchain sourcefs; do
	cp -R "$project_root/src/cmd/gecko/internal/$pkg" "$work_dir/cmd/gecko/internal/$pkg"
done
cp -R "$project_root/src/cmd/gpm" "$work_dir/cmd/gpm"
# Stage the vendored x/mod transparency-log client gpm verifies
# checksum-database answers with (both pinned signatures, Merkle
# inclusion and tree consistency, as cmd/go does). The single source
# stays src/cmd/vendor; only the import prefix is rewritten to the
# bootstrap module. Server/test files are not staged.
xmod_src="$project_root/src/cmd/vendor/golang.org/x/mod"
xmod_dst="$work_dir/cmd/gpm/internal/xmod"
mkdir -p "$xmod_dst/module" "$xmod_dst/semver" "$xmod_dst/internal/lazyregexp" "$xmod_dst/sumdb/note" "$xmod_dst/sumdb/tlog"
cp "$xmod_src"/module/*.gk "$xmod_dst/module/"
cp "$xmod_src"/semver/*.gk "$xmod_dst/semver/"
cp "$xmod_src"/internal/lazyregexp/*.gk "$xmod_dst/internal/lazyregexp/"
cp "$xmod_src/sumdb/client.gk" "$xmod_src/sumdb/cache.gk" "$xmod_dst/sumdb/"
cp "$xmod_src"/sumdb/note/*.gk "$xmod_dst/sumdb/note/"
cp "$xmod_src"/sumdb/tlog/*.gk "$xmod_dst/sumdb/tlog/"
find "$xmod_dst" -name '*.gk' -exec sed -i 's#golang.org/x/mod#gecko/cmd/gpm/internal/xmod#g' {} +
mkdir -p "$work_dir/cmd/gecko-lsp"
cp "$project_root/tools/gecko-lsp/main.gk" "$work_dir/cmd/gecko-lsp/main.gk"

# Bootstrap module prefix is gecko/; package directories mirror src/cmd/.
# The go directive tracks the pinned reference version, like the
# distribution VERSION stamp.
go_version="$(sed -E 's/^go([0-9]+\.[0-9]+).*/go \1/' "$project_root/src/gecko/compiler/BOOTSTRAP_GO_VERSION")"
printf 'module gecko\n\n%s\n' "$go_version" > "$work_dir/go.mod"

# Compile the .gk sources directly with the bootstrap driver. GKOS/GKARCH
# cross-compile the final tools; the driver itself runs on the host.
final_env=(
  GOROOT="$toolchain_root"
  GOTOOLCHAIN=local
  GOENV=off
  GOWORK=off
  CGO_ENABLED=0
  GOCACHE="${GOCACHE:-$HOME/.cache/gecko/bootstrap-build}"
  GOPATH="${GOPATH:-$HOME/.cache/gecko/bootstrap-modules}"
)
if [[ -n "${GKOS:-}" ]]; then
	final_env+=(GOOS="$GKOS")
fi
if [[ -n "${GKARCH:-}" ]]; then
	final_env+=(GOARCH="$GKARCH")
fi
cd "$work_dir"
env "${final_env[@]}" "$driver" build -trimpath -ldflags='-s -w' -o "$output_dir/gecko$output_suffix" ./cmd/gecko/gkmain
env "${final_env[@]}" "$driver" build -trimpath -ldflags='-s -w' -o "$output_dir/gpm$output_suffix" ./cmd/gpm
env "${final_env[@]}" "$driver" build -trimpath -ldflags='-s -w' -o "$output_dir/gecko-lsp$output_suffix" ./cmd/gecko-lsp

echo "gecko: built $output_dir/gecko$output_suffix"
echo "gpm: built $output_dir/gpm$output_suffix"
echo "gecko-lsp: built $output_dir/gecko-lsp$output_suffix"
