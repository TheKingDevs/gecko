#!/usr/bin/env python3
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

"""Repeatable Go/Gecko benchmark used by CI.

Every fixture is built in Go and in Gecko common/typed modes. The binaries are
warmed up and then run in rotating interleaved order; RSS is sampled by a
background thread so polling never inflates the measured wall time. The report
records median/mean/stddev/p95/min latency and peak RSS, and checks identical
stdout. If a baseline is supplied, a median regression above --threshold-pct
fails the run.
"""
import argparse
import hashlib
import json
import os
import shutil
import statistics
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent
FIXTURES = ROOT / "fixtures"
GO_BIN = shutil.which("go") or "/usr/local/go/bin/go"


def measure(cmd, cwd):
    """Run one process, returning wall time in ms, peak RSS in KB and stdout."""
    start = time.perf_counter_ns()
    proc = subprocess.Popen(cmd, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    peak = 0
    stop = threading.Event()

    def sample_rss():
        nonlocal peak
        while not stop.is_set():
            try:
                status = Path(f"/proc/{proc.pid}/status").read_text()
                for line in status.splitlines():
                    if line.startswith("VmHWM:"):
                        peak = max(peak, int(line.split()[1]))
                        break
            except OSError:
                pass
            stop.wait(0.001)

    sampler = threading.Thread(target=sample_rss, daemon=True)
    sampler.start()
    out, err = proc.communicate()
    elapsed = (time.perf_counter_ns() - start) / 1e6
    stop.set()
    sampler.join(timeout=1)
    if proc.returncode != 0:
        raise RuntimeError((err + out).decode("utf-8", "replace")[:1000])
    return elapsed, peak, out


def percentile95(samples):
    ordered = sorted(samples)
    index = (len(ordered) - 1) * 0.95
    low = int(index)
    high = min(low + 1, len(ordered) - 1)
    return ordered[low] * (high - index) + ordered[high] * (index - low)


def summarize(samples, peaks, output):
    ordered = sorted(samples)
    return {
        "median_ms": round(statistics.median(samples), 3),
        "mean_ms": round(statistics.mean(samples), 3),
        "stdev_ms": round(statistics.pstdev(samples), 3),
        "p95_ms": round(percentile95(samples), 3),
        "min_ms": round(ordered[0], 3),
        "peak_kb": int(statistics.median(peaks)),
        "sha256": hashlib.sha256(output).hexdigest(),
    }


def rotate(names, i):
    offset = i % len(names)
    return names[offset:] + names[:offset]


def bench_set(specs, warmup, runs):
    """Benchmark all specs with interleaved, rotating execution order."""
    names = list(specs)
    data = {name: {"samples": [], "peaks": [], "output": b""} for name in names}
    for i in range(warmup):
        for name in rotate(names, i):
            measure(*specs[name])
    for i in range(runs):
        for name in rotate(names, i):
            elapsed, peak, output = measure(*specs[name])
            data[name]["samples"].append(elapsed)
            data[name]["peaks"].append(peak)
            data[name]["output"] = output
    return {
        name: summarize(data[name]["samples"], data[name]["peaks"], data[name]["output"])
        for name in names
    }


def build_gecko(src, mode, tmp, gecko):
    dest = tmp / f"gecko-{mode}"
    shutil.copytree(src, dest)
    cfg_path = dest / "gecko.json"
    cfg = json.loads(cfg_path.read_text())
    cfg["type"] = mode
    cfg_path.write_text(json.dumps(cfg))
    proc = subprocess.run(
        [gecko, "build", "-o", "app", "."],
        cwd=dest, capture_output=True, text=True,
    )
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr[-1000:])
    return dest


def load_baseline(path):
    if not path:
        return {}
    data = json.loads(Path(path).read_text())
    rows = data["results"] if isinstance(data, dict) else data
    return {row["fixture"]: row["modes"] for row in rows}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--gecko", default=str(ROOT.parent / "bin" / "gecko"))
    parser.add_argument("--warmup", type=int, default=int(os.environ.get("PERF_WARMUP", 5)))
    parser.add_argument("--runs", type=int, default=int(os.environ.get("PERF_RUNS", 60)))
    parser.add_argument("--threshold-pct", type=float, default=25.0)
    parser.add_argument("--baseline")
    parser.add_argument("--update-baseline")
    parser.add_argument("--output")
    args = parser.parse_args()

    gecko = str(Path(args.gecko).resolve())
    baseline = load_baseline(args.baseline)
    results = []
    failures = []

    for fixture in sorted(p for p in FIXTURES.iterdir() if p.is_dir()):
        go_src = fixture / "go"

        with tempfile.TemporaryDirectory(prefix="gecko-perf-") as tmpdir:
            tmp = Path(tmpdir)
            go_app = tmp / "go-app"
            subprocess.run([GO_BIN, "build", "-o", str(go_app), "."], cwd=go_src, check=True)
            common = build_gecko(fixture / "gecko", "common", tmp, gecko)
            typed = build_gecko(fixture / "gecko", "typed", tmp, gecko)
            stats = bench_set(
                {
                    "go": ([str(go_app)], tmp),
                    "common": ([str(common / "app")], common),
                    "typed": ([str(typed / "app")], typed),
                },
                args.warmup,
                args.runs,
            )
            row = {"fixture": fixture.name, "modes": stats}
            print(f"{fixture.name}: go={stats['go']['median_ms']:.3f}ms", flush=True)
            for mode in ("common", "typed"):
                stats[mode]["same_output"] = stats[mode]["sha256"] == stats["go"]["sha256"]
                print(
                    f"{fixture.name}: {mode}={stats[mode]['median_ms']:.3f}ms "
                    f"same_output={stats[mode]['same_output']}",
                    flush=True,
                )
                if not stats[mode]["same_output"]:
                    failures.append(f"{fixture.name}/{mode}: output differs from Go")

        if args.baseline and fixture.name in baseline:
            for mode, prior in baseline[fixture.name].items():
                current = row["modes"][mode]["median_ms"]
                limit = prior["median_ms"] * (1 + args.threshold_pct / 100)
                if current > limit:
                    failures.append(
                        f"{fixture.name}/{mode}: median {current:.3f}ms exceeds "
                        f"{limit:.3f}ms (baseline {prior['median_ms']:.3f}ms)"
                    )
        results.append(row)

    report = {
        "warmup": args.warmup,
        "runs": args.runs,
        "threshold_pct": args.threshold_pct,
        "results": results,
        "failures": failures,
    }
    text = json.dumps(report, indent=2) + "\n"
    if args.update_baseline:
        Path(args.update_baseline).write_text(text)
    if args.output:
        Path(args.output).write_text(text)
    if failures:
        for failure in failures:
            print(f"PERF FAIL: {failure}", file=sys.stderr)
        return 1
    print("perf: ok")
    return 0


if __name__ == "__main__":
    sys.exit(main())
