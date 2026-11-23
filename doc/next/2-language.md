## Changes to the language {#language}

Gecko now uses TypeScript-style `:` annotations at every typing point. The old
Go-style spelling is rejected with a file, line and column diagnostic.

```gecko
var name: string = "gecko"

func auth(name: string, pass: string): boolean {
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
`boolean` and `int`; `boolean` is now recognized by the native frontend. The
uppercase aliases `String`, `Number` and `Boolean` remain accepted for
compatibility, but lowercase is now the documented default and is used throughout
the examples.

`new` instantiates a class: `var p = new Person("Ana", 20)`. A constructor no
longer needs a variable declared before it, and `new Person("Ana", 20).greet()`
can be used directly as an expression.

Constructor parameters marked with `public`, `private`, `protected` or
`readonly` are TypeScript-style parameter properties: `public name: string`
declares and initializes the field automatically. Unmarked parameters stay
local to the constructor. Gecko visibility is still controlled by `export`.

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
may omit types, and a result annotation is written after it.

```gecko
var double = (n: int): int => { return n * 2 }
var r = ((v: int): int => { return v + 1 })(9)
((v) => { println(`oi ${v}`) })("gecko")
```

`struct` is no longer Gecko syntax. Use `interface Name { Field: Type }` for
named field shapes; the Go bridge still emits a backing struct internally, but
the `struct` spelling is rejected in `.gk` sources.

Declared `interface` and `class` names must be PascalCase, such as
`interface User`, `interface ApiError`, `class Person` or `class ApiError`.
Lowercase names such as `interface user` or `class person` are compile errors.
A parent class named in `extends` must also be PascalCase.

Imports now use the ES-module style exclusively:

```gecko
import f from "fmt"               // default import
import { Sprintf } from "fmt"     // named imports
import g, { Errorf } from "fmt"   // both in one statement
```

A default import binds the module under a local name. Named imports bring
specific exported names into scope. The two forms can be combined, repeated
imports from the same module are allowed, and duplicate names are diagnosed.
Go-style `import "path"`, `import alias "path"` and grouped `import ( ... )`
blocks are rejected with a file, line and column diagnostic. Use one ES-style
import per module instead.

A semicolon is now an optional statement terminator. Newlines still separate
statements, but `var total = 0;`, `println(total);` and
`if (ok) { println("yes") };` are accepted as well. Empty semicolons are
ignored, and the semicolons inside `for (i = 0; i < 10; i++)` keep their usual
loop-header meaning. `gecko fmt` preserves statement terminators; redundant
empty semicolons are normalized away.

<!-- github.com/TheKingDevs/gecko/issue/12854 -->

Gecko 1.28 allows [omitting the type](/ref/spec#Omitting_composite_literal_types)
of a [composite literal](/ref/spec#Composite_literals) whenever its type can be
[inferred](/issue/12854) from [assignment context](/ref/spec#Assignability).
Previously, a composite literal could omit its type only when appearing within
an enclosing array, slice, or map literal.

```go
type Point struct{ X, Y float64 }

var origin Point  = {}      // Point{}
var ptr    *Point = {1, 2}  // &Point{1, 2}
```

<!-- github.com/TheKingDevs/gecko/issue/3939 -->

Starting with Gecko 1.28, the [conversion](/ref/spec#Conversions_to_and_from_a_string_type)
of an integer value `x` to a string type is valid only if `x`'s underlying type is `byte`
or `rune`, or if `x` is an untyped rune constant.
The ability to convert any integer value to a string type has been removed.
This new restriction lifts a long-existing `vet` check to the language level.
See [issue #3939](/issue/3939) for a discussion of this change.

## Gecko control syntax

Gecko now requires parentheses around control headers and braced blocks in
every `case`/`default` clause. Sources that use `if cond {`, `for cond {`,
`switch x {`, or an unbraced case are rejected at compile time by Gecko's own
lexer and parser. The same frontend powers `gecko fmt`, which preserves the
Gecko spelling. See [Gecko control syntax](../gecko-syntax.md) for the full set
of forms, including `while (cond)` and `for ()`.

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
default: {
	println(label)
}
}
```

Backtick strings with `${...}` are template strings. They interpolate
variables, expressions, string expressions and ternaries in `print`,
`println`, assignments and return values, without `fmt.Printf` or
`fmt.Sprintf`. A backtick string without `${...}` remains a raw string.
An interpolation can now include a `fmt` format spec after `:`, written
without the leading percent: `${n:04d}`, `${price:.2f}`, `${s:q}` or
`${price:*.*f, width, 3}`. All flags, widths, precisions, verbs and argument
indexes are supported natively, and several specs in one template are fused
into a single `Sprintf` call. No `fmt` import is required in Gecko source.
Malformed specs produce a Gecko diagnostic with the source location.

```go
string('a')     // "a"
string(97)      // invalid: 97 is not a rune constant
```

### Shorthand collection and object literals

Gecko accepts JavaScript-style literals alongside the existing Go-style
composite literals. Shorthand is lowered only when emitting Go; `gecko fmt`
keeps the Gecko spelling unchanged.

```gecko
var fruits = ["apple", "banana"]                 // []string
var scores = {"ana": 20, "bia": 25}               // map[string]int
var ana = {name: "ana", age: 20, admin: true}      // anonymous struct
var cid: User = {name: "cid", age: 30, admin: false}
```

An object literal with identifier keys becomes an anonymous Go struct when no
named type is known; with an explicit expected type it becomes that named type.
A map literal uses quoted or parenthesized keys. Without expected type, `{}` is
an empty object; use `map[K]V{}` or an annotation for an empty map. Verbose forms
such as `[]int{1, 2}`, `map[string]int{"ana": 20}` and `Point{X: 1, Y: 2}` keep
working.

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

Untyped class parameters use the backing `interface{}` type, while top-level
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
when possible (otherwise it also becomes `interface{}`). Free-standing methods
still need a typed receiver, such as `func (p: *Point) move(dx, dy)`; their
parameters and results may still be inferred. Typed mode continues to require
explicit constructor/method/function parameters and result annotations on
value-returning methods and functions. An explicit `void` result is valid in
both modes for functions and methods: `func test(): void { ... }` lowers to a
function with no result.

Frontend errors now print a numbered source frame with the message once in the
headline and the location once in the pointer. The offending span is underlined
with carets, and every `examples/invalid_*.gk` case gets the same frame,
including the new switch-scope fixtures:

```text
gecko: TypeError: Expected a value string in x
  --> main.gk:4:18
     |
  02 |
  03 | func main() {
> 04 |     var x: string = 19;
     |                     ^^
  05 |     println(x)
  06 | }
     |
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
