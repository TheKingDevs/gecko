# geckols

A tiny Language Server for Gecko that exists for one thing: **syntax
highlighting in editors that support LSP semantic tokens**, notably the Replit
Project Editor.

It does not parse or type-check Gecko code. `gecko fmt` and `gecko build` remain
the source of truth for correctness.

## Replit setup

Create a `.replit` file at the repository root with this configuration
(it is not tracked in the repository):

```toml
onBoot = "test -x bin/geckols || (mkdir -p bin && go build -o bin/geckols tools/geckols/main.go)"

[languages.gecko]
pattern = "**/*.gk"
syntax = "go"

  [languages.gecko.languageServer]
  start = ["bin/geckols"]
```

- `pattern` associates every `.gk` file with the profile.
- `syntax = "go"` gives a usable baseline tokenizer (Gecko reuses much of Go's
  lexical shape).
- `start` launches this server; it replies to `initialize` advertising a
  semantic token provider and returns Gecko-specific tokens for each document.

On a new Replit environment the shell command in `onBoot` builds `bin/geckols`
once. To rebuild after editing this tool:

```sh
go build -o bin/geckols tools/geckols/main.go
```

In **User Settings → Code Editing**, keep **Semantic tokens** enabled so the
editor applies the server's tokens.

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
