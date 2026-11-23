# AGENTS.md

## What this repo actually is

- Gecko is a reskinned fork of the Go toolchain. Most of `src/` is Go source with mechanically renamed identifiers (`.gk` files, `gkroot`, `cmd/gecko`, `internal/gk*`). Do not "fix" those renames.
- The CLI sources under `cmd/gecko/` and `cmd/gpm/` are native Gecko now. `scripts/build-gecko.sh` lowers them with the frozen frontend seed (`scripts/gkbuild.go` + `scripts/bootstrap/`) and builds the generated Go in a temp dir with a throwaway `go.mod`.
- `scripts/bootstrap/frontend/` and `scripts/bootstrap/syntax/` are frozen bootstrap helpers used by `gkbuild`; they are not user-facing examples.
- The CLI sources import each other as `gecko/cmd/...`: `scripts/build-gecko.sh` builds them in a throwaway module named `gecko`. Keep user-project `gecko.local/<name>/...` resolution in `project.gk` unchanged.
- The final binaries are built with `go` from **PATH**, not the vendored `.bootstrap/go/bin/go`.
- There is no root `go.mod` or `go.work`; `go test ./...` from the repo root does not work.

## Build and test

- `make build` → `bin/gecko` + `bin/gpm` v1.0.0 (needs Go on PATH). `bin/`, `pkg/`, `.gecko/` and `.bootstrap/` are gitignored artifacts — rebuild instead of debugging stale binaries.
- `make test` = `build` + `smoke`. Smoke drives `gecko run/build` and `gpm init/add/install/verify/script` flows in temp dirs. `make build-cross` cross-compiles both tools for linux/darwin/windows × amd64/arm64 via `GKOS`/`GKARCH`.
- `test/README.md` documents `bin/gecko test …`, but the built `gecko` only has `build`, `run`, `env`, `version`, `help` — there is no `test` subcommand. That doc is stale.
- `src/all.bash` / `src/run.bash` are the Go-derived toolchain harness and require `GKROOT/src` as cwd; `make test` does not run them.

## Toolchain and env

- Gecko env vars are `GK*` and map 1:1 to Go's: `GKOS`→`GOOS`, `GKARCH`→`GOARCH`, `GKTOOLCHAIN`→`GOTOOLCHAIN`, `GKFLAGS`→`GOFLAGS`, … `gecko env` prints the mapping. `GKDEBUG=gomod` enables the compiler's go.mod debug path.
- `GKTOOLCHAIN` defaults to `auto`; `findGo` falls back to `go` on PATH and only then errors with "install Go or set GKTOOLCHAIN".

## Manifests and packages

- Every `gpm` command except `version`/`help` requires `gecko.json`. A fresh manifest has only `name`, `version`, `description`, `main`, `scripts`; `dependencies`/`devDependencies` are written by `gpm`, not by hand (`-D` → dev).
- Scripts run via `gpm run|start|dev|build`, never `gecko`. `start`/`dev`/`build` are manifest script names, not real subcommands — they are absent from `gpm help`.
- `gecko build` always reads `gecko.json` and applies `gecko-lock.json` when present. `gpm add`/`install` accept `module`, `module@version`, `module@latest`; the first one creates the lockfile.
- Optional `"source": { "root": "src" }` makes the source root the generated module root: local imports use the sanitized manifest name (`pgk`, `pgk/models`) and plain `gecko build`/`run` discovers that tree. Without it, `gecko.local/<name>/...` and all module imports are unchanged.
- Packages resolve from the public Go module proxy/checksum DB; `gpm search` uses the pkg.go.dev search API. Registry endpoints, cache and lockfile locations are internal — don't add config knobs for them.

## Repo conventions that bite

- PRs are imported into Gerrit: title `package: lowercase verb phrase`, ideally ≤72 chars, no Markdown; body wrapped ~72; `Fixes #1234` / `Updates #1234`. Target branch is `master` (`codereview.cfg`).
- Release notes go in `doc/next/**` files; do **not** add `RELNOTE=yes` comments. Each `api/next` entry needs a matching `doc/next/*stdlib/*minor` file.
- `src/simd/AGENTS.md` governs generated SIMD files: check `head -1 | grep 'Code generated'` before reading, and sample stanzas instead of reading generated files end to end.

## OpenCode / LSP in this workspace

- `opencode.json` runs gopls with `GOEXPERIMENT=greenteagc`, `GOFLAGS=-buildvcs=false`, and `-tags=netgo,osusergo`. gopls must be on PATH (installed under `~/.config/npm/node_global/bin`).
- gopls matches only the **last** dot-segment of setting names and rejects duplicates: use `diagnosticsDelay`, `analyses`, `local` — not `diagnostics.delay`, `diagnostics.analyses`, `formatting.local`.
