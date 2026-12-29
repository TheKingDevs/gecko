# Contributing to Gecko

Gecko is an open source project maintained by TheKingDevs and authored by
alisson farias. It is the work of many contributors. We appreciate your help!

## Before filing an issue

If you are unsure whether you have found a bug, ask first in the
[discussions](https://github.com/TheKingDevs/gecko/discussions). If the
behavior is confirmed as a bug or issue, it can be re-raised in the issue
tracker at https://github.com/TheKingDevs/gecko/issues.

## Filing issues

Sensitive security-related issues must be reported privately through
https://github.com/TheKingDevs/gecko/security/advisories/new and must not be
filed as public issues.

When filing an issue, make sure to answer these five questions:

1. What version of Gecko are you using (`gecko version`)?
2. What operating system and processor architecture are you on (the host
   is in `gecko version` output; if cross-compiling, the target
   `GKOS`/`GKARCH`)?
3. What did you do?
4. What did you expect to see?
5. What did you see instead?

For change proposals, start a discussion first; confirmed bugs go to
https://github.com/TheKingDevs/gecko/issues.

## Contributing code

Read this repository's documentation under `doc/` and the build instructions
in the README before sending patches. A fresh user project manifest contains
only `name`, `version`, `description`, `main`, `type` and `scripts`; `dependencies` and
`devDependencies` are added by `gpm` after the first install (the latter only
with `-D`/`--save-dev`). Scripts run through `gpm run`, `gpm start`, `gpm dev`
and `gpm build`, never through `gecko`; `start`/`dev`/`build` are real
shorthands for the same-named scripts, while `test` has no shorthand — the
`test` script runs with `gpm run test`. Registry endpoints, cache and lockfile
locations are internal to Gecko. The standard library already ships as native
Gecko (332 packages plus `gecko/test`, see `doc/gecko-toolchain.md`); until Gecko has its own
registry, packages are resolved from the public Go module proxy and checksum
database, and
`gpm search` uses the pkg.go.dev search API. `gpm add` and `gpm install` both
accept `module`, `module@version`, `module@latest`, local directories
(`module=./lib`), git and tarball sources. `@latest` (or no version) is
only a request spelling: the concrete resolved version is written into
`gecko.json`, never a floating `latest`. Dependencies are locked in
`gecko-lock.json` after the first one of those commands.

From a clean checkout, build once with `make bootstrap`, put
`.bootstrap/go-tip/bin` on `PATH`, then `make dist` (the bootstrap
needs a stable Go 1.26.0 or newer, and a stable Go alone cannot build
the distribution; the preflights explain). With a
previous Gecko distribution, `GKBOOTSTRAP=/path/to/distribution make
build` skips the bootstrap entirely.

Run the gates for the area you touched; the full table is in
`doc/gecko-toolchain.md`. `make test` alone is only build + smoke, not
the suite. Toolchain/stdlib changes should pass the whole table,
including `make dist`, `make check-direct`, `make check-migrated-frontend`,
`make migrate-check`, `make std-test`, `make test-check`,
`make security-check`, `make env-check`, `make lsp-check` and
`examples/check.sh`. End users never need Go
installed; Go is used only by the internal bootstrap/packaging step.

Unless otherwise noted, the Gecko source files are distributed under the
BSD-style license found in the LICENSE file. Portions derived from the
upstream Go project (https://github.com/golang/go) remain under the original
copyright and license.
