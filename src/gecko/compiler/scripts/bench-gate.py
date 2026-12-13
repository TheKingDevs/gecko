#!/usr/bin/env python3
"""Run the paired Go/Gecko benchmark and enforce the checked-in baseline.

Correctness is strict: every common/typed mode must produce the same SHA256 as
its Go reference and as the baseline. Runtime and peak memory use a small,
documented tolerance because process timing is noisy. The separate
`examples/check.sh` gate remains the zero-tolerance no-slower-than-Go rule.
"""
import argparse
import json
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
DEFAULT_BASELINE = ROOT / "src" / "gecko" / "compiler" / "bench-baseline.json"
DEFAULT_REPORT = ROOT / "src" / "gecko" / "compiler" / "bench-report.json"
DEFAULT_PROJECTS = HERE.parents[2] / "workspace" / "projects" / "gecko"
MODES = ("common", "typed")


def check(report, baseline, tolerance, mem_tolerance):
    failures = []
    baseline_by_project = {item["project"]: item["modes"] for item in baseline}
    for item in report:
        modes = item["modes"]
        for mode in MODES:
            stats = modes[mode]
            prefix = f"{item['project']}/{mode}"
            if not stats.get("same_output"):
                failures.append(f"{prefix}: output differs from Go")
            old = baseline_by_project.get(item["project"], {}).get(mode)
            if old is None:
                failures.append(f"{prefix}: missing baseline")
                continue
            if stats["sha256"] != old["sha256"]:
                failures.append(f"{prefix}: SHA256 changed from baseline")
            for key in ("median_ms", "mean_ms"):
                limit = max(0.25, old[key] * tolerance)
                if stats[key] > old[key] + limit:
                    failures.append(
                        f"{prefix}: {key[:-3]} {stats[key]:.3f}ms exceeds "
                        f"baseline {old[key]:.3f}ms + {limit:.3f}ms"
                    )
            mem_limit = max(1024, old["peak_kb"] * mem_tolerance)
            if stats["peak_kb"] > mem_limit:
                failures.append(
                    f"{prefix}: peak {stats['peak_kb']}KB exceeds baseline "
                    f"{old['peak_kb']}KB x {mem_tolerance:g}"
                )
    return failures


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--gecko", default=str(ROOT / "bin" / "gecko"))
    parser.add_argument("--projects", default=str(DEFAULT_PROJECTS))
    parser.add_argument("--baseline", default=str(DEFAULT_BASELINE))
    parser.add_argument("--report", default=str(DEFAULT_REPORT))
    parser.add_argument("--warmup", type=int, default=5)
    parser.add_argument("--runs", type=int, default=60)
    parser.add_argument("--tolerance", type=float, default=0.10)
    parser.add_argument("--mem-tolerance", type=float, default=1.25)
    args = parser.parse_args()

    baseline = json.loads(Path(args.baseline).read_text())
    with tempfile.TemporaryDirectory(prefix="gecko-bench-gate-") as tmpdir:
        raw = Path(tmpdir) / "bench.json"
        subprocess.run(
            [
                sys.executable, str(HERE / "bench_projects.py"),
                "--gecko", str(Path(args.gecko).resolve()),
                "--projects", str(Path(args.projects).resolve()),
                "--warmup", str(args.warmup),
                "--runs", str(args.runs),
                "--output", str(raw),
            ],
            check=True,
        )
        report = json.loads(raw.read_text())

    failures = check(report, baseline, args.tolerance, args.mem_tolerance)
    Path(args.report).write_text(json.dumps(report, indent=2) + "\n")
    for failure in failures:
        print(f"BENCH_FAIL: {failure}")
    if failures:
        raise SystemExit(1)
    print(
        f"BENCH_GATE_OK projects={len(report)} "
        f"tolerance={args.tolerance:g} mem_tolerance={args.mem_tolerance:g}"
    )


if __name__ == "__main__":
    main()
