# Gecko syntax

Gecko requires parentheses around the condition or header of every control
statement. The old Go-style spelling is rejected with a compile error that
points at the offending file, line and column.

Parsing, diagnostics and formatting are owned by Gecko's own frontend: a
Gecko lexer, parser and AST, with no Go parser involved. The backing Go
toolchain is only the current code-generation bridge; it is not the source of
Gecko's syntax.

```gecko
var x = 12

if (x > 0) {
	println("positive")
} else if (x < 0) {
	println("negative")
} else {
	println("zero")
}

var i = 0
for (i = 0; i < 10; i++) {
	print(i)
}

var xs = []string{"a", "b"}
var item = ""
for (item = range xs) {
	println(item)
}

for () { // infinite loop
}

while (x > 0) { // alias of for (x > 0)
	x--
}

switch (value) {
case "a": {
	println("a")
}
case "b", "c": {
	println("b or c")
}
default: {
	println("other")
}
}
```

## Rules

- `if`, `else if`, `for`, `while` and `switch` require `(...)`. An empty
  header is written `()` and means an infinite loop (`for ()`) or a switch
  with no tag (`switch ()`).
- `while (cond)` is translated to `for cond`; Gecko has a single loop
  statement in the generated Go code.
- `:=` is not Gecko syntax. Declare with `var name = value` and reassign with
  `=`. This also applies to range headers: write `for (i, v = range xs)`.
- `print`, `println` and `input` are native. No `fmt` import is needed;
  `input("prompt")` reads a full line from stdin and returns it as a string.
  The prompt is optional, so `input()` is also valid.
- Every `case` and `default` clause must have a braced block, including
  clauses in `select`. A clause such as `case "a": fmt.Println("a")` is an
  error; write `case "a": { fmt.Println("a") }`.
- Parentheses are mandatory even when the condition is a single identifier:
  `if (ok) { ... }`, not `if ok { ... }`.
- Strings, raw strings, rune literals and comments are never rewritten. A
  comment containing `if cond {` does not trigger the check.
- The rule applies to every `.gk` source compiled by `gecko build` or
  `gecko run`, including sources copied from installed packages. The
  reskinned Go toolchain under `src/` is build machinery and is exempt.

## Errors

```text
main.gk:5:2: if requires parentheses: use if (...) { ... }
main.gk:9:2: ':=' is not Gecko syntax: use 'var name = value'
main.gk:12:2: case clause requires a braced block: use case <expr>: { ... }
```

## Visibility

Every declaration starts private. Promote it with `export <name>` or with a
braced list; the export applies to the whole package, so references in other
files use the exported name too.

```gecko
func teste() {
	println("teste")
}

var x = 12

export teste
export { x }
```

A private name keeps its Gecko spelling in the backing Go bridge. An exported
name is capitalized in that bridge so other Go packages can import it; Gecko
source still uses the original name. Names that would collide with Go keywords
are given a safe backing name automatically.

`export` may also name fields and methods of interfaces and classes.

## Interfaces

An `interface` describes a named shape with TypeScript-like `name: Type`
fields. Commas and newlines separate fields; a trailing comma is allowed.

```gecko
interface User {
	name: String,
	age: Number
}

func describe(user: User) {
	println(user.name, user.age)
}
```

The backing bridge emits a struct with the mapped field types. Field names
follow the same visibility rule as top-level declarations.

## Classes

A `class` groups fields and methods. The `constructor` is optional and is
called by writing the class name like a function. Inside methods and
constructors, `this` refers to the instance.

```gecko
class Person {
	name: String

	constructor(name: String, age: Number) {
		this.name = name
	}

	greet() {
		println(this.name)
	}
}

var person = Person("Ana", 30)
person.greet()
```

Fields may be declared before the constructor, or introduced by `this.field =
value` inside it. Parameter types are optional; they are inferred from a
declared field with the same name when possible, otherwise they use the
backing `interface{}` type.

Inheritance uses `extends`. An optional `super(...)` call in the constructor
initializes the parent part of the instance. `super(...)` is only valid in a
constructor of a class that has `extends`.

```gecko
class Animal {
	name: String

	constructor(name: String) {
		this.name = name
	}

	speak() {
		println(this.name)
	}
}

class Dog extends Animal {
	constructor(name: String) {
		super(name)
	}
}

var dog = Dog("Bidu")
dog.speak()
```

If a parent has no constructor, the generated child constructor initializes it
automatically.

## Types

Gecko's familiar type names are mapped to the backing Go types:

| Gecko | Backing Go |
| --- | --- |
| `String`, `string` | `string` |
| `Number`, `number`, `float`, `float64` | `float64` |
| `Int`, `int` | `int` |
| `Boolean`, `bool` | `bool` |
| `Byte`, `byte` | `byte` |
| `Any`, `any` | `interface{}` |

Composite and generic types keep their structure; only the element names are
mapped. The mapping belongs to the backend bridge and does not change Gecko
source syntax.

## Errors

```text
main.gk:5:4: super requires a class with extends
main.gk:8:4: super is only valid in a constructor
main.gk:12:2: expected ':' after field "name"
main.gk:14:1: export list cannot be empty
```

## Native frontend

`gecko fmt` parses `.gk` files with the Gecko frontend and prints them back
with Gecko syntax intact:

```sh
gecko fmt main.gk
gecko fmt -w .
```

The parser produces a Gecko AST and Gecko diagnostics. The AST also drives the
backend bridge: control statements are lowered from parsed nodes, while opaque
expression regions such as function literals and case expressions are lowered
in place. Syntax checks therefore apply inside function literals too. The
temporary Go emitted by the bridge is an implementation detail, not the source
language; the bridge will be replaced by the in-memory compiler path without
changing the syntax described here.
