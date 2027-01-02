## Changes to the language {#language}

Gecko uses TypeScript-style `:` annotations at every typing point. The
spelling without `:` is rejected with a file, line and column diagnostic.

```gk
var name: string = "gecko"

func auth(name: string, pass: string): bool {
	return name == "ana" && pass == "segredo"
}

func split(n: int): (int, int) {
	return n / 2, n % 2
}

interface Point {
	X: number
	Y: number
}

func (p: Point) String(): string {
	return "point"
}
```

Primitive annotations use the lowercase Gecko names `string`, `number`,
`bool` and `int`; `bool` is the only spelling of the truth type, and
writing `boolean` is a compile error whose diagnostic teaches `bool`.
There are no uppercase aliases: `String` and `Number` are undefined
names, and lowercase is used throughout the examples.

`new` instantiates a class: `var p = new Person("Ana", 20)`. A constructor no
longer needs a variable declared before it, and `new Person("Ana", 20).greet()`
can be used directly as an expression.

Constructor parameters marked with `public`, `private`, `protected` or
`readonly` are TypeScript-style parameter properties: `public name: string`
declares and initializes the field automatically. Unmarked parameters stay
local to the constructor. The modifiers are enforced: reading a `private`
or `protected` field from outside the class, or assigning a `readonly`
field outside its constructor, is a compile error. Package visibility is
still controlled by `export` (and PascalCase names, which export as
written). A child method marked `override` is verified against the
parent, and a near-miss spelling of a parent method is rejected with a
did-you-mean error. Callback parameters can be typed with the arrow
spelling, `cb: (msg: string) => void`. `input` throws an error wrapping
`io.EOF` at end of input (an empty Enter still returns `""`), and
`readLine`, `inputInt` and `parseInt` share its reader.

```gecko
class Person {
	constructor(public name: string, public age: number) {}

	greet(): string {
		return `oi ${this.name}`
	}
}
```

`try`, `catch`, `finally` and `throw` are Gecko statements. `catch (e)` binds
the thrown value without a type annotation, `finally` always runs, and `try`
requires at least one of `catch` or `finally`.

```gecko
try {
	throw "zero"
} catch (e) {
	println(`erro: ${e}`)
} finally {
	println("limpeza")
}
```

Anonymous functions (`func () { ... }()`) and arrow literals are supported as
values and callbacks. Arrow literals require a braced block; the parameter list
may omit types, and a result annotation is written after it. A function
literal without a result annotation infers its result from its return
statements, like an arrow: `var f = func() { return 42 }` returns an `int`.

```gecko
var double = (n: int): int => { return n * 2 }
var r = ((v: int): int => { return v + 1 })(9)
((v) => { println(`oi ${v}`) })("gecko")
```

`struct` is not Gecko syntax. Use `interface Name { Field: Type }` for named
field shapes; the `struct` spelling is rejected in `.gk` sources.

Declared `interface` and `class` names must be PascalCase, such as
`interface User`, `interface ApiError`, `class Person` or `class ApiError`.
Lowercase names such as `interface user` or `class person` are compile errors.
A parent class named in `extends` must also be PascalCase.

Inheritance crosses packages: `class Dog extends lib.Animal`, or a
named-import parent, dispatches virtually and converts to the parent
type exactly as a same-package parent, through as many packages as
the chain spans. The parent class and every member overridden or
used must be exported by their package; a private member of another
package cannot be overridden or reached through `super`, and a shape
or standard-library type cannot be extended.

`enum` declares a nominal closed set of variants:

```gecko
enum Color {
	Red
	Green
	Blue
}

var current: Color = Color.Green
println(current) // Green
```

A value is not an `int` or a `string`: no conversion, arithmetic or
ordering, and the zero value is the first variant. A `switch` over an
enum must cover every variant or carry a `default`, so adding a
variant turns unhandled switches into compile errors. Variants print
and marshal as their name. `export enum` carries the variants across
packages (`lib.Color.Red`, or a named import). Variants with values
(`Red = 1`, `Red(1)`) are compile errors: an integral constant bag is
not an enum, and associated values wait for pattern binding.

Imports now use the ES-module style exclusively:

```gecko
import f from "fmt"               // default import
import { Sprintf } from "fmt"     // named imports
import g, { Errorf } from "fmt"   // both in one statement
```

A default import binds the module under a local name. Named imports bring
specific exported names into scope, and `as` renames one locally
(`import { Animal as Bicho } from "..."`), for calls, types, construction
and `extends`. The two forms can be combined, repeated imports from the
same module are allowed, and duplicate names are diagnosed. Common-mode
inference also reads imported contracts: a parameter or result fed by
`lib.make(...)` or a named import infers its declared type instead of
degrading to `any`.
Imports without `from` (`import "path"`, `import alias "path"`) and grouped
`import ( ... )` blocks are rejected with a file, line and column diagnostic.
Use one ES-style import per module instead.

Hostile source shapes are bounded in linear time instead of hanging the
compiler: nesting over 200 levels or an operator or selector chain
over 256 operators is rejected with the correction in the diagnostic.
Flat lists and generated tables stay unbounded.

A semicolon is now an optional statement terminator. Newlines still separate
statements, but `var total = 0;`, `println(total);` and
`if (ok) { println("yes") };` are accepted as well. Empty semicolons are
ignored, and the semicolons inside `for (i = 0; i < 10; i++)` keep their usual
loop-header meaning. `gecko fmt` preserves statement terminators; redundant
empty semicolons are normalized away.

A composite literal may omit its type when the expected type is known from
the assignment context:

```gecko
interface Point {
	X: number
	Y: number
}

var origin: Point = {}   // zero Point
```

Converting an integer value to a string type is valid only when the value is
a `byte`, a `rune`, or an untyped rune constant. Converting any other integer
to a string is a compile error; format the number instead (for example with a
template string).

```gecko
var letter: string = string('a')   // "a"
// string(97) is invalid: 97 is not a rune constant
```

## Gecko control syntax

Gecko now requires parentheses around control headers and braced blocks in
every `case`/`default` clause. Sources that use `if cond {`, `for cond {`,
`switch x {`, or an unbraced case are rejected at compile time by Gecko's own
lexer and parser. The same frontend powers `gecko fmt`, which preserves the
Gecko spelling. See [Gecko control syntax](../gecko-syntax.md) for the full set
of forms, including `while (cond)` and `for (true)`.

Variables shared by several switch clauses are now declared before the first
`case`, directly inside the switch. They use the ordinary `var` rules (`common`
infers the type; `typed` requires an annotation), are initialized once on switch
entry, and are visible to every clause but not after the switch. Each clause is
an isolated braced scope, so the same local name can be used in different cases
without a conflict. There is no fallthrough. `public case` and `private case`
are rejected; `public` and `private` remain valid only as existing class
parameter-property and field modifiers. `select` is unchanged: braced clauses
and no shared section.

```gecko
var n = 2
switch (n) {
var label = "one"
case 1: {
	var local = "first"
	println(label, local)
}
case 2: {
	var local = "second"
	println(label, local)
}
default {
	println(label)
}
}
```

Backtick strings with `${...}` are template strings. They interpolate
variables, expressions, string expressions and ternaries in `print`,
`println`, assignments and return values. A backtick string without `${...}`
remains a template string with nothing to interpolate; there is no
third raw-string mode (escapes live in double quotes). An interpolation can include a format spec after `:`,
written without a leading percent: `${n:04d}`, `${price:.2f}`, `${s:q}` or
`${price:*.*f, width, 3}`. Flags, widths, precisions, verbs and argument
indexes are supported natively. Malformed specs produce a Gecko diagnostic
with the source location.

### Shorthand collection and object literals

Gecko accepts JavaScript-style literals alongside the verbose composite
literals. `gecko fmt` keeps the spelling you wrote unchanged.

```gecko
var fruits = ["apple", "banana"]
var scores = {"ana": 20, "bia": 25}
var ana = {name: "ana", age: 20, admin: true}      // anonymous shape
var cid: User = {name: "cid", age: 30, admin: false}
```

An object literal with identifier keys becomes an anonymous shape when no
named type is known; with an explicit expected type it becomes that named type.
The expected type is supplied by a declaration annotation, an assignment
target or a declared result alike, for objects, slices, maps and arrays:
`user = {name: "bia", age: 25}` and `return {name: "cid", age: 30}` build
the `*User` the target or result declares, and `nums = [4, 5, 6]` fills a
`[3]int`. The same propagation covers nested fields, slice and map
elements and call arguments with a declared parameter type; a class
literal never runs the constructor (`new` is the form that does). Entries
stay keyed by decision: the positional form `{1, 2}` is a compile error
teaching `{name: value}` even with a known expected type, because the key
is what survives field additions, reordering and same-typed fields; the
verbose `Point{1, 2}` keeps the positional spelling where the type is
named. A map literal uses quoted or parenthesized keys. Without expected
type, `{}` is an empty object; use `map[K]V{}` or an annotation for an
empty map. Verbose forms such as `[]int{1, 2}`, `map[string]int{"ana": 20}`
and `Point{X: 1, Y: 2}` keep working.

### Project source root

`gecko.json` may now declare `"source": { "root": "src" }`. When present,
sources under that directory are discovered automatically by `gecko build` and
`gecko run`, and local imports are written relative to the project name:
`import { User } from "pgk/models"` resolves to `src/models` when the manifest
name is `pgk`. The name prefix also covers the root itself, so `pgk` maps to
`src`. This replaces the older `gecko.local/<name>/...` form for projects that
opt in; projects without `source.root` keep the old resolution exactly as
before. External and `gpm` module imports are unaffected.

The `"type"` field in `gecko.json` controls strict typing. `"typed"` requires
explicit types on inferred `var`/`const` declarations and arrow parameters;
`"common"` (the default when the field is missing) keeps inference such as
`var name = "bia"`. Common mode also lets constructors, methods and top-level
functions omit parameter and return annotations:

```gecko
class Person {
	constructor(name, age) {
		this.name = name
		this.age = age
	}

	greet() {
		return "Olá, tudo bom?"
	}
}

func auth(name, pass) {
	return name == "admin" && pass == "gecko"
}
```

Untyped class parameters use `any`, while top-level
function parameters are inferred from body uses and call sites, including
callbacks passed as values. Pointer expressions take part in that inference:
`new User(...)` and `&value` yield pointer results, `*p` yields the pointee
type, and an address-of argument infers a pointer parameter; `null` returns stay
compatible with an inferred pointer result. An omitted result can therefore be
optional without writing `?`:

```gecko
func find(id) {
	if (id == 1) {
		return new User("bia")
	}
	return null
}

var user = find(1)
println(user?.name)
```

An omitted method or function result is inferred from its `return` expressions
when possible (otherwise it also becomes `any`). Free-standing methods
still need a typed receiver, such as `func (p: *Point) move(dx, dy)`; their
parameters and results may still be inferred. Typed mode continues to require
explicit constructor/method/function parameters and result annotations on
value-returning methods and functions. An explicit `void` result is valid in
both modes for functions and methods: `func test(): void { ... }` is a
function with no result.

Frontend errors now print a numbered source frame with the message once in the
headline and the location once in the pointer. The offending span is underlined
with carets, and every `examples/invalid/*.gk` case gets the same frame,
including the new switch-scope fixtures:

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

Colored frames use a semantic palette: bright-red prefix and line marker,
bright-magenta typed labels, bright-green hints, yellow strings, blue keywords,
cyan types and numbers, gray punctuation and context numbers, and bright-red
carets. Paths are shortened relative to the working directory. Colors follow
`GECKO_COLOR`, `NO_COLOR`, `FORCE_COLOR` and terminal detection;
`GECKO_COLOR` wins over the other switches.

GkDoc comments (`/** ... */`) are now recognized before declarations, methods
and constructors. `@param { Type } name - description` tags are validated
against the signature and provide parameter types in common mode; `gecko fmt`
preserves the original comment, including a description followed immediately by
`*/`.

Safe navigation now covers indexing, slicing and calling, not only member
access: `scores?.[0]`, `scores?.[lo:hi]` and `callback?.()` evaluate to `null`
when the receiver is null, without evaluating the index, bounds or arguments.
The unsafe-index and unsafe-call diagnostics teach these spellings.

Declarations can be created already exported, and the public names of a
file can be collected in one end-of-file list. The legacy single name
stays accepted:

```gk
export func getId(db, name) { ... }
const Tts = (voz: string, prompt) => { return voz + prompt }
interface User { name: string }

export { Tts, User }
```

A `const` with a runtime initializer is an immutable binding
initialized once; a `const` with a compile-time initializer stays a
constant. Reassigning either is a compile error.

Loops gained `in`/`of` iteration — `in` binds the key, `of` binds
the value, and the pair form `for (key, value of xs)` binds both —
and the `range(...)` builtin. The older spellings `for ()` and
`for (key, value = range xs)` are compile errors teaching
`for (true)` and the pair form; the single-variable range clause
remains for channels, integer counts and one-value iterators.
`while` is its own loop with one bool condition, and `default` takes no
colon: `default { ... }` is the only spelling in `switch` and `select`,
and `default: { ... }` is a compile error teaching the colon-free form:

```gk
for (user of users) { println(user) }
for (index in users) { println(index, users[index]) }
for (index, user of users) { println(index, user) }
for (n of range(3)) { println(n) }
println(range(2, 5), range(5, 0, -2))

switch (value) {
case 1: { println("one") }
default { println("other") }
}
```

A bare name in a `for` header reuses an existing variable or is
created for the loop only; `var` in the header always creates a
loop-scoped variable; `const` in a header is a compile error.

Class hierarchies and null contracts now span the whole package: a base
class in one file, a subclass in another and the use in a third dispatch
virtually and convert to the base type exactly as in one file, and an
optional return, field or global declared in another file (or in an
imported Gecko package) is checked at every use. `gecko run` builds the
whole package around `main` plus the project packages it imports.
Exporting a class exports the class only, never its members; an
imported class is constructed with `new lib.ClassName(...)` or a named
import (and can be extended, as above).

Compiler diagnostics are framed on the original source in the names as
written, with the correction named, the same as frontend diagnostics:
generated names, staged paths and backend vocabulary never reach the
user, and secondary errors caused by the first are not repeated.
Diagnostics also carry a stable category code in both renderings —
`error[GK1002]: undefined: nope` in text, `"code":"GK1002"` with
`-json` — from one catalog shared by the frontend and the compiler
translation: syntax, undefined names, null safety, enum, export,
arity, missing members, the `boolean` spelling, legacy loop forms,
imports, redeclarations, assignment to `const`/`readonly`,
conversions, returns, `void` used as a value, and the existing
`GK1024` for incompatible types. The catalog is documented in
`doc/gecko-diagnostics.md`. The underlined span now covers the whole
token the compiler points at (a string literal, a selector member),
with `endColumn` in JSON naming the column just past it.
`string(n)` with an integer other than `byte`/`rune` is rejected
teaching both readings: `strconv.Itoa(n)` for the decimal text and
`string(rune(n))` for the character it names.

### Block-terminated statements {#block-terminated-statements}

A statement that ends with a block no longer needs a semicolon (or a
newline) before the next statement: `} return x` after a `try`, `if`,
`while` or `switch` block on the same line is valid Gecko. `gecko fmt`
still puts the next statement on its own line.

### `any` fallbacks name themselves {#any-fallback}

When a value whose type was never declared or resolved — an
unannotated parameter inference could not pin down, or `return`
expressions that disagree in common mode — reaches an operation that
rejects `any`, the diagnostic now says so and teaches the fix:
annotate the parameter or result it comes from. The language
reference gained a "When a value becomes `any`" section separating
declared `any`, interop `any` and inference fallback, including the
honest limit that nothing warns at the fallback itself today; typed
mode keeps rejecting the unresolved declaration outright.

### Embedded files with `include` {#embedded-files}

Files now embed into the binary with a typed native declaration
instead of a directive comment. `include` is a named import from
`"embed"`, valid only as the initializer of a package-level `const`
whose annotation — `[]byte` or `string` for exactly one file,
`embed.FS` for a tree — is mandatory and decides the form, identically
in `common` and `typed` projects:

```gecko
import embed, { include } from "embed"

const logo: []byte = include("assets/logo.png")
const home: string = include("templates/home.html")
const assets: embed.FS = include("assets", "templates/*.html")
```

Patterns are independent double-quoted literals relative to the
declaring package, in canonical form only (no absolute paths, `.`/`..`
elements, empty elements or backslashes; nothing is normalized), with
a per-pattern `all:` prefix admitting hidden and `_` elements that a
directory scan otherwise skips. Every pattern must match at least one
file or non-empty directory. `embed.FS` gains a lowercase
`exists(name)` membership test that never cleans its argument, beside
`ReadFile`/`ReadDir`/`Open` returning errors as values and globbing
through `fs.Glob`. Known credential names are refused when matched
directly, by glob or through `all:` (no opt-out) and excluded inside a
matched directory; a symlink in any matched component is an error and
is never followed. Content enters the binary byte for byte, entries
are deterministically ordered with no embedded modification times, and
changing an asset recompiles only the affected package. The full
guide — patterns, HTTP and template serving, the modular
package-owns-its-assets layout, common errors and anti-patterns — is
[Embedded files](../gecko-syntax.md#embedded-files) in the language
reference.
