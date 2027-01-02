# gecko-lsp

A [Language Server](https://microsoft.github.io/language-server-protocol/)
for Gecko: **diagnostics, hover, go-to-definition and semantic-token
highlighting** in any editor or client that speaks LSP.

Diagnostics are not a second analysis that could disagree with the
compiler. The server runs the same check as the terminal — the
sibling `gecko build -json` — and republishes its diagnostics
(schemaVersion 1, see `doc/gecko-diagnostics.md`) with their stable
codes, `expected`/`received`/`help` lines and UTF-16 positions.
`gecko build` remains the source of truth; the editor now shows
exactly what it says, as you type.

## Where to get it

`gecko-lsp` ships in the Gecko distribution as `bin/gecko-lsp` (next to
`bin/gecko` and `bin/gpm`), so an installed distribution needs no extra
build. From a source checkout, `make build` also produces `bin/gecko-lsp`,
or build it directly:

```sh
gecko build -o bin/gecko-lsp tools/gecko-lsp
```

Keep `gecko-lsp` next to `gecko`: diagnostics locate the CLI as the
sibling of the server executable, falling back to `gecko` on `PATH`.
The server speaks JSON-RPC 2.0 over stdio, so any LSP client can launch
`bin/gecko-lsp` as the language server command for `.gk` files. Keep
**semantic tokens** enabled in your editor so it applies the server's tokens.

## How diagnostics work

On open, edit and save (debounced, and a newer edit cancels the build
it supersedes), the server:

1. finds the project by walking up from the file to the nearest
   `gecko.json`, the same manifest search the CLI does;
2. mirrors the project into a private temporary directory and overlays
   the unsaved text of every open document in that project — your
   files on disk are never written;
3. runs `gecko build -json` in the mirror, reusing one output path per
   project so an unchanged program is not relinked;
4. publishes the diagnostics per file, converting the compiler's
   byte columns to LSP UTF-16 positions against the text the editor
   holds, and clearing files that no longer have any. Closing a
   document clears its diagnostics and re-checks through a remaining
   open document.

Because the real build runs, `"type": "common"` and `"type": "typed"`
projects, local imports, aliases and `source.root` all behave exactly
as they do in a terminal. The limits follow from the same design:

- Only packages reachable from the manifest's `main` entry are
  checked, because that is what `gecko build` compiles. An unimported
  library file reports no diagnostics until something imports it.
- A file with no `gecko.json` above it (or an unsaved buffer with no
  path) cannot be checked; the server publishes one warning saying so
  instead of guessing a project mode. Hover, definition and semantic
  tokens still work there.
- Symlinked directories are not followed into the mirror (a symlinked
  file is copied by content), non-source assets over 32 MiB and
  anything past a 256 MiB mirror budget are left behind, and a local
  dependency pointing outside the project root does not resolve
  inside the mirror.
- A check is a build: about a second with a warm cache. It runs in
  the background, so hover and highlighting stay responsive.

## Hover and go-to-definition

Both read one symbol table extracted from the open document and the
same-package sibling files beside it: top-level `func`, `class`,
`interface`, `enum`, `var`, `const`, `type` and imports; class and
interface members and enum variants; parameters, locals, `catch` and
loop binders. Hover shows the declaration as written — signature,
annotation and all — and definition jumps to it, including into a
sibling file of the same package and to a member or variant through a
selector (`person.greet()`, `Color.Green`).

The extraction is a token scan, not a second parser, and it does not
invent what it cannot see: no inferred types for unannotated
declarations, no resolution into imported packages (a selector on an
imported package, or an ambiguous member name shared by several
classes, resolves to the declarations it can see or to nothing), and
scope is approximated by declaration order. Builtin names (`bool`,
`println`, `null`, …) hover with the fact the language defines for
them; `boolean`, `nil` and `struct` hover with the spelling that
replaces them. The embed intrinsic hovers the same way: `include`
imported from `"embed"` shows its typed-const forms and pattern
rules, and `assets.exists(...)` on an embedded `embed.FS` shows its
`bool` contract — unless a declaration of your own named `include`
or `exists` is in scope, which wins.

## Editor setup

Point your editor's LSP configuration at the built binary for the `gecko`
language / `*.gk` files. Examples:

### Replit

Create a `.replit` file at the repository root with this configuration
(it is not tracked in the repository):

```toml
onBoot = "test -x bin/gecko-lsp || (mkdir -p bin && gecko build -o bin/gecko-lsp tools/gecko-lsp)"

[languages.gecko]
pattern = "**/*.gk"
syntax = "go"

  [languages.gecko.languageServer]
  start = ["bin/gecko-lsp"]
```

- `pattern` associates every `.gk` file with the profile.
- `syntax = "go"` gives a usable baseline tokenizer (Gecko reuses much of Go's
  lexical shape).
- `start` launches this server; it replies to `initialize` advertising
  full-document sync, hover, definition and a semantic token provider,
  and publishes diagnostics for each open document.

On a new Replit environment the shell command in `onBoot` builds
`bin/gecko-lsp` once. In **User Settings → Code Editing**, keep
**Semantic tokens** enabled.

## What gets highlighted

| Token class | Examples |
| --- | --- |
| Keyword | `if`, `else`, `for`, `while`, `switch`, `case`, `default`, `func`, `var`, `import`, `from`, `export`, `class`, `interface`, `enum`, `constructor`, `extends`, `override`, `super`, `this`, `new`, `try`, `catch`, `finally`, `throw`, `go`, `select`, `chan`, `in`, `of`, `range`, `return`, `public`, `private`, `protected`, `readonly`, `void` |
| Type | `string`, `int`, `number`, `bool`, `byte`, `rune`, `error`, `any` and the backing numeric spellings (`float64`, `int64`, …) |
| Function / method | declarations and calls, plus natives `print`, `println`, `quote`, `input`, `include`, `len`, `append`, `make`, `cap`, `copy`, `delete`, `close`, `panic`, `recover` |
| Class / interface / enum | names following `class`, `new`, `extends`, `interface`, `enum`; capitalized selector members highlight as enum members |
| Property | identifiers in `name: Type` positions and selector members |
| Comment / string / number / operator | literal syntax |

`boolean` and the uppercase aliases (`String`, `Number`, …) are compile
errors in Gecko, so they highlight as ordinary names, not types; a
contextual word used as a name (`var class = "turma"`) highlights as a
variable. Columns are UTF-16 code units throughout, so emoji and
accents before a token do not shift it.

## Protocol notes

- JSON-RPC 2.0 over stdio with `Content-Length` headers.
- Full-document sync (`textDocumentSync: 1`), `hoverProvider`,
  `definitionProvider` and a full semantic tokens provider.
- Handles `initialize`, `initialized`, `shutdown`, `exit`,
  `textDocument/didOpen`, `didChange`, `didSave`, `didClose`,
  `textDocument/hover`, `textDocument/definition` and
  `textDocument/semanticTokens/full`; publishes
  `textDocument/publishDiagnostics` with `source: "gecko"` and the
  stable diagnostic `code` when the CLI provides one.
- Token legend: the standard LSP semantic token types, plus four token
  modifiers (`declaration`, `definition`, `readonly`, `static`); no
  modifier is emitted yet, so no `tokenModifiers` bit is set on any token.
- `make lsp-check` runs the protocol test
  (`src/gecko/scripts/lsp-check.sh`) against the built binaries.
