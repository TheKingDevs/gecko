# Gecko Diagnostics and Fixes

Gecko reports errors as a single headline plus one location pointer.
Categorized diagnostics carry their stable code in the headline;
uncategorized ones render plain:

```text
gecko: error[GKxxxx]: message
  --> main.gk:LINE:COLUMN
gecko: error: message
  --> main.gk:LINE:COLUMN
```

The `gecko:` prefix comes from the CLI wrapper. The path appears once in the
pointer, shortened relative to the working directory, and the message is never
repeated below the frame. Frontend errors add a numbered source frame with
carets under the offending span:

```text
gecko: error[GK1024]: incompatible types in x
  --> main.gk:4:18
     |
  02 |
  03 | func main() {
> 04 |     var x: string = 19;
     |                     ^^
  05 |     println(x)
  06 | }
     |
expected: string
received: int
help: convert the value to a string, for example with a template string, or change the declared type
```

When output is a TTY or color is forced, the CLI prefix and line marker are
bold/bright red, typed labels are bright magenta, hints are bright green, the
pointer is bright cyan, the path is underlined cyan, positions and strings are
yellow, context line numbers and punctuation are gray/dim, Gecko keywords are
blue, types and numbers are cyan, the offending span is bold red, and the
carets are bright red. Redirected output is plain. `GECKO_COLOR=always` and
`GECKO_COLOR=never` override `NO_COLOR`/`FORCE_COLOR`. The first error is
usually the only one worth fixing; later errors are often cascades.

## Stable codes and `-json`

A code names a category, not one message, and stays put when the
wording is rewritten. The catalog has 16 codes today (full contract in
`doc/gecko-diagnostics.md`):

| Code | Category |
| --- | --- |
| `GK1001` | syntax (not Gecko syntax) |
| `GK1002` | undefined name |
| `GK1003` | null-safety (unguarded possibly-null use; `null` where only an optional fits) |
| `GK1004` | invalid enum (non-exhaustive switch, missing/duplicate/valued variant) |
| `GK1005` | invalid export |
| `GK1006` | wrong arity |
| `GK1007` | missing or inaccessible member |
| `GK1008` | `boolean` spelling (the only name is `bool`) |
| `GK1009` | legacy loop form |
| `GK1010` | unresolved or unused import |
| `GK1011` | redeclaration or duplicate |
| `GK1012` | assignment to `const`, a `readonly` field or a non-variable |
| `GK1013` | invalid conversion |
| `GK1014` | missing or invalid return |
| `GK1015` | `void` value used as a value |
| `GK1024` | incompatible types |

`GK1016`–`GK1023` are unassigned: the gap is not a category and no
diagnostic emits a number from that range today. Categories with no
clear shape yet (typed-mode explicit-type demands, GkDoc divergence,
declared-and-unused, manifest errors) render without a code — plain
`error:` in text, no `code` field in JSON.

`gecko build -json`, `gecko run -json` and `gecko test -json` print
one JSON object per diagnostic, one per line, on stderr, and nothing
else in place of the diagnostic; the exit code is the same as the text
form. In `gecko test` only compile diagnostics become JSON (test
results stay text); in `gecko run`, everything after `--` belongs to
the program. Fields (`schemaVersion` 1): `severity` and `message`
always; `code` only where the category has one; `file`/`line`/`column`
(1-based) and `endColumn` (just past the underlined span) when there
is a position; `expected`/`received` only on known type mismatches;
`help` only when there is a concrete fix to teach. Within a version,
fields are only added. Text caps at 20 diagnostics; JSON emits all of
them.

## Gecko frontend diagnostics

These come from Gecko's own parser and are fixed by changing the Gecko syntax.
The payloads below are asserted by `examples/check.sh` and documented in
`doc/gecko-syntax.md`.

| Diagnostic (payload) | Cause | Fix |
| --- | --- | --- |
| `if requires parentheses: use if (...) { ... }` | `if x {` or `else if x {` | `if (x) {`, `else if (x) {` |
| `for requires parentheses: use for (...) { ... }` | `for i = 0; ... {` | `for (i = 0; ...) {` |
| `while requires parentheses: use while (...) { ... }` | `while x {` | `while (x) {` |
| `switch requires parentheses: use switch (...) { ... }` | `switch x {` | `switch (x) {`; no-tag is `switch () {` |
| `':=' is not Gecko syntax: use 'var name = value'` | A short declaration in any position, including range headers | `var name = value`; declare with `var name = value`; loop headers take bare names or `var` |
| `variable types require ':': use 'n: Type'` | `var n int` | `var n: int` |
| `parameter requires ':': use 'name: Type'` | `func f(a int)` | `func f(a: int)` |
| `function results require ':': use '): Type'` | `func f() int` | `func f(): int` |
| `expected ':' after field "name"` | A class or interface field lacks `:` | `name: Type` |
| `'struct' is not Gecko syntax: use 'interface Name { Field: Type }'` | `type Point struct { X: int }` | `interface Point { X: int }` (PascalCase) |
| `interface name must be PascalCase: use 'interface User'` | A lowercase interface declaration name | `interface User { ... }` / `interface ValidationError { ... }` |
| `class name must be PascalCase: use 'class Person'` | A lowercase class declaration name | `class Person { ... }` |
| `parent class name must be PascalCase: use 'class Animal'` | A lowercase parent in `extends` | `class Dog extends Animal { ... }` |
| `case clause requires a braced block: use case <expr>: { ... }` | `case 1: doThing()` | `case 1: { ... }` |
| `default clause requires a braced block: use default { ... }` | `default doThing()` | `default { ... }` |
| `public case is not supported: use case <expr>: { ... }` | `public case 1:` | Use a plain `case` with a braced block |
| `private case is not supported: use case <expr>: { ... }` | `private case 1:` | Use a plain `case` with a braced block |
| `switch declarations must be var statements: use 'var name = value' before the first case` | A non-`var` statement before the first `case` | Remove it or move it into a clause; declare shared values with `var` |
| `switch variable "label" is already declared in this switch` | Two shared `var label` declarations in one switch | Rename one declaration |
| `catch is only valid after try` | A bare `catch (e)` | Put it after a `try { ... }` block |
| `finally is only valid after try` | A bare `finally` | Put it after a `try { ... }` block |
| `try requires catch or finally` | `try { ... }` with no handler | Add `catch (e) { ... }`, `finally { ... }`, or both |
| `arrow requires a braced block: use => { ... }` | `(v: int) => v * 2` | `(v: int) => { return v * 2 }` |
| `arrow requires a parameter list: use (v: int) => { ... }` | An arrow without `(...)` | Add the parameter list, even if empty: `() => { ... }` |
| `empty template expression` | `` `${}` `` | Put an expression inside `${...}` |
| `import name list cannot be empty` | `import { } from "fmt"` | Name at least one binding, or use `import fmt from "fmt"` |
| `invalid import syntax` | Malformed ES import, e.g. `import { a } os` (missing `from`) | Use one of the forms in `syntax.md` |
| `go-style imports are not supported: use import name from "module"` | A bare quoted module path or an aliased Go-style import after `import` | Use an ES-style default import, e.g. `import fmt from "fmt"` |
| `grouped imports are not supported: use import name from "module"` | A parenthesized group of import paths | Use one ES-style `from` import per module |
| `super requires a class with extends` | `super(...)` in a class without `extends` | Add `extends`, or remove `super` |
| `super is only valid in a constructor` | `super(...)` in a regular method | Move it to the constructor |
| `export list cannot be empty` | `export { }` | Name at least one declaration, or remove `export` |
| `cannot export interface field "name" directly: use 'export { User }'` | `export name` where `name` is a field of `interface User` | Remove the field export; PascalCase `User` and its fields are visible as written |
| `error[GK1024]: incompatible types in x` | A focused common-mode `var`/`const` initializer disagrees with its explicit primitive type | Follow the `expected`/`received`/`help` lines; the source frame underlines the value |
| `GkDoc @param "wrong" does not match a parameter in Auth` | A GkDoc `@param` names no parameter of the following declaration | Use a real parameter name |
| `GkDoc @param type "Bogus" is not a valid Gecko type` | A GkDoc type is unknown or malformed | Use a Gecko/Go type or a declared, qualified type |
| `GkDoc @param "name" type does not match Auth: expected string, got float64` | A GkDoc type disagrees with an explicit annotation | Make the tag and signature agree |

### Additional exact frontend payloads

These are emitted by `src/cmd/gecko/internal/gkfrontend` but are not individually asserted
by `examples/check.sh`. They matter when a translation leaks Go/TypeScript
habits:

| Payload | Cause / fix |
| --- | --- |
| `missing ':' after case` / `missing ':' after default` | A `case`/`default` clause without `:` |
| `case is only valid inside switch or select` / `default is only valid inside switch or select` | Move the clause into a `switch`/`select` |
| `%s case is not supported: use case <expr>: { ... }` | `public`/`private` before a clause | Use a plain braced `case`/`default` |
| `switch variable requires a name` | A shared declaration with no identifier | Give it a name |
| `switch declarations cannot be grouped: use one 'var name = value' per line` | A grouped shared declaration | Split it into single `var` statements |
| `switch variable cannot be '_'` | `var _ = ...` before the first case | Give the shared value a real identifier |
| `switch supports one variable per declaration: use separate 'var' statements` | Comma-separated shared names | Split them into separate declarations |
| `typed mode requires explicit types: use 'label: Type'` | An untyped shared `var` in `typed` mode | Add the Gecko type annotation |
| `switch variable %q is already declared in this switch` | Duplicate shared names | Rename one declaration |
| `<word> is only valid as a statement, not inside a function literal` | `try`, `catch`, `finally`, or `throw` inside a `func`/arrow literal; restructure |
| `catch requires one variable name: use catch (e)` / `catch accepts a single variable name` | Use exactly one untyped identifier in `catch (...)` |
| `try requires a braced block: use try { ... }` / `catch requires a braced block: use catch (e) { ... }` / `finally requires a braced block: use finally { ... }` | Brace every block |
| `duplicate or misplaced %s clause in try` | Reorder the `try`/`catch`/`finally` clauses |
| `throw requires an expression` | Give `throw` a value |
| `type parameters require ':': use 'T: Constraint'` / `type parameter requires ':': use '[T: any]'` | Annotate generic parameters |
| `named results require ':': use 'name: Type'` | Annotate named results |
| `method results require ':': use '): Type'` | Annotate method results |
| `arrow results require ':': use '): Type'` / `missing type after ':' for arrow result` | Annotate typed arrow results |
| `unterminated arrow block` | Close the arrow's `{ ... }` |
| `unterminated template expression` / `unterminated template string` | Close `${...}` or the backtick string |
| `import requires a module path` / `import requires 'from "module"'` / `import path must be a non-empty string literal` | Use a valid import form |
| `import name requires an identifier` / `invalid import syntax: use import x, { a, b } from "module"` | Fix ES import syntax |
| `duplicate import name %q` / `%q and %q both map to Go name %q` | Rename the conflicting bindings |
| `export requires a name or a braced list` / `expected a name in export list` | Supply a name to `export` |
| `class %s already has a constructor` / `constructor cannot declare a result` | One braced constructor, no result type |
| `variable types require ':': use '%s: Type'` | The payload includes the offending variable name, e.g. `use 'n: Type'` |
| `typed mode requires explicit types: use '%s: Type'` | An untyped constructor, method, or top-level function parameter in typed mode; payload includes the parameter name |
| `typed mode requires explicit types: use '): Type'` | A typed-mode function or method that returns a value without a result annotation; `void` may be explicit and needs no value |
| `GkDoc @param requires a name: use @param { Type } name - description` | A GkDoc `@param` tag without a name | Add the parameter name |
| `GkDoc @param %q requires a type: use @param { Type } %s` | A GkDoc `@param` name without `{ Type }` | Add a braced Gecko type |
| `GkDoc @param %q is documented more than once in %s` | Duplicate `@param` tags for one parameter | Keep one tag per parameter |

Several `examples/check.sh` assertions are **prefixes** of the full payload
(for example `expected ':' after field` and the quoted `'struct' is not Gecko
syntax`); the table above gives the complete form.

### `include` (embed) diagnostics

Embedding is a typed package-level `const` (see `syntax.md`, Native
builtins); these payloads name the form that replaces the Go habit:

| Payload | Cause / fix |
| --- | --- |
| `embed.include is not the intrinsic: import it by name, import embed, { include } from "embed", then write const name: embed.FS = include("assets")` | A selector call instead of the named import; import `include` by name (alias is free) |
| `include is only valid as a typed package-level const: write const name: []byte = include("assets/logo.png"), const name: string = include("templates/home.html") or const name: embed.FS = include("assets")` | A local declaration or a `var`; move it to package level as an annotated `const` |
| `include requires an annotated type of []byte, string or embed.FS: write const x: []byte = include("assets/logo.png"), const x: string = include("templates/home.html") or const x: embed.FS = include("assets")` | The `const` has no annotation; the annotation decides the representation, so it is mandatory |
| `include for x takes exactly one pattern with type bytes: use embed.FS to embed several patterns` | Several patterns under `[]byte` (likewise `string`); one pattern matching one file, or switch the annotation to `embed.FS` |
| `invalid include pattern "../secret.txt" in x: use a canonical relative path like "assets/logo.png" or "assets/*.png", with no leading or trailing slash, no "." or ".." element and no backslash` | A non-canonical pattern; patterns are literal and package-relative, nothing is normalized silently |
| `embed pattern "missing.html" in <file> matched no files` | The pattern matches nothing (or only a symlink); fix the path — every pattern must match at least one file or non-empty directory |
| `refusing embed pattern ".env" in <file>: it matches credential file ".env", which is never embedded; remove the pattern` | A credential file matched directly, by glob or through `all:`; remove the pattern — credential files are never embedded |

Diagnostics apply inside function literals too: an unparenthesized `if` or a
bare `catch` inside `func() { ... }` is still rejected.

Exact headline/pointer pairs asserted by `examples/check.sh` (all sources are
copied to `main.gk` in a temp project):

```text
gecko: error: if requires parentheses: use if (...) { ... }
  --> main.gk:4:2
gecko: error: case clause requires a braced block: use case <expr>: { ... }
  --> main.gk:6:3
gecko: error: ':=' is not Gecko syntax: use 'var name = value'
  --> main.gk:4:4
gecko: error: super requires a class with extends
  --> main.gk:6:3
gecko: error: expected ':' after field "name"
  --> main.gk:4:7
gecko: error: export list cannot be empty
  --> main.gk:3:10
gecko: error: if requires parentheses: use if (...) { ... }
  --> main.gk:5:3
gecko: error: while requires parentheses: use while (...) { ... }
  --> main.gk:5:3
gecko: error: ':=' is not Gecko syntax: use 'var name = value'
  --> main.gk:5:12
gecko: error: default clause requires a braced block: use default { ... }
  --> main.gk:9:3
gecko: error: variable types require ':': use 'n: Type'
  --> main.gk:4:8
gecko: error: parameter requires ':': use 'name: Type'
  --> main.gk:3:13
gecko: error: function results require ':': use '): Type'
  --> main.gk:3:15
gecko: error: 'struct' is not Gecko syntax: use 'interface Name { Field: Type }'
  --> main.gk:3:12
gecko: error: empty template expression
  --> main.gk:4:13
gecko: error: catch is only valid after try
  --> main.gk:4:2
gecko: error: try requires catch or finally
  --> main.gk:4:2
gecko: error: arrow requires a braced block: use => { ... }
  --> main.gk:4:19
gecko: error: import name list cannot be empty
  --> main.gk:3:8
gecko: error: invalid import syntax
  --> main.gk:3:8
gecko: error: go-style imports are not supported: use import name from "module"
  --> main.gk:3:8
gecko: error: grouped imports are not supported: use import name from "module"
  --> main.gk:3:8
gecko: error: interface name must be PascalCase: use 'interface User'
  --> main.gk:3:11
gecko: error: class name must be PascalCase: use 'class Person'
  --> main.gk:3:7
gecko: error: parent class name must be PascalCase: use 'class Animal'
  --> main.gk:3:19
gecko: error: shorthand object entries require ':': use name: value
  --> main.gk:4:13
gecko: error: typed mode requires explicit types: use 'name: Type'
  --> main.gk:4:11
gecko: error: typed mode requires explicit types: use 'v: Type'
  --> main.gk:4:4
gecko: error: typed mode requires explicit types: use 'name: Type'
  --> main.gk:4:14
gecko: error: typed mode requires explicit types: use 'value: Type'
  --> main.gk:4:8
gecko: error: typed mode requires explicit types: use '): Type'
  --> main.gk:4:2
gecko: error: typed mode requires explicit types: use 'name: Type'
  --> main.gk:3:11
gecko: error: typed mode requires explicit types: use '): Type'
  --> main.gk:3:1
gecko: error[GK1024]: incompatible types in x
  --> main.gk:4:18
gecko: error: GkDoc @param "wrong" does not match a parameter in Auth
  --> main.gk:4:22
gecko: error: GkDoc @param type "Bogus" is not a valid Gecko type
  --> main.gk:4:13
gecko: error: GkDoc @param "name" type does not match Auth: expected string, got float64
  --> main.gk:4:13
```

Manifest `type` validation is not a source-position diagnostic; both tools report
`invalid type %q in <manifest>: use "typed" or "common"`.

## Compiler diagnostics that signal Gecko misuse

These pass the frontend and fail in the compiler. They are almost
always caused by a Go habit or a visibility mistake, not by a missing
compiler feature.

| Diagnostic | Cause | Fix |
| --- | --- | --- |
| `error[GK1013]: cannot convert "Ana" to model.Person: it is string` | Bare `model.Person(...)` across packages | Construct with `new model.Person(...)` or `model.NewPerson(...)` |
| `error[GK1011]: "new Person" is already declared in this package (first declared at main.gk:2): rename or remove one declaration` | You declared `func NewPerson(...)`; every class already gets that helper | Remove your function; construct with `new model.Person(...)` or `model.NewPerson(...)` |
| `error[GK1001]: fallthrough is not supported: a case does not fall into the next one; combine the values ('case 1, 2: { ... }') or extract the shared code into a function` | `fallthrough` inside a braced case block | Combine the case values or extract the shared code |
| `error[GK1001]: 'default:' is not Gecko syntax: use 'default { ... }'` | Colon after `default` | Write `default { ... }` |
| `error: "x" is declared but never used: use it, or remove the declaration` | Unused local variable (no code: declared-and-unused is uncategorized) | Use the variable or remove it |
| `error[GK1010]: import "strings" is not used: remove the import or use a member of the package` | Unused import | Remove the import or use it |
| `error[GK1002]: undefined: String: check the spelling, or declare String before using it` | Uppercase type spelling (`String`, `Number`, ...) | Write `string` / `number`; only a GkDoc tag accepts `{String}` |
| `gecko: build: flag -o must come before paths; move it before the first path` | Flags placed after the path: `gecko build . -o out` | Put flags first: `gecko build -o out .` |
| `package <name>/src/... is not in std (...)` | Local import missing the `gecko.local/<manifest-name>/` prefix in a project without `source.root` | Add the prefix from `gecko.json` `name`, or set `source.root` and use a short local path |
| `import "./x" is not allowed; use a module-relative path or an alias` | Relative, absolute or `..`-escaping import specifier | Use a module-relative path, a manifest alias or `source.root` |
| `for (key, value = range xs) is not Gecko syntax` | Pair range clause | Use the pair form `for (key, value of xs)` |
| `for () is not an infinite loop` | Empty `for` header | Use `for (true) { ... }` |
| `undefined: helper` when building one explicit file of a multi-file package | An explicit file argument builds that file only | Use plain `gecko build` / `gecko run` (whole main package and package graph, multi-package included) |
| `boolean is not a type in Gecko: use bool` | `boolean` annotation | Write `bool` (the only truth type) |
| `for (;;)` rejected | Go infinite-loop spelling | Write `for (true) { ... }` |
| enum switch not exhaustive / duplicate or foreign case | Missing, repeated or other-enum `case` | Cover every variant once; then no `default` is needed |
| `Color(1)` / `Red = 1` rejected | Treating an enum as an integer | Use the variant name `Color.Red` |
| `gecko build -fast` rejected | Dev tier requested for a shipped binary | Use `gecko run -fast` / `gecko test -fast`; build is always optimized |
| `missing return` | A function with a declared result can fall off the end | Return a value on every path |

Visibility is not a diagnostic source to fix with `export` on
PascalCase names: they export as written (an `Error` method satisfies
`error` with no `export`), and a lowercase name consumers need gets
an `export` and is seen capitalized.

The unused-variable and unused-import rules are compiler rules. They
are not a reason to switch to a Go build workflow; fix the source and
keep using `gecko build`.

## Toolchain diagnostics

| Diagnostic | Cause | Fix |
| --- | --- | --- |
| `gecko: gecko.json not found; run 'gpm init' to create a Gecko project` | Running `gecko` outside a project, or the manifest is missing | Run from the project root or create `gecko.json` with `gpm init` |
| `gecko: no .gk files found` | No sources at the given path | Pass a path containing `.gk` files, or create `main.gk` |
| `gecko run requires exactly one main package, found N` | Running a project with zero or several `main` packages | Run one specific package path |
| `found N main packages; build one explicit path at a time` | Building several `main` packages at once | Build one path at a time |
| `gpm: gecko.json is required; run 'gpm init' to create it` | A project `gpm` command outside a project | Run from the project root or use `-g` for global packages |
| `gpm: script "start" is not defined in gecko.json` | The script name is missing from `scripts` | Add the script or use a defined name |
| `invalid type "strict" in <manifest>: use "typed" or "common"` | Unsupported `gecko.json` `type` value | Set it to `"typed"` or `"common"`, or remove it to default to `"common"` |
| `gecko: exit status 1` | The compiled program ran and exited non-zero (for `gecko run`) | Inspect the program's own output and exit path |
| `parameter requires ':': use 't: Type'` on `func TestX(t *testing.T)` | Go test signature copied into a `.gk` file | Write a `*.test.gk` file with `func TestX()` and `expect` from `gecko/test`; run `gecko test` |
| `gecko: built /path/bin/name` | Successful build notice (stderr) | No fix needed |

## Debugging order

1. **Read the first error.** Fix only that one, then rebuild.
2. **Run `gecko fmt <file>`.** This parses with the Gecko frontend and reports
   syntax errors without compiling. It is a **detector, not a
   corrector**: frontend diagnostics match `gecko build` exactly, and the source
   is not rewritten unless you pass `-w`. Errors that pass `fmt` and fail only in the compiler are in the table
   above.
3. **Fix Gecko syntax first.** Use the frontend table. For a GkDoc error, edit
   the `@param` name or type inside the comment; the carets point to the exact
   span. Do not touch type names or control flow until the parser is clean.
4. **Run `gecko build`.** If the frontend passes and the compiler
   fails, use the compiler table. The usual causes are `fallthrough`,
   a bare cross-package constructor call, a user-declared
   `New<Class>` helper, or one explicit file of a multi-file package
   (plain build/run resolve the whole graph, multi-package included).
5. **Run `gecko run`** (or `gecko run .`) and check program output.

## Never do this when fixing an error

- Do not change `.gk` to `.go` or add `go.mod`/`go.sum`.
- Do not replace `gecko build` with `go build` or `gecko run` with `go run`.
- Do not run `gofmt`; use `gecko fmt`.
- Do not "simplify" by removing required parentheses or braces.
- Do not translate Gecko code to Go to make a compiler error disappear.
- Do not copy toolchain-internal patterns from `src/cmd/**` into user
  code. See `repo-boundaries.md`.
