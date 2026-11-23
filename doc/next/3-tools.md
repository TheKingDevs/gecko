## Tools {#tools}

### gpm {#gpm}

`gpm add` and `gpm install` now use a compact progress report: a progress line,
a `Packages: +N` counter, a grouped `dependencies` / `devDependencies` summary
and a final timing line. The progress line is redrawn in place on a terminal
and updated after each resolve and install. Redirected output stays plain for
logs. Colors follow the terminal by default; `GPM_COLOR=always`,
`GPM_COLOR=never`, `NO_COLOR` and `FORCE_COLOR` override that choice.

When the lockfile and the package cache are already current, `gpm install`
reports `Lockfile is up to date` and `Already up to date`. Run
`scripts/gpm-progress-demo.sh` to see the live progress line in a pseudo-terminal.

`gpm search` and `gpm info` are discovery commands and no longer require a
`gecko.json`; they work from any directory. They still use declared, locked and
cached packages as a local fallback when a project is present and the registry
is unavailable.

`gpm verify` now audits locked registry versions against the OSV advisory
database after checking checksums. Local, source-checked and placeholder
versions are skipped because they have no meaningful public advisory lookup.
Results are printed in a boxed summary with severity, fixed version and
advisory link. Advisory lookups are best effort: checksum verification still
succeeds when OSV is unavailable, and a warning is included in the report.

### Gecko command {#go-command}

`gecko.json` accepts a `"type"` field with value `"typed"` or `"common"`.
`"typed"` makes `gecko build` and `gecko run` require explicit types for
inferred local/top-level declarations and arrow parameters. `"common"`
preserves inference and is the default when the field is absent. An invalid
value fails with `invalid type %q in <manifest>: use "typed" or "common"` in
both `gecko` and `gpm`. `gpm init` writes `"type": "common"`.

`gecko fmt` is independent of this setting: it never expands shorthand array,
map or object literals, so formatting remains byte-for-byte idempotent in both
modes.

### Cgo {#cgo}

### Vet {#vet}

The new [`scannererr`](https://github.com/TheKingDevs/gecko/golang.org/x/tools/go/analysis/passes/scannererr)
analyzer checks for failure to handle scanner errors after a loop
around [bufio.Scanner.Scan], which may cause scanning or I/O errors to
go unreported. <!-- /issue/17747/ -->

The [`sqlrowserr`](https://github.com/TheKingDevs/gecko/golang.org/x/tools/go/analysis/passes/sqlrowserr)
analyzer performs a similar check for loops around [sql.Rows.Next],
so that iteration errors are correctly distinguished from a smaller result.
