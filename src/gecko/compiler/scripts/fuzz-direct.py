#!/usr/bin/env python3
"""Differential smoke fuzz for the direct Gecko frontend.

For each deterministic generated program, build once with the direct compiler
and once with the legacy bridge, then compare stdout. This guards the AST
lowering and compound-assignment fold against semantic drift between the two
frontends. No Go source text is generated for the user program.
"""
import os
import pathlib
import random
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[4]
GECKO = ROOT / "bin" / "gecko"
SCRIPT = ROOT / "src" / "gecko" / "compiler" / "scripts" / "direct.sh"
CACHE = os.environ.get(
    "GECKO_DIRECT_CACHE",
    str(pathlib.Path(os.environ.get("XDG_CACHE_HOME", pathlib.Path.home() / ".cache")) / "gecko" / "direct"),
)
CASES = int(sys.argv[1]) if len(sys.argv) > 1 else 12
SEED = int(sys.argv[2]) if len(sys.argv) > 2 else 20261124
rng = random.Random(SEED)


def program(i: int) -> str:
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
        "\tdefault: {",
        '\t\tprintln("two")',
        "\t}",
        "\t}",
        "}",
        "",
    ]
    return "\n".join(lines)


def build(root: pathlib.Path, direct: bool, out: pathlib.Path) -> None:
    env = os.environ.copy()
    env["GKDIRECT"] = "1" if direct else "0"
    if direct:
        env["GECKO_DIRECT_SCRIPT"] = str(SCRIPT)
        env["GECKO_DIRECT_CACHE"] = CACHE
    proc = subprocess.run(
        [str(GECKO), "build", "-o", str(out), "."],
        cwd=root,
        env=env,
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
            source = program(i)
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
                build(root, True, root / "direct-bin")
                build(root, False, root / "bridge-bin")
            except RuntimeError as exc:
                print(f"case {i}: {exc}\n{source}")
                fail = 1
                continue
            direct = subprocess.run(
                [str(root / "direct-bin")], stdout=subprocess.PIPE, text=True
            ).stdout
            bridge = subprocess.run(
                [str(root / "bridge-bin")], stdout=subprocess.PIPE, text=True
            ).stdout
            if direct != bridge:
                fail = 1
                print(f"case {i}: MISMATCH\n{source}")
                print("--- direct ---")
                print(direct)
                print("--- bridge ---")
                print(bridge)
            else:
                print(f"case {i}: ok ({len(direct.splitlines())} lines)")
    print(f"FUZZ_FAIL={fail}")
    return fail


if __name__ == "__main__":
    sys.exit(main())
