# Gecko control syntax

Gecko requires parentheses around the condition or header of every control
statement. The old Go-style spelling is rejected with a compile error that
points at the offending file, line and column.

Parsing, diagnostics and formatting are owned by Gecko's own frontend: a
Gecko lexer, parser and AST, with no Go parser involved. The backing Go
toolchain is only the current code-generation bridge; it is not the source of
Gecko's syntax.

```gecko
if (x > 0) {
	fmt.Println("positive")
} else if (x < 0) {
	fmt.Println("negative")
} else {
	fmt.Println("zero")
}

for (i := 0; i < 10; i++) {
	fmt.Println(i)
}

for (item := range items) {
	fmt.Println(item)
}

for () { // infinite loop
}

while (x > 0) { // alias of for (x > 0)
	x--
}

switch (value) {
case "a": {
	fmt.Println("a")
}
case "b", "c": {
	fmt.Println("b or c")
}
default: {
	fmt.Println("other")
}
}
```

## Rules

- `if`, `else if`, `for`, `while` and `switch` require `(...)`. An empty
  header is written `()` and means an infinite loop (`for ()`) or a switch
  with no tag (`switch ()`).
- `while (cond)` is translated to `for cond`; Gecko has a single loop
  statement in the generated Go code.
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
main.gk:9:2: case clause requires a braced block: use case <expr>: { ... }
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
