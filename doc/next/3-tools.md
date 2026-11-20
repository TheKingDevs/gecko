## Tools {#tools}

### gpm {#gpm}

`gpm add` and `gpm install` now use a pnpm-style report: a progress line,
a `Packages: +N` counter, a grouped `dependencies` / `devDependencies` summary
and a final timing line. When the lockfile and the package cache are already
current, `gpm install` reports `Lockfile is up to date` and `Already up to date`.

### Gecko command {#go-command}

### Cgo {#cgo}

### Vet {#vet}

The new [`scannererr`](https://github.com/TheKingDevs/gecko/golang.org/x/tools/go/analysis/passes/scannererr)
analyzer checks for failure to handle scanner errors after a loop
around [bufio.Scanner.Scan], which may cause scanning or I/O errors to
go unreported. <!-- /issue/17747/ -->

The [`sqlrowserr`](https://github.com/TheKingDevs/gecko/golang.org/x/tools/go/analysis/passes/sqlrowserr)
analyzer performs a similar check for loops around [sql.Rows.Next],
so that iteration errors are correctly distinguished from a smaller result.
