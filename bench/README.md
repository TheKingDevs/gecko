# Performance regression bench

`bench/perf.py` builds every fixture under `bench/fixtures/` as Go and as
Gecko in both `common` and `typed` modes. The suite covers the map-heavy
compute workload and a loopback HTTP request/response workload. Each binary is
warmed up, then all three are run in rotating interleaved order so scheduler
drift affects every mode equally. RSS is sampled by a background thread, never
inside the measured wall-clock region. The report records median, mean,
standard deviation, p95, minimum latency, peak RSS and the output SHA256.

Prerequisites: Go and Python 3 on `PATH` — Go builds the Go fixture
binaries the Gecko modes are compared against, and Python 3 runs
`bench/perf.py` itself. (The shipped Gecko distribution needs neither;
this bench is a repository gate, not a user build.)

Run locally:

```sh
make build
python3 bench/perf.py --gecko ./bin/gecko --baseline bench/baseline.json
```

Override sample counts with `PERF_WARMUP` and `PERF_RUNS`. The default is
5 warm-up runs and 60 measured runs. A median more than 25% above the
baseline (`--threshold-pct`) fails the command in any mode — Go,
Gecko `common` or Gecko `typed` alike; update the baseline only with
an intentional, reviewed performance change:

```sh
python3 bench/perf.py --gecko ./bin/gecko --update-baseline bench/baseline.json
```

The GitHub Actions workflow `.github/workflows/perf-regression.yml` runs this
check on pushes to `master`, pull requests and manual dispatch, and uploads
the generated report as an artifact.
