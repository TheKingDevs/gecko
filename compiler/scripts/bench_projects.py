#!/usr/bin/env python3
"""Compare paired Go/Gecko projects across Gecko common and typed modes.

This is a self-contained copy of the workspace benchmark harness. It is kept
under compiler/ so CI can reproduce the numbers without depending on files
outside the repository. Every Gecko build is forced through the direct path:
a bridge fallback is treated as a failure.

Timing is wall-clock around process start/exit only. RSS is sampled by a
background thread so the polling never inflates the measured latency. All
binaries are run in rotating order within each round so scheduler drift and
warm caches affect every mode equally.
"""
import argparse
import hashlib
import json
import os
import shutil
import statistics
import subprocess
import tempfile
import threading
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
DEFAULT_PROJECTS = HERE.parents[2] / "workspace" / "projects" / "gecko"
WARMUP = 5
RUNS = 60


def measure(cmd, cwd=None):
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
        raise RuntimeError((err + out).decode("utf-8", "replace")[:500])
    return elapsed, peak, out


def summarize(samples, peaks, output):
    ordered = sorted(samples)
    index = (len(ordered) - 1) * 95 / 100
    low = int(index)
    high = min(low + 1, len(ordered) - 1)
    p95 = ordered[low] * (high - index) + ordered[high] * (index - low)
    return {
        "median_ms": round(statistics.median(samples), 3),
        "mean_ms": round(statistics.mean(samples), 3),
        "stdev_ms": round(statistics.pstdev(samples), 3),
        "p95_ms": round(p95, 3),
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


def build_gecko_mode(src, mode, tmp, gecko):
    dest = tmp / f"gecko-{mode}"
    shutil.copytree(src, dest)
    cfg_path = dest / "gecko.json"
    cfg = json.loads(cfg_path.read_text())
    cfg["type"] = mode
    cfg_path.write_text(json.dumps(cfg))
    env = dict(os.environ, GKDEBUG="direct")
    proc = subprocess.run(
        [gecko, "build", "-o", "app", "."],
        cwd=dest, capture_output=True, text=True, env=env,
    )
    if proc.returncode != 0 or "direct build failed" in proc.stderr:
        raise RuntimeError((proc.stderr + proc.stdout)[-1000:])
    return dest


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--gecko", required=True, help="path to built gecko binary")
    parser.add_argument("--projects", default=str(DEFAULT_PROJECTS), help="directory with numbered Go/Gecko project pairs")
    parser.add_argument("--warmup", type=int, default=WARMUP)
    parser.add_argument("--runs", type=int, default=RUNS)
    parser.add_argument("--output", required=True, help="JSON report path")
    args = parser.parse_args()
    gecko = str(Path(args.gecko).resolve())

    projects = Path(args.projects).resolve()
    if not projects.is_dir():
        raise SystemExit(f"benchmark projects directory not found: {projects}")

    results = []
    for project in sorted(p for p in projects.iterdir() if p.is_dir() and p.name[:2].isdigit()):
        with tempfile.TemporaryDirectory(prefix="gecko-bench-") as tmpdir:
            tmp = Path(tmpdir)
            subprocess.run(["go", "build", "-o", "app", "."], cwd=project / "go", check=True)
            common = build_gecko_mode(project / "gecko", "common", tmp, gecko)
            typed = build_gecko_mode(project / "gecko", "typed", tmp, gecko)
            stats = bench_set(
                {
                    "go": ([str(project / "go" / "app")], project / "go"),
                    "common": ([str(common / "app")], common),
                    "typed": ([str(typed / "app")], typed),
                },
                args.warmup,
                args.runs,
            )
            go_hash = stats["go"]["sha256"]
            for mode in ("common", "typed"):
                stats[mode]["same_output"] = stats[mode]["sha256"] == go_hash
            results.append({"project": project.name, "modes": stats})
            print(
                f"{project.name}: go={stats['go']['median_ms']:.3f} "
                f"common={stats['common']['median_ms']:.3f} "
                f"typed={stats['typed']['median_ms']:.3f}",
                flush=True,
            )
    Path(args.output).write_text(json.dumps(results, indent=2) + "\n")
    print(f"wrote {args.output}")


if __name__ == "__main__":
    main()
