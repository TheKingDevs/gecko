# gecko-lsp

A tiny [Language Server](https://microsoft.github.io/language-server-protocol/)
for Gecko that exists for one thing: **syntax highlighting in any editor or
client that supports LSP semantic tokens**.

It does not parse or type-check Gecko code. `gecko fmt` and `gecko build`
remain the source of truth for correctness.

## Where to get it

`gecko-lsp` ships in the Gecko distribution as `bin/gecko-lsp` (next to
`bin/gecko` and `bin/gpm`), so an installed distribution needs no extra
build. From a source checkout, `make build` also produces `bin/gecko-lsp`,
or build it directly:

```sh
gecko build -o bin/gecko-lsp tools/gecko-lsp
```

The server speaks JSON-RPC 2.0 over stdio, so any LSP client can launch
`bin/gecko-lsp` as the language server command for `.gk` files. Keep
**semantic tokens** enabled in your editor so it applies the server's tokens.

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
- `start` launches this server; it replies to `initialize` advertising a
  semantic token provider and returns Gecko-specific tokens for each document.

On a new Replit environment the shell command in `onBoot` builds
`bin/gecko-lsp` once. In **User Settings → Code Editing**, keep
**Semantic tokens** enabled.

## What gets highlighted

| Token class | Examples |
| --- | --- |
| Keyword | `if`, `else`, `for`, `while`, `switch`, `case`, `default`, `func`, `var`, `import`, `from`, `export`, `class`, `constructor`, `extends`, `super`, `this`, `new`, `try`, `catch`, `finally`, `throw`, `go`, `select`, `range`, `return`, `public`, `private`, `protected`, `readonly` |
| Type | `string`, `int`, `number`, `boolean`, `String`, `Number`, `error`, `any` |
| Function | declarations/calls, plus natives `print`, `println`, `quote`, `input`, `len`, `append` |
| Class / interface | names following `class`, `new`, `interface` |
| Property | identifiers in `name: Type` positions |
| Comment / string / number / operator | literal syntax |

## Protocol notes

- JSON-RPC 2.0 over stdio with `Content-Length` headers.
- Full-document sync (`textDocumentSync: 1`).
- Handles `initialize`, `shutdown`, `exit`, `textDocument/didOpen`,
  `didChange`, `didClose` and `textDocument/semanticTokens/full`.
- Token legend: the standard LSP semantic token types; no modifiers are
  emitted yet, so no `tokenModifiers` bit is set.
