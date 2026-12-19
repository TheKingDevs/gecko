#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Compile a Gecko source file or project directly to a binary with no
# intermediate Go source text. The installed Go toolchain is copied once, its
# syntax frontend and package loader are patched, and go build discovers real
# .gk files natively. No virtual .go paths or overlays are used.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd)"
overlay_script="$root/src/gecko/compiler/scripts/apply-overlay.sh"
overlay_dir="$root/src/gecko/compiler/overlay"
# The patched toolchain in this cache is executed on every build, so the
# default cache must be private to the user. A predictable path in a shared
# /tmp lets another local user pre-plant compiler binaries (cache poisoning).
cache="${GECKO_DIRECT_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/gecko/direct}"

usage="usage: $0 [-build-only] [-o BINARY] [-module PATH] [-os OS] [-arch ARCH] PATH [EXPECTED.out]"
output=""
build_only=""
module_path=""
target_os=""
target_arch=""
while [[ $# -gt 0 ]]; do
	case "$1" in
		-o)
			[[ $# -ge 2 ]] || { printf '%s\n' "$usage" >&2; exit 2; }
			output="$2"
			shift 2
			;;
		-module)
			[[ $# -ge 2 ]] || { printf '%s\n' "$usage" >&2; exit 2; }
			module_path="$2"
			shift 2
			;;
		-os)
			[[ $# -ge 2 ]] || { printf '%s\n' "$usage" >&2; exit 2; }
			target_os="$2"
			shift 2
			;;
		-arch)
			[[ $# -ge 2 ]] || { printf '%s\n' "$usage" >&2; exit 2; }
			target_arch="$2"
			shift 2
			;;
		-build-only|--build-only)
			build_only=1
			shift
			;;
		--)
			shift
			break
			;;
		*)
			break
			;;
	esac
done

if [[ $# -lt 1 || $# -gt 2 ]]; then
	printf '%s\n' "$usage" >&2
	exit 2
fi

target="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
expected="${2:-}"
project=""
src=""
if [[ -d "$target" ]]; then
	project="$target"
	[[ -f "$project/gecko.json" ]] || { echo "missing gecko.json: $project" >&2; exit 2; }
	if [[ -z "$module_path" ]]; then
		module_path="$(python3 - "$project/gecko.json" <<'PY'
import json
import sys

config = json.load(open(sys.argv[1], encoding="utf-8"))
name = config.get("name") or "gecko-app"
source = config.get("source")
root = source.get("root", "") if isinstance(source, dict) else ""
import re
if not re.fullmatch(r"[A-Za-z0-9._~-]+", name):
    raise SystemExit(f"invalid project name in gecko.json: {name!r}")
print(name if root else "gecko.local/" + name)
PY
)"
	fi
else
	src="$target"
	[[ -f "$src" ]] || { echo "missing source: $src" >&2; exit 2; }
fi
[[ -n "$module_path" ]] || module_path="geckodirect"

# The bridge titles fields of exported declarations through the package name
# map. The direct compiler needs the same list so cross-package literals and
# selectors use Go's exported spelling, plus the package's top-level names
# (bare for-loop variables reuse package variables from other files) and
# variable names (a const initialized from one is an immutable binding).
# This is a textual approximation of the frontend name map for the direct
# gate; the real driver computes the exact sets.
package_context() {
	python3 - "$1" <<'PY'
import pathlib
import re
import sys

target = pathlib.Path(sys.argv[1])
if target.is_file():
    files = [target]
else:
    files = [
        path for path in target.rglob("*.gk")
        if path.is_file() and ".gecko" not in path.parts and ".deps" not in path.parts
    ]
text = "\n".join(
    path.read_text(encoding="utf-8", errors="replace") for path in files
)
keywords = {"func", "var", "const", "type", "interface", "class"}
exported = set()
for match in re.finditer(r"(?m)^\s*export\s*\{([^}]*)\}", text):
    exported.update(re.findall(r"[A-Za-z_]\w*", match.group(1)))
for match in re.finditer(
    r"(?m)^\s*export\s+(?:func|var|const|type|interface|class)\s+([A-Za-z_]\w*)", text
):
    exported.add(match.group(1))
for match in re.finditer(r"(?m)^\s*export\s+([A-Za-z_]\w*)", text):
    if match.group(1) not in keywords:
        exported.add(match.group(1))
fields = set(exported)
for match in re.finditer(r"\binterface\s+([A-Za-z_]\w*)\s*\{([^}]*)\}", text):
    if match.group(1) in exported:
        fields.update(re.findall(r"([A-Za-z_]\w*)\s*:", match.group(2)))
globals_ = set()
vars_ = set()
for match in re.finditer(
    r"(?m)^(?:export\s+)?(func|var|const|type|interface|class)\s+([A-Za-z_]\w*)", text
):
    globals_.add(match.group(2))
    if match.group(1) == "var":
        vars_.add(match.group(2))
for match in re.finditer(r"(?ms)^(?:export\s+)?(var|const|type)\s*\((.*?)\)", text):
    for entry in re.finditer(r"(?m)^\s*([A-Za-z_]\w*)", match.group(2)):
        globals_.add(entry.group(1))
        if match.group(1) == "var":
            vars_.add(entry.group(1))
print(",".join(sorted(fields)))
print(",".join(sorted(globals_)))
print(",".join(sorted(vars_)))
PY
}

mapfile -t package_context_lines < <(package_context "${project:-$src}")
export GECKO_EXPORTED_FIELDS="${package_context_lines[0]:-}"
export GECKO_PACKAGE_GLOBALS="${package_context_lines[1]:-}"
export GECKO_PACKAGE_VARS="${package_context_lines[2]:-}"

base_goroot="${BASE_GOROOT:-$(go env GOROOT)}"
host_os="$(go env GOHOSTOS)"
host_arch="$(go env GOHOSTARCH)"
host_triplet="${host_os}_${host_arch}"
# Only the compiler overlay changes the patched toolchain. Keeping this
# script out of the key avoids rebuilding GOROOT for driver-only fixes.
go_version="$(go env GOVERSION)"
GECKO_GO_DIRECTIVE="$(printf '%s' "$go_version" | sed -E 's/^go([0-9]+\.[0-9]+).*/\1/')"
export GECKO_GO_DIRECTIVE
# The key covers the patches AND the base toolchain: reusing a patched copy
# of a different Go version/architecture than the installed one is a silent
# downgrade.
overlay_hash="$(cd "$overlay_dir" && find . -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -c1-16)"
# The native input helpers import gecko/input, which the patched
# toolchain carries as a standard package; its source is part of
# the toolchain identity too.
input_hash="$(cd "$root/src/gecko/input" && find . -type f -name '*.gk' -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -c1-16)"
cache_key="$(printf '%s|%s|%s|%s|%s' "$overlay_hash" "$input_hash" "$go_version" "$host_triplet" "$base_goroot" | sha256sum | cut -c1-16)"
build="$cache/$cache_key"
patched_compile="$build/goroot/pkg/tool/$host_triplet/compile"

# Create the cache private and refuse a pre-planted symlink or a directory
# owned by someone else: everything under it gets executed.
if [[ -L "$cache" ]]; then
	echo "gecko: refusing symlinked direct cache: $cache" >&2
	exit 2
fi
mkdir -p "$cache"
chmod 700 "$cache" 2>/dev/null || true
if [[ "$(stat -c %u "$cache" 2>/dev/null || stat -f %u "$cache")" != "$(id -u)" ]]; then
	echo "gecko: direct cache is not owned by the current user: $cache" >&2
	exit 2
fi

# Serialize toolchain construction; concurrent builds must not rm -rf the
# copy another process is patching.
exec 8>"$cache/.toolchain.lock"
flock 8

if [[ ! -f "$build/.complete" || ! -x "$build/compile" || ! -x "$build/go" || ! -x "$patched_compile" ]]; then
	echo "building patched compiler (cache key $cache_key)..."
	# Each patched GOROOT copy is ~300 MB. Keep only the current build so
	# repeated patch iterations cannot exhaust a small tmpfs. Only remove
	# directories that look like our own toolchain builds (hex key +
	# patch-stamp); never work/ or anything else that happens to be here.
	if [[ -d "$cache" ]]; then
		for old in "$cache"/*/; do
			[[ -d "$old" ]] || continue
			old_name="$(basename "$old")"
			if [[ "$old_name" != "$cache_key" && "$old_name" =~ ^[0-9a-f]{12,16}$ && -f "$old/patch-stamp" ]]; then
				chmod -R u+w "$old" 2>/dev/null || true
				rm -rf "$old"
			fi
		done
	fi
	rm -rf "$build"
	mkdir -p "$build"
	cp -a "$base_goroot" "$build/goroot"
	chmod -R u+w "$build/goroot"
	stamp="$(bash "$overlay_script" "$build/goroot")"
	mkdir -p "$build/goroot/src/gecko/input"
	cp "$root"/src/gecko/input/*.gk "$build/goroot/src/gecko/input/"
	printf '%s\n' "$stamp" > "$build/patch-stamp"
	# The patched toolchain must always be built for the host. Otherwise a
	# cross-target GOOS/GOARCH inherited from the caller would poison the cached
	# compile/go binaries and break later host builds.
	(
		cd "$build/goroot/src/cmd/compile"
		env GOROOT="$build/goroot" GO111MODULE=off GOOS="$host_os" GOARCH="$host_arch" \
			GOFLAGS= GOWORK= GOTOOLCHAIN=local \
			go build -o "$build/compile" .
	)
	# The stock cmd/go binary has the unpatched go/parser compiled in, so it
	# cannot discover ES-style imports or the injected fmt import. Rebuild it
	# from the patched source and use that binary for all builds.
	(
		cd "$build/goroot/src/cmd/go"
		env GOROOT="$build/goroot" GO111MODULE=off GOOS="$host_os" GOARCH="$host_arch" \
			GOFLAGS= GOWORK= GOTOOLCHAIN=local \
			go build -o "$build/go" .
	)
	# Replacing the GOROOT tool directly avoids a toolexec shell hop on every
	# compile invocation. The rest of this GOROOT is an isolated copy.
	cp "$build/compile" "$patched_compile"
	chmod +x "$patched_compile"
	# Written last: the stock compile copied from GOROOT is also executable,
	# so existence alone does not prove the patched one was installed.
	touch "$build/.complete"
fi
flock -u 8
exec 8>&-

# A stable work directory lets cmd/go reuse its build cache across invocations.
# The directory name includes every source digest, so edits cannot reuse stale
# artifacts. flock keeps concurrent builds of the same source from racing.
if [[ -n "$project" ]]; then
	src_hash="$( {
		sha256sum "$project/gecko.json"
		cd "$project"
		find . -type f -name '*.gk' -not -path './.gecko/*' -print0 | sort -z | xargs -0 sha256sum
	} | sha256sum | cut -c1-16)"
else
	src_hash="$(sha256sum "$src" | cut -c1-16)"
fi
flag_hash="$(printf '%s|%s|%s' "$module_path" "$target_os" "$target_arch" | sha256sum | cut -c1-16)"
work="$cache/work/$cache_key-$src_hash-$flag_hash"
mkdir -p "$work"
exec 9>"$work.lock"
flock 9

if [[ -n "$project" ]]; then
	proj="$work/project"
	rm -rf "$proj"
	mkdir -p "$proj"
	python3 - "$project" "$proj" "$module_path" <<'PY'
import json
import os
import pathlib
import re
import shutil
import sys

project, work = map(pathlib.Path, sys.argv[1:3])
module_path = sys.argv[3]
config = json.loads((project / "gecko.json").read_text())
project = project.resolve()

MODULE_RE = re.compile(r"^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$")

def fail(msg):
    raise SystemExit(f"gecko: {msg}")

def inside(base, rel, what):
    """Resolve rel under base, rejecting absolute paths and escapes.

    The manifest is project-controlled input: source.root, main, dependency
    targets and aliases must never read or write outside the project (or,
    for destinations, outside the work directory)."""
    if not isinstance(rel, str) or rel == "" or "\\" in rel:
        fail(f"invalid {what}: {rel!r}")
    candidate = (base / rel).resolve()
    if candidate != base.resolve() and base.resolve() not in candidate.parents:
        fail(f"{what} escapes the project: {rel!r}")
    return candidate

if not MODULE_RE.fullmatch(module_path) or ".." in module_path.split("/"):
    fail(f"invalid module path: {module_path!r}")

source_rel = ""
source_cfg = config.get("source")
if isinstance(source_cfg, dict) and isinstance(source_cfg.get("root"), str):
    source_rel = source_cfg["root"]
source_root = inside(project, source_rel, "source.root") if source_rel else project

main_rel = config.get("main", "")
if isinstance(main_rel, str) and main_rel:
    main_path = inside(project, main_rel, "main")
else:
    main_path = source_root / "main.gk"
try:
    main_from_root = main_path.relative_to(source_root)
except ValueError:
    fail(f"main is outside source.root: {main_rel!r}")
build_rel = str(main_from_root.parent)
(work / ".gecko-build-dir").write_text(build_rel)
(work / ".gecko-module-path").write_text(module_path)
(work / ".gecko-short-local").write_text("1" if source_rel else "0")

def gk_sources(root):
    found = []
    for path in sorted(root.rglob("*.gk")):
        if ".gecko" in path.parts or ".deps" in path.parts:
            continue
        # Never follow a symlinked source out of the project.
        if path.is_symlink() or not path.is_file():
            continue
        if root.resolve() not in path.resolve().parents:
            continue
        found.append(path.relative_to(root))
    return found

sources = gk_sources(source_root)
for rel in sources:
    dst = work / rel
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(source_root / rel, dst)

main_count = sum(
    "func main(" in (source_root / rel).read_text(encoding="utf-8", errors="replace")
    for rel in sources
)
if main_count > 1:
    raise SystemExit(f"found {main_count} main packages")

deps = config.get("dependencies", {})
if not isinstance(deps, dict):
    deps = {}
go_directive = os.environ.get("GECKO_GO_DIRECTIVE", "1.26")
gomod = [f"module {module_path}", "", f"go {go_directive}", ""]
for name, target in sorted(deps.items()):
    if not isinstance(target, str) or not target.startswith("./"):
        continue
    if not MODULE_RE.fullmatch(name) or ".." in name.split("/"):
        fail(f"invalid dependency name: {name!r}")
    dep_rel = target[2:]
    dep_src = inside(project, dep_rel, f"dependency {name} target")
    dep_dst = inside(work, dep_rel, f"dependency {name} destination")
    gomod += [f"require {name} v0.0.0", "", f"replace {name} => {target}", ""]
    dep_dst.mkdir(parents=True, exist_ok=True)
    if dep_src.is_dir():
        for rel in gk_sources(dep_src):
            dst = dep_dst / rel
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(dep_src / rel, dst)
    (dep_dst / "go.mod").write_text(f"module {name}\n\ngo {go_directive}\n")
(work / "go.mod").write_text("\n".join(gomod))

aliases = {}
for key, targets in (config.get("alias") or {}).items():
    if not isinstance(targets, list) or "/" in key or "\\" in key or key in ("", ".", ".."):
        continue
    for target in targets:
        if not isinstance(target, str):
            continue
        rel = target
        if rel == "$root":
            rel = "."
        elif rel.startswith("$root/"):
            rel = rel[len("$root/"):]
        if rel == ".":
            aliases[key] = module_path
            break
        # Alias targets are relative to the source root in the work tree;
        # reject anything that would escape it.
        try:
            candidate = inside(work, rel, f"alias {key} target")
        except SystemExit:
            continue
        if candidate.is_dir():
            aliases[key] = module_path + "/" + candidate.relative_to(work.resolve()).as_posix()
            break
(work / ".gecko-aliases.json").write_text(json.dumps(aliases, sort_keys=True))
PY
	build_rel="$(cat "$proj/.gecko-build-dir")"
	if [[ -n "$build_rel" ]]; then
		build_dir="$proj/$build_rel"
	else
		build_dir="$proj"
	fi
	export GECKO_MODULE_PATH="$(cat "$proj/.gecko-module-path")"
	export GECKO_IMPORT_ALIASES="$(cat "$proj/.gecko-aliases.json")"
	export GECKO_IMPORT_BASE="$proj"
	if [[ "$(cat "$proj/.gecko-short-local")" == "1" ]]; then
		export GECKO_SHORT_LOCAL=1
	else
		unset GECKO_SHORT_LOCAL || true
	fi
	(
		cd "$build_dir"
		env GOROOT="$build/goroot" GOOS="${target_os:-$host_os}" \
			GOARCH="${target_arch:-$host_arch}" \
			"$build/go" build -o "$work/app" .
	)
else
	printf '%s\n' "module $module_path" "" "go ${GECKO_GO_DIRECTIVE:-1.26}" > "$work/go.mod"
	cp "$src" "$work/main.gk"
	export GECKO_MODULE_PATH="$module_path"
	export GECKO_IMPORT_ALIASES='{}'
	export GECKO_IMPORT_BASE="$work"
	unset GECKO_SHORT_LOCAL || true
	(
		cd "$work"
		env GOROOT="$build/goroot" GOOS="${target_os:-$host_os}" \
			GOARCH="${target_arch:-$host_arch}" \
			"$build/go" build -o app .
	)
fi

if [[ -n "$output" ]]; then
	cp -- "$work/app" "$output"
	chmod +x "$output"
fi

if [[ -z "$build_only" ]]; then
	actual="$("$work/app")"
	printf '%s\n' "$actual"
	if [[ -n "$expected" ]]; then
		diff -u -- "$expected" <(printf '%s\n' "$actual")
	fi
fi
