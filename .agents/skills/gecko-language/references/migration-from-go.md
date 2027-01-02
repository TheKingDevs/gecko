# Migrating Go Code to Gecko

Gecko deliberately resembles Go, but it is not Go. Translate the syntax and the
project tooling deliberately; a find-and-replace migration will produce code
that fails at the parser or in the compiler.

**Hard rule:** do not start by renaming `.go` files to `.gk`. Read the Go
sources for behavior, create fresh `.gk` files, and rewrite each construct with
the table below. Run `gecko fmt` on each file as soon as it is written. In a
real incident, renaming Go sources produced 134 `:=` errors, 9 `struct` errors,
and unbuildable files.

## Side-by-side syntax

| Go | Gecko |
| --- | --- |
| `x := 1` | `var x = 1` |
| `var x int` | `var x: int` |
| `var x int = 1` | `var x: int = 1` |
| `const n int = 3` | `const n: int = 3` |
| `func f(a int, b string) bool` | `func f(a: int, b: string): bool` |
| `func f() (int, error)` | `func f(): (int, error)` |
| `func f() (n int, err error)` | `func f(): (n: int, err: error)` |
| `func (p *Point) Move(dx int)` | `func (p: *Point) Move(dx: int)` |
| `if x > 0 {` | `if (x > 0) {` |
| `else if x < 0 {` | `else if (x < 0) {` |
| `for i := 0; i < n; i++ {` | `for (i = 0; i < n; i++) {` (bare `i` created for the loop; `for (var i = 0; ...)` shadows an outer `i`) |
| `for i, v := range xs {` | `for (i, v of xs) {` |
| `for _, v := range xs {` | `for (v of xs) {` (`of` = value, `in` = key/index) |
| `for x > 0 {` | `while (x > 0) {` or `for (x > 0) {` |
| `switch x {` | `switch (x) {` |
| `switch {` | `switch () {` |
| `case 1:` | `case 1: { ... }` |
| `case 1, 2:` | `case 1, 2: { ... }` |
| `default:` | `default { ... }` |
| `case v := <-ch:` | declare `v` first, then `case v = <-ch: { ... }` |
| `type Point struct { X int; Y int }` | `interface Point { X: number, Y: number }` |
| `type MyInt int` | `type MyInt int` (same structure) |
| `type Alias = int` | `type Alias = int` (same structure) |
| `func() int { ... }` | `func(): int { ... }` |
| `go func(n int) { ... }(i)` | `go func(n: int) { ... }(i)` |
| `defer f()` | `defer f()` (same) |
| anonymous `func(n int) int { return n * 2 }` | `(n: int): int => { return n * 2 }` (block required) |
| `fmt.Sprintf("hi %s", name)` | `` `hi ${name}` `` (template string) |
| `panic(x)` + `defer recover()` | `throw x` + `try { ... } catch (e) { ... } finally { ... }` |
| A bare quoted module path after `import` | An ES-style default import, e.g. `import f from "fmt"` |
| `import _ "embed"` + `//go:embed assets/logo.png` above `var logo []byte` | `import embed, { include } from "embed"` + `const logo: []byte = include("assets/logo.png")` |
| `//go:embed templates/home.html` above `var home string` | `const home: string = include("templates/home.html")` (same named import) |
| `//go:embed assets templates/*.html` above `var assets embed.FS` | `const assets: embed.FS = include("assets", "templates/*.html")` (one pattern per argument) |
| A parenthesized group of import paths | One ES-style `from` import per module; grouped imports are rejected |
| `const ( A = iota; B; C )` | unchanged; grouped annotations also work one-line (`var ( x: int; y = 2 )`) |
| `x[1:3]`, `x.(T)`, labels/`goto`, `a ? b : c` | supported as written — slicing, type assertions, labels/`goto`, and the ternary as a general expression (inside `${}` or anywhere else) |
| `fallthrough` | no equivalent; restructure the cases |
| `go build`, `go run` | `gecko build`, `gecko run` |
| `go test` | `gecko test` over `*.test.gk` files |
| `gofmt -w .` | `gecko fmt -w .` |
| `go.mod`, `go.sum` | `gecko.json`, `gecko-lock.json` (written by `gpm`) |
| `go get` / `go install` | `gpm add` / `gpm install` |
| `GOOS`, `GOARCH` | `GKOS`, `GKARCH` or `-os`, `-arch` |
| Go interface method set | Gecko `interface` is a data shape; redesign behavior with a class or concrete type |

Primitive annotations use the lowercase canonical spellings `string`, `number`,
`bool`, `int`, `byte`, and `any`. The uppercase forms (`String`, `Number`,
`Boolean`, `Int`, `Byte`, `Any`) are errors — `String`/`Number` fail with
`error[GK1002]: undefined: String` (likewise `Number`). The one exception
is a GkDoc tag: `@param {String} name` is accepted there.

## Worked transcription procedure

When asked to convert Go code to Gecko:

1. Identify the source as Go. Do **not** copy it into the target tree with a
   `.gk` extension, and do not bring `go.mod`, `go.sum`, or module paths.
2. List each Go construct in the file: short declarations, `struct`, control
   headers, cases, interfaces, formatting calls, imports.
3. Rewrite it into a new `.gk` file with the table above. Keep Go-looking
   constructs that are genuinely valid Gecko (composite literals, channels,
   `go`, `defer`, `iota`), but rewrite every import as an ES-style `from` import.
4. Run `gecko fmt <file>` immediately. If it reports a Go-ism, fix that line
   before writing more files.
5. Run `gecko build`, then `gecko run`. Plain build/run resolve the
   whole main package and package graph, multi-package included.
   Never switch to `go build` when this fails.

## Full example

Go:

```go
package main

type Person struct {
	Name string
	Age  int
}

func (p *Person) Greet() string {
	if p.Age < 0 {
		return "invalid"
	}
	return "hi " + p.Name
}

func main() {
	p := &Person{Name: "Ana", Age: 30}
	println(p.Greet())
}
```

Gecko, using an `interface` for the data shape:

```gecko
package main

interface Person {
	name: string,
	age: number
}

func (p: *Person) Greet(): string {
	if (p.age < 0) {
		return "invalid"
	}
	return `hi ${p.name}`
}

func main() {
	var p = Person{name: "Ana", age: 30}
	println(p.Greet())
}
```

`struct` is not Gecko syntax. `type Person struct { ... }` is rejected with
`'struct' is not Gecko syntax: use 'interface Name { Field: Type }'`.

A TypeScript-style class is also valid when it fits the design. Prefer `new`
and parameter properties:

```gecko
package main

class Person {
	constructor(public name: string, public age: number) {}

	greet(): string {
		if (this.age < 0) {
			return "invalid"
		}
		return `hi ${this.name}`
	}
}

func main() {
	var p = new Person("Ana", 30)
	println(p.greet())
	println(new Person("Bia", 20).greet())
}
```

`public` (or `private`, `protected`, `readonly`) on a constructor parameter
declares and initializes the field. An unmarked parameter stays local to the
constructor — it does not create a field. In common mode, constructor/method
parameters and method results may omit annotations; untyped parameters fall
back to `any` and omitted results are inferred from `return`
expressions. Construction without `new` parses but is not the documented style;
do not introduce it in new code.

## Translation rules that need thought

### `:=` is not just a spelling change

`x := 1` becomes `var x = 1`, not `x = 1`. A bare assignment to an undeclared
variable fails with `undefined: x`. The same applies to `if` and `for` headers:
declare the variable before the header.

```gecko
var err = validate(age)
if (err != null) {
	println(err)
}
```

### `iota` constant groups become enums

A Go `const ( A Kind = iota; B; C )` closed set is a Gecko nominal
`enum Kind { A, B, C }`: variants are not integers, the zero value is
the first variant, and `switch` over it must be exhaustive. Keep
`iota` only where the numeric values themselves are the API (bit flags,
wire codes).

### Loop variables: bare, var, never const

```gecko
for (i, v of xs) {
	println(i, v)
}
for (v of xs) { println(v) }
for (i in xs) { println(i) }
```

A bare name in a `for` header reuses an existing variable or is
created for the loop only; `var` in the header always creates a
loop-scoped variable shadowing an outer one; `const` in a header is
an error because the loop reassigns its variable.

### Every case body needs a block

```gecko
switch (status) {
case 200: {
	println("ok")
}
case 400, 401: {
	println("client error")
}
default {
	println("other")
}
}
```

Do not preserve Go's one-line `case 200: println("ok")` form. Do not preserve
`fallthrough`; it fails with `error[GK1001]: fallthrough is not supported:
a case does not fall into the next one; combine the values
('case 1, 2: { ... }') or extract the shared code into a function`.

### Gecko interfaces are records, not behavior

A Go interface describes behavior:

```go
type Greeter interface {
	Greet() string
}
```

Do not translate this into a Gecko `interface` with methods. Gecko's
`interface` declares fields (a named data shape):

```gecko
interface User {
	name: string,
	age: number
}

func (u: *User) Greet(): string {
	return `hi ${u.name}`
}
```

For behavior, use a class or a concrete shape with a receiver method. If the
original design depends on polymorphic interface values, ask the user how they
want the behavior modeled instead of inventing a translation.

### Template strings replace formatting calls

Use backtick strings with `${...}` and `print`/`println` in context instead
of the `fmt` formatting family: statement writes, string context formats
without writing, and the `error(...)` constructor builds an error with its
cause (`` return error(`load ${name}`, err) ``, `` throw `load failed: ${err}` ``).
Print never builds an error. Expressions, ternaries, and nested
templates are supported; a plain backtick string is a template with
nothing to interpolate (escapes live in double quotes).

```gecko
var name = "Gecko"
var a = 2
var b = 3

println(`${name}`)
println(`${a + b}`)
println(`${a > b ? "big" : "small"}`)
println(`nested ${`hi ${name}`}`)
```

An empty `${}` is a syntax error. The ternary is a general expression,
available inside a template expression and anywhere else.

### Exceptions replace panic/recover for new code

```gecko
func risky(n: int) {
	if (n == 0) {
		throw "zero"
	}
}

try {
	risky(0)
} catch (e) {
	println(`erro: ${e}`)
} finally {
	println("cleanup")
}
```

`try` needs `catch`, `finally`, or both; all blocks are braced. The constructs
are not supported inside function literals. Legacy `defer`/`panic`/`recover`
still work and appear in existing examples.

### Arrows and imports

```gecko
var double = (n: int): int => { return n * 2 }
import { Sprintf } from "fmt"
import g, { Errorf } from "fmt"
```

Arrow blocks are mandatory: `(v) => v * 2` is rejected. Named ES imports bring
exported names into scope; a default import binds the module under a local
name. Go-style quoted and aliased imports are rejected with `go-style imports
are not supported: use import name from "module"`; grouped blocks are rejected
with `grouped imports are not supported: use import name from "module"`.

### Embedded files: `//go:embed` becomes `include`

Go embeds through a comment directive above a `var`, armed by a blank
import. Gecko has neither: `include` is imported by name from `"embed"`
and only valid as a typed package-level `const`, where the mandatory
annotation (`[]byte`, `string` or `embed.FS`) decides the representation.
Translate each directive into that declaration, one literal pattern per
argument, keeping the patterns relative to the package directory exactly
as Go had them — canonical slash form, no `.`/`..` elements, nothing
normalized silently. The semantics carry over (directory subtrees skip
`.`/`_` names unless the pattern carries the `all:` prefix, `*` does not
cross `/`), with two hardenings to check while translating: known
credential files (`.env`, private keys and the like) are never embedded —
matching one directly, by glob or through `all:` fails the build, and one
inside a matched directory is excluded — and a symlink in any matched
component is an error. `embed.include(...)` is an error teaching the
named import; the alias is free (`include as inc`), and an `include` of
any other origin is an ordinary function. On the resulting `embed.FS`,
`assets.exists(name)` answers presence as a `bool` where Go code would
probe with `Open`/`Stat` and an error check.

### Cross-package visibility follows the name

Like Go, capitalization controls visibility: a PascalCase declaration
is exported as written, no `export` needed, and consumers see exactly
that spelling. A lowercase declaration is package-private until
exported — prefix form, one end-of-file list (`export { greet, other }`),
or the legacy `export greet` — and consumers then see it capitalized
(`Greet`, `Other`).

```gecko
func Greet(name: string): string {
	return "hi " + name
}
```

An interface's fields come with it and must not be exported by name.
Class fields/methods follow the same name rule on their own. An
`Error` method satisfies `error` as written. Every class also gets an
exported `New<Class>` constructor helper; cross-package code constructs
with `new model.Person("Ana")` or `model.NewPerson("Ana")`. Do not
write your own `NewPerson` or you will get
`error[GK1011]: "new Person" is already declared in this package`.
See `syntax.md` for all ES import forms.

### Go standard-library imports are allowed through ES syntax

`import fmt from "fmt"`, `import strings from "strings"`, and similar ES default
imports are valid in Gecko today. Do not "fix" them into a Gecko-specific
standard library: the shipped stdlib is Gecko, but its package names and
APIs keep their familiar spellings. The rule is about source syntax and project
tooling, not about banning Go libraries. A bare quoted module path after
`import` is not valid Gecko; use an ES-style `from` import.

## Tooling migration

| Go project file/command | Gecko replacement |
| --- | --- |
| `go.mod` | `gecko.json` (run `gpm init`) |
| `go.sum` | `gecko-lock.json` (written by `gpm`) |
| `go get example.com/lib` | `gpm add example.com/lib` |
| `go mod tidy` | `gpm install` / `gpm update` |
| `go build` | `gecko build` |
| `go run .` | `gecko run .` |
| `go test ./...` | `gecko test` (all packages by default) |
| `gofmt -w .` | `gecko fmt -w .` |
| `GOOS=linux GOARCH=arm64 go build` | `GKOS=linux GKARCH=arm64 gecko build` or `gecko build -os linux -arch arm64` |
| `go generate` | no Gecko equivalent; run the generator directly if needed |

Do not create a `go.mod` inside a Gecko project just to make a Go command work.
Use `gpm`; it owns the manifest and lockfile.

For packages inside the same project there are two schemes. Without
`source.root`, imports use `gecko.local/<manifest-name>/...`, where
`<manifest-name>` is the sanitized `name` in `gecko.json`. Plain
build/run resolve the whole package graph, multi-package included:

```sh
gecko build                # works, multi-package included
gecko run                  # works
gecko build -o out .       # works: flags before the path
gecko build . -o out       # fails: gecko: build: flag -o must come before paths; move it before the first path
```

With `"source": { "root": "src" }` in `gecko.json`, use the project name itself
instead: `import { User } from "myapp/models"` resolves to `src/models`, and
`myapp` resolves to `src`. The whole source root is discovered by plain
`gecko build` / `gecko run`, so dot builds are optional. The legacy
`gecko.local/...` prefix is not used in this mode.

Use `gpm run build` / `gpm run start` with scripts containing
`gecko build` and `gecko run` to make this repeatable.

### Pre-flight source scan

Before building a transcribed project, scan the sources. This would have caught
the leaked `swindler` constructs immediately:

```sh
rg -n ':=' --glob '*.gk' .
rg -n '\bstruct\b' --glob '*.gk' .
rg -n '\b(if|for|switch)\s+[^{(]' --glob '*.gk' .
rg -n '^\s*default:' --glob '*.gk' .
rg -n '\bboolean\b' --glob '*.gk' .
rg -n 'for \(;;\)' --glob '*.gk' .
rg -n ',\s*[A-Za-z_]+\s*=\s*range\b' --glob '*.gk' .
rg -n 'func[^\n]*\([^)]*[A-Za-z_]\s+[A-Za-z_]' --glob '*.gk' .
rg -n 'go:embed' --glob '*.gk' .
```

Every `go:embed` hit is a directive that survived transcription: migrate
it to a typed package-level `const name: []byte|string|embed.FS =
include("pattern")` with `import embed, { include } from "embed"`, and
delete the blank import that armed it.

`scripts/validate-gecko-project.sh` performs the same checks with `grep` and
then runs `gecko fmt` plus `gecko build`.

## Builtins

Do not over-correct the migration. These Go-looking pieces are valid Gecko
(note that imports are the exception: they must be ES-style `from` imports):

- `[]T{...}`, `[N]T{...}`, `map[K]V{...}`, `&T{...}`, type aliases/defined
  types, `const` groups with `iota`, multi-value `var`, and assignment-based
  `if (v, err = f(); err == null)`;
- `go`, `defer`, channels, `<-`, `select`, slicing (`xs[1:3]`), type
  assertions (`x.(T)`), labels/`goto`, and the ternary as a general
  expression;
- the full builtin set below and the standard library.

Native builtins, no import needed: `print`, `println`, `input`,
`readLine`, `inputInt`, `parseInt`, `quote`, `error(...)` and
`range(...)`. `print`/`println` accept an optional leading writer (for
example `println(os.Stderr, err)`), `quote(x)` replaces
`fmt.Sprintf("%q", x)`, and `error(...)` builds errors. `include`,
imported by name from `"embed"`, is the embed intrinsic and only valid
as a typed package-level `const`.

Universe builtins resolved by the compiler, all verified working:
`append`, `cap`, `clear`, `close`, `complex`, `copy`, `delete`,
`imag`, `len`, `make`, `max`, `min`, `new(T)` (non-class types),
`panic`, `real` and `recover` — `min(3, 1)`, `max(3, 1)` and
`clear(m)` (empties a map) included.

`;` is an optional statement terminator in Gecko, not an error. Go's automatic
semicolons need no translation, but an explicit trailing `;` is accepted after
declarations, simple statements, and braced statements (`examples/common/semicolons.gk`).

## Do not rewrite these (verified no-op constructs)

Over-correction is as harmful as copying Go syntax. These compile unchanged
once any imports are written as ES-style `from` imports:

- `&http.Client{Timeout: ...}` and other external struct literals;
- standard-library calls other than the `fmt` formatting family, which
  `print`/`println` (writing/formatting) and `error(...)` (error
  building) replace;
- `defer func() { ... }()` and plain `defer f()`;
- `func init()` with no parameters or results;
- template strings `` `hello ${name}` ``;
- `const ( A = iota; B; C )` (multiline or one-line, without annotations).

## Anti-patterns

- **Regex-only conversion.** `:=` to `=` without adding `var`, or adding `:`
  after every identifier, will break code.
- **Keeping Go type syntax.** `var n int`, `func f(a int) int`, and struct field
  declarations are rejected; `struct` itself is not Gecko syntax.
- **Keeping Go control syntax.** `if x {`, `switch x {`, and unbraced cases are
  rejected.
- **Keeping Go-style imports.** Grouped blocks and bare or aliased quoted
  imports are rejected; use ES-style `from` imports.
- **Lowercase type declaration names.** Interface/class declarations and
  `extends` parents must be PascalCase.
- **Forgotten loop declarations.** A bare `for (i, v of xs)` creates both
  names for the loop or reuses both; mixing one existing name with one new
  name is an error — declare the new one first or use `for (var i, v of xs)`.
- **Mechanical interface translation.** A Go method-set interface is not a
  Gecko `interface`.
- **Constructing classes without `new`.** Bare `Person(...)` parses but is not
  the documented style; `new Person(...)` is.
- **Declaring `NewPerson` yourself.** Every class already gets that
  helper (`error[GK1011]`).
- **Unbraced arrows or bare `catch`.** Both are syntax errors.
- **Adding Go build files.** No `go.mod`, `go.sum`, `go.work`, or `vendor/`.
- **Running Go tooling.** No `go build`, `go run`, `go test`, `go vet`, or
  `gofmt` for project work.
- **Using `GO*` variables.** Use `GK*` or `-os`/`-arch`.
- **Copying the Go test shape.** User tests are `*.test.gk` with
  `Test<Name>` functions and `describe`/`it`/`expect` from `gecko/test`,
  not `*_test.gk` with `testing.T`.

## Migration checklist

- [ ] Create fresh `.gk` files from the Go behavior; never copy/rename a `.go`
      file and then "clean it up".
- [ ] Replace every `:=` with `var`, including inside `if`, `for`, and range
      headers.
- [ ] Rewrite every Go import as an ES-style `from` import; no grouped, bare,
      or aliased Go-style imports remain.
- [ ] Leave valid constructs alone: composite literals, `iota`,
      channels, `go`, `defer`.
- [ ] Declare interface/class names and `extends` parents in PascalCase.
- [ ] Add `:` to every written type: variables, parameters, results, receivers,
      fields, generics, function types. Use lowercase canonical primitive
      names (`string`, `number`, `bool`, `int`, `byte`, `any`); `boolean`
      and uppercase aliases are errors.
- [ ] Visibility follows the name: PascalCase declarations, fields and
      methods export as written; lowercase names consumers need carry an
      `export` and are seen capitalized. Never export an interface
      field by name.
- [ ] Parenthesize `if`, `else if`, `for`, `while`, and `switch`; leave
      `select` unparenthesized.
- [ ] Brace every `case` and `default`.
- [ ] Loop variables use the header forms (bare reuses/creates, `var`
      loop-scoped, pair `for (k, v of xs)`, infinite `for (true)`).
- [ ] Remove `fallthrough`.
- [ ] Replace `struct` with `interface Name { Field: Type }`.
- [ ] Redesign Go behavioral interfaces.
- [ ] Construct classes with `new` and use parameter properties where useful;
      never declare `New<Class>` yourself.
- [ ] Prefer template strings for interpolation and `try`/`catch` for
      exceptions; give arrows a braced block.
- [ ] Public API follows the name rule above (an `Error` method needs
      no `export`).
- [ ] Replace `go.mod`/`go.sum` with `gecko.json`/`gecko-lock.json`.
- [ ] Replace Go commands with `gecko`/`gpm` commands.
- [ ] Local imports match the manifest: `gecko.local/<manifest-name>/...` when
      `source.root` is absent, or `<manifest-name>/...` under `source.root`.
      Plain `gecko build` / `gecko run` resolve the whole package graph,
      multi-package included; flags come before any path.
- [ ] Tests are `*.test.gk` files with `Test<Name>` functions and
      `describe`/`it`/`expect` from `gecko/test`; `gecko test` passes.
- [ ] Run the pre-flight `rg` scan, then `gecko fmt`, `gecko build`, and
      `gecko run`.
