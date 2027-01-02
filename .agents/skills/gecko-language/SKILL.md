---
name: gecko-language
description: "MUST use for every Gecko task: creating, editing, reviewing, running, formatting, or debugging .gk sources, gecko.json/gecko-lock.json, and gecko/gpm commands. Also MUST use when transcribing, porting, or translating a Go project into Gecko: never copy .go files to .gk, never write Go syntax into .gk, and never use Go build tooling in a Gecko project. Covers the full Gecko language (declarations, control flow, functions, arrows, classes, enums, interfaces, generics, collections, concurrency, exceptions, template strings, imports, visibility), the native frontend and direct compiler, the Gecko toolchain, diagnostics, and the boundary between user code and the repository's Go-derived bootstrap sources."
---

# Gecko Language

Skill version 1.7.0 (2027-01-02). Language facts are verified against
`doc/gecko-syntax.md`, `doc/next/2-language.md`, the production frontend
`src/cmd/compile/internal/syntax/*.gk` (the overlay under
`src/gecko/compiler/overlay/` is bootstrap stage0 only),
`examples/` (`common/`, `typed/`, `annotated/`, `invalid/`, `projects/`)
and `examples/check.sh`; CLI facts against
`src/cmd/gecko/gkmain/main.gk`, `src/cmd/gpm/main.gk` and the built
`bin/gecko`/`bin/gpm` v1.0.0 (`examples: ok`).

Gecko is its own backend language — easy, fast, multiplatform — born from
the Go compiler but leaving the Go ecosystem toward global independence,
not only in syntax. Every decision starts from critical senior analysis
end to end: no redundancy, no duplicated mechanism, no name that lies.
Audit/report files are temporary and live in the chat, never in the repo.

## HARD GATE — read this before writing any `.gk` line

This section overrides the instinct to mirror a Go source file. An agent that
"translated" a Go project by renaming `.go` to `.gk` produced 134 `:=` errors,
9 `struct` errors and broken files. **None of the rules below are stylistic.**

1. **Never copy a Go file and rename it to `.gk`.** There is no automatic
   Go-to-Gecko syntax conversion. Rewrite every line using the Go → Gecko
   table below and in `references/migration-from-go.md`.
2. **`gecko build` does not accept Go source.** A `.gk` file containing Go
   syntax is not "almost Gecko"; it is invalid input. Do not "help" it by
   adding `go.mod`, `.go` files, or running `go build` / `go run` / `gofmt`.
   Fix the Gecko spelling instead.
3. **A directory with `*.go` + `go.mod` is a Go project, not a Gecko project.**
   A Gecko project is identified by `gecko.json` and `.gk` sources. When
   porting `/some/go/project` into `/some/gecko/project`, carry over the
   *behavior*, not the syntax, build files, or module path.
4. **The Go-looking `.gk` files in the Go-derived part of `src/` are
   repository machinery** (the compatible subset of `.gk` that the Gecko
   compiler accepts for its own toolchain/stdlib tree). They are not
   examples for user code. Never paste snippets from them into a project.
   Custom Gecko code lives in `src/cmd/gecko/`, `src/cmd/gpm/` and
   `src/gecko/scripts/`.
5. **Run `gecko fmt <file>` immediately after writing each `.gk` file.** It
   **detects but does not correct** Go syntax: it exits non-zero and prints the
   same message, location pointer and numbered source frame as `gecko build`.
   Without `-w` it prints formatted source instead of rewriting the file. Do
   not write five files and then debug them all at once.
6. **If you catch yourself typing any of the following in a `.gk` file, stop
   and rewrite that line:** `:=`, `struct`, `type X struct`, `var x int`,
   `func f(a int) int`, `if x {`, `for i := 0;`, `switch x {`,
   `case 1: doThing()`, `fallthrough`, `public case 1:`, `private case 1:`,
   `fmt.Sprintf`/`fmt.Errorf`/`fmt.Fprintf` (print/println format text, `error(...)` builds errors), `throw print(...)` / `print(error, ...)`,
   `panic`/`recover` in new code,
   unbraced `=> expr`, bare `catch`, empty `${}`. Every case needs `{ ... }`.
7. **Imports must be ES-module-style:** `import x from "y"`,
   `import { a } from "y"`, or `import a, { b, c } from "y"`. A parenthesized
   import block, a bare quoted module path after `import`, or an aliased
   Go-style import is rejected with diagnostics; rewrite each as an ES-style
   `from` import instead. Do not keep Go-style imports because they look harmless.
8. **Local imports are module-relative.** Without `source.root`, use
   `gecko.local/<manifest-name>/...`; with `"source": { "root": "src" }`, use
   short paths such as `import user from "model/user"`. Manifest `alias` keys
   may map to fallback directories with `$root`. `./`, `../`, absolute and
   `..`-escaping specifiers are build errors, not rewritten by `gecko fmt`.

## The one rule

**`.gk` in a Gecko project is Gecko, not Go.** Gecko has its own lexer, parser,
diagnostics, and formatter. Never write Go source syntax into a `.gk` file, and
never run Go project commands in a Gecko project.

This does **not** forbid ES-style `import x from "y"` or `go func`.
Gecko compiles `.gk` directly to a native executable with its bundled
toolchain; users do not need Go installed. Go module dependencies keep
their `.go` sources and are compiled alongside `.gk` sources.
It forbids Go *source syntax* (including grouped/plain/aliased Go-style imports),
Go *build files*, and Go *tooling*.

| Allowed in a Gecko project | Forbidden in a Gecko project |
| --- | --- |
| `.gk` sources, `gecko.json`, `gecko-lock.json` | `.go` sources, `go.mod`, `go.sum`, `go.work`, `vendor/` |
| `gecko build`, `gecko run`, `gecko fmt`, `gecko env` | `go build`, `go run`, `go test`, `gofmt`, `go vet` |
| `gpm init/add/install/run/...` | `go mod`, `go get`, `go install` used as project tooling |
| `GKOS`, `GKARCH`, `GKTOOLCHAIN`, `GKFLAGS`, ... | `GOOS`, `GOARCH`, `GOTOOLCHAIN`, `GOFLAGS`, ... |
| ES-style imports (`import fmt from "fmt"`, `import { Sprintf } from "fmt"`), switch-shared `var` declarations before the first `case` | grouped, plain, or aliased Go-style imports (parenthesized blocks or quoted module paths after `import`), Go's `:=`, Go type syntax, Go-style unbraced `case`/`default` bodies, `public`/`private` case modifiers |
| `new Person(...)`, `interface Point { X: number }` (PascalCase names) | lowercase interface/class declaration names, `type Point struct { X int }` (`struct` is not Gecko syntax) |
| `print`, `println`, `quote`, `input`, template strings, `print(os.Stderr, ...)` for stderr, `print` in a string context, `error(...)` for errors | `fmt.Sprintf` / `fmt.Errorf` / `fmt.Fprintf` for formatting; `throw print(...)` / `print(error, ...)` (print does not build an error) |
| `try`/`catch`/`finally`/`throw`, arrow functions | unbraced `=> expr`, `catch` without `try` |

### Go-looking constructs that ARE valid Gecko

Do not "fix" these into something else; they were verified end to end:

```gecko
import strings from "strings"

println(strings.ToUpper("gecko"))

type MyInt int
type Alias = int

const (
	A: int = iota
	B
	C
)

var xs = []int{1, 2, 3}
var m = map[string]int{"a": 1}
var p = Point{x: 1, y: 2}
var q = &Point{x: 3, y: 4}
var x, err = pair()
if (v, ok = m["a"]; ok) { println(v) }
var ch = make(chan int, 1)
ch <- 9
select {
case got = <-ch: { println(got) }
default { println("empty") }
}
go func(n: int) { println(n) }(5)
defer println("done")
```

ES-style imports, `[]T{...}`, `map[K]V{...}`, `&T{...}`, aliases/defined types,
`const` groups with `iota`, multi-value `var`, assignment-based if-init,
channels, `go`, `defer`, and the Go standard library all work. Grouped imports
and other Go-style import forms do **not**: use `import name from "module"`,
`import { name } from "module"`, or `import name, { other } from "module"` for
every import. What is otherwise forbidden is Go *source syntax*: `:=`, `struct`,
unparenthesized control headers, Go-style type placement, and unbraced
`case`/`default` bodies. `public`/`private` case modifiers are not Gecko syntax;
switch-shared `var` declarations are written before the first `case`.
The `fmt` package still exists for Go-module compatibility, but Gecko
code does not need it: `print`/`println` write or format to a string
by context, and `error(...)` builds errors with causes (see Native
builtins).

## Before you write code

1. **Identify the context.**
   - **Gecko user project:** has `gecko.json` and `.gk` sources parsed by
     `gecko`. Use the Gecko rules in this skill.
   - **Gecko toolchain repository:** the repo `src/` tree (CLI, migrated
     frontend/stdlib, overlay stage0) is toolchain code. Read `AGENTS.md`
     and `references/repo-boundaries.md` before editing there.
   - **Plain Go project:** this skill does not apply. Use the Go skills.
2. **If a Gecko project has no manifest,** create one with `gpm init -y` (or
   copy `assets/gecko.json`) before building.
3. **Read the existing `.gk` files** and follow their local style, but enforce
   the mandatory rules below.
4. **Write Gecko syntax,** then validate with `gecko fmt`, `gecko build`, and
   `gecko run`.
5. **Never "fix" a Gecko error by converting the file to Go.** Fix the Gecko
   spelling instead.

### V-C-P-E-B: pre-flight check for every transcribed file

- **V — Variables:** every `:=` became `var`. A bare name in a `for` header
  reuses an existing variable or is created for the loop; `var` in the header
  always creates a loop-scoped one; `const` in a header is an error.
- **C — Colons:** parameters, results, receivers, fields, generics and `var` use
  `name: Type`. Grouped `var`/`const` with annotations works in both
  spellings: one annotated name per line, and the one-line form
  `var ( x: int; y = 2 )`.
- **P — Parentheses and blocks:** `if (...)`, `for (...)`, `while (...)`,
  `switch (...)`; every `case`/`default` has `{ ... }`. Variables needed by all
  clauses go before the first `case`; no `fallthrough`.
- **E — Exports and names:** interface/class declaration names (and `extends`
  parents) must be PascalCase. A PascalCase declaration is exported as
  written, with no `export` needed; a lowercase name needs `export`
  (prefix `export func name() { ... }`, one end-of-file list
  `export { x, y }`, or the legacy `export x`) and consumers then see
  it PascalCase (`sum` → `Sum`). Never export an interface field by
  name; its fields come with the interface.
- **B — Match the manifest:** without `source.root`, local imports use
  `gecko.local/<manifest-name>/...`; plain `gecko build` / `gecko run`
  resolve the whole package graph, multi-package projects included
  (flags still come before any path: `gecko build -o out .`).
  With `"source": { "root": "src" }`, use `<manifest-name>/...` instead:
  `pgk/models` maps to `src/models`, and plain build/run discovers the tree.

## Go → Gecko rewrite table (use when transcribing)

Rewrite line by line. Do not paste Go and then "clean it up".

| Go source | Gecko source | Note |
| --- | --- | --- |
| `x := v` | `var x = v` | `:=` is always rejected, including inside `if`/`for` headers |
| `x, err := f()` | `var x, err = f()` | multi-value `var` is valid |
| `var x int` | `var x: int` | type goes after the name with `:` |
| `func f(a int, b string) bool` | `func f(a: int, b: string): bool` | parameters and results |
| `func (p *Point) Move(dx int)` | `func (p: *Point) Move(dx: int)` | receiver gets a type annotation |
| `if err != nil {` | `if (err != null) {` | parentheses mandatory; Gecko spells the null literal `null`, never `nil` |
| `if v, err := f(); err == nil {` | predeclare, then `if (v, err = f(); err == null) {` | if-init uses `=`, never `:=` |
| `if info, ok := f(); ok {` | `var info: *T?`, `var ok = false`, then `if (info, ok = f(); ok) {` | multi-value if-init, including blank identifiers |
| `if removed, err := f(); err != nil {` | `var removed: bool`, `var err: error = null`, then `if (removed, err = f(); err != null) {` | same pattern with `_`/named values |
| `p *Point` as an optional result | `p: Point?` | `T?` is Gecko's optional type |
| `if p != nil { return p.X }` | `return p?.X ?? 0` | safe navigation and lazy null coalescing |
| `if p == nil { panic(...) }` | `return p!` | postfix `!` force-unwraps and panics on null |
| `interface X { Value: int }` used as `X{Value: 1}` | unchanged | PascalCase names export as written, fields included; never export an interface field by name |
| `for i := 0; i < n; i++ {` | `for (i = 0; i < n; i++) {` | bare `i` is created for the loop, or reuses an outer `i`; `for (var i = 0; ...)` always creates a loop-scoped `i` |
| `for _, v := range xs {` | `for (v of xs) {` | `of` binds the value, `in` binds the key/index; `for (k, v of xs)` binds both |
| `switch x {` / `switch {` | `switch (x) {` / `switch () {` | no-tag switch uses `()` |
| `case 1: do()` | `case 1: { do() }` | every `case`/`default` needs braces |
| Shared case variable from Go's `case 1: x = v` | `var x = v` before the first `case` | switch-shared scope; typed mode requires `var x: T = v` |
| A private Go `case` with local declarations | `case 1: { ... }` | each clause is braced and lexically local |
| `fallthrough` in a case | restructure the cases | not supported in Gecko |
| `type Point struct { X int; Y int }` | `interface Point { X: int, Y: int }` | `struct` keyword is rejected; interface names are PascalCase |
| A lowercase interface or class declaration name | `interface User { ... }` / `class Person { ... }` | declared interface/class names must be PascalCase; `extends` parents too |
| `type Alias = int`, `type MyInt int` | unchanged | both are valid |
| `const ( A = iota; B; C )` | unchanged | grouped declarations also accept annotations, one-line included: `var ( x: int; y = 2 )` |
| Grouped, plain, or aliased Go-style imports (including quoted module paths) | `import fmt from "fmt"`, `import alias from "path"` | grouped and Go-style imports are rejected; use ES-style `from` imports |
| `//go:embed assets/logo.png` above `var logo []byte`, with `import _ "embed"` | `import embed, { include } from "embed"` then `const logo: []byte = include("assets/logo.png")` | no directive, no blank import: a typed package-level `const` embeds; `string` and `embed.FS` are the other two annotated forms (see Native builtins) |
| `fmt.Sprintf("hi %s", name)` | `` `hi ${name}` `` | interpolation is native |
| `fmt.Errorf("load %s: %w", name, err)` | `` return error(`load ${name}`, err) `` | error constructor; cause chain kept |
| `s := fmt.Sprintln(x)` | `var s = println(x)` | string context formats, writes nothing |
| `panic(x)` / `defer recover()` | `throw x` / `try { ... } catch (e) { ... }` | legacy forms still work |
| `go func(n int) { ... }(i)` | `go func(n: int) { ... }(i)` | only annotations change |
| `[]struct{ Name string }{{"a"}}` | `interface` shape + `[]Shape{Shape{Name: "a"}}` | no inline `struct` |
| A Go-style local import such as `me/app/src/lib` | `import lib from "gecko.local/app/src/lib"` without `source.root`; `import lib from "app/lib"` when `source.root` is `src` | prefix comes from `gecko.json` `name`; with a source root, paths are relative to that root |
| `go.mod` / `go.sum` | `gecko.json` / `gecko-lock.json` | use `gpm init`, `gpm add` |
| `go build`, `go run`, `go test`, `gofmt` | `gecko build`, `gecko run`, `gecko test`, `gecko fmt` | tests are `*.test.gk` + `describe`/`it`/`expect` from `gecko/test` |
| `GOOS`/`GOARCH` | `GKOS`/`GKARCH` or `-os`/`-arch` | Go variables are stripped |

For a behavioral Go interface (a method set), do **not** write a Gecko
`interface`: that is a data shape. Use a class or a concrete type with a method,
or ask how the behavior should be modeled. See
`references/migration-from-go.md` for worked examples and the full checklist.

## Mandatory Gecko syntax

These are compile errors, not style preferences.

### 1. Parenthesize every control header

```gecko
if (x > 0) {
	println("positive")
} else if (x < 0) {
	println("negative")
} else {
	println("zero")
}

for (i = 0; i < 10; i++) {
	println(i)
}

for (user of users) {
	println(user)
}
for (index in users) {
	println(index, users[index])
}
for (n of range(3)) {
	println(n)
}

for (true) {
	break
}

while (x > 0) {
	x--
}

switch (value) {
case "a": {
	println("a")
}
default {
	println("other")
}
}
```

Need a variable from one case in the others? Declare it before the first
`case`, directly inside the switch. In `common` mode the type is inferred; in
`typed` mode add an annotation. Every clause keeps its own braced scope:

```gecko
switch (n) {
var label = "one"
case 2: {
	var local = "two"
	println(label, local)
}
case 1: {
	println(label)
}
default {
	println(label)
}
}
```

Shared variables are initialized once on switch entry, visible in every clause
of that switch, and not visible after it. The same local name may be used in
different clauses; duplicate shared names in one switch are rejected. Nested
switches may reuse names without clobbering the outer value. `public case` and
`private case` are rejected.

`select` has **no** parentheses and no shared section; every clause still needs
a braced block.

```gecko
var done = make(chan string, 1)
var msg = ""
select {
case msg = <-done: {
	println(msg)
}
default {
	println("empty")
}
}
```

### 2. Use `var`, never `:=`

```gecko
var name = "gecko"          // inferred in "type": "common"
var count: int = 3          // explicit; required in "type": "typed"
var label: string           // zero value
name = "lizard"             // reassignment
count, name = count+1, "g"  // multiple assignment
```

In `"type": "typed"` projects, `gecko build` and `gecko run` reject inferred
`var`/`const` declarations with `typed mode requires explicit types: use 'name:
Type'`. Arrow parameters, constructor/method/function parameters, and result
annotations on value-returning methods and functions must also be explicit.
Missing `"type"` means `"common"`, where those annotations may be omitted and
explicit annotations still work. An explicit `void` result is also valid:
`func test(): void { ... }` is a function with no return value in both modes.
Frontend errors print a numbered source frame with syntax-colored code and
carets under the offending span; the message stays in the headline and the path
appears once in the pointer. Use `GECKO_COLOR=always` or `NO_COLOR` to control
ANSI colors. `gecko fmt` is mode-independent.

`:=` is rejected with:
`':=' is not Gecko syntax: use 'var name = value'`.

A bare name in a `for` header reuses an existing variable or is created
for the loop only; `var` in the header always creates a loop-scoped
variable. The pair form binds key and value together.

```gecko
var i = 0
for (i = 0; i < len(xs); i++) {
	println(i)
}

var index = 0
var value = 0
for (index, value of xs) {
	println(index, value)
}
```

### 3. Put `:` after every declared name when writing a type

```gecko
var n: int
var name: string
var ok: bool
var score: number

func sum(a: int, b: int): int {
	return a + b
}

func split(n: int): (int, int) {
	return n / 2, n % 2
}

func (p: Point) String(): string {
	return "point"
}

interface Point {
	X: number
	Y: number
}

func first[T: any](xs: []T): T {
	var zero: T
	return zero
}
```

This applies to local/top-level declarations, parameters (including variadic
`items: ...string`), results (single, multiple, named, or unnamed), receivers,
interface fields, generic parameters (`[T: any]`, including
`interface Box[T: any]`), and function types (`func(): int`). Inferred
`var name = "gecko"` is fine when no type is written. In common mode, top-level
function parameters and results may also be omitted: parameters are inferred
from body uses and call sites (including callbacks passed as values), and
omitted results are inferred from `return` expressions (or `any` when
they do not agree). Pointer expressions participate: `new User(...)` and
`&value` yield pointer results, `*p` yields the pointee type, and `&local`
infers a pointer parameter; a `null` return does not widen a consistent pointer
result, so `func find(id) { ... return new User(...) ... return null }` and
`var user = find(1)` infer an optional pointer without writing `?`. Unresolved
parameters fall back to `any`. Explicit annotations can be mixed with
that inference, including `): void` for a function with no return value.
Free-standing methods still need a typed receiver (`func (p: *Point) move()`),
even in common mode. Typed mode requires annotations when a value is returned,
but accepts `void`.

**`struct` is not Gecko syntax.** `type Point struct { X: int }` is rejected
with `'struct' is not Gecko syntax: use 'interface Name { Field: Type }'`.
Use an `interface` for a named field shape
internally. Plain aliases and defined types still work:
`type Celsius = float64`, `type MyInt int`.

### 4. Brace every case; declare shared values before the first case

```gecko
switch (value) {
var label = "shared"
case "a": {
	handleA(label)
}
case "b": {
	var label = "local"
	handleB(label)
}
default {
	handleOther(label)
}
}
```

`case "a": handleA()` is rejected; every clause needs `{ ... }`. Put values
needed by all clauses before the first `case`; each case body is its own scope.
`public case` and `private case` are rejected in both `switch` and `select`.
**Do not use `fallthrough`**: it is rejected with
`error[GK1001]: fallthrough is not supported: a case does not fall into
the next one; combine the values ('case 1, 2: { ... }') or extract the
shared code into a function`. Restructure the logic instead.

### 5. Use Gecko type names

Lowercase is the only spelling. There are no uppercase aliases:
`String`, `Number`, `Int`, `Boolean`, `Byte` and `Any` are undefined
names, and `boolean` is a compile error teaching `bool` — `bool` is the
only name of the truth type — `String`/`Number` fail with
`error[GK1002]: undefined: String` (likewise `Number`). The one
exception is a GkDoc tag: `@param {String} name` is accepted there.
Inherited spellings (`float64`, `interface{}`) are accepted where a
type is expected; new code does not use them.

| Gecko spelling | Underlying type |
| --- | --- |
| `string` | `string` |
| `number` | `float64` |
| `int` | `int` |
| `bool` | `bool` |
| `byte` | `byte` |
| `any` | `interface{}` |

`error`, `rune`, pointers, slices, maps, channels, and generic types keep their
structure; only element names are mapped. Method/identifier names such as
`String()` are not type annotations and are never rewritten.

A `?` suffix marks an explicit type optional (`User?`, `int?`). It lowers to a
nullable pointer, so value-type optionals are initialized with an address
(`var n: int = 5` then `var x: int? = &n`). In common mode, a function that
returns `new User(...)` and `null` infers the optional pointer result, so
`var user = find(1)` needs no `?` annotation. Use `null` for the null literal —
`nil` in Gecko source is rejected with a diagnostic. `print`/`println` render
null values as `null`, never `<nil>`. An optional leading writer sends output
to stderr (`println(os.Stderr, err)`); `quote(x)` renders Go-style quoted text
for diagnostics. Both are native — no `fmt` import or `eprint` keyword.

### 6. Export deliberately

Visibility follows the name. A PascalCase declaration — function,
variable, type, class/interface, field or method — is exported as
written, no `export` needed, and consumers see exactly that spelling.
A lowercase declaration is package-private until exported: prefix form
(`export func name() { ... }`), one braced list at the end of the
file, or the legacy single name; consumers then see it with the first
letter capitalized. Export applies to the whole package, including
references in other files. Exporting a name that does not exist, or
the same top-level name twice in one file in any mix of spellings, is
an error. There is no `export default` and no `shape` declaration: a
named shape is an `interface`.

```gecko
export func getId(db, name) { ... }
export const nome = "Gecko"
export const Tts = (voz: string, prompt) => { return voz + prompt }
export interface User { name: string }
export class Person { ... }

func hidden() {
	println("package-private")
}

var token = "secret"

export { hidden, token }
```

The legacy single name (`export hidden`) is still accepted on its own;
mixing it with the block for the same name is a duplicate-export error,
as above.

`const` with a compile-time initializer is a constant; `const` with a
runtime initializer (arrow, call, variable) is an immutable binding
initialized once, and reassigning it is a compile error. A top-level
arrow bound to `var`/`const` infers untyped parameters from its body.

Cross-package consumers see a PascalCase declaration exactly as
written (`Sum`, `Token`, `Point{X: 1}`), and an exported lowercase
name capitalized: `export { sum }` becomes `Sum`; `export { token, x }`
becomes `Token`, `X`. Prefer declaring public API names in PascalCase
so source and consumer spellings match.

An interface's fields come with it: never name an interface field in
an export list. Class fields and methods follow the same name rule —
PascalCase members are visible as written; a lowercase member needs
its own `export` and is then seen capitalized (`name` → `Name`,
`greet` → `Greet`).

An `Error` method needs no `export` to satisfy `error`: PascalCase
already exports it as written.

### 7. Classes: construct with `new`, promote parameters with modifiers

```gecko
class Person {
	constructor(public name: string, public age: number) {}

	greet(): string {
		return `hello, ${this.name}`
	}
}

var p = new Person("Ana", 30)
println(p.greet())
println(new Person("Bia", 20).greet())
```

- Declare classes in `PascalCase` (`class Person`, `class ApiError`); a parent
  named in `extends` must also be `PascalCase` (`class Dog extends Animal`).
  A lowercase class name is rejected with `class name must be PascalCase: use
  'class Person'`, and a lowercase parent in `extends` with `parent class name
  must be PascalCase: use 'class Animal'`.
- Construct with `new ClassName(...)`; the result can be chained with `.method()`.
- `this` refers to the instance.
- A constructor parameter marked `public`, `private`, `protected`, or
  `readonly` becomes a field automatically (TypeScript parameter property):
  no field declaration and no `this.name = name` needed. Unmarked parameters
  stay local to the constructor.
- Fields can still be declared before the constructor or introduced by
  `this.field = value` inside it.
- `extends` is real inheritance: virtual dispatch (an override runs through
  a parent reference and through `this.` in a parent method) and subtyping
  (a child fits a parent-typed local, assignment, parameter, slice/map
  element and return; common-mode join sites infer the parent type).
  `super(...)` is only valid in a constructor of a class with `extends`;
  `super.method()` is the static parent call. A hierarchy may be split
  across the files of a package (base, child and use in different files
  dispatch and convert the same). A hierarchy may cross packages:
  `class Dog extends lib.Animal` (or a named-import parent) dispatches
  and converts the same, provided the parent class and every member
  overridden or used are exported by their package; a private member
  of another package cannot be overridden or reached through
  `super`, and a shape or standard-library type cannot be extended.
  Mark an override with `override` where the language accepts it; it is
  verified, and a near-miss typo of a parent member errors with a
  did-you-mean. Subtyping is through pointers: copying a child value
  into a parent value copies the parent part. No downcast/type switch
  over classes yet, no mutable-slice covariance, and a constructor is
  not inherited.
- A method with no result omits `: Type`; a method with a result uses
  `name(): Type`. In common mode, constructor/method parameters and method
  results may be omitted: untyped parameters become `any` (or inherit a
  same-named declared constructor field), and omitted results are inferred from
  `return` expressions when possible, otherwise `any`. Free-standing
  methods still need a typed receiver (`func (p: *Point) move()`), even in
  common mode. Typed mode requires the annotations whenever a value is returned.
- Other packages construct an exported class with `new lib.ClassName(...)`
  or a named import (`import { ClassName } from "..."`, then
  `new ClassName(...)`). Members follow the name rule on their own:
  PascalCase members are visible as written; export a lowercase member
  by name to expose it (seen capitalized).
- Older bare `ClassName(...)` construction still parses, but `new` is the
  documented form; do not introduce it in new code.

### 7b. Enums are nominal

```gecko
enum Color {
	Red
	Green
	Blue
}

func label(c: Color): string {
	switch (c) {
	case Color.Red: { return "vermelho" }
	case Color.Green: { return "verde" }
	case Color.Blue: { return "azul" }
	}
}

println(label(Color.Green)) // verde
println(Color.Red)          // Red
```

`enum` is a closed nominal set, not an `int` or a `string`: a raw
integer, `Color(1)`, arithmetic and ordering are compile errors
teaching `Color.Red`. The zero value is the first variant; printing and
JSON use the variant name. A `switch` over an enum must be exhaustive
(missing, duplicated or foreign cases are named) and then needs no
`default` and no trailing return. A PascalCase enum is visible across
packages as written (`export enum Color { ... }` also works).
Associated values do not exist yet.

### 8. Gecko `interface` is a data shape (and replaces `struct`)

```gecko
interface User {
	name: string,
	age: number
}

var u = User{name: "Ana", age: 30}
println(u.name, u.age)
```

Declared interface names must be `PascalCase` (`interface User`, `interface
ApiError`); a lowercase interface name is rejected with `interface name must be
PascalCase: use 'interface User'`. Fields use `name: Type`, separated by commas
or newlines. Generic shapes work: `interface
Box[T: any] { value: T }`. Do not translate a Go behavioral interface (a method
set) mechanically; use a class or concrete type, or ask the user how the
behavior should be modeled. Never write the `struct` keyword in a `.gk` file.

### 9. Template strings are native

Backtick strings with `${...}` interpolate natively, with the full
format-spec grammar after `:` (`${n:05d}`, `${x:#v}`, `${x:T}`). Expressions, ternaries, and nested templates are supported; a
backtick string without `${...}` is a template with nothing to
interpolate — there is no third raw-string mode; escapes live in
double quotes (`"primeira\nsegunda"`), and a backtick string keeps
line breaks literally.

```gecko
var name = "Gecko"
var a = 2
var b = 3

println(`${name}`)                      // Gecko
println(`${a + b}`)                     // 5
println(`${a > b ? "big" : "small"}`)   // small
println(`nested ${`hi ${name}`}`)       // nested hi Gecko
```

The ternary is a general expression, inside templates and anywhere
else: `var label = ok ? "yes" : "no"`, `println(ok ? 1 + 2 : 3 * 4)`.
Empty `${}` is a syntax error.

`print`, `println`, `quote`, and `input` are native builtins; no import is
needed. `input("prompt")` reads one full line and returns a string; the prompt
is optional. `print`/`println` accept an optional leading writer, so
`println(os.Stderr, err)` writes diagnostics to stderr. `quote(x)` renders
`x` with Go-style quoting for those diagnostics.

### 10. Exceptions: `try` / `catch` / `finally` / `throw`

```gecko
func risky(n: int) {
	if (n == 0) {
		throw "zero"
	}
	println(`valor: ${n}`)
}

try {
	risky(0)
} catch (e) {
	println(`erro: ${e}`)
} finally {
	println("limpeza")
}
```

`catch (e)` binds the thrown value without a type annotation. `try` requires
at least one of `catch` or `finally`; `catch`/`finally` are only valid after a
`try` block, and every block must be braced. These statements are not
supported inside function literals. The legacy `defer`, `panic`, and
`recover` forms still work and are used by existing examples, but prefer
`try`/`catch` for new code.

### 11. Arrow functions and callbacks

```gecko
func apply(v: int, f: func(n: int): int): int {
	return f(v)
}

var double = (n: int): int => { return n * 2 }
println(apply(4, (n: int): int => { return n * 2 }))
println(((v: int): int => { return v + 1 })(9))
((v) => { println(`oi ${v}`) })("gecko")
func () { println("anonymous") }()
```

Arrow parameters may omit types (then they use `any`); typed
parameters use `name: Type`. A result annotation goes after the parameter
list: `(n: int): int => { ... }`. **Blocks are required** — `(v) => v * 2`
is rejected with `arrow requires a braced block: use => { ... }`. Anonymous
`func () { ... }()` literals remain valid.

### 12. Imports: ES-module-style only

```gecko
import x from "y"                  // default import: x.Member(...)
import { a, b } from "c"           // named imports: a(...), b(...)
import { a as x } from "c"         // renamed named import: x(...)
import a, { b, c } from "d"        // both forms in one statement
```

A default import binds the module under a local name; named imports bring
specific exported names into scope (mapped to the capitalized Go export).
Forms can be combined and repeated. Empty name lists, missing `from "module"`,
and duplicate bindings are diagnosed. Go-style forms are rejected: a bare
quoted module path or an aliased Go-style import produces `go-style imports
are not supported: use import name from "module"`, while a parenthesized import
block produces `grouped imports are not supported: use import name from
"module"`. Replace them with one ES-style import per module, e.g. `import fmt
from "fmt"` or `import strings from "strings"` followed by
`strings.ToUpper(...)`. Go standard-library imports are allowed this way; this
is not permission to use Go build tooling.

One named import is an intrinsic, not an ordinary function: embedding files
imports `include` by name, `import embed, { include } from "embed"` (the
alias is free, `include as inc`). `embed.include(...)` is an error that
teaches the named import, and there is no blank-import form: never write
`import _ "embed"` or a `//go:embed` directive in `.gk` code. Origin
decides — an `include` you declare yourself, or import from another package,
is an ordinary function; only `"embed"`'s is the intrinsic. See Native
builtins for the declaration forms.

### 13. Program structure, statements and semicolons

A source file starts with `package <name>`. An executable needs one
`func main()` in package `main`. Statements are separated by newlines; `;` is an
optional terminator for simple declarations/statements and braced statements.
Empty semicolons are ignored; `gecko fmt` preserves real terminators. The
semicolons inside `for (...;...;...)` keep their loop meaning.

```gecko
package main

func main() {
  var total = 0;
  total += 1
  if (total > 0) { println(total) };
}
```

`break`, `continue`, bare blocks `{ ... }`, `return`, `go`, `defer`, `throw`,
`try`/`catch`/`finally` and `select` are statements. `fallthrough` is not
supported; it is rejected with `error[GK1001]: fallthrough is not
supported: a case does not fall into the next one; combine the values
('case 1, 2: { ... }') or extract the shared code into a function`.
Labels and `goto`, slicing (`xs[1:3]`) and type assertions (`x.(T)`)
are supported.

### 14. Constants, `iota` and type declarations

```gecko
const max = 10
const port: int = 8080

const (
	A: int = iota
	B
	C
)

type Celsius = float64
type MyInt int
interface Box[T: any] { value: T }
```

`type Alias = T` and `type Defined T` are both valid. Only `struct` is not a
Gecko type declaration: use `interface Name { Field: Type }`.

### 15. Literals, collections and composite literals

Slices, arrays, maps, pointers and interface-shaped values keep the familiar
composite-literal spelling, but with Gecko field syntax and Gecko types. Gecko
also accepts JS-like shorthand literals:

```gecko
var xs = []int{1, 2, 3}                 // verbose Go-style form
var arr = [3]string{"a", "b", "c"}
var m = map[string]int{"a": 1, "b": 2}
var p = Point{x: 1, y: 2}
var q = &Point{x: 3, y: 4}

var fruits = ["apple", "banana"]         // []string
var scores = {"ana": 20, "bia": 25}      // map[string]int
var ana = {name: "ana", age: 20}         // anonymous struct
var cid: User = {name: "cid", age: 30}   // named type from annotation
var users = [{name: "ana"}, {name: "bia"}]
```

Shorthand arrays lower to `[]T{...}`, maps to `map[K]V{...}`, and objects to an
anonymous struct unless an expected named type is known. Map keys must be
quoted or parenthesized; object keys are identifiers followed by `:`. Without
expected type `{}` is an empty object, not an empty map. `gecko fmt` preserves
shorthand verbatim; expansion happens only during compilation.

Indexing, slicing, `len`, `append`, `make`, `delete`, channel send/receive and
type assertions keep their familiar shape. Range and if-init variables must be
declared before use; Gecko never declares a variable with `:=`.

Optional values use `value?.member` for short-circuiting member access,
`value ?? fallback` for lazy null coalescing and `value!` to force-unwrap
(panicking on null). `?.` keeps the receiver's static type, so it works on
class fields and methods; `??` and `!` yield an untyped value in common mode.
Direct access to a possibly-null value is a compile error: flow analysis
narrows after `if (x != null)`, an early return/throw on `x == null`, `&&`,
`||`, ternary and switch; reassignment and closure capture invalidate the
proof, and fields/globals never narrow (copy to a local and check that).
Optional contracts cross files and Gecko packages: a `User?` result,
field, global or parameter declared in another file or package guards
accesses the same way. Only the standard library and Go dependencies are
trusted without a contract.

### 16. Native builtins

`print`, `println`, `quote` and `input` are native and need no import. `input()`
and `input("prompt")` read a full line and return a string. `print`/`println`
format text and never build an error: as a statement they write to stdout or
to a writer first argument; in a string context (string result/assignment,
untyped `var`, concatenation) they format without writing. `println` adds the
newline in both roles. Where the string destination type is not spelled in
the source, name it: `print(string, ...)`. An error is a value with its own
constructor: `error(message, causes...)` builds one in any position, a cause
argument (or an error interpolated into the message template) is kept for
`errors.Is`/`As`, and `throw` with a string/template raises an error built
from the message. `throw print(...)` and `print(error, ...)` are rejected.
`quote(x)` renders Go-style quoted text. Never import `fmt` for formatting
in Gecko code:

```gecko
import os from "os"

var name = input("name? ")
println(`hello ${name}`)
println(len("gecko"), 3 + 4)
println(os.Stderr, `saved ${quote(name)}`)
```

Other familiar functions (`len`, `cap`, `append`, `make`, `new`, `delete`,
`close`, `copy`, `min`, `max`, `clear`, `panic`, `recover`) are universe
identifiers resolved by the compiler and work in Gecko code today; use
the Go standard library through normal imports when you need it. They are not
Gecko-specific syntax. The native builtins need no import either:
`print`, `println`, `input`, `readLine`, `inputInt`, `parseInt`,
`quote`, `error(...)` and `range(...)`.

`include` is the one native builtin that *is* imported, by name from
`"embed"`, and it is not a value: it is only valid as a typed package-level
`const`, where the mandatory annotation decides the representation:

```gecko
import embed, { include } from "embed"

const logo: []byte = include("assets/logo.png")
const home: string = include("templates/home.html")
const assets: embed.FS = include("assets", "templates/*.html")
```

`[]byte` and `string` take exactly one pattern matching exactly one file;
`embed.FS` takes one or more. Patterns are literal strings, canonical and
relative to the declaring file's package directory — no absolute path, no
`.` or `..` or empty element, no leading or trailing slash, no backslash,
and nothing is normalized silently; a pattern matching nothing fails the
build naming the pattern. A directory pattern embeds its whole subtree
except names beginning with `.` or `_`; a glob follows `path.Match`, so `*`
does not cross `/`; the `all:` prefix on one pattern admits the hidden and
`_` names for that pattern. Known credential files (`.env`, private keys
and the like) are never embedded: matching one directly, by glob or through
`all:` is a build error, and one merely inside a matched directory is
excluded from the tree. A symlink in any matched component is an error.
The `const` binding cannot be reassigned (the contents of a `[]byte` stay
mutable). An `embed.FS` is a read-only file system: `ReadFile`, `ReadDir`
and `Open` report absence as an error value, `assets.exists(name)` answers
the same question as a `bool` (a file, a directory, or `"."` for the root;
an invalid name is simply absent), and it implements the `io/fs`
interfaces, so `http.FileServer` and the template packages serve it
directly. A local `var`, an unannotated `const`, or `embed.include(...)`
are all errors that teach this form.

### 17. Generics

Type parameters use `:` annotations, just like every other typing point:

```gecko
func first[T: any](xs: []T): T {
	var zero: T
	return zero
}
```

Generic types can be declared on functions and interfaces (`interface
Box[T: any] { value: T }`). Calling syntax is the familiar one.

### 18. Concurrency

`go`, `defer`, channels and `select` are supported. `select` has **no**
parentheses, but every clause needs a braced block:

```gecko
var ch = make(chan int, 1)
ch <- 9
var got = 0
select {
case got = <-ch: {
	println(got)
}
default {
	println("empty")
}
}

go func(n: int) { println(n) }(5)
defer println("done")
```

`while (cond)` is its own loop with one bool condition, not a `for` alias:
no init/post clauses, no `in`/`of`, non-bool conditions are errors.
`for (cond)` remains valid. `default { ... }` takes no colon: it is the
only spelling in `switch` and `select`, and `default: { ... }` is a
compile error; `case` keeps its colon.
`for (true)` is the infinite loop (`for ()` is a compile error) and `switch ()` is a tagless switch.

### 19. Errors

Error values and `null` keep their usual shape. A custom error type's
`Error` method satisfies the `error` interface as written — PascalCase
exports it, no `export` needed:

```gecko
interface ValidationError {
	field: string
}

func (e: *ValidationError) Error(): string {
	return `invalid ${e.field}`
}
```

For new control flow prefer `throw` with `try`/`catch`/`finally` (section 10).
`defer`/`panic`/`recover` still work and appear in existing examples.

### 20. Strings, runes and comments

Double-quoted strings (escapes), backtick template strings and
rune literals are preserved by the frontend. Comments are never rewritten, so
a comment containing `if x {` does not trigger a diagnostic. Only real source
tokens are checked.

Comment form: a short comment that fits on one line uses `//` (inline when
that reads better); a long comment or documentation uses a `/** ... */`
block with the `*` aligned and the closing ` */` on its own line. GkDoc is
that block before a declaration, only where documentation is actually needed
(public/exported API, didactic examples) — summary line, then
`@param { type } name - description` per parameter and
`@returns { type } - description` when it returns a value. Do not add GkDoc
to every declaration. Comments are always in English, across the whole
repo, including the inherited std/toolchain/vendor trees; the only
exceptions are directives (`//go:...`, `//line`, build tags), license
headers, generated files (`DO NOT EDIT`) and testdata/fixtures, which keep
their own forms. Changing comment form never changes code or behavior.

## Workflow

### New project

```sh
mkdir hello && cd hello
gpm init -y
# gpm init creates gecko.json + main.gk, scripts derived from the entry
gecko run
gecko run -fast       # dev-only fast tier; gecko build rejects -fast
gecko build -o hello
```

Set `"type": "typed"` in `gecko.json` only when every declaration, arrow
parameter, constructor/method/function parameter, and value-returning method or
function result should be explicit. Invalid values are rejected by both `gecko`
and `gpm`; see `references/toolchain-cli.md`.

### Existing project

```sh
# from the project root that contains gecko.json
gecko fmt main.gk        # parse/format check; add -w to rewrite
gecko build
gecko run
```

For a `main` package split across several files, plain `gecko build` /
`gecko run` already build the whole main package (every `.gk` file
beside the manifest `main`) and resolve the whole package graph,
multi-package projects included. An explicit file argument builds that
one file only; `gecko build .` / `gecko run .` build the whole tree.
`gecko build` requires `package main` with `func main` — a library
package is refused with exit code 1 and no artifact.

### Testing

Tests live in `*.test.gk` files next to the code they test, in the same
package (private declarations are reachable; do not export for tests).
Declare `Test<Name>` functions with no parameters and no result; inside
them, `describe`/`it`/`expect`/`beforeEach`/`afterEach` from
`gecko/test` group and assert (`toBe` compares by value, plus
`toContain`, `toBeNull`, `toThrow`, `.not`). A `Test<Name>` without
`it` cases is one case. Test files never enter `gecko build`/`run`.

```sh
gecko test                       # every package in the project
gecko test pricing               # one package directory
gecko test -name "empty cart"    # filter by substring of the case name
gecko test -timeout 30s          # per Test<Name> function (default 10s)
gecko test -fast                 # dev-only fast tier, same as run -fast
gecko test -sandbox              # confine each test binary (filesystem only)
gpm run -sandbox check           # confine a manifest script the same way
```

`-sandbox` is opt-in confinement (Landlock, Linux only; a kernel
without it refuses the run): the project, staging and temp
directories stay writable, the system stays readable, every other
path is denied, and the network is **not** restricted — filesystem
confinement, not network confinement. Repeatable
`-sandbox-allow dir` adds a writable directory. The build/driver is
not confined by default. A sandboxed script that itself calls
`gecko` needs `-sandbox-allow` for the distribution and the build
cache; prefer `gecko test -sandbox`, which needs neither.

Exit code is non-zero on any failure, throw, timeout, missing tests or
a `-name` filter that matches nothing. Full design:
`doc/gecko-testing.md` in the repo.

### Package management & vulnerability remediation

```sh
gpm add example.com/lib                 # resolves latest, writes the concrete version
gpm add example.com/lib@v1.2.3         # pinned
gpm add "example.com/lib=./local-lib"  # local directory
gpm install                            # restore declared packages; alias: gpm i
gpm verify                             # verify checksums + vulnerability card
gpm audit                              # audit and auto-fix vulnerabilities (OSV)
gpm update example.com/lib             # move to latest
```

When `gpm verify` reports vulnerabilities, run `gpm audit` to auto-apply available fixes. If no fix is available, assess/replace/remove/mitigate and re-run `gpm verify`.

Registry packages may require other modules: `gpm add`/`install`/`update`
close the lockfile over those requirements recursively. Transitive
packages live in `gecko-lock.json` only, marked `"indirect": true`, each
with its own checksum; `gecko.json` keeps only declared dependencies.
Selection is minimal version selection (a locked version at or above
every requirement stands), and `gpm remove` prunes indirect entries
nothing requires any more. `gecko build` recomputes every locked
checksum with the algorithm `gpm` recorded it with and refuses a
tampered cache copy or lockfile sum.

### After a diagnostic

1. Read the **first** headline and follow its location pointer to the
   numbered source frame.
2. If it is a Gecko syntax diagnostic, fix the spelling using
   `references/migration-from-go.md` and `references/diagnostics.md`.
3. If it is a compiler diagnostic, check for the Gecko misuse listed in
   `references/diagnostics.md` (undeclared range variable, unexported member,
   multi-file package, ...).
4. Re-run `gecko fmt`, then `gecko build`.
5. Never fall back to Go syntax or Go commands.

## Resource routing

| Resource | Read when |
| --- | --- |
| `references/syntax.md` | You need the full language reference: declarations, control flow, functions, arrows, interfaces, classes, generics, collections, concurrency, exceptions, template strings, imports, visibility, cross-package rules |
| `references/toolchain-cli.md` | You need exact `gecko`/`gpm` commands, flags, manifest fields, build outputs, cross-compilation, or environment variables |
| `references/repo-boundaries.md` | You are working inside the Gecko repository, touching `src/`, the compiler overlay/stage0, or need the repo layout and gates |
| `references/migration-from-go.md` | You are translating Go code or reviewing Go habits in a `.gk` file |
| `references/diagnostics.md` | A build fails and you need the cause and exact fix for a diagnostic |
| `assets/main.gk`, `assets/gecko.json` | You need a verified starter project |
| `scripts/validate-gecko-project.sh` | You want a repeatable syntax + build check for a project |
| `evals/evals.json` | You are evaluating whether an agent follows these rules |

## Red flags

Stop and correct the approach if you see any of these:

- `:=`, `var x int`, `func f(a int) int`, `type point struct { X int }`
- `if x {`, `for i := 0; ...`, `switch x {`, `case 1: doThing()`
- bare `model.Person(...)` for a cross-package class (construct with
  `new model.Person(...)` or the generated `model.NewPerson(...)`; both
  work, the bare call does not)
- `constructor(name: string) { this.name = name }` without a declared field or
  a `public`/`private`/`protected`/`readonly` modifier
- unbraced arrows (`(v) => v * 2`), `catch` without `try`, empty `${}`
- `go.mod`, `go.sum`, `go.work`, `vendor/`, or a `.go` file added to a Gecko
  project
- `go build`, `go run`, `go test`, `go vet`, or `gofmt` used for project work
- `GOOS`/`GOARCH` instead of `GKOS`/`GKARCH` or `-os`/`-arch`
- Go-style tests in user code: `*_test.gk` with `func TestX(t: *testing.T)`
  is the inherited std shape, not the user API — write `*.test.gk` with
  `Test<Name>` functions and `describe`/`it`/`expect` from `gecko/test`
- grouped, plain, or aliased Go-style imports instead of an ES-style `from`
  import
- `//go:embed`, `import _ "embed"`, `embed.include(...)`, or an unannotated /
  local / `var` embedding declaration instead of a typed package-level
  `const name: []byte|string|embed.FS = include("pattern")`
- a lowercase interface/class declaration name, or a lowercase parent in
  `extends`
- copying toolchain-internal snippets from `src/cmd/**` into user code
- mass-"fixing" the Go-derived `src/` tree to Gecko syntax instead of
  migrating package by package

## Validation checklist

Before finishing a Gecko task:

- [ ] Every source file ends in `.gk`; no `.go` files were added.
- [ ] `gecko.json` exists and its `main` points at a real file.
- [ ] Interface/class declaration names (and `extends` parents) are PascalCase.
- [ ] Imports are ES-style (`from "..."`); no grouped, plain, or aliased
      Go-style imports remain.
- [ ] Control headers have parentheses; every `case`/`default` is braced.
      Shared switch values are ordinary `var` declarations before the first
      `case` (typed in `typed` mode, inferred in `common` mode); no
      `public`/`private` case modifiers.
- [ ] No `:=`; loop variables use the header forms (bare name reuses or
      is created for the loop, `var` always loop-scoped, pair is
      `for (k, v of xs)`, infinite is `for (true)`).
- [ ] Every written type uses `name: Type`, including receivers, fields, and
      results; no `struct` keyword. Primitive annotations use the
      lowercase Gecko names (`bool` is the only truth type; `boolean`
      and uppercase aliases are errors).
- [ ] Classes use `new`; parameter properties or explicit fields are correct;
      overrides are marked `override`; enums are nominal with exhaustive
      switch.
- [ ] Template strings use `${...}` with a non-empty expression; arrows and
      `try`/`catch`/`finally` blocks are braced.
- [ ] Public API follows the name rule: PascalCase declarations are
      exported as written; lowercase names consumers need carry an
      `export` (and are seen capitalized).
- [ ] If translating from Go: no `.go` file was copied or renamed, no `go.mod`
      or module path was carried over, and every line was rewritten with the
      Go → Gecko table.
- [ ] `gecko fmt <files>` succeeds, `gecko build` succeeds, and
      `gecko test` passes when the project has `*.test.gk` files.
- [ ] Plain `gecko run` (whole main package and package graph,
      multi-package included) produces the expected output.
- [ ] No Go tooling, Go build files, or `GO*` environment variables were used.
- [ ] Optional repeatable check:
      `scripts/validate-gecko-project.sh <project-root>` reports `validate: ok`.
