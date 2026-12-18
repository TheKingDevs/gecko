#!/usr/bin/env python3
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

"""Smoke fuzz for the direct Gecko compiler with a Python oracle.

For each deterministic generated program, the expected stdout is computed
here in Python from the same parameters, the program is built once with
the Gecko compiler, and stdout must match the oracle exactly. There is
no second frontend to compare against: the bridge is gone, and comparing
the compiler with itself proved nothing.
"""
import os
import pathlib
import random
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[4]
GECKO = ROOT / "bin" / "gecko"
CASES = int(sys.argv[1]) if len(sys.argv) > 1 else 12
SEED = int(sys.argv[2]) if len(sys.argv) > 2 else 20261124
rng = random.Random(SEED)


def program(i: int) -> tuple[str, str]:
    a, b = rng.randint(1, 99), rng.randint(1, 9)
    n = rng.randint(2, 6)
    keys = ["a", "b", "c", "d"][:n]
    vals = [rng.randint(0, 20) for _ in keys]
    lines = [
        "package main",
        "",
        "func bump(v: int): int {",
        "\treturn v + 1",
        "}",
        "",
        "func main() {",
        f"\tvar a: int = {a}",
        f"\tvar b: int = {b}",
        '\tvar m: map[string]int = map[string]int{}',
    ]
    for key, value in zip(keys, vals):
        lines.append(f'\tm["{key}"] = {value}')
    lines += [
        "\tvar i: int = 0",
        f"\tfor (i = 0; i < {n}; i = i + 1) {{",
        "\t\tvar key: string = string(rune('a' + i))",
        "\t\tm[key] = m[key] + i",
        "\t}",
        "\tvar total: int = 0",
        "\tvar j: int = 0",
        f"\tfor (j = 0; j < {n}; j = j + 1) {{",
        "\t\tvar key: string = string(rune('a' + j))",
        "\t\ttotal = total + m[key]",
        "\t}",
        f"\tprintln(a + b, a - b, a * b, a / b, a % b)",
        "\tprintln(bump(a), bump(b))",
        "\tprintln(total)",
    ]
    for key in keys:
        lines.append(f'\tprintln(m["{key}"])')
    if a > b:
        lines += [
            "\tif (a > b) {",
            '\t\tprintln(`big ${a:04d}`)',
            "} else {",
            '\t\tprintln(`small`)',
            "\t}",
        ]
    else:
        lines += [
            "\tif (a > b) {",
            '\t\tprintln(`big`)',
            "} else {",
            '\t\tprintln(`small ${b:03d}`)',
            "\t}",
        ]
    lines += [
        f'\tvar s: string = `case-${i}`',
        "\tprintln(`q=${quote(s)}`)",
        "\tswitch (i % 3) {",
        "\tcase 0: {",
        '\t\tprintln("zero")',
        "\t}",
        "\tcase 1: {",
        '\t\tprintln("one")',
        "\t}",
        "\tdefault {",
        '\t\tprintln("two")',
        "\t}",
        "\t}",
        "}",
        "",
    ]
    m = dict(zip(keys, vals))
    for idx in range(n):
        key = chr(ord("a") + idx)
        m[key] = m.get(key, 0) + idx
    expected = [
        f"{a + b} {a - b} {a * b} {a // b} {a % b}",
        f"{a + 1} {b + 1}",
        str(sum(m[chr(ord("a") + idx)] for idx in range(n))),
    ]
    expected += [str(m[key]) for key in keys]
    expected.append(f"big {a:04d}" if a > b else f"small {b:03d}")
    expected.append(f'q="case-${i}"')
    expected.append(["zero", "one", "two"][n % 3])
    return "\n".join(lines), "\n".join(expected) + "\n"


def build(root: pathlib.Path, out: pathlib.Path) -> None:
    proc = subprocess.run(
        [str(GECKO), "build", "-o", str(out), "."],
        cwd=root,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    if proc.returncode:
        raise RuntimeError(f"build failed: {proc.stdout}{proc.stderr}")


def main() -> int:
    fail = 0
    tmp_root = pathlib.Path(tempfile.gettempdir())
    with tempfile.TemporaryDirectory(prefix="gecko-fuzz-", dir=tmp_root) as tmp:
        for i in range(CASES):
            root = pathlib.Path(tmp) / f"case{i}"
            root.mkdir()
            (root / "gecko.json").write_text(
                '{"name":"fuzz","version":"1.0.0","type":"common",'
                '"main":"main.gk","scripts":{},"dependencies":{}}'
            )
            source, expected = program(i)
            (root / "main.gk").write_text(source)
            fmt = subprocess.run(
                [str(GECKO), "fmt", "main.gk"],
                cwd=root,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
            )
            if fmt.returncode:
                print(f"case {i}: fmt failed\n{fmt.stderr}\n{source}")
                fail = 1
                continue
            try:
                build(root, root / "fuzz-bin")
            except RuntimeError as exc:
                print(f"case {i}: {exc}\n{source}")
                fail = 1
                continue
            got = subprocess.run(
                [str(root / "fuzz-bin")], stdout=subprocess.PIPE, text=True
            ).stdout
            if got != expected:
                fail = 1
                print(f"case {i}: MISMATCH\n{source}")
                print("--- expected (oracle) ---")
                print(expected)
                print("--- got ---")
                print(got)
            else:
                print(f"case {i}: ok ({len(got.splitlines())} lines)")
    print(f"FUZZ_FAIL={fail}")
    return fail


if __name__ == "__main__":
    sys.exit(main())
