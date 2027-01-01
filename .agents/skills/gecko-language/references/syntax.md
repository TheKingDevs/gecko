# Gecko Syntax Reference

Verified against Gecko `v1.0.0` (`doc/gecko-syntax.md`,
`doc/next/2-language.md`, the `examples/` suite, `examples/check.sh`, and
end-to-end builds with `bin/gecko`). Gecko syntax is parsed by Gecko's own
frontend; the production compiler frontend is the migrated Gecko syntax
package and there is no transpilation step.

## Program shape

```gecko
package main

import fmt from "fmt"

func main() {
	fmt.Println("hello, gecko")
}
```

- A runnable program uses `package main` and `func main()`.
- A library uses its own package name, for example `package greet`.
- Statements are normally one per line. A trailing `;` is an **optional
  terminator** after declarations, simple statements, and braced statements;
  leading or repeated `;` are ignored as empty statements. The semicolons in
  `for (...;...;...)` keep their loop meaning. `examples/common/semicolons.gk` is the
  verified reference. Comments use `//`, `/* ... */`, and GkDoc `/** ... */`.
- Every `.gk` file compiled by `gecko build` or `gecko run` must be valid Gecko
  syntax, including files copied from installed packages.
- `print`, `println`, `input`, `readLine`, `inputInt`, `parseInt`,
  `quote`, `error(...)` and `range(...)` are native builtins; the example
  above uses `fmt.Println` to show an ES default import of a
  standard-library package.

## Declarations and assignment

```gecko
var name = "gecko"           // inferred string
var count: int = 3           // explicit type
var ready: bool           // zero value
const limit = 3

const (
	A: int = iota
	B
	C
)

count = 4                    // reassignment
count, name = count+1, "g"   // multiple assignment
count++                      // increment statement
```

Rules:

- `:=` is **not** Gecko syntax. Use `var name = value`.
- A written type goes after `:`: `var count: int`, never `var count int`.
  This applies to `var`, `const`, parameters, results, receivers, interface
  fields, generic parameters, and function types.
- `"type": "typed"` in `gecko.json` requires the annotation on inferred
  `var`/`const` declarations, arrow parameters, constructor/method/function
  parameters, and results of value-returning methods and functions during
  `gecko build`/`run`. Missing `"type"` or `"type": "common"` keeps inference
  valid, including omitted class and top-level function annotations; explicit
  annotations still work in common mode. An explicit `void` result is valid in
  both modes. Frontend errors print a numbered source frame with carets under
  the offending span and Gecko syntax colors on a TTY; the message stays in the
  headline and the path appears once in the pointer. The `gecko fmt` command
  ignores the mode and never rewrites source syntax.
- Multiple names can share a type: `var q, r: int = split(7)`.
- The zero value is available without an initializer:
  `var label: string`, `var n: int`, `var err: error`.
- **Grouped `var`/`const` with annotations must be one name per line.**
  `var ( x: int; y = 2 )` passes `gecko fmt` but fails the build with
  `syntax error: unexpected :, expected type`. The multiline form works;
  an unannotated group (`var ( x = 1; y = 2 )`) also works.
- Short declarations are forbidden in `if` and `for` headers. Declare the
  variable first, then assign it in the header:

```gecko
var err: error = null
if (err = maybe(); err != null) {
	println("failed")
}
```

Multi-value if-init works the same way for comma-separated results and blank
identifiers. Predeclare every variable before the header:

```gecko
var n = 0
var err: error = null
if (n, err = strconv.Atoi("42"); err == null) {
	println(n)
}
```

The same pattern rewrites the real `rtx` line
`if info, ok := debug.ReadBuildInfo(); ok {` as `var info: *debug.BuildInfo`,
`var ok = false`, `if (info, ok = debug.ReadBuildInfo(); ok) { ... }`; whether
that particular standard-library package is available depends on the backing
Go toolchain.

### Type declarations

Plain aliases and defined types keep their structure:

```gecko
type Celsius = float64   // alias
type MyInt int           // defined type
```

`struct` is **not** Gecko syntax. `type Point struct { X: int }` is rejected
with `'struct' is not Gecko syntax: use 'interface Name { Field: Type }'`.
Use an `interface` for every named field shape; see below.

## GkDoc

GkDoc is Gecko's TSDoc-style documentation comment. It starts with `/**`, ends
with `*/`, and may precede a function, method, constructor, or other top-level
declaration:

```gecko
/** Auth is a function for authtentication users
 * @param { String } name - username for login*/
func Auth(name) {
	println(`welcome ${name}`)
}
```

`@param { Type } name - description` is checked against the declaration's
parameters. Unknown names, missing or invalid types, duplicate tags, and
type/annotation mismatches are frontend errors with the same source frame as
other diagnostics. Gecko type spellings apply: `String`/`string` lower to
`string`, `number` lowers to `float64`, and named types must be declared in the
file or be qualified.

In common mode, a GkDoc type supplies the backing type for an otherwise untyped
parameter, including method and constructor parameters. In typed mode it must
agree with the explicit annotation. Prose and other tags are preserved
verbatim, including the exact one-line closing `*/` form shown above.

## Control flow

### `if` / `else if` / `else`

Parentheses are mandatory, even for a single identifier.

```gecko
if (ok) {
	println("ok")
} else if (count > 10) {
	println("many")
} else {
	println("few")
}
```

### `for`

```gecko
for (i = 0; i < 10; i++) {
	println(i)
}

var xs = []int{10, 20, 30}
for (value of xs) {
	println(value)
}
for (index in xs) {
	println(index, xs[index])
}
for (index, value of xs) {
	println(index, value)
}
for (n of range(3)) {
	println(n)
}
println(range(5), range(2, 5), range(5, 0, -2))

for (true) {      // infinite loop
	break
}
```

- `in` binds the key/index, `of` binds the value (slice index/element,
  map key/value, string byte-offset/rune). Binding both is the pair
  form: `for (i, v of xs)`, never `for i, v := range xs` or
  `for (i, v = range xs)`. `in`/`of` over a channel or an integer is
  an error (a channel receives with `for (v = range ch)`); the target
  must be a name, not a literal (`for (0 in range(100))` is rejected).
- `range(stop)`, `range(start, stop)` and `range(start, stop, step)`
  build a `[]int`; a zero step panics.
- A bare name in the header reuses an existing variable (visible
  after the loop) or is created for the loop only. `var` in the header
  always creates a loop-scoped variable, shadowing an outer one:
  `for (var i = 0; i < 10; i++)`, `for (var user of users)`.
- `const` in a header is an error: the loop reassigns its variable.
- Omitting a half is written with `_` or by choosing the single form:
  `for (v of xs)`, `for (k in xs)`, `for (_ of xs)`.
- `continue` and `break` work as expected.

### `while`

```gecko
var n = 3
while (n > 0) {
	n--
}
```

`while (cond)` is its own loop with one bool condition, not a `for`
alias: parentheses are required, init/post clauses and `in`/`of` are
rejected with the `for` spelling, and a non-bool condition is an error.

### `switch`

```gecko
switch (value) {
case "a": {
	println("a")
}
case "b", "c": {
	println("b or c")
}
default {
	println("other")
}
}
```

- `switch (value)`, not `switch value`.
- `switch ()` is a switch with no tag; its cases are bool expressions.
- Every `case`/`default` requires a braced block. `default` takes no
  colon (`default { ... }` only; `default: { ... }` is a compile error),
  in `switch` and `select`. `public case` and `private case` are rejected.
- Variables needed by every clause are declared before the first `case`,
  directly inside the switch. They follow the ordinary `var` rules: inferred
  in `common` mode, explicitly typed in `typed` mode. Each declaration is one
  named `var` statement; grouped declarations, `const`, `_`, multiple names, and
  duplicate shared names in one switch are rejected:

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
  }
  ```

  Shared variables are initialized once on switch entry, visible in every
  clause of that switch, and not visible after it. Each clause is an isolated
  scope, so the same local name may appear in different clauses.
- Do not use `fallthrough`; the backing compiler reports `fallthrough statement
  out of place`.

### `select`

`select` does **not** take parentheses, but its clauses must be braced.

```gecko
var done = make(chan string, 1)
done <- "ready"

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

## Functions, closures, and arrows

```gecko
func sum(a: int, b: int): int {
	return a + b
}

func split(n: int): (int, int) {
	return n / 2, n % 2
}

func classify(n: int): (label: string, ok: bool) {
	if (n > 0) {
		label = "positive"
		ok = true
	}
	return
}

func join(parts: ...string): string {
	var out = ""
	var part = ""
	for (part of parts) {
		out += part
	}
	return out
}

func counter(): func(): int {
	var n = 0
	return func(): int {
		n++
		return n
	}
}

func trace(name: string) {
	defer println("exit", name)
	println("enter", name)
}
```

Rules:

- Parameters use `name: Type`; a variadic parameter is `items: ...string`.
- Results use `): Type`; multiple results use `): (int, int)`; named results
  use `): (label: string, ok: bool)`.
- In common mode, top-level functions may omit parameter and result
  annotations: `func auth(name, pass) { ... }`. Untyped parameters are inferred
  from body uses and call sites, including callbacks passed as values;
  unresolved parameters use the backing `interface{}` type. Pointer expressions
  participate: `new User(...)` and `&value` infer pointer results, `*p` infers
  the pointee type, and `&local` infers a pointer parameter. A literal `null`
  return stays compatible with an inferred pointer result, so a function with
  `new User(...)` and `null` returns infers an optional result without `?`, and
  `var user = find(1)` keeps that type. Omitted results are inferred from all
  `return` expressions when they agree (including multiple results and calls to
  other functions), otherwise falling back to `interface{}`. Typed mode
  requires explicit parameters and results on value-returning functions.
- A function with no result omits the result type: `func trace(name: string)`.
  An explicit no-value result is also accepted and equivalent:
  `func test(): void { ... }`; it lowers to a Go function with no result.
- Function types preserve the annotation style: `func(): int`.
- Closures and named function literals use the same rules:
  `func(): int { return 1 }()`: `func () { println("hi") }()` is valid.
- `defer` is supported.

### Methods and receivers

```gecko
interface Point {
	X: number
	Y: number
}

func (p: Point) String(): string {
	return "point"
}

func (p: *Point) move(dx: int, dy: int) {
	p.X += dx
	p.Y += dy
}
```

The receiver uses `name: Type`; use `*Type` for a pointer receiver. The receiver
type is required even in common mode, where only the method's parameters and
results may be inferred. Interface and class declaration names are
`PascalCase`; `String()` above is a method identifier, not a type name. Methods
are declarations like any other and are private unless exported. Export the
whole interface with `export { Point }`; capitalized fields such as `X`/`Y` are
exported with it and must not be exported by name.

### Arrow functions

```gecko
func apply(v: int, f: func(n: int): int): int {
	return f(v)
}

var double = (n: int): int => { return n * 2 }
println(double(4))
println(apply(4, (n: int): int => { return n * 2 }))
println(((v: int): int => { return v + 1 })(9))
((v) => { println(`oi ${v}`) })("gecko")
(() => { println("sem argumentos") })()
```

- Syntax: `(params): Type => { ... }`; the result annotation is optional.
- Typed parameters keep `name: Type`; untyped arrow parameters use the backing
  `any` type.
- **A braced block is required.** `(v: int) => v * 2` is rejected with
  `arrow requires a braced block: use => { ... }`.
- Missing parameter lists and missing result colons have their own diagnostics
  (`arrow requires a parameter list`, `arrow results require ':'`).

## Interfaces (named field shapes)

Gecko `interface` declares a named record shape. It is not a Go behavioral
interface, declares no methods, and replaces the old `struct` spelling.

```gecko
interface User {
	name: string,
	age: number
}

var u = User{name: "Ana", age: 30}
println(u.name, u.age)
```

Declared interface names must be `PascalCase`; a lowercase name is rejected
with `interface name must be PascalCase: use 'interface User'`. Fields use
`name: Type`, separated by commas or newlines; a trailing comma is allowed.
Export the interface as a whole (never its fields by name) — and see the
visibility note about capitalized field names. Generic
shapes keep their parameters:

```gecko
interface Box[T: any] {
	value: T
}

var b = Box[int]{value: 7}
```

Embedded-style composition is not part of the Gecko surface; keep shapes flat
or use a class.

## Classes and inheritance

```gecko
class Person {
	constructor(public name: string, public age: number) {}

	greet(): string {
		return `hello, ${this.name}`
	}
}

class Empty {
	label: string
}

var p = new Person("Ana", 30)
println(p.greet())
println(new Person("Bia", 20).greet())

var e = new Empty()
e.label = "free"
```

- Class declaration names and parents in `extends` must be `PascalCase`; a
  lowercase name is rejected with `class name must be PascalCase: use 'class
  Person'` (or the matching parent-class diagnostic).
- Construct with `new ClassName(...)`; the expression can be chained:
  `new Person("Ana", 30).greet()`.
- `this.field` refers to the instance.
- A `constructor` is optional; a class with no constructor still gets
  `new Empty()`.
- Parameters marked `public`, `private`, `protected`, or `readonly` are
  TypeScript-style parameter properties: `public name: string` declares and
  initializes `this.name` automatically. Unmarked parameters stay local.
- Fields may still be declared before the constructor or introduced by
  `this.field = value` inside it. A parameter with no type is inferred from a
  declared field with the same name, otherwise it uses the backing
  `interface{}` type.
- In common mode, constructor/method parameters and method results may be
  omitted entirely. An omitted result is inferred from all `return`
  expressions when they agree, and falls back to `interface{}` when they do
  not. A GkDoc `@param` type can supply a backing type for an untyped parameter.
  Typed mode requires the corresponding annotations: untyped class parameters
  and results on value-returning methods are rejected.
- A parameter assigned to a differently named field (`this.fullName = name`)
  is not promoted a second time.
- `extends` and `super(...)` handle inheritance:

```gecko
class Animal {
	constructor(public kind: string) {}

	speak() {
		println(this.kind)
	}
}

class Dog extends Animal {
	constructor() {
		super("cachorro")
	}
}

class Cat extends Animal {
}

var dog = new Dog()
dog.speak()
var cat = new Cat()
cat.kind = "cat"
```

- `super(...)` initializes the parent part and is only valid in a constructor
  of a class that has `extends`.
- A parent with no constructor is initialized automatically.
- The parent may live in another package: `class Dog extends lib.Animal`
  or a named-import parent (`extends Animal`) dispatches virtually and
  converts to the parent type exactly as a same-package parent, across
  as many packages as the chain spans. The parent class and every
  member overridden or used must be exported by their package; a
  private member of another package cannot be overridden or reached
  through `super`, and a shape or standard-library type cannot be
  extended — compose those as a field.
- Older bare `Person(...)` construction still parses, but prefer `new`.

## Generics

```gecko
interface Box[T: any] {
	value: T
}

func first[T: any](xs: []T): T {
	var zero: T
	if (len(xs) == 0) {
		return zero
	}
	return xs[0]
}

func Map[T: interface{ ~int | ~string }](xs: []T): []T {
	var out = make([]T, 0, len(xs))
	var x: T
	for (x of xs) {
		out = append(out, x)
	}
	return out
}
```

Generic parameters use `T: Constraint`; constraints keep their structure,
including interface constraints with type sets.

## Collections

```gecko
var nums = make([]int, 0, 4)
nums = append(nums, 1, 2, 3)

var copied = make([]int, len(nums))
copy(copied, nums)

var matrix = [2][2]int{{1, 2}, {3, 4}}
println(matrix[1][0], len(nums), cap(nums))

var ages = map[string]int{"Ana": 30, "Bia": 25}
delete(ages, "Bia")
ages["Cid"] = 40

var name = ""
for (name, age of ages) {
	println(name, age)
}
```

`make`, `append`, `copy`, `delete`, `len`, `cap`, indexing, and composite
literals follow the familiar Go-like forms. Gecko still requires Gecko control
syntax around them. `for (cond)` is a condition-only loop and `for (true)` is
infinite; `break`, `continue`, bare blocks, and comments are statements too.

Composite forms verified end to end include slices (`[]T{...}`), arrays
(`[N]T{...}`), maps (`map[K]V{...}`), interface-shaped structs (`Shape{...}`),
pointer literals (`&Shape{...}`), and generic instantiations (`box[int]{...}`).
Struct literals must be Gecko shapes: there is no inline `struct{...}` type.

Shorthand literals are valid alongside those verbose forms:

```gecko
var fruits = ["apple", "banana"]                 // []string
var scores = {"ana": 20, "bia": 25}               // map[string]int
var ana = {name: "ana", age: 20, admin: true}      // anonymous struct
var cid: User = {name: "cid", age: 30, admin: false}
var users = [{name: "ana", age: 20}, {name: "bia", age: 25}]
```

Shorthand arrays lower to `[]T{...}` and maps to `map[K]V{...}`. Object literals
with identifier keys lower to an anonymous Go struct unless an explicit named
type is expected. Map keys must be quoted or parenthesized; object entries must
be `name: value`. With no expected type `{}` is an empty object; annotate or use
`map[K]V{}` for an empty map. `gecko fmt` preserves shorthand exactly.

### Expression and literal inventory

Verified Gecko spellings include:

- identifiers and calls, including parenthesized IIFEs;
- interpreted strings `"..."` (escapes), backtick templates `` `...` ``, rune literals `'é'`,
  numbers, `true`/`false`, `null`;
- address-of `&x`, dereference `*p`, pointer literals `&Point{...}`;
- arithmetic `+ - * / %`, `++`/`--`, `+=`, comparisons, `&&`, `||`, unary `!`;
- channel send/receive `<-` and variadic parameters `items: ...string`;
- type conversions such as `string(r)` and generic constraints `~int | ~string`;
- `this`, `super(...)` in a constructor, `new Class(...)`, and `x.(T)`-style
  type assertions.

Slicing (`xs[1:3]`) and type assertions (`x.(T)`) work. Labels/`goto`
have no Gecko-level support, and a ternary outside `${...}` is rejected;
do not teach those as Gecko features.

## Strings, runes, and template strings

```gecko
import strings from "strings"

var a = "gecko"
var b = `template\nline` // template: literal backslash-n, no escapes
var r = 'é'

println(a + "-" + b)
println(len(a), string(r))
println(strings.ToUpper(a), strings.Contains(a, "eck"))
```

Backtick strings containing `${...}` are template strings. They interpolate
variables, expressions, string expressions, ternaries, and nested templates in
`print`, `println`, assignments, and return values. `print`/`println` in a
string context format without writing and never build an error; name the
string destination where the type is not spelled in the source:
`print(string, ...)`. Errors are values: `error(message, causes...)` builds
one, keeping a cause argument (or an error interpolated into the message
template) for `errors.Is`/`As`, and `throw` with a template raises an error
built from the message. A backtick string without `${...}` is a template
with nothing to interpolate; there is no third raw-string mode.

```gecko
var name = "Gecko"
var a = 2
var b = 3

println(`${name}`)                        // Gecko
println(`${a + b}`)                       // 5
println(`${"ab" + "cd"}`)                 // abcd
println(`${a > b ? "big" : "small"}`)      // small
println(`nested ${`hi ${name}`}`)          // nested hi Gecko
```

The ternary form is available only inside a template expression. An empty
`${}` is a syntax error (`empty template expression`). `sort.Ints` and
`sort.Strings` are available through `import sort from "sort"`.

## Native builtins

`print`, `println`, `input`, `readLine`, `inputInt`, `parseInt`,
`quote`, `error(...)` and `range(...)` are native: no import is needed
for them, and declaring one of these names shadows it in that scope.

```gecko
func main() {
	var name = input("Name: ")
	var age = input()
	println(`Hello, ${name}`)
	println(`Age: ${age}`)
}
```

`input("prompt")` reads one full line and returns a string; the prompt is
optional, only the line terminator (`\n`/`\r\n`) is trimmed, an empty
line returns `""`, and EOF before any byte throws an error wrapping
`io.EOF`. Its companions share the same reader: `readLine()` returns
`(string, error)` instead of throwing, `inputInt()` reads a line and
parses a whole decimal integer (throwing on EOF or invalid text), and
`parseInt(text)` converts text already in hand, returning
`(int, error)`. `quote(x)` renders a string with quoted escaping.
`error(message, causes...)` builds an error value in any position,
keeping a cause argument (or an error interpolated into the message
template) for `errors.Is`/`As`; `error(err)` is that error unchanged
and `error(null)` is `null`. `range(stop)`, `range(start, stop)` and
`range(start, stop, step)` build the `[]int` they return. Template
strings lower to `_geckoFmt.Sprint(...)` and the template ternary
lowers to `map[bool]any{true: (...), false: (...)}[(...)]`; that is
why a ternary outside `${...}` is not Gecko-level syntax.

`len`, `cap`, `append`, `make`, `copy`, `delete`, `close`, `min`,
`max`, `clear`, `panic`, `recover`, and `new(T)` for non-class types
are universe identifiers resolved by the compiler, not frontend
rewrites — and they all work in Gecko code today: `close(ch)`,
`min(3, 1)`, `max(3, 1)` and `clear(m)` (empties a map) included.
`strings.*`, `strconv.*`, `sort.*`, `time.*`, `math.*`, and `sync.*` require a
normal import. Formatting never does: `print`/`println` cover writing,
string formatting, and error building.

### `include`: embedding files

`include` is a native intrinsic imported by name from `"embed"` — the one
builtin that needs an import, and not a value. It is only valid as a typed
package-level `const`; the mandatory annotation decides the representation
and how many patterns the declaration takes:

```gecko
import embed, { include } from "embed"

const logo: []byte = include("assets/logo.png")
const home: string = include("templates/home.html")
const assets: embed.FS = include("assets", "templates/*.html")
```

- `[]byte` and `string` take exactly one pattern matching exactly one
  file; `embed.FS` takes one or more patterns. A local declaration, a
  `var`, or a missing annotation is an error teaching this form, and so
  is `embed.include(...)`: import it by name. The alias is free
  (`include as inc`, and the default binding may be renamed too, with the
  annotation following it). Origin decides: an `include` declared in the
  package or imported from elsewhere is an ordinary function; only
  `"embed"`'s is the intrinsic. There is no blank-import form and no
  `//go:embed` directive in Gecko code.
- Patterns are literal strings, independent of each other and relative to
  the package directory of the declaring file, in canonical slash form:
  no absolute path, no `.` or `..` or empty element, no leading or
  trailing slash and no backslash. Nothing is normalized silently. Every
  pattern must match at least one file or non-empty directory, or the
  build fails naming the pattern.
- A pattern naming a directory embeds its whole subtree except names
  beginning with `.` or `_`; a glob follows `path.Match`, so `*` does
  not cross `/`. The `all:` prefix on one pattern admits hidden and `_`
  names for that pattern. The embedded set is the union of the patterns,
  deduplicated by name, in a deterministic order that does not depend on
  argument order or the operating system; names differing only by case
  are an error.
- Known credential files (`.env`, private keys and the like) are never
  embedded: a pattern matching one explicitly, by glob or through `all:`
  fails the build, and one merely inside a matched directory is excluded
  from the tree. The name list is a heuristic, not a guarantee: a secret
  inside an innocently named file is the author's responsibility. A
  symlink in any matched component is an error.
- The `const` binding cannot be reassigned; the contents of a `[]byte`
  remain mutable, as with any slice.
- `embed.FS` is a read-only file system: `ReadFile`, `ReadDir` and
  `Open` report absence as an error value, `assets.exists(name)` answers
  the same question as a `bool` (a file, a directory, or `"."` for the
  root; an invalid name — empty, absolute, or holding `.`/`..` elements —
  is simply absent, never cleaned into a different path), and `fs.Glob`
  matches patterns over the tree. It implements the `io/fs` interfaces,
  so `net/http`, `text/template` and `html/template` can serve it
  directly, e.g.
  `http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(assets))))`.

## Concurrency

```gecko
import fmt from "fmt"
import sort from "sort"
import sync from "sync"

func main() {
	var ch = make(chan int, 4)
	var i = 0
	for (i = 0; i < 4; i++) {
		go func(n: int) {
			ch <- n * n
		}(i)
	}

	var values = []int{}
	var n = 0
	for (n = 0; n < 4; n++) {
		values = append(values, <-ch)
	}
	sort.Ints(values)
	fmt.Println(values)

	var wg: sync.WaitGroup
	var mu: sync.Mutex
	var total = 0
	for (i = 0; i < 4; i++) {
		wg.Add(1)
		go func(n: int) {
			defer wg.Done()
			mu.Lock()
			total += n
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	fmt.Println(total)
}
```

`go` is the goroutine keyword in Gecko too. Channels, `<-`, `close`, `select`,
and `sync` types work as shown. A receive with an `ok` value uses a
predeclared variable:

```gecko
var ch = make(chan int, 1)
ch <- 5
close(ch)
var v, ok = <-ch
println(v, ok)
```

## Errors and exceptions

### Go-style errors

```gecko
import errors from "errors"

interface ValidationError {
	field: string
}

func (e: *ValidationError) Error(): string {
	return `invalid ${e.field}`
}

export { Error }

func validate(age: int): error {
	if (age < 0) {
		return &ValidationError{field: "age"}
	}
	return null
}
```

`error(message, causes...)` builds an error with its cause chain, and
`throw` with a string/template raises one; `errors.New` remains for
sentinel values. `throw print(...)` and `print(error, ...)` are rejected:
print does not build an error. To implement Go's
`error` interface, the `Error` method must be exported: Gecko lowers private
method names, so without `export { Error }` the build fails with
`*ValidationError does not implement error (missing method Error)`.

### `defer`, `panic`, `recover` (legacy, still supported)

```gecko
func safe(age: int): (err: error) {
	defer func() {
		var r = recover()
		if (r != null) {
			err = errors.New(`panic: ${r}`)
		}
	}()
	if (age == 42) {
		panic("unexpected")
	}
	return validate(age)
}
```

### `try` / `catch` / `finally` / `throw` (preferred)

```gecko
func risky(n: int) {
	if (n == 0) {
		throw "zero"
	}
	println(`valor: ${n}`)
}

func main() {
	var result = "pendente"
	try {
		risky(0)
	} catch (e) {
		println(`erro: ${e}`)
		result = "recuperado"
	} finally {
		println("limpeza")
	}
	println(result)

	try {
		risky(2)
	} finally {
		println("sem erro")
	}
}
```

`throw` raises a value, `catch (e)` binds it without a type annotation, and
`finally` always runs. `try` requires at least one of `catch` or `finally`;
`catch`/`finally` are only valid after a `try` block; all three need braced
blocks. This lowers to a function literal with `defer`/`recover`,
so `try`/`catch`/`finally`/`throw` are not supported inside function literals.

## Imports and the standard library

Gecko accepts ES-module-style imports only:

```gecko
import x from "y"                  // default import: x.Member(...)
import { a, b } from "c"           // named imports: a(...), b(...)
import a, { b, c } from "d"        // both forms in one statement
```

- A default import binds the module under a local name (like a Go alias).
  Named imports bring specific exported names into scope; each maps to the
  capitalized Go export.
- The forms can be combined and repeated. Duplicate bindings, an empty
  name list, and a missing `from "module"` are diagnosed with file, line, and
  column.
- Go-style forms are rejected: a bare quoted module path or an aliased Go-style
  import produces `go-style imports are not supported: use import name from
  "module"`; a parenthesized block produces `grouped imports are not supported:
  use import name from "module"`. Rewrite each as one ES-style import per
  module.
- Gecko does not ship its own standard library yet. Import Go standard-library
  packages by name through ES default imports (`import strings from "strings"`,
  then `strings.ToUpper(...)`; also `fmt`, `sort`, `time`, ...). This is a
  supported dependency surface, not permission to use Go build tooling or Go
  source syntax.
- Embedding files is the one intrinsic named import:
  `import embed, { include } from "embed"`, then a typed package-level
  `const` (see Native builtins). `embed.include(...)`, a blank import and
  the `//go:embed` directive are not Gecko forms.
- Import a local package by the module path recorded with `gpm`:

```gecko
import g, { Hello } from "example.com/greet"

func main() {
	println(Hello("Gecko"))
	println(g.Hello("mundo"))
}
```

The dependency module path is the import path. The package name is the
`package` clause in the dependency's source.

### Local project packages

For projects without `source.root`, import paths are prefixed with
`gecko.local/` + the sanitized `name` from `gecko.json`:

```gecko
import services from "gecko.local/myapp/src/services"
import utils from "gecko.local/myapp/src/utils"
```

A path without that prefix fails in the backing build with
`package myapp/src/greet is not in std (...)`. With
`"source": { "root": "src" }`, `src` becomes the module root and short paths
work instead:

```gecko
import services from "services"       // src/services/*.gk
import utils from "util/helpers"      // src/util/helpers/*.gk
```

The manifest may also define `alias` keys whose values are fallback directory
lists; `$root` expands to `source.root` (or to the manifest directory). The
first existing target wins, and aliases take precedence over standard-library
and dependency names. Relative (`./`, `../`), absolute and `..`-escaping import
specifiers are rejected with a source diagnostic.

## Visibility and cross-package use

Every declaration starts private. Style rule: create it already
exported with the prefix form, or collect public names in one
end-of-file list; the legacy single name stays accepted. The export
applies package-wide. Nonexistent or duplicate top-level exports are
errors; there is no `export default` and no `shape` declaration (a
named shape is an `interface`). `const` with a runtime initializer
is an immutable binding; reassigning it is an error.

```gecko
export func getId(db, name) { ... }
export const Tts = (voz: string, prompt) => { return voz + prompt }
export interface User { name: string }

func hidden() {
	println("same package only")
}

var token = "same package only"

export { hidden, token }
```

Private declarations are usable from any file in the same package. Other
packages use the exported name, which capitalizes the first letter.
Prefer `PascalCase` public names so the source and consumer names match.

A lowercase name keeps its spelling for consumers. A declared `PascalCase`
name that is **not** exported is lowered (`X` becomes `x`), so a literal such
as `point{X: 1}` fails with `unknown field X in struct literal ... but does
have x` even in the same package. For an interface, declare the field lowercase
or export the whole type: `export { Point }`. For a class field, export the field
itself: `export { X }`.

The rule applies to class fields and methods too. Export any method
that must be visible outside the package or satisfy a Go interface, such as
`Error` for the `error` interface.

Verified diagnostics for missing exports:

```text
# same package, field declared PascalCase but not exported
unknown field Value in struct literal of type box, but does have value
b.Value undefined (type *box has no field or method Value, but does have field value)

# cross-package, interface not exported
unknown field URL in struct literal of type models.Proxy, but does have unexported uRL
p.URL undefined (type models.Proxy has no field or method URL, but does have unexported field uRL)
```

Add `export { Box }` or `export { Proxy }` as appropriate. Export the interface, never
its fields by name: `export { URL }` is rejected with
`cannot export interface field "URL" directly: use 'export { Proxy }'`.
Real external struct literals such as `http.Client{Timeout: ...}` use the
library's own exported fields and are unaffected.

### Exported interfaces

```gecko
// library file, package model
interface Point {
	X: number
	Y: number
}

interface User {
	Name: string,
	Age: number
}

export { Point, User }
```

```gecko
// consumer
import model from "example.com/model"

var p = model.Point{X: 1, Y: 2}
var u = model.User{Name: "Ana", Age: 30}
println(p.X, p.Y, u.Name, u.Age)
```

Exporting an interface exports its fields too. Do not list `X`, `Y`, `Name` or
`Age` in an export statement.

### Cross-package classes: `new lib.Class` or the generated constructor

The frontend emits an exported `New<ClassName>` helper for every class.
Cross-package construction works both ways: `new model.Person(...)` and
`model.NewPerson(...)` (verified end to end). **Do not declare your own
`New<ClassName>` function** —
it collides with the generated one and the build fails with
`NewPerson redeclared in this block`.

```gecko
// library file, package model
class Person {
	constructor(public Name: string) {}

	Greet(): string {
		return `hi ${this.Name}`
	}
}

export { Person, Name, Greet }
```

```gecko
// consumer with a default ES import
import model from "example.com/model"

func main() {
	var p = model.NewPerson("Ana")
	println(p.Name, p.Greet())
}
```

Facts verified end to end:

- `model.NewPerson("Ana")` works from another package.
- `new model.Person("Ana")` also works with a default ES import.
- Bare `model.Person("Ana")` fails with
  `cannot convert "Ana" (untyped string constant) to type model.Person`.
- With a named ES import, `new Person("Ana")` is rewritten and works:

```gecko
import { Person } from "example.com/model"

func main() {
	var p = new Person("Ana")
	println(p.Name, p.Greet())
}
```

Bare `Person("Ana")` through a named ES import still fails. Prefer
`new model.Person(...)` in new code; `model.NewPerson(...)` remains
accepted.

Export each field and method the consumer uses. If you omit them, names are
lowered for consumers and the consumer sees diagnostics such as
`p.Name undefined (type *Person has no field or method Name, but does have field name)`.
Exporting the class alone is not enough.

`gpm add` copies local sources at add time. After editing the library, refresh
the copy with `gpm install <module>` before running the consumer.

## Enums

`enum` declares a nominal closed set of PascalCase variants. It is not
an `int` or a `string`: a raw integer, `Color(1)`, `Red = 1`,
arithmetic and ordering are compile errors teaching `Color.Red`. The
zero value is the first variant; printing and JSON use the variant
name, and user methods replace the generated ones. A `switch` over an
enum must be exhaustive — missing, duplicated or foreign cases are
named — and then needs no `default` and no trailing return.
`export enum` exports it across packages. Associated values and a
ternary join of two enum values do not exist yet.

```gecko
enum Color {
	Red
	Green
	Blue
}

var c = Color.Green
println(c) // Green
```

## Formatting

```sh
gecko fmt main.gk        # print formatted source to stdout
gecko fmt -w main.gk     # rewrite in place
gecko fmt -w .           # format every .gk below the current directory
```

`gecko fmt` uses Gecko's own printer. It preserves Gecko parentheses, braced
case blocks, and GkDoc comments (including their original `@param` braces and
one-line closing `*/`). It is a syntax-aware printer, not a full normalizer:
spacing such as `var x=1` and `x>0` can remain, and blank lines inside statement
blocks may be collapsed. Every example in `examples/` is already in canonical
`gecko fmt` form (`examples/check.sh` diffs formatted output against the source).
Run `gecko fmt` without `-w` first to see the canonical output for a file. Write
clean, tab-indented code rather than relying on `fmt` to restyle everything.
`gecko fmt` rejects Go-isms with diagnostics; it does not auto-fix them.

## Known limitations and traps

- **No `struct`:** use `interface Name { Field: Type }`.
- **No Go-style imports:** use ES-style `from` imports only; grouped blocks and
  bare/aliased quoted imports are rejected.
- **PascalCase type declarations:** declared `interface`/`class` names and
  parents in `extends` must start with an uppercase letter.
- **Lowercase primitives are the only spelling:** write `string`,
  `number`, `bool`, `int`, `byte`, and `any`; uppercase aliases
  (`String`, `Number`, ...) and `float` are undefined names. The
  backing spellings `float64`/`interface{}` are accepted where a type
  is expected, but new code does not use them.
- **`as` is contextual:** it means something only in an import rename
  (`import { Animal as Bicho } from "..."`); elsewhere it is an
  ordinary name (`var as = 3` is valid), like `map`, `type`, `class`
  and `string`.
- **Every case is braced:** `public case`/`private case` are rejected. Shared
  switch values are `var` declarations before the first `case`.
- **Tests:** `*.test.gk` files beside the code, same package,
  `Test<Name>` functions with `describe`/`it`/`expect` from
  `gecko/test`; run with `gecko test`.
- **Loop variables:** bare names reuse or are created for the loop;
  `var` in the header always creates a loop-scoped variable; `const`
  in a header is an error.
- **No `:=` anywhere:** including `if`, `for`, range, and `select` clauses.
- **`select` has no parentheses,** unlike `switch`.
- **Arrow blocks are mandatory:** `(v) => v * 2` is invalid.
- **`fallthrough` is unsupported:** it reports `fallthrough statement out of
  place`.
- **Labels and `goto` have no Gecko-level support:** they are pass-through tokens
  with no frontend AST node, diagnostic, or example.
- **Ternary is only a template feature:** `a > b ? x : y` outside `${...}` is
  rejected.
- **`try`/`catch`/`finally`/`throw` are unsupported inside function literals.**
- **The default build/run is the whole main package:** every `.gk`
  file beside the manifest `main` is included, so a split package
  needs no extra command. An explicit file argument
  (`gecko run main.gk`) builds that one file only; `gecko build .` /
  `gecko run .` build the whole tree. `gecko build` on a library
  package is refused (exit 1, no artifact): it needs `package main`
  with `func main`.
- **Cross-package classes:** construct with `new model.Person(...)` or
  `model.NewPerson(...)`, never bare `model.Person(...)`; never declare
  `NewPerson` yourself.
- **Gecko interfaces are data shapes:** do not model Go method-set interfaces
  with them.
- **Capitalized unexported fields are lowered:** export the owning interface
  (`export { Type }`), export class fields individually, or use lowercase.
