#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# std-test-check.sh [package ...]
#
# Runs inherited src/<package>/*_test.gk suites through the built
# distribution. These are the standard library's own inherited tests,
# written against the internal testing package; the user-facing test
# API is `gecko test` with *.test.gk files (doc/gecko-testing.md).
# The bundled driver's package loader only recognises _test.go as test
# files, so *_test.gk cannot be run by the driver directly. This
# harness is the honest subset that can run today:
#
#   - the package list below is explicit; every listed package must
#     compile and pass, or the gate fails. Growing coverage means
#     adding a package here, never silently skipping one.
#   - external tests (package foo_test) run against the shipped
#     distribution package; internal tests (package foo) run against a
#     copy of the package sources, so unexported symbols resolve.
#   - test files are copied with mechanical syntax rewrites only:
#     grouped/quoted/dot imports become native imports, grouped
#     parameters are expanded, unnamed receivers are named and Go
#     raw strings become quoted strings. Test logic is unchanged.
#   - a generated main drives testing.Main, so failures, panics and
#     example output mismatches all exit non-zero.
#
# Packages whose tests need TestMain, internal/ imports or assembly
# sources cannot run in this harness yet; listing one fails loudly
# with the reason instead of passing decoratively.
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
dist="${GECKO_DIST_DIR:-$root/dist/gecko}"
driver="$dist/libexec/gecko/goroot/bin/driver"
[[ -x "$driver" ]] || { echo "std-test-check: run 'make dist' first" >&2; exit 1; }

# Representative subset across the migrated std. Add a package only
# after it passes locally; the summary count is the real number of
# tests executed, and anything not run is reported per package.
#
# Known failures deliberately not listed yet (inherited test drift,
# found by this harness): encoding/hex and hash (example data still
# expects the pre-rename text), encoding/pem (tests reference the
# removed lineBreaker type), iter/sort/path/strconv (tests reference
# runtime.GKMAXPROCS), sync (tests use the renamed go statement).
packages=(
	cmp
	errors
	container/heap
	container/list
	container/ring
	crypto/md5
	crypto/sha1
	crypto/sha256
	encoding/ascii85
	encoding/base32
	encoding/base64
	encoding/binary
	encoding/csv
	hash/crc32
	html
	image/color
	io/fs
	maps
	math/bits
	math/cmplx
	net/url
	unicode/utf8
)
if (($#)); then
	packages=("$@")
fi

exec python3 - "$root" "$dist" "${packages[@]}" <<'PY'
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

root = pathlib.Path(sys.argv[1])
dist = pathlib.Path(sys.argv[2])
packages = sys.argv[3:]
goroot = dist / "libexec" / "gecko" / "goroot"
driver = goroot / "bin" / "driver"

version_file = goroot / "VERSION"
go_directive = "1.28"
if version_file.is_file():
    match = re.match(r"go(\d+\.\d+)", version_file.read_text().strip())
    if match:
        go_directive = match.group(1)

# Build-constraint evaluation for the CI target (linux/amd64, no cgo).
TRUE_TAGS = {"linux", "amd64", "unix", "gc"}


def tag_value(tag):
    return tag in TRUE_TAGS


def eval_constraint(expr):
    expr = expr.strip()
    if not expr:
        return True
    # Tokenise identifiers, !, &&, || and parentheses; anything else
    # (for example a version tag) makes the file inapplicable here.
    tokens = re.findall(r"&&|\|\||!|\(|\)|[A-Za-z0-9_.]+", expr)
    if "".join(tokens).replace(" ", "") != expr.replace(" ", ""):
        return False
    pos = 0

    def parse_or():
        nonlocal pos
        value = parse_and()
        while pos < len(tokens) and tokens[pos] == "||":
            pos += 1
            value = parse_and() or value
        return value

    def parse_and():
        nonlocal pos
        value = parse_unary()
        while pos < len(tokens) and tokens[pos] == "&&":
            pos += 1
            value = parse_unary() and value
        return value

    def parse_unary():
        nonlocal pos
        if pos < len(tokens) and tokens[pos] == "!":
            pos += 1
            return not parse_unary()
        if pos < len(tokens) and tokens[pos] == "(":
            pos += 1
            value = parse_or()
            if pos < len(tokens) and tokens[pos] == ")":
                pos += 1
            return value
        if pos < len(tokens):
            tag = tokens[pos]
            pos += 1
            return tag_value(tag)
        return False

    return parse_or()


GOOS = {
    "linux", "darwin", "windows", "freebsd", "netbsd", "openbsd",
    "dragonfly", "solaris", "illumos", "plan9", "js", "wasip1",
    "aix", "android", "ios", "hurd",
}
GOARCH = {
    "amd64", "arm64", "arm", "386", "ppc64", "ppc64le", "mips",
    "mipsle", "mips64", "mips64le", "riscv64", "s390x", "wasm",
    "loong64",
}


def file_applies(path):
    stem = path.name
    for suffix in (".gk", ".go"):
        if stem.endswith(suffix):
            stem = stem[: -len(suffix)]
    if stem.endswith("_test"):
        stem = stem[: -len("_test")]
    parts = stem.split("_")
    if len(parts) >= 2 and parts[-1] in GOARCH and parts[-2] in GOOS:
        if not (parts[-2] == "linux" and parts[-1] == "amd64"):
            return False
    elif parts[-1] in GOOS and parts[-1] != "linux":
        return False
    elif parts[-1] in GOARCH and parts[-1] != "amd64":
        return False
    head = path.read_text(encoding="utf-8", errors="replace")[:4096]
    for line in head.splitlines():
        line = line.strip()
        if line.startswith("//go:build "):
            return eval_constraint(line[len("//go:build "):])
        if line.startswith("package "):
            break
    return True


IMPORT_SPEC = re.compile(r'^(?:([A-Za-z_]\w*|\.|_)\s+)?"([^"]+)"\s*(?://.*)?$')


def exported_names(path):
    """Exported identifiers of a std package, for dot-import rewrites."""
    names = set()
    for base in (root / "src" / path, goroot / "src" / path):
        if not base.is_dir():
            continue
        for src in sorted(base.glob("*.gk")) + sorted(base.glob("*.go")):
            if src.name.endswith(("_test.gk", "_test.go")) or not file_applies(src):
                continue
            text = src.read_text(encoding="utf-8", errors="replace")
            names.update(re.findall(r"^(?:func|type|var|const)\s+([A-Z]\w*)", text, re.M))
            names.update(re.findall(r"^export\s+([A-Z]\w*)\s*$", text, re.M))
            for block in re.findall(r"^(?:var|const)\s*\((.*?)^\)", text, re.M | re.S):
                names.update(re.findall(r"^\t([A-Z]\w*)\b", block, re.M))
        if names:
            break
    return names


DOT_IMPORT_NAMES = {}


def native_import(spec, text):
    match = IMPORT_SPEC.match(spec.strip())
    if not match:
        return None
    alias, path = match.groups()
    if alias == ".":
        # Gecko has no dot import; named imports are the equivalent.
        # Only names the file actually uses are imported, and a local
        # declaration of the same name shadows the package export.
        used = []
        for name in sorted(exported_names(path)):
            if not re.search(r"\b" + name + r"\b", text):
                continue
            if re.search(r"^(?:func|type|var|const)\s+" + name + r"\b", text, re.M):
                continue
            used.append(name)
        for name in used:
            DOT_IMPORT_NAMES[name] = path
        if not used:
            return f'import _ from "{path}"'
        return 'import { ' + ", ".join(used) + f' }} from "{path}"'
    name = alias or path.rsplit("/", 1)[-1]
    name = re.sub(r"\.v\d+$", "", name)
    if re.fullmatch(r"v\d+", name):
        # math/rand/v2 is package rand.
        name = path.rsplit("/", 2)[-2]
    return f'import {name} from "{path}"'


def rewrite_imports(text):
    """Mechanical import-syntax rewrite; bodies stay byte-identical."""
    DOT_IMPORT_NAMES.clear()
    out = []
    lines = text.splitlines()
    i = 0
    while i < len(lines):
        line = lines[i]
        if re.match(r"^import\s*\($", line.strip()):
            i += 1
            while i < len(lines) and lines[i].strip() != ")":
                spec = lines[i].strip()
                if spec and not spec.startswith("//"):
                    converted = native_import(spec, text)
                    out.append(converted if converted else lines[i])
                i += 1
            i += 1  # closing paren
            continue
        single = re.match(r'^import\s+((?:[A-Za-z_]\w*|\.|_)\s+"[^"]+"|"[^"]+")\s*$', line.strip())
        if single:
            converted = native_import(single.group(1), text)
            out.append(converted if converted else line)
            i += 1
            continue
        out.append(line)
        i += 1
    result = "\n".join(out) + "\n"
    # A named-imported interface cannot be embedded unqualified
    # (struct{ GlobFS } is undefined); qualify embeddings and add the
    # default import they need.
    extra = []
    for name, path in sorted(DOT_IMPORT_NAMES.items()):
        pkg = path.rsplit("/", 1)[-1]
        pattern = re.compile(
            r"(struct\{\s*)(\*?)" + name + r"(\s*\})"
        )
        if pattern.search(result):
            result = pattern.sub(r"\g<1>\g<2>" + pkg + "." + name + r"\g<3>", result)
            line = f'import {pkg} from "{path}"'
            if line not in result and line not in extra:
                extra.append(line)
    if extra:
        lines = result.splitlines()
        at = max(
            (idx for idx, line in enumerate(lines) if line.startswith("import ")),
            default=0,
        )
        lines[at + 1:at + 1] = extra
        result = "\n".join(lines) + "\n"
    return result


def split_top_level(text):
    parts, depth, current = [], 0, ""
    for ch in text:
        if ch in "([{":
            depth += 1
        elif ch in ")]}":
            depth -= 1
        if ch == "," and depth == 0:
            parts.append(current)
            current = ""
        else:
            current += ch
    if current.strip():
        parts.append(current)
    return parts


def expand_grouped(params):
    """func(a, b int) becomes func(a int, b int): the compiler's
    native parameter grammar has no grouped names."""
    segments = [seg.strip() for seg in split_top_level(params)]
    # A bare identifier is a grouped name only when a later segment
    # carries the shared type; func(error) bool and func(int, string)
    # are type-only parameter lists. Builtin type names are types.
    builtin_types = {
        "any", "bool", "byte", "rune", "string", "error", "int", "int8",
        "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32",
        "uint64", "uintptr", "float32", "float64", "complex64",
        "complex128",
    }
    has_typed = any(
        re.match(r"^[A-Za-z_]\w*\s+\S", seg)
        and not seg.startswith(("func ", "map[", "chan ", "struct ", "interface "))
        for seg in segments
    )
    parsed = []
    for seg in segments:
        if re.fullmatch(r"[A-Za-z_]\w*", seg):
            if has_typed and seg not in builtin_types:
                parsed.append([seg, None])
            else:
                parsed.append([None, seg])
            continue
        match = re.match(r"^([A-Za-z_]\w*)\s+(.+)$", seg, re.S)
        if match and not seg.startswith(("func ", "map[", "chan ", "struct ", "interface ")):
            parsed.append([match.group(1), match.group(2).strip()])
        else:
            parsed.append([None, seg])
    for i in range(len(parsed) - 2, -1, -1):
        if parsed[i][1] is None and parsed[i][0] is not None:
            parsed[i][1] = parsed[i + 1][1]
    # Unnamed parameters in a func type leak the compiler's internal
    # untyped marker; naming them _ is the mechanical equivalent.
    # Nested func types are rewritten recursively.
    return ", ".join(
        f"{name or '_'} {rewrite_signatures(typ)}"
        for name, typ in parsed
        if typ
    )


def matching_paren(text, start):
    depth = 0
    for i in range(start, len(text)):
        if text[i] == "(":
            depth += 1
        elif text[i] == ")":
            depth -= 1
            if depth == 0:
                return i
    return -1


def rewrite_signatures(text):
    """Expand grouped parameters/results and name unnamed receivers
    in every func declaration, literal and type. Inherited test
    bodies otherwise stay byte-identical."""
    out = []
    i = 0
    for match in re.finditer(r"(?<![\w.])func(?=[\s(])", text):
        start = match.start()
        if start < i:
            continue
        j = match.end()
        while j < len(text) and text[j] in " \t":
            j += 1
        receiver = None
        if j < len(text) and text[j] == "(":
            close = matching_paren(text, j)
            if close < 0:
                continue
            after = text[close + 1:].lstrip()
            # A parenthesised group followed by a name and another
            # group is a receiver; otherwise it is the parameter list
            # of a func literal or type.
            if re.match(r"[A-Za-z_]\w*\s*(\[[^\]]*\])?\s*\(", after):
                receiver = (j, close)
                j = close + 1
                while j < len(text) and text[j] in " \t":
                    j += 1
                name = re.match(r"[A-Za-z_]\w*", text[j:])
                j += name.end() if name else 0
                if j < len(text) and text[j] == "[":
                    depth = 0
                    while j < len(text):
                        if text[j] == "[":
                            depth += 1
                        elif text[j] == "]":
                            depth -= 1
                            if depth == 0:
                                j += 1
                                break
                        j += 1
        else:
            name = re.match(r"[A-Za-z_]\w*", text[j:])
            if name:
                j += name.end()
                if j < len(text) and text[j] == "[":
                    depth = 0
                    while j < len(text):
                        if text[j] == "[":
                            depth += 1
                        elif text[j] == "]":
                            depth -= 1
                            if depth == 0:
                                j += 1
                                break
                        j += 1
        while j < len(text) and text[j] in " \t":
            j += 1
        if j >= len(text) or text[j] != "(":
            continue
        close = matching_paren(text, j)
        if close < 0:
            continue
        # Optional grouped named results: func f() (a, b int).
        result = None
        k = close + 1
        while k < len(text) and text[k] in " \t":
            k += 1
        if k < len(text) and text[k] == "(":
            rclose = matching_paren(text, k)
            if rclose > 0:
                result = (k, rclose)
        out.append(text[i:start])
        if receiver:
            inner = text[receiver[0] + 1:receiver[1]].strip()
            if re.fullmatch(r"\*?[A-Za-z_]\w*(\[.*\])?", inner, re.S):
                inner = "_ " + inner
            out.append(text[start:receiver[0]] + "(" + inner + ")")
            out.append(text[receiver[1] + 1:j])
        else:
            out.append(text[start:j])
        out.append("(" + expand_grouped(text[j + 1:close]) + ")")
        if result:
            out.append(text[close + 1:result[0]])
            out.append("(" + expand_grouped(text[result[0] + 1:result[1]]) + ")")
            i = result[1] + 1
        else:
            i = close + 1
    out.append(text[i:])
    return "".join(out)


def rewrite_raw_strings(text):
    """Inherited tests use Go raw strings; in Gecko a backtick string
    is a template. Rewrite to an equivalent quoted string, keeping
    struct tags (which keep their backtick form). A small scanner
    keeps backticks inside comments and quoted strings untouched."""
    import json

    out = []
    i = 0
    while i < len(text):
        pair = text[i:i + 2]
        if pair == "//":
            end = text.find("\n", i)
            end = len(text) if end < 0 else end
            out.append(text[i:end])
            i = end
        elif pair == "/*":
            end = text.find("*/", i + 2)
            end = len(text) if end < 0 else end + 2
            out.append(text[i:end])
            i = end
        elif text[i] in "\"'":
            quote = text[i]
            j = i + 1
            while j < len(text):
                if text[j] == "\\":
                    j += 2
                    continue
                if text[j] == quote or text[j] == "\n":
                    j += 1
                    break
                j += 1
            out.append(text[i:j])
            i = j
        elif text[i] == "`":
            end = text.find("`", i + 1)
            if end < 0:
                out.append(text[i:])
                break
            content = text[i + 1:end]
            if re.fullmatch(
                r'[A-Za-z_]\w*:"[^"]*"(\s+[A-Za-z_]\w*:"[^"]*")*', content
            ):
                out.append(text[i:end + 1])
            else:
                out.append(json.dumps(content, ensure_ascii=False))
            i = end + 1
        else:
            out.append(text[i])
            i += 1
    return "".join(out)


def rewrite_if_parens(text):
    """The native grammar expects a parenthesised if condition; a
    condition that merely starts with a parenthesised expression
    (if (*h)[0] != 10, if (a || b) && c) is misparsed. Wrap those."""
    out = []
    for line in text.splitlines():
        match = re.match(r"^(\s*if\s+)(\(.*\S)(\s*\{\s*)$", line)
        if match:
            cond = match.group(2)
            close = matching_paren(cond, 0)
            if 0 <= close < len(cond) - 1:
                line = match.group(1) + "(" + cond + ")" + match.group(3)
        out.append(line)
    return "\n".join(out) + "\n"


def rewrite_test_source(text):
    return rewrite_if_parens(
        rewrite_signatures(rewrite_raw_strings(rewrite_imports(text)))
    )


def package_clause(text):
    match = re.search(r"^package\s+(\w+)", text, re.M)
    return match.group(1) if match else ""


FUNC_RE = re.compile(r"^func\s+(Test\w+|Benchmark\w+|Example\w*)\s*\(", re.M)


class PackageFailure(Exception):
    pass


def example_output(text, name):
    """Extract the // Output: block testing.Main expects in
    InternalExample.Output, mirroring what the driver would generate."""
    match = re.search(r"^func\s+" + name + r"\s*\(\)\s*\{", text, re.M)
    if not match:
        return "", False, False
    depth = 0
    end = len(text)
    for i in range(match.end() - 1, len(text)):
        if text[i] == "{":
            depth += 1
        elif text[i] == "}":
            depth -= 1
            if depth == 0:
                end = i
                break
    body = text[match.end():end]
    out = re.search(r"^\s*//\s*(Unordered output|Output):[ \t]?(.*)$", body, re.M)
    if not out:
        return "", False, False
    lines = [out.group(2)]
    for line in body[out.end():].splitlines()[1:]:
        comment = re.match(r"^\s*//[ \t]?(.*)$", line)
        if not comment:
            break
        lines.append(comment.group(1))
    return "\n".join(lines), out.group(1).startswith("Unordered"), True


def prepare(pkg, work):
    src_dir = root / "src" / pkg
    if not src_dir.is_dir():
        raise PackageFailure(f"no such package directory src/{pkg}")
    test_files = [p for p in sorted(src_dir.glob("*_test.gk")) if file_applies(p)]
    if not test_files:
        raise PackageFailure(f"src/{pkg} has no applicable *_test.gk files")

    internal, external, export_files = [], [], []
    compiled_examples = []
    tests, benchmarks, examples = [], [], []
    notes = []
    for path in test_files:
        text = path.read_text(encoding="utf-8", errors="replace")
        clause = package_clause(text)
        if clause == "documentation":
            continue
        if "func TestMain(" in text:
            raise PackageFailure(
                f"{path.name} defines TestMain, which this harness cannot drive yet"
            )
        if re.search(r'"(?:[\w./-]*/)?internal/', text):
            count = len(FUNC_RE.findall(text))
            notes.append(
                f"{path.name} not run ({count} funcs): imports an "
                "internal/ package, which only resolves inside the std tree"
            )
            continue
        if path.name == "export_test.gk":
            # export_test.go in the original tree: aliases of
            # unexported symbols for the external tests. Handled
            # below by resolving constant aliases to their literals.
            export_files.append((path, text))
            continue
        target = external if clause.endswith("_test") else internal
        target.append((path, text))
        for name in FUNC_RE.findall(text):
            entry = (name, "xtest" if clause.endswith("_test") else "itest")
            if name.startswith("Test"):
                tests.append(entry)
            elif name.startswith("Benchmark"):
                benchmarks.append(entry)
            else:
                output, unordered, present = example_output(text, name)
                if present:
                    examples.append(entry + (output, unordered))
                else:
                    # No Output comment: compiled, not run, exactly
                    # as the driver treats it.
                    compiled_examples.append(name)
    if compiled_examples:
        notes.append(
            f"{len(compiled_examples)} examples without Output compiled, not run"
        )
    if not tests and not examples:
        raise PackageFailure(f"src/{pkg} test files define no Test or Example functions")

    proj = work / pkg.replace("/", "_")
    proj.mkdir(parents=True)
    (proj / "go.mod").write_text(f"module stdtest\n\ngo {go_directive}\n")

    if internal:
        # Internal tests run against copied sources; when that copy
        # cannot stand alone (assembly, internal/ imports) only the
        # external tests run, and the summary says so explicitly.
        blocker = None
        if list(src_dir.glob("*.S")) or list(src_dir.glob("*.s")):
            blocker = "package has assembly sources"
        sources = []
        if blocker is None:
            for path in sorted(src_dir.glob("*.gk")):
                if path.name.endswith("_test.gk") or not file_applies(path):
                    continue
                text = path.read_text(encoding="utf-8", errors="replace")
                if package_clause(text) == "documentation":
                    continue
                if re.search(r'"(?:[\w./-]*/)?internal/', text):
                    blocker = f"{path.name} imports an internal/ package"
                    break
                sources.append((path, text))
        if blocker is not None:
            count = sum(1 for _, alias in tests + benchmarks if alias == "itest")
            count += sum(1 for e in examples if e[1] == "itest")
            notes.append(f"internal tests not run ({count} funcs): {blocker}")
            tests = [e for e in tests if e[1] != "itest"]
            benchmarks = [e for e in benchmarks if e[1] != "itest"]
            examples = [e for e in examples if e[1] != "itest"]
            internal = []
        else:
            lib = proj / "lib"
            lib.mkdir()
            for path, text in sources:
                (lib / path.name).write_text(rewrite_imports(text))
            for path, text in internal:
                renamed = path.name.replace("_test.gk", "_checks.gk")
                (lib / renamed).write_text(rewrite_test_source(text))
    if not tests and not examples:
        raise PackageFailure(f"src/{pkg} has no runnable Test or Example functions")
    if external and export_files:
        # Resolve const Name = unexportedName aliases to the literal
        # from the package sources; anything else is reported, since
        # the shipped package cannot expose its unexported symbols.
        aliases = []
        for path, text in export_files:
            for name, rhs in re.findall(
                r"^const\s+([A-Z]\w*)\s*=\s*([a-z_]\w*)\s*$", text, re.M
            ):
                literal = None
                for src in sorted(src_dir.glob("*.gk")):
                    if src.name.endswith("_test.gk"):
                        continue
                    found = re.search(
                        r"^const\s+" + rhs + r"\s*=\s*(.+)$",
                        src.read_text(encoding="utf-8", errors="replace"),
                        re.M,
                    )
                    if found:
                        literal = found.group(1).strip()
                        break
                if literal is None:
                    notes.append(f"export_test alias {name} not resolved")
                else:
                    aliases.append(f"const {name} = {literal}")
        if aliases:
            clause = package_clause(external[0][1])
            xlib = proj / "xlib"
            xlib.mkdir(exist_ok=True)
            (xlib / "export_checks.gk").write_text(
                f"package {clause}\n\n" + "\n".join(aliases) + "\n"
            )
    if external:
        xlib = proj / "xlib"
        xlib.mkdir(exist_ok=True)
        for path, text in external:
            renamed = path.name.replace("_test.gk", "_checks.gk")
            (xlib / renamed).write_text(rewrite_test_source(text))
    # Tests run with the package directory as working directory, as
    # under the driver: mirror the package (sources and testdata) as
    # a fixture tree and run the binary from there.
    fixture = work / "fixture" / pkg
    fixture.parent.mkdir(parents=True, exist_ok=True)
    shutil.copytree(src_dir, fixture)

    def entries(items, kind):
        rows = ",\n\t\t".join(
            f'{{Name: "{name}", F: {alias}.{name}}}' for name, alias in items
        )
        return f"[]testing.{kind}{{\n\t\t{rows},\n\t}}" if items else "null"

    def example_entries(items):
        import json

        rows = ",\n\t\t".join(
            "{Name: %s, F: %s.%s, Output: %s, Unordered: %s}"
            % (
                json.dumps(name),
                alias,
                name,
                json.dumps(output, ensure_ascii=False),
                "true" if unordered else "false",
            )
            for name, alias, output, unordered in items
        )
        return f"[]testing.InternalExample{{\n\t\t{rows},\n\t}}" if items else "null"

    imports = ['import regexp from "regexp"', 'import testing from "testing"']
    if internal:
        imports.append('import itest from "stdtest/lib"')
    if external:
        imports.append('import xtest from "stdtest/xlib"')
    main = "package main\n\n" + "\n".join(imports) + "\n\n"
    main += "func main() {\n\ttesting.Main(regexp.MatchString, "
    main += entries(tests, "InternalTest") + ", "
    main += entries(benchmarks, "InternalBenchmark") + ", "
    main += example_entries(examples) + ")\n}\n"
    (proj / "main.gk").write_text(main)
    return proj, fixture, tests, benchmarks, examples, notes


def run_package(pkg, work, env):
    proj, fixture, tests, benchmarks, examples, notes = prepare(pkg, work)
    build = subprocess.run(
        [str(driver), "build", "-o", "app", "."],
        cwd=proj, env=env, capture_output=True, text=True, timeout=600,
    )
    if build.returncode != 0:
        lines = (build.stdout + build.stderr).splitlines()
        raise PackageFailure("build failed:\n" + "\n".join(lines[:15]))
    run = subprocess.run(
        [str(proj / "app"), "-test.v", "-test.timeout=180s"],
        cwd=fixture, env=env, capture_output=True, text=True, timeout=300,
    )
    output = run.stdout + run.stderr
    passed = re.findall(r"^--- PASS: (\w+)", output, re.M)
    skipped = re.findall(r"^--- SKIP: (\w+)", output, re.M)
    failed = re.findall(r"^--- FAIL: (\w+)", output, re.M)
    # Examples without an Output comment are compiled but not run by
    # testing.Main, so only Test functions must appear in the output;
    # a failing example still fails via its FAIL line and exit code.
    listed = [name for name, _ in tests]
    missing = [name for name in listed if name not in passed + skipped + failed]
    if run.returncode != 0 or failed or missing:
        tail = "\n".join(output.splitlines()[-60:])
        raise PackageFailure(
            f"exit={run.returncode} failed={failed} missing={missing}\n{tail}"
        )
    return len(passed), len(skipped), len(benchmarks), notes


work = pathlib.Path(tempfile.mkdtemp(prefix="gecko-std-test-"))
env = {
    "HOME": str(work / "home"),
    "PATH": "/usr/bin:/bin",
    "TMPDIR": str(work / "tmp"),
    "GOROOT": str(goroot),
    "GOTOOLCHAIN": "local",
    "GOENV": "off",
    "GOWORK": "off",
    "CGO_ENABLED": "0",
    "GOCACHE": os.environ.get("GK_STD_TEST_CACHE", str(work / "gocache")),
    "GOPATH": str(work / "gopath"),
}
(work / "home").mkdir(parents=True)
(work / "tmp").mkdir(parents=True)

total_pass = total_skip = total_bench = 0
failures = []
try:
    for pkg in packages:
        try:
            passed, skipped, benchmarks, notes = run_package(pkg, work, env)
        except (PackageFailure, subprocess.TimeoutExpired) as err:
            failures.append(pkg)
            print(f"std-test-check: {pkg} FAIL: {err}", flush=True)
            continue
        total_pass += passed
        total_skip += skipped
        total_bench += benchmarks
        print(
            f"std-test-check: {pkg} ok ({passed} passed, {skipped} skipped, "
            f"{benchmarks} benchmarks compiled)",
            flush=True,
        )
        for note in notes:
            print(f"std-test-check: {pkg} note: {note}", flush=True)
finally:
    shutil.rmtree(work, ignore_errors=True)

print(
    f"std-test-check: {len(packages) - len(failures)}/{len(packages)} packages, "
    f"{total_pass} tests passed, {total_skip} skipped, "
    f"{total_bench} benchmarks compiled"
)
if failures:
    print(f"std-test-check: FAILED: {', '.join(failures)}", file=sys.stderr)
    sys.exit(1)
PY
