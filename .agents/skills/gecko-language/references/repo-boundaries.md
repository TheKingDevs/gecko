# Repository Boundaries

| Path | What it is | Rules |
| --- | --- | --- |
| A user project with `gecko.json` | Gecko source | Full Gecko syntax from `syntax.md` |
| `examples/**/*.gk` | User-facing examples | Full Gecko syntax; `examples/check.sh` validates |
| `src/cmd/gecko/**`, `src/cmd/gpm/**`, `src/cmd/internal/**` | Native Gecko CLI/gpm | Full Gecko syntax, current style rules |
| `src/cmd/compile/internal/syntax/*.gk` | Production compiler frontend, migrated | Gecko syntax; parity gate `make check-migrated-frontend` |
| `src/<stdlib>/**/*.gk` | Migrated stdlib (332 packages plus `gecko/test` — 333 entries in `src/gecko/compiler/migrated-std.txt`) | Gecko syntax in the compatible subset; do not mass-rename |
| `src/gecko/compiler/overlay/**` | Stage0 bootstrap frontend + loader/driver mirroring GOROOT paths | Bootstrap only; production is the migrated frontend |
| Rest of `src/**`, `test/**` | Go-derived toolchain tree | Inherited conventions; comments in English, copyright by origin |

`AGENTS.md` in the repo root is the authority for architecture, gates and
conventions; read it before editing toolchain code.

## Facts that bite

- End users never need Go. `make dist` builds the self-contained
  distribution (`bin/gecko`, `bin/gpm`, `bin/gecko-lsp`, `libexec/gecko`);
  installed binaries discover their toolchain in standard locations, no
  `GECKO_HOME` needed.
- Clean checkout: `make bootstrap` once (pinned reference tree,
  `go1.28rc1`; stable Go 1.26.0+ + git + network), put
  `.bootstrap/go-tip/bin` on `PATH`, then `make dist`.
  With a previous distribution, `GKBOOTSTRAP=/path/to/distribution make
  build` skips the bootstrap. `make build` itself uses no Go.
- There is no root `go.mod`/`go.work`; `go test ./...` from the root does
  not work. Gates: `make test`, `examples/check.sh`, `make check-direct`,
  `make check-migrated-frontend`, `make migrate-check`, `make env-check`,
  `make security-check`, `make test-check`, `make std-test`,
  `make lsp-check`. `make build` produces `bin/gecko`, `bin/gpm` and
  `bin/gecko-lsp`.
- `bin/`, `dist/`, `pkg/`, `.gecko/`, `.bootstrap/` are ignored artifacts.
- User projects use `GK*` variables and `-os`/`-arch`, never `GO*`.
  `gecko env` prints `GKROOT`, `GKVERSION` and the `GK*` in effect.
- Comments are always in English (`//` short, `/** ... */` documentation),
  including inherited trees; exceptions are directives, license headers,
  generated files and fixtures. Copyright follows each file's origin:
  Gecko-created is 2026 Gecko Authors only, migrated/Go-derived
  carries the 2026 Gecko line and the original Go line, vendor keeps
  its holders. Examples carry no header.
- Audit/report files never enter the repo; reports live in chat.
- Branches are semantic without suffix (`fix`, `feat`, `docs`, `refactor`,
  `styles`, `test` for prototypes); `master` is final.

## Before editing a `.gk` file

1. User project, `examples/`, CLI/gpm or migrated frontend/stdlib: full
   Gecko syntax; validate with `gecko fmt`, the relevant gate above.
2. Overlay/stage0 or inherited toolchain: follow the surrounding code and
   `AGENTS.md`; a change to language behavior must land in the migrated
   frontend and keep the parity gate green.
3. Never move code between contexts without translating it deliberately.
