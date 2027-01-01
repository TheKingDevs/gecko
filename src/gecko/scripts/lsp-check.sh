#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# lsp-check.sh
#
# Protocol test for gecko-lsp: it launches the built server next to
# the built gecko binary and speaks JSON-RPC over stdio, exactly like
# an editor. It proves initialize capabilities, publishDiagnostics
# from the real `gecko build -json` check (a common-mode type error
# with its stable code, a typed-mode error, UTF-16 positions after
# an emoji and an accent, unsaved text checked without touching the
# file on disk, diagnostics clearing on fix and on close), hover,
# go-to-definition in the same file and a sibling file, semantic
# tokens (including `boolean` not highlighting as a type, and every
# native builtin highlighting and hovering), hover and tokens on a
# real typed `include` const embedding assets from disk plus
# `assets.exists(...)`, and a clean
# shutdown/exit. It also fails when the server's keyword, type or
# builtin lists drift from the frontend's canonical lists, or when
# a builtin loses its hover text. Run via `make lsp-check` after
# `make build`; CI runs it too.

set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
lsp="$root/bin/gecko-lsp"
gecko="$root/bin/gecko"
[[ -x "$lsp" && -x "$gecko" ]] || { echo "lsp-check: run 'make build' first" >&2; exit 1; }
command -v python3 >/dev/null || { echo "lsp-check: python3 is required" >&2; exit 1; }

# Drift gate: the LSP is a standalone single-file program, so its
# keyword/type/builtin lists cannot import the frontend's; instead
# this compares the two copies and fails naming the difference.
# Every builtin must also carry hover text.
python3 - "$root" <<'PYEOF'
import re
import sys

root = sys.argv[1]
frontend = open(root + "/src/cmd/gecko/internal/gkfrontend/frontend.gk").read()
fn = frontend[frontend.index("func gkGeckoWordColor"):]
fn = fn[:fn.index("\n}\n")]
groups = re.findall(r"case ([^:]+):", fn)
if len(groups) != 3:
    print("lsp-check: gkGeckoWordColor no longer has 3 case lists", file=sys.stderr)
    sys.exit(1)
canonical = [set(re.findall(r'"([^"]+)"', g)) for g in groups]
lsp = open(root + "/tools/gecko-lsp/main.gk").read()
failures = []
for name, want in zip(["keywords", "builtinTypes", "builtinFuncs"], canonical):
    match = re.search(r"var %s[^=]*= map\[string\]bool\{(.*?)\n\}" % name, lsp, re.S)
    have = set(re.findall(r'"([^"]+)":', match.group(1))) if match else set()
    if have != want:
        failures.append(
            "%s drift: missing %s, extra %s"
            % (name, sorted(want - have), sorted(have - want))
        )
docs = re.search(r"var builtinDocs[^=]*= map\[string\]string\{(.*?)\n\}", lsp, re.S)
documented = set(re.findall(r'"([^"]+)":', docs.group(1))) if docs else set()
undocumented = sorted(canonical[2] - documented)
if undocumented:
    failures.append("builtins without hover text: %s" % undocumented)
if failures:
    for failure in failures:
        print("FAIL: " + failure, file=sys.stderr)
    sys.exit(1)
print("ok: keyword/type/builtin lists match the frontend, every builtin hovers")
PYEOF
[[ $? -eq 0 ]] || exit 1

tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-lsp-check-XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

# A common-mode project whose file on disk is correct; the error the
# editor opens with exists only in the unsaved buffer.
common="$tmp/common"
mkdir -p "$common"
cat >"$common/gecko.json" <<'JSON'
{"name":"lspcommon","version":"1.0.0","description":"","main":"main.gk","type":"common","scripts":{}}
JSON
cat >"$common/helper.gk" <<'EOF'
package main

func helper(name: string): string {
	return "oi " + name
}
EOF
cat >"$common/main.gk" <<'EOF'
package main

enum Color {
	Red
	Green
}

class Person {
	constructor(public name: string) {}

	greet(): string {
		return "oi " + this.name
	}
}

func greet(name: string): string {
	var message: string = helper(name)
	return message
}

func main() {
	var person = new Person("Ana")
	var favorite: Color = Color.Green
	println(greet(person.name), person.greet(), favorite)
}
EOF

# A typed-mode project for the explicit-types diagnostic.
typed="$tmp/typed"
mkdir -p "$typed"
cat >"$typed/gecko.json" <<'JSON'
{"name":"lsptyped","version":"1.0.0","description":"","main":"main.gk","type":"typed","scripts":{}}
JSON
cat >"$typed/main.gk" <<'EOF'
package main

func main() {
	var age: int = 3
	println(age)
}
EOF

# A project embedding real assets through typed include consts; the
# assets sit beside the source so the mirror build embeds them too.
embedded="$tmp/embedded"
mkdir -p "$embedded/assets" "$embedded/templates"
cat >"$embedded/gecko.json" <<'JSON'
{"name":"lspembedded","version":"1.0.0","description":"","main":"main.gk","type":"common","scripts":{}}
JSON
printf 'PNGDATA' >"$embedded/assets/logo.png"
printf '<h1>oi</h1>' >"$embedded/templates/home.html"
cat >"$embedded/main.gk" <<'EOF'
package main

import embed, { include } from "embed"

const logo: []byte = include("assets/logo.png")
const home: string = include("templates/home.html")
const assets: embed.FS = include("assets", "templates/*.html")

func main() {
	println(len(logo), home, assets.exists("assets/logo.png"))
}
EOF

# A file with no project above it.
mkdir -p "$tmp/loose"
cat >"$tmp/loose/loose.gk" <<'EOF'
package main

func main() {
	println("loose")
}
EOF

LSP_BIN="$lsp" LSP_TMP="$tmp" python3 - <<'PY'
import json
import os
import subprocess
import sys
import threading
import time

tmp = os.environ["LSP_TMP"]
proc = subprocess.Popen(
    [os.environ["LSP_BIN"]],
    stdin=subprocess.PIPE,
    stdout=subprocess.PIPE,
    stderr=subprocess.PIPE,
)
messages = []
condition = threading.Condition()
failures = []


def reader():
    stream = proc.stdout
    while True:
        length = None
        while True:
            line = stream.readline()
            if not line:
                with condition:
                    condition.notify_all()
                return
            line = line.strip()
            if not line:
                break
            if line.lower().startswith(b"content-length:"):
                length = int(line.split(b":", 1)[1])
        if length is None:
            return
        body = stream.read(length)
        if len(body) < length:
            return
        with condition:
            messages.append(json.loads(body))
            condition.notify_all()


threading.Thread(target=reader, daemon=True).start()
next_id = 0


def send(method, params=None, request=False):
    global next_id
    message = {"jsonrpc": "2.0", "method": method}
    if params is not None:
        message["params"] = params
    if request:
        next_id += 1
        message["id"] = next_id
    body = json.dumps(message).encode()
    proc.stdin.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
    proc.stdin.flush()
    return next_id if request else None


def wait_for(description, predicate, timeout=float(os.environ.get("LSP_CHECK_TIMEOUT", "90"))):
    deadline = time.time() + timeout
    seen = 0
    with condition:
        while time.time() < deadline:
            while seen < len(messages):
                message = messages[seen]
                seen += 1
                if predicate(message):
                    return message
            condition.wait(timeout=max(0.1, deadline - time.time()))
    raise AssertionError("timed out waiting for %s; messages so far: %s" % (description, json.dumps(messages)[-2000:]))


def request(method, params=None):
    request_id = send(method, params, request=True)
    message = wait_for(method, lambda m: m.get("id") == request_id)
    if "error" in message:
        raise AssertionError("%s errored: %s" % (method, message["error"]))
    return message.get("result")


def check(name, condition_ok, detail=""):
    if condition_ok:
        print("ok: " + name)
    else:
        print("FAIL: " + name + (" -- " + str(detail) if detail else ""), file=sys.stderr)
        failures.append(name)


def uri(path):
    return "file://" + path


def diagnostics_for(path, predicate):
    target = uri(path)
    message = wait_for(
        "diagnostics for " + path,
        lambda m: m.get("method") == "textDocument/publishDiagnostics"
        and m["params"]["uri"] == target
        and predicate(m["params"]["diagnostics"]),
    )
    return message["params"]["diagnostics"]


def utf16_col(line, index):
    return len(line[:index].encode("utf-16-le")) // 2


def position_of(text, needle, occurrence=1):
    index = -1
    for _ in range(occurrence):
        index = text.index(needle, index + 1)
    line = text.count("\n", 0, index)
    line_start = text.rindex("\n", 0, index) + 1
    return {"line": line, "character": utf16_col(text[line_start:index + len(needle)], len(text[line_start:index])) + 1}


try:
    result = request("initialize", {"processId": None, "rootUri": uri(tmp), "capabilities": {}})
    caps = result["capabilities"]
    check("initialize advertises full sync", caps.get("textDocumentSync") == 1, caps)
    check("initialize advertises hover", caps.get("hoverProvider") is True, caps)
    check("initialize advertises definition", caps.get("definitionProvider") is True, caps)
    check(
        "initialize advertises semantic tokens",
        caps.get("semanticTokensProvider", {}).get("full") is True,
        caps,
    )
    send("initialized", {})

    common_main = os.path.join(tmp, "common", "main.gk")
    with open(common_main) as handle:
        good = handle.read()
    # The emoji (2 UTF-16 units, 4 bytes) and the accent (1 unit,
    # 2 bytes) sit before the error on the same line.
    bad = good.replace(
        'println(greet(person.name), person.greet(), favorite)',
        'var label: string = "\U0001f600é"; var age: int = "twenty"\n\tprintln(label, age)',
    )
    send("textDocument/didOpen", {"textDocument": {"uri": uri(common_main), "languageId": "gecko", "version": 1, "text": bad}})
    diags = diagnostics_for(common_main, lambda ds: len(ds) > 0)
    coded = [d for d in diags if d.get("code") == "GK1024"]
    check("common error carries GK1024", len(coded) == 1, diags)
    if coded:
        diag = coded[0]
        line = [l for l in bad.split("\n") if '"twenty"' in l][0]
        start = utf16_col(line, line.index('"twenty"'))
        check("diagnostic source is gecko", diag.get("source") == "gecko", diag)
        check("diagnostic severity is error", diag.get("severity") == 1, diag)
        check(
            "diagnostic range is UTF-16 after emoji and accent",
            diag["range"]["start"]["character"] == start
            and diag["range"]["end"]["character"] == start + len('"twenty"'),
            (diag["range"], start),
        )
        check(
            "diagnostic message carries expected/received/help",
            "expected: int" in diag["message"]
            and "received: string" in diag["message"]
            and "help:" in diag["message"],
            diag["message"],
        )
    with open(common_main) as handle:
        check("unsaved buffer never overwrote the file", handle.read() == good)

    send("textDocument/didChange", {
        "textDocument": {"uri": uri(common_main), "version": 2},
        "contentChanges": [{"text": good}],
    })
    diagnostics_for(common_main, lambda ds: ds == [])
    check("fixing the buffer clears diagnostics", True)

    hover = request("textDocument/hover", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "greet(person"),
    })
    check(
        "hover shows the function signature",
        hover and "func greet(name: string): string" in hover["contents"]["value"],
        hover,
    )
    hover = request("textDocument/hover", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "message\n"),
    })
    check(
        "hover shows the local declaration",
        hover and "var message: string" in hover["contents"]["value"],
        hover,
    )
    hover = request("textDocument/hover", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "name)", 2),
    })
    check(
        "hover shows a parameter declaration",
        hover and "name: string" in hover["contents"]["value"],
        hover,
    )

    definition = request("textDocument/definition", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "greet(person"),
    })
    greet_line = good[:good.index("func greet")].count("\n")
    check(
        "definition jumps to the function in the same file",
        definition and definition["uri"] == uri(common_main)
        and definition["range"]["start"]["line"] == greet_line,
        definition,
    )
    definition = request("textDocument/definition", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "helper(name)"),
    })
    check(
        "definition jumps to a sibling file in the package",
        definition and definition["uri"] == uri(os.path.join(tmp, "common", "helper.gk"))
        and definition["range"]["start"]["line"] == 2,
        definition,
    )
    definition = request("textDocument/definition", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "Green", 2),
    })
    green_line = good[:good.index("\tGreen")].count("\n")
    check(
        "definition jumps to the enum variant",
        definition and definition["range"]["start"]["line"] == green_line,
        definition,
    )
    definition = request("textDocument/definition", {
        "textDocument": {"uri": uri(common_main)},
        "position": position_of(good, "greet(), favorite"),
    })
    method_line = good[:good.index("\tgreet()")].count("\n")
    check(
        "definition jumps to the class method",
        definition and definition["range"]["start"]["line"] == method_line,
        definition,
    )

    tokens = request("textDocument/semanticTokens/full", {"textDocument": {"uri": uri(common_main)}})
    data = tokens["data"]
    check("semantic tokens are emitted", len(data) > 0 and len(data) % 5 == 0, len(data))
    decoded = []
    line = col = 0
    for i in range(0, len(data), 5):
        delta_line, delta_col, length, typ, _mod = data[i:i + 5]
        if delta_line:
            line += delta_line
            col = delta_col
        else:
            col += delta_col
        decoded.append((line, col, length, typ))
    legend = caps["semanticTokensProvider"]["legend"]["tokenTypes"]
    enum_line = good[:good.index("enum Color")].count("\n")
    check(
        "enum name highlights as enum",
        any(l == enum_line and legend[t] == "enum" for l, _c, _n, t in decoded),
        decoded[:8],
    )

    # boolean is a compile error, not a type: it must not highlight
    # as one, while bool must.
    extra = os.path.join(tmp, "common", "extra.gk")
    extra_text = "package main\n\nvar ready: bool = true\nvar broken: boolean = true\n"
    with open(extra, "w") as handle:
        handle.write(extra_text)
    send("textDocument/didOpen", {"textDocument": {"uri": uri(extra), "languageId": "gecko", "version": 1, "text": extra_text}})
    diags = diagnostics_for(extra, lambda ds: any("boolean" in d["message"] for d in ds))
    check("boolean diagnostic teaches bool", any("use bool" in d["message"] for d in diags), diags)
    tokens = request("textDocument/semanticTokens/full", {"textDocument": {"uri": uri(extra)}})
    data = tokens["data"]
    decoded = []
    line = col = 0
    for i in range(0, len(data), 5):
        delta_line, delta_col, length, typ, _mod = data[i:i + 5]
        if delta_line:
            line += delta_line
            col = delta_col
        else:
            col += delta_col
        decoded.append((line, col, length, legend[typ]))
    bool_token = [t for t in decoded if t[0] == 2 and t[2] == 4]
    boolean_token = [t for t in decoded if t[0] == 3 and t[2] == 7]
    check("bool highlights as a type", bool_token and bool_token[0][3] == "type", decoded)
    check("boolean does not highlight as a type", boolean_token and boolean_token[0][3] != "type", decoded)
    send("textDocument/didClose", {"textDocument": {"uri": uri(extra)}})
    diagnostics_for(extra, lambda ds: ds == [])
    check("closing a document clears its diagnostics", True)
    os.remove(extra)

    # Every native builtin highlights as a function even without a
    # call after it (so the classification comes from the builtin
    # list, not the parenthesis) and hovers with its own text. The
    # drift gate above keeps this list complete against the
    # frontend; these six are the ones that had diverged.
    builtins = os.path.join(tmp, "common", "builtins.gk")
    builtin_names = ["clear", "inputInt", "max", "min", "parseInt", "readLine"]
    builtins_text = (
        "package main\n\nvar builtinRefs = []any{"
        + ", ".join(builtin_names)
        + "}\n"
    )
    with open(builtins, "w") as handle:
        handle.write(builtins_text)
    send("textDocument/didOpen", {"textDocument": {"uri": uri(builtins), "languageId": "gecko", "version": 1, "text": builtins_text}})
    for name in builtin_names:
        hover = request("textDocument/hover", {
            "textDocument": {"uri": uri(builtins)},
            "position": position_of(builtins_text, name),
        })
        check(
            "hover covers builtin " + name,
            hover and ("`" + name) in hover["contents"]["value"],
            hover,
        )
    tokens = request("textDocument/semanticTokens/full", {"textDocument": {"uri": uri(builtins)}})
    data = tokens["data"]
    decoded = []
    line = col = 0
    for i in range(0, len(data), 5):
        delta_line, delta_col, length, typ, _mod = data[i:i + 5]
        if delta_line:
            line += delta_line
            col = delta_col
        else:
            col += delta_col
        decoded.append((line, col, length, legend[typ]))
    refs_line = builtins_text.split("\n")[2]
    for name in builtin_names:
        start = refs_line.index(name)
        token = [t for t in decoded if t[0] == 2 and t[1] == start and t[2] == len(name)]
        check(
            "builtin " + name + " highlights as a function",
            token and token[0][3] == "function",
            decoded,
        )
    send("textDocument/didClose", {"textDocument": {"uri": uri(builtins)}})
    diagnostics_for(builtins, lambda ds: ds == [])
    os.remove(builtins)

    # include is not a value, so it stays out of the builtinRefs
    # fixture above; it is proven where it actually lives, in typed
    # package-level consts embedding real files. The project must
    # check clean through the mirror (assets included), include must
    # hover with its intrinsic fact even though it arrives through a
    # named import, exists must hover through the builtin fallback,
    # and both must highlight (function / method).
    embedded_main = os.path.join(tmp, "embedded", "main.gk")
    with open(embedded_main) as handle:
        embedded_text = handle.read()
    send("textDocument/didOpen", {"textDocument": {"uri": uri(embedded_main), "languageId": "gecko", "version": 1, "text": embedded_text}})
    diagnostics_for(embedded_main, lambda ds: ds == [])
    check("embedded include project checks clean", True)
    hover = request("textDocument/hover", {
        "textDocument": {"uri": uri(embedded_main)},
        "position": position_of(embedded_text, 'include("assets/logo.png")'),
    })
    check(
        "hover covers the include intrinsic",
        hover and "typed package-level const" in hover["contents"]["value"]
        and "embed.FS" in hover["contents"]["value"],
        hover,
    )
    hover = request("textDocument/hover", {
        "textDocument": {"uri": uri(embedded_main)},
        "position": position_of(embedded_text, 'exists("assets/logo.png")'),
    })
    check(
        "hover covers assets.exists",
        hover and "exists(name): bool" in hover["contents"]["value"],
        hover,
    )
    tokens = request("textDocument/semanticTokens/full", {"textDocument": {"uri": uri(embedded_main)}})
    data = tokens["data"]
    decoded = []
    line = col = 0
    for i in range(0, len(data), 5):
        delta_line, delta_col, length, typ, _mod = data[i:i + 5]
        if delta_line:
            line += delta_line
            col = delta_col
        else:
            col += delta_col
        decoded.append((line, col, length, legend[typ]))
    embedded_lines = embedded_text.split("\n")
    include_line = embedded_text[:embedded_text.index('include("assets/logo.png")')].count("\n")
    include_start = embedded_lines[include_line].index("include")
    token = [t for t in decoded if t[0] == include_line and t[1] == include_start and t[2] == len("include")]
    check(
        "include highlights as a function",
        token and token[0][3] == "function",
        decoded,
    )
    exists_line = embedded_text[:embedded_text.index('exists("assets/logo.png")')].count("\n")
    exists_start = embedded_lines[exists_line].index("exists")
    token = [t for t in decoded if t[0] == exists_line and t[1] == exists_start and t[2] == len("exists")]
    check(
        "exists highlights as a method",
        token and token[0][3] == "method",
        decoded,
    )
    send("textDocument/didClose", {"textDocument": {"uri": uri(embedded_main)}})
    diagnostics_for(embedded_main, lambda ds: ds == [])

    typed_main = os.path.join(tmp, "typed", "main.gk")
    with open(typed_main) as handle:
        typed_good = handle.read()
    typed_bad = typed_good.replace("var age: int = 3", "var age = 3")
    send("textDocument/didOpen", {"textDocument": {"uri": uri(typed_main), "languageId": "gecko", "version": 1, "text": typed_bad}})
    diags = diagnostics_for(typed_main, lambda ds: len(ds) > 0)
    check(
        "typed mode requires explicit types",
        any("typed mode requires explicit types" in d["message"] for d in diags),
        diags,
    )
    send("textDocument/didChange", {
        "textDocument": {"uri": uri(typed_main), "version": 2},
        "contentChanges": [{"text": typed_good}],
    })
    diagnostics_for(typed_main, lambda ds: ds == [])
    check("typed fix clears diagnostics", True)

    loose = os.path.join(tmp, "loose", "loose.gk")
    with open(loose) as handle:
        loose_text = handle.read()
    send("textDocument/didOpen", {"textDocument": {"uri": uri(loose), "languageId": "gecko", "version": 1, "text": loose_text}})
    diags = diagnostics_for(loose, lambda ds: len(ds) > 0)
    check(
        "file without gecko.json explains the limit",
        any("gecko.json" in d["message"] and d["severity"] == 2 for d in diags),
        diags,
    )

    result = request("shutdown")
    check("shutdown answers null", result is None, result)
    send("exit")
    try:
        code = proc.wait(timeout=10)
    except subprocess.TimeoutExpired:
        proc.kill()
        code = None
    check("exit terminates the server cleanly", code == 0, code)
except Exception as exc:  # noqa: BLE001 - report and fail the gate
    print("FAIL: %s" % exc, file=sys.stderr)
    failures.append(str(exc))
    proc.kill()

if failures:
    print("lsp-check: %d failure(s)" % len(failures), file=sys.stderr)
    sys.exit(1)
print("lsp-check: ok")
PY
