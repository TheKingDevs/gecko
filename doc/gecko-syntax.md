# Gecko syntax

Gecko requires parentheses around the condition or header of every control
statement. The parenthesis-free spelling is rejected with a compile error that
points at the offending file, line and column.

Parsing, diagnostics and formatting are owned by Gecko's own frontend: a
Gecko lexer, parser and AST. Builds compile `.gk` sources directly with the
bundled Gecko compiler — there is no intermediate source in another
language and no transpilation fallback (see `doc/gecko-toolchain.md`).

```gecko
var x: number = 12

if (x > 0) {
	println("positive")
} else if (x < 0) {
	println("negative")
} else {
	println("zero")
}

for (i = 0; i < 10; i++) {
	print(i)
}

var xs = []string{"a", "b"}
for (item of xs) {
	println(item)
}
for (index in xs) {
	println(index, xs[index])
}

for (true) { // infinite loop
	break
}

while (x > 0) {
	x--
}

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

Declarations placed before the first clause are shared by every clause in that
switch. Each clause has its own braced scope:

```gecko
var outer = "outer"
switch (value) {
var label = "one"
case 1: {
	var local = "first"
	println(outer, label, local)
}
case 2: {
	var local = "second"
	println(outer, label, local)
}
default {
	println(outer, label)
}
}
```

The same switch has three lexical levels: the enclosing block (`outer`), the
switch-shared declarations (`label`), and each isolated case block (`local`).

## Rules

- `if`, `else if`, `for`, `while` and `switch` require `(...)`. An empty
  header is written `()` only for a switch with no tag (`switch ()`); an
  infinite loop is `for (true)`, and `for ()` is a compile error teaching
  that spelling.
- `while (cond)` is its own loop with one bool condition, not a
  `for` alias; `for (cond)` remains valid and means the same loop.
  See Loops below for `in`/`of`, `range(...)` and loop-variable scope.
- `:=` is not Gecko syntax. Declare with `var name = value` and reassign with
  `=`. Iteration headers follow the same rule: write
  `for (i, v of xs)`, never `for (i, v := range xs)`.
- One declaration may bind several names to several values:
  `var i, j = 0, n` pairs each name with its value, and a single call may
  feed every name (`var q, r = split(7)`). The names share one type,
  written on the last name: `var q, r: int = split(7)`.
- Unnamed results are not limited to a plain type name:
  `func load(): ([]string, error)`, `func conn(): (driver.Conn, error)`,
  `func count(): (*int, error)` and `func watch(): (chan int, error)` are
  all unnamed; a named result writes its colon (`err: error`).
- A receive statement discards the value it receives: `<-ch` waits for
  the next value on `ch` and drops it, the counterpart of a send.
- A semicolon (`;`) is an optional statement terminator. It may end a simple
  statement, a declaration or a braced statement. An empty semicolon is
  accepted only where it leads a block or sits on the same line before a
  statement (`; var x = 1`, `var x = 1;; var y = 2`); a lone `;` on its own
  line is not an empty statement. Semicolons inside `for (...;...;...)`
  headers separate the initializer, condition and post statement.
  `gecko fmt` preserves terminators attached to statements and declarations;
  redundant empty semicolons are normalized away.
- `print`, `println`, `input` and `quote` are native. No `fmt` import is needed;
  `input("prompt")` reads a full line from stdin and returns it as a string.
  The prompt is optional, so `input()` is also valid. The trailing line
  ending is not part of the result: both `\n` and `\r\n` are trimmed, so
  a line typed on any platform reads the same. Pressing Enter on an empty
  line returns the empty string. Only the line terminator is trimmed:
  leading and trailing spaces the user typed are preserved. End of
  input (EOF) before any byte throws an error wrapping `io.EOF`
  (`input: end of input: EOF`), never an empty string, so "the user
  typed nothing" and "there is no more input" are always
  distinguishable; catch it with `try`/`catch`. A final line without
  a trailing newline is still returned whole. Three companions share
  the same reader: `readLine()` returns `(string, error)` instead of
  throwing, `inputInt()` reads a line and parses a whole decimal
  integer, throwing on EOF or invalid text, and `parseInt(text)`
  converts text already in hand, returning `(int, error)`.
- `print` and `println` accept an optional writer as the first argument, so
  `print(os.Stderr, msg)` and `println(os.Stderr, err)` write diagnostics to
  stderr without a new keyword. Without a writer they write to stdout. Any
  value implementing `Write([]byte) (int, error)` can be the writer: a
  `bytes.Buffer`, a `strings.Builder`, an `io.Writer`, an
  `http.ResponseWriter` (`println(w, `Olá, ${name}!`)` answers the request).
  The rule is decided by the first argument's type: if it implements
  `Write`, it is the output target and the remaining arguments are the
  values — even when it is the only argument, so `println(w)` writes just
  the newline to `w`. To print a writer value itself, convert it first
  (for example `println(buf.String())`).
- `quote(x)` renders a string with quoted escaping, for diagnostics.
- `print` and `println` format text; they never build an error. As a
  statement they write (above). In a string context they format without
  writing. `println` adds the trailing newline in both roles.

  ```gecko
  var label: string = print("item ", n)     // formats, writes nothing
  var msg = println("line")                 // "line\n"
  ```

  The string role applies to a `string` result or assignment, an untyped
  `var`, concatenation, and arguments whose parameter is declared
  `string` in the same file. Where the destination type is not spelled
  in the source, name it explicitly as the first argument:
  `print(string, ...)` formats to a string. In the string role every
  argument is a value; a writer first argument is only a destination in
  statement position. As a statement, or in a two-value assignment such
  as `var n, err = println(w, x)`, the call keeps returning
  `(int, error)`.
- An error is a value, not a printing destination, so it has its own
  constructor: `error(message, causes...)` builds an error whose message
  is the formatted text. It is a value in every position — return,
  assignment, argument, slice or composite element — with no destination
  inference. A cause argument is appended to the message when the text
  does not already contain it and kept in the chain, so
  `errors.Is`/`errors.As` keep working like the `%w` verb. A nil cause
  is dropped. An error interpolated into the message template is also
  kept as a cause, evaluated once: interpolate the error itself, not
  `err.Error()`, which contributes text only.

  ```gecko
  return error(`load ${quote(name)}`, err)  // err kept as cause
  return error(`load failed: ${err}`)       // same cause, in the text
  var err: error = error("load failed")
  ```

  `error(err)` with a single error argument is that error unchanged and
  `error(null)` is null, preserving the conversion spelling. A
  declaration named `error` in the same file shadows the constructor,
  like defining `print` would.
  `errors.New` remains for sentinel values. `throw print(...)`,
  `print(error, ...)` and `print` in a known error context are rejected
  with a diagnostic teaching these forms: print does not build an
  error.
- `print` and `println` accept template strings. Backtick strings with
  `${...}` interpolate values and may span lines literally; double-quoted
  strings process escapes such as `\n`.
- An interpolation may carry a format spec after `:`, such as
  `${n:04d}` or `${price:.2f}`. Flags, width, precision, verbs, argument
  indexes and dynamic width/precision are supported natively; no `fmt` import
  is needed in Gecko source.
- Every `case` and `default` clause must have a braced block, including clauses
  in `select`. A clause such as `case "a": println("a")` is an error; write
  `case "a": { println("a") }`. There is no fallthrough, and `default`
  takes no colon (see Switch below).
- `public case` and `private case` are not supported. `public` and `private`
  remain valid only where Gecko already supports them: class parameter
  properties and class fields. Cross-package visibility still uses `export`.
- Parentheses are mandatory even when the condition is a single identifier:
  `if (ok) { ... }`, not `if ok { ... }`.
- Strings, template strings, rune literals and comments are never rewritten. A
  comment containing `if cond {` does not trigger the check.
- The rule applies to every `.gk` source compiled by `gecko build` or
  `gecko run`, including sources copied from installed packages. The
  inherited toolchain tree under `src/` is build machinery and is exempt
  until each package is migrated.

## Loops

`for` has these header forms, and `while` is its own loop:

```gecko
for (i = 0; i < 10; i++) { ... }        // three parts
for (index, value of xs) { ... }        // key and value pair
for (value of xs) { ... }               // values only
for (index in xs) { ... }               // keys/indexes only
for (received = range ch) { ... }       // channel, integer, iterator
for (true) { ... }                      // infinite
while (x > 0) { x-- }                   // one bool condition
```

There is one spelling per meaning. `for ()` and `for (;;)` are
compile errors teaching `for (true)`, and the pair range clause
`for (index, value = range xs)` is a compile error teaching the
pair form `for (index, value of xs)`.

`in` binds the key or index and `of` binds the value — the two halves
of an entry, with the same iteration order and the same
per-iteration binding. With two targets, `of` binds both halves at
once, key first: `for (key, value of xs)`. The meanings follow
JavaScript and TypeScript, whose spelling Gecko already follows for
`export`, `class`, arrows and `const`, but without the JavaScript
traps: keys are typed (an `int` index for a slice, the map's key
type for a map, never a string in disguise), and only the
collection's own entries are visited. Kotlin, Python and Rust spell
value iteration `for x in xs`; Gecko keeps `in` for keys so that
`in` and `of` never lie about which half they bind, and the pair
form is the one that binds both. Binding the pair with `in` is
rejected: `for (key, value in xs)` teaches `for (key, value of xs)`.

| collection | `for (k in xs)` | `for (v of xs)` | `for (k, v of xs)` |
| --- | --- | --- | --- |
| slice/array | index `int` | element | index and element |
| map | key | value | key and value |
| string | byte offset of each rune | rune | offset and rune |
| `range(...)` result | index | the number itself | index and number |
| iterator `func(yield func(K, V) bool)` | key | value | key and value |

A channel has no keys, so `in`/`of` over a channel is a compile
error; receive from it with the single-variable range clause,
`for (v = range ch)`, or with `<-`. That clause is also the form
for the other single-value iterations: an integer count,
`for (i = range n)`, and a one-value iterator,
`for (v = range seq)`. An integer is not a collection for `in`/`of`:
`for (i in 5)` is rejected, write `for (i of range(5))`. The loop
target must be a name (or a selector or index): `for (0 in range(100))`
is an error, because `0` is not a variable. `for (_ of xs)` discards
the value and `for (k, _ of xs)` discards it while keeping the key,
though `for (k in xs)` says that directly.

`range(...)` is a builtin that builds the `[]int` it returns, with
Python's argument shapes:

```gecko
range(5)          // [0 1 2 3 4]
range(2, 5)       // [2 3 4]
range(5, 0, -2)   // [5 3 1]
range(0)          // []
```

A step whose direction never reaches the stop gives an empty slice;
a zero step panics. The result is an ordinary slice the caller owns,
so `len(range(3))`, indexing and passing it around all work; it is
materialized, and an absurd size panics instead of exhausting
memory. `range` is a hard keyword: it cannot be redeclared as a
function or variable name.

Loop variables follow one rule in every header form:

- A bare name reuses the variable it names when one is already
  declared in an enclosing scope, and is created for the loop only
  when none is. Reuse is visible after the loop; a created variable
  does not leak.

  ```gecko
  var i = 99
  for (i = 0; i < 3; i++) { ... }
  println(i) // 3: the outer i was reused

  for (j = 0; j < 3; j++) { ... }
  // j does not exist here
  ```

- `var` always creates a loop-scoped variable, shadowing an outer
  one: `for (var i = 0; i < 3; i++) { ... }`,
  `for (var user of users) { ... }`,
  `for (var index, user of users) { ... }`.
- `const` is rejected in every header form, because the loop
  reassigns its variable: `for (const i = 0; i < 3; i++)` is a
  compile error teaching the `var` and bare spellings.
- A header that would create some variables and reuse others is
  rejected instead of guessed: declare the new ones before the loop,
  or use `var` to declare them all in the header.

`while` takes exactly one bool condition. It is not a `for`
alias: parentheses are required, an empty header and init/post
clauses are rejected with the `for` spelling that supports them,
`while (value of xs)` is rejected with the iteration spelling, and
a non-bool condition — a literal, or a variable declared with a
non-bool type — is a compile error naming the type. `break`,
`continue` and labels work as they do in `for`. `for (cond)` remains
valid and means the same loop; `while` is the spelling that says
only a condition is involved.

`default` takes no expression, so it takes no colon:
`default { ... }` is the only spelling in `switch` and `select`, and
`gecko fmt` writes it that way. The colon form `default: { ... }` is
rejected with a diagnostic teaching the colon-free form. `case` keeps
its colon,
because the colon is what separates the case expression from the
block: `case 1: { ... }`.

## Switch-shared declarations

Variables that several clauses need go before the first `case`, directly inside
the switch. They use the ordinary `var` rules for the project mode:

```gecko
var n = 2
switch (n) {
var label = side("one")
case 1: {
	println(label)
}
case 2: {
	var label = "case-local"
	println(label)
}
default {
	println(label)
}
}
println("outer scope is still here")
```

- A shared declaration is one named `var` statement per line, such as
  `var label = value`. Grouped declarations, `const`, `_`, and multiple names on
  one statement are rejected. In `common` mode the type is inferred; in `typed`
  mode it must be explicit: `var label: string = value`.
- Shared declarations are initialized once when the switch is entered, before
  any clause runs. They are visible in every clause of that switch, including
  clauses that appear before the declaration conceptually only through the
  switch order; a clause cannot declare the same name as another clause's
  local variable without shadowing it locally.
- Shared variables are switch-scoped. They are not visible after the switch or
  in a nested switch that redeclares the same name.
- Case-local declarations live inside their own braced clause. The same local
  name may be used in different clauses without a conflict and does not leak.
  A case-local declaration may also shadow a shared or outer name inside
  that clause only; the shared variable keeps its value for other clauses
  and after the switch the outer name is visible again.
- Style: a shared `var` is the canonical place for a value every clause
  needs. Because its initializer runs on switch entry — before any clause
  is chosen, even when no clause matches — declare before the `switch`
  instead when the initializer has a side effect that must only happen
  for some outcomes, or when the value is needed after the switch.
- `select` has no shared section, no modifiers, and uses the same braced
  clauses.
- `gecko fmt` preserves the shared declarations inside the switch. The
  compiler initializes them once on switch entry, and each clause runs in
  its own isolated scope.

For example, these are rejected:

```text
main.gk:5:2: public case is not supported: use case <expr>: { ... }
main.gk:5:2: switch declarations must be var statements: use 'var name = value' before the first case
main.gk:6:6: switch variable "label" is already declared in this switch
```

## Statements and semicolons

Statements are normally separated by newlines. A `;` may be used as an
explicit terminator instead, so both spellings below are valid Gecko:

```gecko
func main() {
  var total = 0;
  total += 1
  total += 1;
  if (total > 0) { println(total) };
}
```

A trailing semicolon is accepted after declarations, simple statements and
braced statements (`if`, `for`, `while`, `switch`, `try`, function literals and
bare blocks). An empty semicolon is accepted only where it leads a block or
sits on the same line before a statement (`; var x = 1`,
`var x = 1;; var y = 2`); a lone `;` on its own line is not an empty
statement.
`gecko fmt` keeps the terminators attached to statements and declarations, so
formatting is byte-for-byte idempotent either way; extra empty semicolons are
normalized away. The semicolons in a `for` header are part of the loop syntax,
not statement terminators.

## Imports

Gecko uses ES-module-style imports. Every import binds a local name and ends
with an explicit `from "module"` clause:

```gecko
import x from "y"                 // default import: x.Member(...)
import { a, b } from "c"          // named imports: a(...), b(...)
import { a as x } from "c"        // renamed named import: x(...)
import a, { b, c } from "d"       // both forms in one statement
import fmt from "fmt"             // local binding for the fmt package
import alias from "path"          // local binding with any name
```

A default import binds the module under a local name. Named imports bring
specific exported names into the current namespace, and `as` renames one
locally (`import { Animal as Bicho } from "..."`), which is how two
packages exporting one name, or a name colliding with a local
declaration, are told apart. The renamed binding works everywhere the
original would: calls, types, `new Bicho(...)` and
`class Dog extends Bicho`. When the module is a
dependency written in Go (installed by `gpm`), its exported names are the
capitalized names that package declares; that is the declared module
compatibility, not Gecko source syntax.
The two forms can be combined in one statement, and multiple imports from the
same module are allowed.

Imports without `from` are not supported. `import "fmt"`, `import alias "path"`
and grouped `import ( ... )` blocks are compile errors. Use one ES-style import
per module instead, for example `import fmt from "fmt"`.

Duplicate binding names are rejected with a compile error. Invalid forms,
such as an empty name list or a missing `from "module"` clause, are
diagnosed with file, line and column.

One file is also bounded so a hostile or generated source cannot hang
the compiler: nesting is limited to 200 levels and one operator or
selector chain to 256 operators. Past a limit the diagnostic names
the correction — split the expression into named steps. Flat lists
and generated tables stay unbounded.

### Project-local imports

When `gecko.json` sets `source.root`, that directory becomes the generated
module root. Imports may then use short project-relative paths instead of
repeating the module name:

```json
{ "source": { "root": "src" } }
```

```gecko
import models from "models"        // src/models/*.gk
import user from "model/user"      // src/model/user/user.gk
import root from "my-project"      // the module path itself (src/*.gk)
```

Standard library and dependency specifiers keep their normal paths unless an
alias uses the same key, in which case the alias wins. Without `source.root`,
the legacy `gecko.local/<name>` paths still resolve; they are a legacy
spelling kept for projects created before `source.root`, not a form new
projects should adopt. Explicit
`-module <path>` changes the module path used for both short imports and
module-qualified imports.

Import specifiers must be module-relative. `./`, `../`, absolute paths and
`..` escapes are rejected at build time with a source diagnostic; they are
never rewritten by the formatter.

The manifest can also define aliases. Each value is a list of directories,
relative to `source.root` when configured or to the directory holding
`gecko.json` otherwise. `$root` expands to that base directory. The first
existing destination wins:

```json
{
  "alias": {
    "@root": ["$root"],
    "@models": ["$root/legacy", "$root/models"]
  }
}
```

```gecko
import config from "@root"         // module root
import models from "@models"       // first existing target: src/models
```

Importing the source root itself — by the module path or through an
`@root` alias — only works when the root package is not `main` and the
`main` package lives in a subdirectory (for example `src/cmd/app` under a
`src` source root). When the `main` package sits at the source root, that
import names the importing package itself and is rejected as an import
cycle.

Formatted source (`gecko fmt`) never rewrites import specifiers; resolution
happens only during a build. Alias keys must be unique, short names without
path separators, and targets must be relative paths that stay inside the
project. Equivalent keys such as `@x` and ` @x ` are rejected rather than
silently overwritten.

## Embedded files

`include` embeds files into the binary at compile time: templates,
images, migrations, static assets. The content is read while building,
never from disk at run time, so deployment stays one executable with
nothing beside it to lose. Changing an asset after the build changes
nothing in the binary; rebuild to ship the new content.

### Declaring an embedded file or tree

`include` is a named import from `"embed"`, and it is only an intrinsic
in one place: the initializer of a package-level `const` whose type
annotation is written out. The annotation decides both the
representation and the cardinality — there is no inference, and
`common` and `typed` projects write this surface identically:

```gecko
package main

import embed, { include } from "embed"

const logo: []byte = include("assets/logo.png")          // exactly one file, as bytes
const home: string = include("templates/home.html")      // exactly one file, as text
const assets: embed.FS = include("assets", "templates/*.html") // a tree of files
```

- `[]byte` and `string` must resolve to exactly one file. A directory,
  or a pattern matching several files, is a cardinality error
  (`GK1006`); use `embed.FS` for anything that is not one file.
- `embed.FS` takes one or more patterns and holds every matched file
  under its package-relative name (below).
- The annotation is mandatory and must be spelled as one of the three
  forms. A derived or named type (`type Logo = []byte` then
  `const logo: Logo = include(...)`), `[]string`, `*embed.FS` and the
  like are type errors (`GK1024`): the compiler reads the annotation
  itself, not what it aliases.
- Only a package-level `const` may declare one; `export const` is fine.
  A `var`, a local `const` inside a function, or `include(...)` in any
  other expression position is a shape error (`GK1001`) teaching the
  typed-`const` form.
- The default import may use any local name, and the annotation follows
  it: `import e, { include } from "embed"` pairs with
  `const assets: e.FS = include("assets")`. For `[]byte` and `string`
  the named import alone is enough. An import consumed only by the
  intrinsic counts as used, so no blank import is needed.
- The named binding may be renamed like any named import:
  `import { include as inc } from "embed"` makes `inc("...")` the
  intrinsic. Origin is what matters, not the spelling: a function you
  declare named `include`, or an `include` imported from another
  package, is an ordinary function and embeds nothing.
  `embed.include(...)` through the default import is an error teaching
  the named import.

`const` protects the binding, not the contents: `logo = other` is a
compile error, but the `[]byte` itself is mutable (`logo[0] = 0`
writes through, and every reader shares the same bytes). Copy it when
callers must not change it. A `string` needs no such care.

### Patterns

Each argument is an independent pattern: a double-quoted string
literal, relative to the directory of the package that declares the
`const`. There is no base-directory argument and no pattern is relative
to another pattern, so reordering patterns changes nothing; the matched
files are unioned and deduplicated by name. Because there is no base
directory to strip, names inside an `embed.FS` keep the full
package-relative path: `include("assets")` holds `assets/logo.png`,
not `logo.png`.

A pattern must already be in canonical form. Nothing is normalized or
cleaned up for you; a pattern outside the form is an error (`GK1001`)
that teaches the correction:

- no absolute paths (`/etc/passwd`, `C:\assets\logo.png`);
- no `.` or `..` elements (`./assets/logo.png`,
  `../shared/logo.png` — move the file under the package, or let the
  package that owns it embed it, as in the modular example below);
- no empty elements and no leading or trailing slash
  (`assets//logo.png`, `/assets/logo.png`, `assets/`);
- `/` is the only separator, on every platform, including Windows and
  Termux builds; a backslash is an error, never a separator;
- literals only: a template string (`` include(`assets/${name}`) ``), a
  concatenation (`include("assets/" + name)`) and a variable are shape
  errors. What gets embedded is decided by the source text, so a
  reviewer can see the whole set without running anything.

What a pattern matches:

| Pattern | Matches |
| --- | --- |
| `assets/logo.png` | that one file |
| `assets` | the directory tree, recursively |
| `templates/*.html` | files directly in `templates/`; `*` follows `path.Match` and never crosses `/`, so `templates/admin/panel.html` is not matched |
| `all:assets` | the tree, including hidden and `_` elements (below) |

Every pattern must match at least one file or non-empty directory. A
pattern that matches nothing — a typo, a renamed folder, an empty
directory — is a compile error naming the pattern and the declaration,
never a silently empty embed.

Entries are ordered deterministically, by directory and element name,
and `ReadDir` returns them sorted. Source modification times are not
embedded, so the same tree builds the same embed regardless of when it
was checked out. Two names that differ only by case (`Logo.png` beside
`logo.png`) are an error, so the embed means the same thing on
case-insensitive filesystems.

### Hidden files and `all:`

A directory scan skips elements whose name begins with `.` or `_`, at
every level: `include("assets")` leaves out `assets/.keep`,
`assets/_draft.txt` and everything under `assets/_old/`. The `all:`
prefix is per pattern and admits those elements in the scan:
`include("all:assets")` embeds them.

Naming a file directly is explicit, so `include("assets/_draft.txt")`
embeds that file without `all:`. A hidden file is stricter: a pattern
that directly matches one, by name or by glob (`assets/.keep`,
`assets/.*`), is refused unless it carries `all:`
(`include("all:assets/.keep")`). `all:` never admits a known
credential name, directly or in a scan (next section).

### Reading an `embed.FS`

Names are the embedded package-relative names, with `/` separators.
`assets.exists(name)` is the cheap membership test, spelled lowercase:

```gecko
assets.exists("templates/home.html") // true: an embedded file
assets.exists("assets")              // true: an embedded directory
assets.exists(".")                   // true: the root of the tree
assets.exists("templates/missing.html") // false
assets.exists("../templates/home.html") // false
assets.exists("./templates/home.html")  // false
assets.exists("templates//home.html")   // false
```

`exists` never cleans the name it is given: an invalid name, a `..`
escape or a non-canonical spelling is simply `false`, even when
cleaning it would land on an embedded file. It answers about the set
already embedded at compile time; it cannot probe the disk, and it
cannot decide what to embed — that decision is the pattern list.

Reading returns errors as values, like the rest of the language:

```gecko
import fs from "io/fs"

func showAssets() {
	var names, err = fs.Glob(assets, "templates/*.html")
	if (err != null) {
		println(err)
		return
	}
	for (name of names) {
		println(`embedded ${name}`)
	}

	var entries, dirErr = assets.ReadDir("assets")
	if (dirErr != null) {
		println(dirErr)
		return
	}
	for (entry of entries) { // sorted by name
		println(entry.Name(), entry.IsDir())
	}

	var page, readErr = assets.ReadFile("templates/home.html")
	if (readErr != null) {
		println(readErr)
		return
	}
	println(len(page))

	var file, openErr = assets.Open("assets/logo.png")
	if (openErr != null) {
		println(openErr)
		return
	}
	defer file.Close()
	var info, statErr = file.Stat()
	if (statErr == null) {
		println(info.Size())
	}
}
```

`ReadFile` on a directory, `ReadDir` on a file and any name that was
not embedded return an error value; check it, do not assume. Globbing
the embedded tree is `fs.Glob` from the standard library, with the same
`*`-does-not-cross-`/` rule as the patterns.

### Serving HTTP and templates

The three forms cover the usual backend shapes in one program. A
single file is served as bytes or text; a tree feeds
`http.FileServerFS` for static files (with `fs.Sub` to root the URL at
the embedded directory) and `template.ParseFS` for pages. Parse
templates once at startup, not per request:

```gecko
package main

import embed, { include } from "embed"
import fs from "io/fs"
import http from "net/http"
import template from "html/template"

const logo: []byte = include("assets/logo.png")
const home: string = include("templates/home.html")
const assets: embed.FS = include("assets", "templates/*.html")

func main() {
	var pages, err = template.ParseFS(assets, "templates/*.html")
	if (err != null) {
		println(err)
		return
	}
	var staticFiles, subErr = fs.Sub(assets, "assets")
	if (subErr != null) {
		println(subErr)
		return
	}

	http.Handle("/static/", http.StripPrefix("/static/", http.FileServerFS(staticFiles)))
	http.HandleFunc("/logo.png", func(w: http.ResponseWriter, r: *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(logo)
	})
	http.HandleFunc("/home", func(w: http.ResponseWriter, r: *http.Request) {
		print(w, home)
	})
	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		var renderErr = pages.ExecuteTemplate(w, "home.html", {"title": "Home"})
		if (renderErr != null) {
			println(renderErr)
		}
	})
	println("listening on :8080")
	http.ListenAndServe(":8080", null)
}
```

`ParseFS` names each template by its base name, so `templates/home.html`
executes as `"home.html"` and the file itself is ordinary
`html/template` markup (`<title>{{.title}}</title>`).

### Modular layout: the package that owns the assets embeds them

Patterns are relative to the declaring package, so the scalable shape
is: the package that owns the files embeds them, and consumers receive
the resulting `embed.FS` — usually through a constructor — instead of
reaching across the tree with `../`. The consumer never learns where
the files live, and tests can hand it a different tree.

The short import specifiers below (`"web"`, `"webassets"`) are the
project-relative form, so the manifest declares the source root they
resolve against:

```json
{
  "name": "site",
  "version": "1.0.0",
  "description": "Site with embedded assets.",
  "main": "src/main.gk",
  "type": "common",
  "source": { "root": "src" },
  "scripts": {}
}
```

```text
src/
  webassets/
    assets.gk
    assets/logo.png
    templates/home.html
  web/
    site.gk
  main.gk
```

```gecko
// src/webassets/assets.gk — the only place that names the files on disk
package webassets

import embed, { include } from "embed"

export const files: embed.FS = include("assets", "templates/*.html")
```

```gecko
// src/web/site.gk — receives the tree, knows no disk paths
package web

import embed from "embed"
import http from "net/http"
import template from "html/template"

class Site {
	private pages: *template.Template

	constructor(private files: embed.FS) {
		var pages, err = template.ParseFS(files, "templates/*.html")
		if (err != null) {
			throw err // embedded templates are known at build time
		}
		this.pages = pages
	}

	Home(w: http.ResponseWriter, r: *http.Request) {
		if (!this.files.exists("templates/home.html")) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var err = this.pages.ExecuteTemplate(w, "home.html", {"title": "Home"})
		if (err != null) {
			println(err)
		}
	}

	Asset(name: string): ([]byte, error) {
		return this.files.ReadFile(name)
	}
}
```

```gecko
// src/main.gk — wires the owner's tree into the consumer
package main

import http from "net/http"
import web from "web"
import webassets from "webassets"

func main() {
	var site = new web.Site(webassets.files)
	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		site.Home(w, r)
	})
	println("listening on :8080")
	http.ListenAndServe(":8080", null)
}
```

Without the declared `source.root`, those short specifiers do not
resolve; with it, `"web"` and `"webassets"` name `src/web` and
`src/webassets`. The patterns do not change when the package moves,
because they are anchored at the package directory, not at the project
root or the working directory.

### Secrets, symlinks and limits

Embedded content is inside the binary, readable by anyone who has the
binary. `include` is for assets, never for secrets: a credential
belongs in the environment or a secret store at run time, not in a
pattern.

Known credential names — `.env`, `.envrc`, `.npmrc`, `.netrc`,
`id_rsa*`, `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.keystore`, `*.jks`
and similar — are guarded:

- A pattern that matches one directly, by glob, or through `all:` is a
  compile error. There is no opt-out flag; rename the file only if it
  truly is not a credential.
- Inside a matched directory, a credential-named file is excluded and
  never embedded, so `include("assets")` does not fail over a stray
  `assets/.env` — and does not ship it either.
- The guard is a heuristic over names, not a guarantee. A secret in a
  file named `config.txt` embeds like any other asset. Review the
  pattern list as you would review what ships.

A symlink in any matched component — the file itself, a directory in
the tree, or a parent element of the path — is a compile error, and
links are never followed. The inherited `embedfollowsymlinks` debug
setting is not honored (see `doc/gkdebug.md`); copy the real file into
the package instead of linking to it.

Staging enforces size ceilings so a runaway pattern fails the build
instead of producing an unbounded binary: 256 MiB per file, 1 GiB in
total, 100 thousand files, and a depth of 64 levels per pattern.

### Cost, determinism and rebuilds

Content enters the binary byte for byte, with no compression: embedding
10 MiB of images makes the executable about 10 MiB larger — declare
one `embed.FS` and share it instead of including the same tree in
several declarations.
In exchange there is no disk read, no missing-file failure and no
working-directory dependence at run time, and the same sources build
the same embed on every platform: patterns are package-relative and
names always use `/`, so cross-compiling (including to Termux) needs no
path adjustments. Rebuilds are incremental by content hash: changing
an asset recompiles the package that embeds it, and only that package
and its dependents.

### Common errors and anti-patterns

| Wrong | Why | Write instead |
| --- | --- | --- |
| `var logo: []byte = include("assets/logo.png")` | only a package-level `const` | `const logo: []byte = include("assets/logo.png")` |
| `const logo = include("assets/logo.png")` | annotation decides the form; no inference | add `: []byte`, `: string` or `: embed.FS` |
| `const logo: Logo = include(...)` with `type Logo = []byte` | derived types are not one of the three forms (`GK1024`) | spell `: []byte` |
| local `const` inside a function | embedding is a package declaration | move it to package level |
| `embed.include("assets/logo.png")` | the intrinsic is the named import | `import { include } from "embed"` |
| `` include(`assets/${name}`) ``, `include("assets/" + name)`, `include(path)` | patterns are literals, decided by the source | one literal pattern per file or tree |
| `include("../shared/logo.png")`, `include("./assets/logo.png")`, `include("/srv/logo.png")` | canonical, package-relative form only | let the owning package embed it and pass the `embed.FS` |
| `include("assets\\logo.png")`, `include("assets/")` | `/` only, no trailing slash | `include("assets/logo.png")`, `include("assets")` |
| `const page: string = include("templates")` | a directory is not one file (`GK1006`) | `const pages: embed.FS = include("templates")` |
| `include("assets/.keep")` | direct hidden match needs `all:` | `include("all:assets/.keep")` |
| `include("all:.env")` | credentials have no opt-out | keep secrets out of the binary entirely |
| `include("assets/missing.png")` | every pattern must match something | fix the path; the error names the pattern |

Two anti-patterns deserve prose. First, `include` is not a run-time
file read: a path that only exists on the deployment machine, a file
the user uploads, or configuration that changes without a rebuild
belongs to `os.ReadFile` and friends at run time — `include` snapshots
the build machine's tree into the binary. Second, `exists` is not a
probe to embed by: it reports on the already-embedded set, so
`if (assets.exists(name))` can guard a read, but it can never widen
what the patterns captured.

The `//go:embed` directive remains only as compatibility for Go
dependencies, outside the Gecko showcase, under the same credential,
symlink and hidden-file guards; Gecko source writes `include`.

## Type annotations

Types use a `:` after the declared name, following the TypeScript style. The
spelling without `:` (`var n int`, `func f(n int) int`) is a compile error with
file, line and column information.

```gecko
var name: string = "gecko"
var count: number = 12
var ready: bool = true

func auth(name: string, pass: string): bool {
	return name == "ana" && pass == "segredo"
}

func split(n: int): (quotient: int, remainder: int) {
	return n / 2, n % 2
}

func counter(): func(): int {
	var n: int = 0
	return func(): int {
		n++
		return n
	}
}

interface Point {
	X: number
	Y: number
}

func (p: Point) String(): string {
	return "point"
}
```

The same rule applies to every typing point:

- local and top-level `var`/`const` declarations;
- function and method parameters, including variadic (`items: ...string`);
- function and method results, single or parenthesized, named or unnamed;
- method receivers (`func (p: point) move(dx: number)`);
- interface fields (`X: number`);
- generic type parameters (`func first[T: any](xs: []T): T`, including
  `interface Box[T: any]`);
- function types (`func(): int`).

`struct` is not Gecko syntax. Use `interface` for named field shapes; the
backing representation is compiler-internal and is not visible in Gecko
source. A field may carry a tag after its type, with the usual
backquoted spelling, for `encoding/json` and friends:

```gk
interface Config {
	Name: string `json:"name"`
	Type: string `json:"type,omitempty"`
}
```

Inferred declarations stay valid when there is no type to write:
`var name = "gecko"` is still accepted. In `"type": "common"` projects class
constructor and method parameters, method results, and top-level function
parameters and results may also omit the annotation; see
[Functions and callbacks](#functions-and-callbacks) and
[Classes](#classes). In `"type": "typed"` projects the build and run paths
require an explicit type at the inferred declaration points instead; see
[Project manifest](#project-manifest).

## Optional values and null safety

`null` is the Gecko null literal. Writing `nil` in Gecko source is a compile
error that suggests `null` instead. `print` and `println` render null values as
`null`.

A `?` suffix makes an explicit type optional. It maps to a nullable pointer in
the compiler, so `User?` can hold either a `User` value or `null`. For value
types, initialize an optional with the address of a variable (`var n: int = 5`
followed by `var x: int? = &n`); reading `x!` or `*x` yields the value. In
`"type": "common"` the annotation is unnecessary: `new User(...)` together with
`return null` infers the nullable pointer result, and `var user = find(1)` keeps
that inferred type.

```gecko
// typed mode
func find(id: int): User? {
	if (id == 1) {
		return new User("bia")
	}
	return null
}
```

```gecko
// common mode
func find(id: int) {
	if (id == 1) {
		return new User("bia")
	}
	return null
}
```

Three operators keep optional values ergonomic:

| Syntax | Meaning |
| --- | --- |
| `value?.field` / `value?.method()` | Access a member only when the receiver is not null; otherwise evaluate to `null`. Later links of the same chain are skipped too. |
| `value?.[index]` / `value?.[lo:hi]` | Index or slice only when the receiver is not null; otherwise evaluate to `null`. The index or bounds are not evaluated when the receiver is null. |
| `value?.(args)` | Call only when the receiver is not null; otherwise evaluate to `null`. The arguments are not evaluated when the receiver is null. |
| `value ?? fallback` | Return `value` when it is not null, otherwise evaluate and return `fallback`. The fallback is lazy. |
| `value!` | Force unwrap: return the value, or panic when it is null. |

```gecko
var user = find(1)
println(user?.name)
println(user?.greet())
println(find(2)?.name ?? "sem usuario")
println(scores?.[0] ?? -1)
println(callback?.() ?? "none")
println(user!)
```

In typed mode the first line is `var user: User? = find(1)`.

`?.` keeps the receiver statically typed, so field and method access follow the
usual member rules. `??` and `!` produce an untyped value in `"common"` mode;
write an explicit type when you need to use the result in arithmetic.

Direct access to a value that may be null is a compile error. The
frontend runs flow analysis over user code: a local or parameter declared
optional, inferred from a function in the package that can return `null`, or
holding an optional field/element result may only be accessed through
`?.`, `!`, or after a check that proves it non-null. Checks narrow:
`if (user != null) { println(user.name) }`, the `else` of `user == null`,
an early `return`/`throw` after `if (user == null)`, `&&`, `||`, the
ternary operator and a `switch` on the value all prove the access safe.
Reassigning a possibly-null value invalidates the proof, and a check
outside a closure does not carry into it. Fields and globals do not
narrow like locals — another call may change them between check and
access — so use `team.leader?.name` or copy the field to a local and
check the copy. The diagnostic names the fix:
`"user" may be null here: use 'user?.name', check 'if (user != null)'
first, or assert 'user!.name'`.

The analysis is deliberately scoped. It tracks the contracts of the
whole package and of the Gecko packages it imports, so an optional
declared in another file or package guards accesses exactly like a
same-file one: a `User?` result, field, global or parameter declared
elsewhere must still be checked, chained with `?.` or asserted with
`!` before a plain access. It trusts values with no readable optional
contract (a plain `*Point` parameter, a result from the standard
library or a Go dependency); the migrated standard library is compiled
by the bundled driver and does not pass through this frontend in a user
build, so its pointer idioms are not retroactively rejected. Slices, maps and channels keep their empty-value idiom and are
not treated as optional. A raw pointer
local (`var empty: *ring.Ring`) keeps the standard-library interop
contract for method calls only: a null receiver is a defined input for
such methods
(`empty.Len()` is `0`), so the call is allowed even when the pointer is
provably null, while field access, indexing and dereferencing it remain
compile errors. The declared optional (`User?`) is the safe contract and
rejects every plain access, method calls included. Passing a raw pointer
local's address to a call ends its always-null proof, because the callee
may assign through the pointer: after `var target: *ApiError`, the
`errors.As` idiom `if (errors.As(err, &target)) { println(target.code) }`
accesses `target` directly. A declared optional passed by address widens
to maybe-null instead and must be checked again.

## Diagnostics

Frontend errors print the message once in the headline and the location once
in the pointer, followed by a numbered source frame with carets under the
offending span. The path is shortened relative to the current directory:

```text
gecko: error[GK1024]: incompatible types in x
  --> main.gk:4:21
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

Compiler errors get the same frame and speak in the names as written:
a class is `Animal`, never its lowered spelling, construction is
`new Dog()`, and no generated helper, staged path or backing-language
vocabulary reaches the message. Each diagnostic names the correction
it implies — check the spelling, declare the name, match the declared
parameters, give the optional value a fallback — and secondary errors
that only restate a primary one are dropped.

On a terminal the frame uses a semantic palette: the CLI prefix is bold red,
the exception label is bright magenta (or bright red for plain `error`),
actionable `use ...` hints are bright green, quoted tokens are bright yellow,
the pointer is bright cyan, the path is underlined cyan, positions and strings
are yellow, context line numbers are dim gray, the offending line number and
marker are bright red, Gecko keywords are blue, types and numbers are cyan,
punctuation is gray, comments are green, the offending span is bold red, and
the carets are bright red. Only unambiguous primitive literal mismatches are
reported before compilation; assignable untyped constants such
as `var n: number = 1` remain valid. Colors are enabled by default on a
terminal. `NO_COLOR` disables them, `FORCE_COLOR` enables them, and
`GECKO_COLOR=always` or `GECKO_COLOR=never` overrides both, taking precedence
like `GPM_COLOR`. Redirected output is plain unless color is forced.

## Comments and GkDoc

A short comment that fits on one line uses `//`, inline when that reads
better:

```gecko
func main() {
	println("simple comment, one line") // trailing note
}
```

A long comment, or documentation, uses a `/** ... */` block with the `*`
aligned and the closing ` */` on its own line. GkDoc is Gecko's TSDoc-style
documentation comment: that same block, placed before a function, method,
constructor or other top-level declaration, used only where documentation is
actually needed (a public or exported declaration, or a didactic example) —
not on every declaration:

```gecko
/**
 * isLogged validates the user's session.
 * @param { int } id - user ID
 * @param { string } name - user name
 * @returns { bool } - true if it exists, false otherwise.
 */
func isLogged(id: int, name: string): bool {
	return id > 0 && name != ""
}
```

The minimum GkDoc form is a summary line, one
`@param { type } name - description` per parameter and, when the declaration
returns a value, `@returns { type } - description`.

`@param { Type } name - description` is checked against the declaration's
parameters. Unknown parameter names, missing or invalid types, duplicate tags
and type/annotation mismatches are reported with the same source frame as other
frontend errors. Gecko type spellings apply (in GkDoc only, `{ String }` and
`{ string }` name the same type), and named types must be declared in
the file or be qualified.

In common mode, a GkDoc type can supply an explicit type for a parameter,
but no hint is required: top-level parameters are inferred from their bodies and
call sites, including call sites fed by another package's function
(`shout(lib.make("gato"))` infers the parameter from `make`'s declared
result, and a result built from `lib.make(...)` infers the same way). In typed mode a GkDoc type must agree with the explicit annotation.
Other tags and prose are preserved verbatim: `gecko fmt` keeps both comment
forms as written and does not reformat their contents. Comments are always
in English, across the whole repo, including the inherited
std/toolchain/vendor trees; the only exceptions are directives (`//go:...`,
`//line`, build tags), license headers, generated files (`DO NOT EDIT`) and
testdata/fixtures, which keep their own forms.

## Shorthand literals

Arrays, maps and objects accept JavaScript-style shorthand next to the
verbose composite literals:

```gecko
var fruits = ["apple", "banana"]
var scores = {"ana": 20, "bia": 25}
var ana = {name: "ana", age: 20, admin: true}
var users = [{name: "ana", age: 20}, {name: "bia", age: 25}]
var cid: user = {name: "cid", age: 30}
```

A shorthand array is a `[]T` value, a shorthand map is a `map[K]V` value,
and a shorthand object is an anonymous shape unless an explicit named type
is expected. With an expected named type the object uses that type instead.
The expected type comes from a declaration annotation, an assignment
target or a declared result, so all three spellings below build a `*User`:

```gecko
var ana: *User = {name: "ana", age: 20}
ana = {name: "bia", age: 25}

func makeUser(): *User {
  return {name: "cid", age: 30}
}
```

The same propagation types a slice, map or array assignment and return
(`users = [{name: "ana", age: 20}]` for a `[]User`, `nums = [4, 5, 6]` for
a `[3]int`), a field, index or dereference target, each position of a
multiple assignment or return, a nested field, a slice or map element, and
a call argument whose parameter type is declared (`show({name: "ana",
age: 20})` for a `Person` parameter). One limit of that argument
propagation: an integer literal does not convert to a `number` field
there, so `show({score: 20})` for a `score: number` field is rejected —
write `show({score: 20.0})`, or declare the value with its annotation
first (`var p: Person = {score: 20}`) and pass `p`.
Without expected type `{}` is an empty object; use `map[K]V{}` or an annotation
to get an empty map. Keys in shorthand objects must be identifiers followed by
`:`; map keys must be quoted or parenthesized. Entries are always keyed:
there is no positional form (`{1, 2}` is rejected teaching
`{name: value}`, even where the expected type is known) and no key-only
shorthand (`{name, age}` is rejected with a diagnostic teaching
`{name: name, age: age}`) — every entry spells its key and its value.

That is a deliberate decision, revisited against the positional
type-elided form other compilers accept (`var p: *Point = {1, 2}`): the
expected type already removes the repeated type name, and the key is what
keeps the literal honest when fields are added, reordered or share a type
(`{1, 2}` cannot say which number is `X`; swapping two same-typed fields
in the declaration would silently swap every positional literal). The
positional spelling stays available only in the verbose form that names
its type (`Point{1, 2}`), where the reader can resolve the order. Build
speed does not change the trade: shorthand and verbose literals lower to
the same composite literal, so the spelling is a readability choice, not
a performance one.

Access follows the literal kind, not JavaScript habits. An object value
is read by field (`ana.name`); indexing it with a string (`ana["name"]`)
is a compile error. A map is read by key (`scores["ana"]`); reading it
by field (`scores.ana`) is a compile error. With an expected named type
the literal takes that type, including a class: `var p: Person =
{name: "ana", age: 20}` builds a `Person` value whose fields are the
literal's entries (methods included), and assigning or returning the
literal where a `*Person` is expected builds the pointer the same way,
including as a call argument; the literal never runs the constructor, so
`new Person("ana", 20)` is the form to use when constructor logic
(validation, derived fields, side effects) must run.

The verbose forms are still valid Gecko source: `[]int{1, 2}`,
`map[string]int{"ana": 20}` and `Point{X: 1, Y: 2}`. `gecko fmt` preserves all
of these spellings; the compiler expands shorthand internally.

## Template strings

Double-quoted strings process escapes: `"primeira\nsegunda"` is two
lines, and `\t`, `\"`, `\\` work the same way. A backtick string is a
template: it may span lines literally, so the line break inside

```gecko
println(`primeira
segunda ${name}`)
```

is part of the value, and `${...}` interpolates. There is no third
raw-string mode to choose between: escapes belong to `"..."`, literal
line breaks and interpolation belong to backticks.

`len(s)` counts bytes, not characters: `len("é")` is 2 and `len("🦎")`
is 4. Count characters with `utf8.RuneCountInString(s)` from
`unicode/utf8` (1 for both examples), and iterate runes with
`for (r of s)`, where `r` is a rune (`string(r)` renders it). Only a
`byte` or a `rune` converts to a string that way: `string(n)` with an
`int` is a compile error, because the digits and the character are
different readings — write `strconv.Itoa(n)` (with
`import strconv from "strconv"`) for the decimal text, or
`string(rune(n))` for the character it names. The
diagnostic names both spellings, with the wider `strconv` form the
integer kind needs.

A backtick string with `${...}` is a template string. It accepts a variable,
an expression, a string expression, a ternary, and even another template
string; interpolation works in assignments and return values as well as in
`print` and `println`. A backtick string without `${...}` is still a template string, just
with nothing to interpolate.

```gecko
var name = "Gecko"
var a = 2
var b = 3

println(`${name}`)                         // Gecko
println(`${a + b}`)                        // 5
println(`${"ab" + "cd"}`)                  // abcd
println(`${a > b ? "big" : "small"}`)      // small
println(`nested ${`hi ${name}`}`)          // nested hi Gecko
println(`name = ${quote("Gecko")}`)        // name = "Gecko"
```

A colon after the expression starts a format spec. The spec uses the usual
format grammar without the leading `%`, so every flag, width, precision and
verb is available, including `#v` and `T` for the value and its type. The
one verb with no template spelling is the error-wrap verb: interpolate
the cause into an `error(...)` message template or pass it as a separate
cause argument instead. Multiple
specs in the same template are fused into one formatting pass. Literal `%` in the surrounding text is printed as-is.

```gecko
var n = 42
var price = 12.3456
var s = "Gecko"
var width = 8

println(`${n:05d}`)                        // 00042
println(`${n:+d} ${n:#x} ${n:b}`)           // +42 0x2a 101010
println(`${price:.2f} ${price:e}`)          // 12.35 1.234560e+01
println(`${s:q} ${s:-10s}`)                 // "Gecko" Gecko
println(`${price:*.*f, width, 3}`)          //   12.346
println(`progress: 100% (${n:03d})`)        // progress: 100% (042)
```

Dynamic width and precision are comma-separated expressions after the spec;
they are consumed in the same order as `%*.*f`. Explicit argument
indexes such as `${value:[1]d}` follow the same rules too. A ternary colon or a
colon inside a slice, map or nested template is not a format spec; wrap the
ternary in parentheses when formatting its result: `${(ok ? 1 : 0):04d}`.
Malformed specs are compile errors with a Gecko source frame.

`quote` is useful when a template must show a value with its quotes and
escapes, for example in a CLI diagnostic:

```gecko
import os from "os"

println(os.Stderr, `gecko: unknown command ${quote(command)}`)
```

The ternary form selects one branch based on the condition, inside a
template expression and as a general expression. Its result is untyped, so
write an explicit type or a conversion where a typed value is required, and
both branches are evaluated before the selection: use `if`/`else` when a
branch has side effects or must stay lazy.

## Functions and callbacks

Anonymous functions use `func` and can be called immediately. Arrow functions
are a shorter form: `(params) => { ... }`, optionally with a result annotation
`: Type` after the parameter list. Arrow parameters may omit their types and
then use `any`; typed parameters keep the usual `name: Type`
rule. Blocks are required on both forms.

```gecko
func apply(v: int, f: func(n: int): int): int {
	return f(v)
}

func main() {
	var double = (n: int): int => { return n * 2 }
	println(double(4))
	println(apply(4, (n: int): int => { return n * 2 }))
	var result = ((v: int): int => { return v + 1 })(9)
	println(result)
	((v) => { println(`oi ${v}`) })("gecko")
	func () { println("anônima") }()
}
```

A callback parameter is typed with the arrow spelling,
`cb: (msg: string) => void`, and any arrow or named function with that
shape can be passed:

```gecko
func run(cb: (msg: string) => void) {
	cb("callback ok")
}

run((msg: string) => { println(msg) })
run(shout) // func shout(msg: string): void
```

In common mode the annotation may be omitted — `func run(cb) { cb("ok") }`
infers the callback shape from the call sites — and a closure captures
the variables it reads, as in `run((msg) => { println(prefix, msg) })`.

A variadic parameter (`parts: ...string`) collects zero or more
arguments into a slice: `join()`, `join("a")` and `join("a", "b")` are
all valid calls to `func join(parts: ...string): string`, and an
existing slice is spread with `join(xs...)`. In common mode
`func join(parts)` collects the call-site arguments the same way,
but it is not a declared variadic: spreading a slice into it
(`join(xs...)`) is rejected, so declare `...string` when callers
need spread. Any other arity mismatch is a compile error naming
the expected parameters.

In `"type": "common"` projects, top-level function parameters and results may
also be omitted:

```gecko
func auth(name, pass) {
	return name == "admin" && pass == "gecko"
}
```

Untyped parameters are inferred from the function body and its call sites.
Operand uses such as `n * 2`, call sites such as `sum(2, 3)`, and callbacks
passed as values such as `apply(4, twice)` all contribute. Pointer expressions
participate too: `new User(name)` and `&value` produce pointer results, `*p`
produces the pointee type, and `&local` or a pointer-returning call infers a
pointer parameter. A literal `null` return does not widen an otherwise
consistent pointer result. A parameter that stays unresolved uses `any`.
An omitted result is inferred from all `return` expressions when they agree,
including multiple results and calls to other functions; otherwise it falls
back to `any`. A function with no value to return keeps no result
annotation. `void` is an explicit no-value result,
so `func test(): void { ... }` is a function with no result in
both modes; methods accept `): void` as well. In `"type": "typed"` projects,
function parameters and the results of value-returning functions must be
explicit, while `void` functions may state their lack of a result explicitly.

### When a value becomes `any`

`any` is a real type, not a missing one: a value typed `any` accepts
anything and gives up compile-time checking on what flows through it.
It appears in three different situations, and only the first is a
choice the author wrote down:

| Situation | Example | What to do |
| --- | --- | --- |
| Declared | `var v: any`, `func first[T: any](...)`, a stdlib or dependency API that takes `any` (`fmt.Println`, `json.Unmarshal` into `&v`) | Nothing: the boundary is explicit. Narrow with a type assertion or a typed struct where the shape is known. |
| Inference could not resolve it (common mode) | a parameter no call site or body use pins down, `return` expressions that disagree (`return 1` beside `return "um"`), an unannotated arrow parameter (`(v) => { ... }`), an unannotated constructor or method parameter | Annotate the parameter or result (`v: int`, `): string`). The annotation is also what callers get checked against. |
| Received from outside the type system | a `catch` variable, a ternary result | Annotate the receiving variable, or convert before use. |

The middle row is the one that hides mistakes: in common mode
`new Person(42)` and `new Person("Ana")` both compile when the
constructor parameter is unannotated, because that parameter is `any`
and so is the field it fills. Nothing warns today when inference
falls back to `any`; the fallback only becomes visible later, when a
use fails with an error naming `any` — and that error says to
annotate the parameter or result the value came from. In `"type":
"typed"` projects this row does not exist: parameters and
value-returning results must be annotated, so an unresolved type is a
compile error at the declaration instead of a silent `any`.

## Exceptions

`throw` raises a value, `catch` receives it, and `finally` always runs. A
`catch` variable needs no type annotation. `try` requires `catch`, `finally`,
or both; `catch` and `finally` are only valid after a `try` block.

Throwing a string or template raises an error built from the message, so
`catch` receives an error value. An error interpolated into the template
is kept as the cause, with its chain intact. Throwing an error value
raises it unchanged, and throwing any other value raises it as-is.
`throw null` is rejected at compile time: throw an error value instead.

```gecko
import errors from "errors"

var errZero = errors.New("zero")

func risky(n: int) {
	if (n == 0) {
		throw `risky failed: ${errZero}`
	}
	println(`valor: ${n}`)
}

func main() {
	try {
		risky(0)
	} catch (e) {
		println(`erro: ${e}`, errors.Is(e.(error), errZero))
	} finally {
		println("limpeza")
	}
}
```

Returning an error instead of throwing is the `error(...)` constructor
above; use `throw` only where the flow is meant to unwind. A written
`panic(...)` keeps its legacy meaning and does not convert strings.

The contract is one mechanism per boundary, not three spellings of the
same thing:

| Situation | Mechanism |
| --- | --- |
| A value may simply be absent (lookup found nothing) | return `null` / an optional `T?`; the caller checks or uses `?.`/`??` |
| An operation can fail in an expected way the caller must decide on (parse, I/O, validation) | return `(value, error)` with `error(...)`; the caller checks `err != null` and propagates it unchanged or wrapped with a cause |
| The flow cannot continue here and unwinding to a handler is the point (invariant broken, deep call chain) | `throw error(...)` (or throw a template message); `catch` receives the error value |

In common mode the same boundary holds without annotations:
`func parseAge(text) { var n, err = strconv.Atoi(text); ... }` returns
the `(value, error)` pair and the caller checks `err` — expected
failures travel as values, never as a panic the caller must recover.
Reserve `try`/`catch` for the throw boundary; do not throw for a
failure every caller is expected to handle, and do not return an
`error` for a state the program cannot continue from.

`finally` and `defer` also have separate jobs. `finally` runs when its
`try` block exits — normally, by `throw`, or by `return`/`break`/
`continue` — so it pairs with the throw boundary and with cleanup that
must happen at that point in the function. `defer` runs when the
enclosing function returns, in last-in-first-out order, so it pairs
with acquiring a resource for the rest of the function
(`defer file.Close()` right after opening). Cleanup for one block:
`finally`. Cleanup for the function: `defer`.

`return`, `break`, `continue` and `goto` inside `try`, `catch` or
`finally` behave as they do outside: `finally` runs first, then the
control flow continues in the enclosing function or loop. A `return` (or
branch) in `finally` replaces an exception still in flight.

Function literals are an opaque expression region for the frontend, so
`try`/`catch`/`finally`/`throw` are not supported inside them.

## Errors

```text
main.gk:5:2: if requires parentheses: use if (...) { ... }
main.gk:9:2: ':=' is not Gecko syntax: use 'var name = value'
main.gk:12:2: case clause requires a braced block: use case <expr>: { ... }
main.gk:18:8: variable types require ':': use 'n: Type'
main.gk:24:13: parameter requires ':': use 'name: Type'
main.gk:30:15: function results require ':': use '): Type'
main.gk:36:4: expected ':' after field "X", or a bare type name to embed it
main.gk:40:12: 'struct' is not Gecko syntax: use 'interface Name { Field: Type }'
main.gk:44:2: catch is only valid after try
main.gk:48:2: try requires catch or finally
main.gk:52:19: arrow requires a braced block: use => { ... }
```

## Keywords

Hard keywords cannot be used as names anywhere:

`break`, `case`, `chan`, `const`, `continue`, `default`, `defer`,
`else`, `fallthrough`, `for`, `func`, `go`, `goto`, `if`, `import`,
`interface`, `package`, `range`, `return`, `select`, `struct`,
`switch`, `var`. The statement words `try`, `catch`, `finally`,
`throw` and `while` are equally unavailable in name position:
`var try = 1` and `var while = 1` are compile errors.

Contextual words mean something only in their position and stay usable
as ordinary names elsewhere — `var type = "tipo"`, `func map(xs)`,
`var class = "turma"` and `var string = "texto"` are all valid:

`map`, `type`, `class`, `enum`, `extends`, `super`, `this`, `new`,
`export`, `from`, `as`, `get`, `set`, `in`, `of`, `override`, `private`,
`public`, `protected`, `readonly`, `constructor`, `void`, and the
type names (`bool`, `string`, `int`, `error`, `number`, `byte`,
`any`) plus the native builtins (`print`,
`println`, `input`, `readLine`, `inputInt`, `parseInt`, `quote`,
`error(...)`, `range(...)`, `len`, `append`, `cap`, `make`, `copy`,
`delete`, `close`, `min`, `max`, `clear`, `panic`, `recover`), and
`include(...)`, which is native only as the named import from
`"embed"` in a typed package-level `const` (see
[Embedded files](#embedded-files)).
`as` means something only in an import rename
(`import { Animal as Bicho } from "..."`); elsewhere it is an ordinary
name (`var as = 3` is valid). Declaring one of these shadows it in
that scope — after `var string = "texto"`, later `: string`
annotations in the same scope no longer name the type — so shadow
only when the name is worth it. `null`, `true` and `false` are
literals; do not redeclare them. Two contextual words turn hard as
class members: `map` and `type` cannot name a field or method, and
the error teaches a rename (`mapValue`).

## Visibility

Visibility has two doors, and only two. A PascalCase name is exported
as written — `func Hello(...)` and `var Token` are visible to importing
packages with no marker, which is also how names from Go dependencies
arrive. A lowercase name starts private and becomes visible only with
`export`. There are three export spellings, and they all mean the same
thing:

```gecko
export func getId(db, name) { ... }   // declare and export in one step
export const nome = "Gecko"
export const Tts = (voz: string, prompt) => { return voz + prompt }
export var contador = 0
export interface User { name: string }
export class Person { ... }
export enum Color { Red, Green, Blue }
export type Ids = []int

export { getId, nome, Tts }           // the end-of-file list
export getId                          // legacy single name
```

Style rule: either create the declaration already exported with the
prefix form, or collect the public names in one braced list at the end
of the file, `export { x, y, Z }`, which reads as the file's public
API. The list can span multiple lines and accept a trailing comma.
The single-name form `export x` stays accepted for existing code.
Grouped declarations export every name in the group:
`export var (a = 1; b = 2)` and `export var a, b = pair()` export
both names. A method can be declared exported the same way, which
exports the method name.

Prefer one door per declaration: PascalCase for a name that is public
by design, `export` for a lowercase name made public on purpose; do
not rely on both at once. `export` in a `package main` file is legal
and documents intent, but a main package is a program, not a library:
it cannot be imported by another package, so its exports are not an
API other code can call. Put reusable code in a named package and
export from there.

The export applies to the whole package, so references in other files
use the exported name too. A private name keeps its Gecko spelling;
an exported name is capitalized in the compiled package so other
packages can import it, while Gecko source still uses the original
name. Names that would collide with reserved words of the backing
representation are given a safe internal name automatically.

`export` may also name fields and methods of classes. Exporting a
class exports the class only, not its members; members stay private
until exported by name or written PascalCase. An interface is
exported as a whole, in any spelling: `export interface User { ... }`
and `export { User }` both export the shape and its fields, and naming an
interface field in an export list is an error. A named shape is an
`interface`; there is no separate `shape` declaration, and
`export shape User { ... }` is rejected with the interface spelling.
There is no `export default` either: name the declaration and export
it. The exported name must be declared in the package: exporting a
name that does not exist, or exporting the same top-level name twice
in one file in any mix of spellings, is a compile error. `gecko fmt`
preserves the spelling as written.

`const` has two honest meanings, decided by the initializer. A const
whose initializer is a compile-time constant stays a constant, usable
in array lengths, case labels and `iota` groups. A const whose
initializer is a runtime value — an arrow, a call, a composite
literal, a variable — is an immutable binding initialized once, the
meaning the spelling promises from JavaScript and TypeScript:

```gecko
const maxRetries = 3                 // constant
const Tts = (voz: string, prompt) => { return voz + prompt }
var base = 40
const total = base + 2               // immutable binding, 42
```

Reassigning a const name is a compile error in both meanings. The
binding is what is immutable, not the contents: `const xs = [1, 2, 3]`
forbids `xs = [...]`, but `xs[0] = 9` and `append` through another
reference still mutate the slice, and a const map's entries can be
written and deleted. `const` is not a deep freeze; copy the collection
when callers must not change it. An
arrow bound to a top-level `var` or `const` infers its untyped
parameters and result from its body and call sites, exactly like a
function declaration of the same name, so `prompt` above is a
`string`.

## Interfaces

An `interface` describes a named shape with TypeScript-like `name: Type`
fields. Commas and newlines separate fields; a trailing comma is allowed.
Interface names must be PascalCase, such as `User` or `ApiError`; a name like
`user` or `validationError` is a compile error.

```gecko
interface User {
	name: string,
	age: number
}

func describe(user: User): string {
	println(user.name, user.age)
	return user.name
}
```

Export the whole interface to expose its fields: `export interface User { ... }` or `export { User }`. Do not export `name` or `age`
separately; the frontend rejects a direct interface-field export with
`cannot export interface field "name" directly: use 'export { User }'`.

## Classes

A `class` groups fields and methods. Class names must be PascalCase, such as
`Person` or `ApiError`; a name like `person` is a compile error. A parent class
named in `extends` must also be PascalCase. The `constructor` is optional and is
called with `new ClassName(...)`. Inside methods and constructors, `this`
refers to the instance. There is no need to declare a variable before calling
the constructor: `new Person("Ana", 20)` creates the instance directly and can
be chained with `.greet()`.

```gecko
class Person {
	constructor(public name: string, public age: number) {}

	greet(): string {
		println(this.name)
		return this.name
	}
}

var person = new Person("Ana", 30)
person.greet()
println(new Person("Bia", 20).greet())
```

A constructor parameter marked with `public`, `private`, `protected` or
`readonly` becomes a field automatically, like a TypeScript parameter property:
`name` and `age` above need neither a field declaration nor a `this.name =
name` assignment. Unmarked parameters remain local to the constructor. The
modifiers promote the parameter to a field and are enforced by the
frontend: reading a `private` or `protected` field from outside the
class is a compile error naming the class, and assigning a
`readonly` field outside its constructor is a compile error too.
Cross-package visibility is still controlled by `export` (and
PascalCase); the modifiers govern member access, not package
visibility.

Fields are declared by name and type before the constructor
(`label: string`, no initializer — fields start at their zero value),
by a promoted constructor parameter, or, in common mode, by the first
`this.field = value` assignment in the constructor. Inside a method or
constructor `this` is the instance: `this.name` reads the field,
`this.greet()` calls a method, and dispatch stays virtual, so a parent
method calling `this.speak()` runs the child's override. Marking
the child method `override speak() { ... }` is verified: the parent
must declare that method, so `override speek()` is a compile error
naming the parent. Even without the marker, a near-miss spelling of
a parent method (`speek` beside `speak`) is rejected with a
did-you-mean error instead of silently adding a new method;
renaming it away from the parent spelling makes it an ordinary new
method. `super.method()` reaches the parent implementation when
that is what is meant. A parameter that is explicitly assigned to a differently
named field (`this.fullName = name`) is not promoted a second time.

Fields may still be declared before the constructor, or introduced by
`this.field = value` inside it. When a parameter has no type, it is inferred
from a declared field with the same name when possible, otherwise it uses the
`any` type.

In `"type": "common"` projects, constructor and method parameters and method
results may omit annotations entirely:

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
```

Untyped constructor and method parameters use `any`; an omitted method
result is inferred from its `return` expressions when possible and falls back to
`any`. Explicit annotations keep working. Free-standing methods on
interface-shaped types still need a typed receiver even in common mode, such as
`func (p: *Point) move(dx: int, dy: int)`; only their parameters and results may
be inferred. In `"type": "typed"` projects, constructor and method parameters
must be annotated, and a method that returns a value must declare its result. A
method with no value to return still omits `: Type`.

Inheritance uses `extends`. An optional `super(...)` call in the constructor
initializes the parent part of the instance. `super(...)` is only valid in a
constructor of a class that has `extends`.

```gecko
class Animal {
	constructor(public name: string) {}

	speak() {
		println(this.name)
	}
}

class Dog extends Animal {
	constructor(name: string) {
		super(name)
	}
}

var dog = new Dog("Bidu")
dog.speak()
```

If a parent has no constructor, the generated child constructor initializes it
automatically.

`extends` is real inheritance: a child is a subtype of its parent and
method calls dispatch virtually. A child value can be used wherever the
parent type is expected — typed local, assignment, parameter, slice or
map element, return — and the object is shared, never copied. An
overridden method runs even through a parent reference, including
`this.speak()` inside a parent method and in a constructor; `super(...)`
initializes the parent part and `super.method()` calls the parent
implementation statically while `this.` inside it stays virtual. In
common mode, a parameter, result or literal fed both child types joins
to the parent type. Only classes in a hierarchy pay for dispatch: a
class with no parent and no children carries no dispatch state.

A hierarchy may be split across the files of a package: the base in
one file, a child in another and the use in a third dispatch and
convert exactly as the same declarations in one file, and a plain
`gecko run` builds the whole main package (every `.gk` file beside
the manifest's main, plus the project packages it imports), so
splitting a package across files needs no extra command. `gecko run .`
still builds the whole tree, and an explicit file argument still
builds that one file.

A hierarchy may also cross packages: `class Dog extends lib.Animal`
(or a named-import parent, `extends Animal`) dispatches and converts
exactly as a same-package parent, through as many packages as the
chain spans. The parent class and every member the child overrides
or uses must be exported by their package — exporting a class
exports the class only, never its members — and a private member of
another package stays private: it cannot be overridden or reached
through `super`. A shape, a standard-library type or an unexported
class cannot be extended; compose those as a field instead.

Limits, stated plainly: subtyping is for pointers (`*Dog` to
`*Animal`), not values or slices of children; there is no downcast or
type switch over classes yet; a value copy of an object keeps
dispatching to the original it was copied from, so share the pointer
instead of copying; and a common-mode local that already inferred
the child type does not widen on reassignment — write the parent
type or use a join site.

## Types

Gecko's primitive type names are lowercase: `string`, `number`, `int`,
`bool`, `byte` and `any`. `bool` is the only spelling of the truth
type: writing `boolean` is a compile error whose diagnostic teaches
`bool`. `number` is a 64-bit floating-point value and
`any` accepts a value of any type.

There are no uppercase aliases: `String`, `Number`, `Int`, `Bool`,
`Byte` and `Any` are undefined names. Spellings inherited from the
backing representation (`float64`, `interface{}`) are accepted
where a type is expected; new Gecko code should not use them. `float`
is not accepted either — it is an undefined name; write `number` (or
the backing `float64`).

Composite and generic types keep their structure; only the element names
follow the rules above.

Numeric literals take their type from context, with fixed defaults when
there is none: an integer literal (`42`) is an `int`, a fractional
literal (`9.5`) is a `number`. In a typed position the literal adapts —
`var score: number = 9` and `var count: int = 1.0` are both valid —
but a fractional literal never silently truncates: `var count: int =
1.5` is a compile error. `int` and `number` values do not mix in
arithmetic; convert one side explicitly.

Evaluation order is left to right: call arguments, composite literal
elements and operands run in the order written. `&&` and `||`
short-circuit. The ternary `cond ? a : b` is the exception: both
branches are evaluated before the selection, so use `if`/`else` when a
branch has side effects or must stay lazy. `??` is lazy: the fallback
runs only when the value is null.

`i++` and `i--` are statements, not expressions: `println(i++)` and
`var j = i++ + 1` are compile errors. Increment on its own line (or in
a `for` post clause), then use the value.

A `switch` clause never falls through: there is no `fallthrough`
statement, and writing one is a compile error that teaches the
alternatives (combine the case values, or extract the shared code
into a function); each clause ends at its closing brace. Code after
`return` in the same block is unreachable and is not executed. The
compiler issues no unreachable-code warning today; that diagnostic
is a known, recorded cost, not a promise the code runs.

An `enum` is a nominal closed set of variants, in the
Rust/Kotlin/Swift sense:

```gecko
enum Color {
	Red
	Green
	Blue
}

var current: Color = Color.Green
println(current) // Green
switch (current) {
case Color.Red: {
	println("vermelho")
}
case Color.Green, Color.Blue: {
	println("outra")
}
}
```

The enum name and its variants are PascalCase, separated by commas or
newlines, and an enum needs at least one variant. A value of the enum
type is not an `int` or a `string`: there is no conversion to or from a
number or a name (`Color(1)` and `var current: Color = 1` are compile
errors), no arithmetic and no ordering. Equality (`==`, `!=`), slices,
maps, channels and function parameters and results work as they do for
any comparable value, and the zero value (`var current: Color`) is the
first variant. Variants print by name, and text encodings such as JSON
carry the name too: `json.Marshal(Color.Green)` is `"Green"`, and
unmarshalling a name that is not a variant is an error. A variant is a
value, not a variable: `Color.Red = Color.Blue` and `&Color.Red` are
compile errors, and naming a variant that does not exist reports the
variants that do.

A `switch` over an enum must cover every variant or carry a `default`
clause; a missing variant, a duplicated variant and a case from another
enum are each named in the diagnostic. That is the point of the closed
set: adding a variant turns every switch that does not handle it into a
compile error instead of a silent fall-through.

Export an enum like a class — `export enum Color { ... }` or naming it
in an export list — and other packages write `lib.Color` for the type
and `lib.Color.Red` for a variant, or import the name directly with
`import { Color } from "..."`. Exporting the enum exports its variants
with it; there is no separate variant export. An enum may be declared
in one file of a package and used in the others, switch
exhaustiveness included.

Variants carry no values yet: `Red = 1` (an integral constant bag is
not an enum) and `Red(1)` (associated values wait for pattern binding
in `switch`) are compile errors teaching the plain spelling. When the
values really are numbers, use typed const declarations; when each
case carries data, model it with a class or interface shape until
associated values land.

## Testing

Tests live in `*.test.gk` files next to the code they test, in the same
package. A test file declares `Test<Name>` functions with no parameters
and no result; inside them, `describe`, `it` and `expect` from
`gecko/test` group cases and assert. `gecko test` discovers, compiles
and runs them with the bundled toolchain, and test files never enter a
normal build:

```gecko
package pricing

import { describe, it, expect } from "gecko/test"

func TestWithTax() {
	describe("withTax", () => {
		it("adds ten percent", () => {
			expect(withTax(100)).toBe(110)
		})
	})
}
```

See `doc/gecko-testing.md` for the full API, filtering, timeouts and
the reasoning behind the shape.

## Project manifest

`gecko.json` is required by every `gecko` build/run command and by project-level
`gpm` commands. Discovery commands (`gpm search`, `gpm info`, `gpm version` and
`gpm help`) work without a manifest. `gpm init` writes the base keys `name`,
`version`, `description`, `main`, `type` and `scripts`; `dependencies` and
`devDependencies` are added by `gpm add`/`gpm install`.

The optional `source` object declares a relative source root:

```json
{
  "name": "pgk",
  "main": "src/main.gk",
  "source": { "root": "src" }
}
```

With `source.root`, `gecko build` and `gecko run` discover sources under that
directory by default, and project-local imports use the sanitized `name` as the
prefix: `pgk` resolves to `src`, `pgk/models` resolves to `src/models`, and so
on. The generated module is the project name itself, so `gecko.local/<name>/...`
is not used in this mode. `source.root` must be a relative path inside the
project. When the field is absent, all current module imports and the
`gecko.local/<name>/...` scheme are unchanged.

The optional `type` field accepts `"common"` or `"typed"`:

- `"common"` is the default when the field is missing. Types may be inferred,
  so `var name = "gecko"`, `constructor(name)`, `visit(value)`,
  `func auth(name, pass)` and `greet()` with an inferred result are valid.
- `"typed"` rejects inferred `var`/`const` declarations, untyped arrow
  parameters, untyped constructor/method/function parameters and omitted
  results on value-returning methods/functions during build and run. Write
  `var name: string = "gecko"`, `(v: int) => { ... }`,
  `func auth(name: string, pass: string): bool` and `greet(): string { ... }`
  instead.

The optional `source` object accepts a relative `root`. When present, all
`.gk` files under that directory are built, paths in the generated module start
there, and project-local import specifiers become relative to it. The optional
`alias` object maps short keys to arrays of relative directories; `$root` means
`source.root` when configured and the manifest directory otherwise. Both
fields survive `gpm` rewrites. Absolute paths and `..` escapes are rejected
with a manifest diagnostic.

Dependencies are recorded with the version `gpm` resolved:
`gpm add example.com/lib@latest` asks for the newest release on the
command line, and `gecko.json` stores the concrete version that was
installed — a manifest never contains a floating `latest`, so a build
tomorrow resolves the same code as a build today. The same holds for a
hand-written example manifest: write the resolved version.

A registry package may itself require other modules. `gpm add`,
`gpm install` and `gpm update` close the lockfile over those
requirements recursively: transitive packages are recorded in
`gecko-lock.json` only, marked `"indirect": true`, each with its own
checksum, while `gecko.json` keeps only the dependencies the operator
declared. Selection is minimal version selection — a locked version
at or above every requirement stands, a higher requirement upgrades
the entry. `gpm remove` prunes indirect entries nothing requires any
more. Before compiling, `gecko build` recomputes every locked
checksum with the same algorithm `gpm` recorded it with (module
dirhash for registry packages, framed tree hash for source packages)
and refuses a tampered cache copy or lockfile sum.

Invalid values fail with a manifest diagnostic naming the file and listing the
valid choices. `gecko fmt` is mode-independent and never expands shorthand
literals, so formatted files remain byte-for-byte idempotent.

## More diagnostics

```text
main.gk:5:4: super requires a class with extends
main.gk:8:4: super(...) is only valid in a constructor: use super.method() in a method
main.gk:12:2: expected '(' or ':' after name
main.gk:14:1: export list cannot be empty
main.gk:7:8: cannot export interface field "name" directly: use 'export { User }'
main.gk:4:14: typed mode requires explicit types: use 'name: Type'
main.gk:6:10: duplicate export "f": "f" is already exported in this file
main.gk:3:13: cannot export "naoExiste": no declaration named "naoExiste" in this package
main.gk:4:8: const cannot be a for loop variable: the loop variable is reassigned by the loop
main.gk:4:8: for loop variable must be a name: use 'for (i in xs)' with a variable name, not a literal or expression
main.gk:5:9: while condition must be boolean: "count" is int, use a comparison, as in while (count > 0)
main.gk:4:11: range(...) takes 1 to 3 arguments: use range(stop), range(start, stop) or range(start, stop, step)
main.gk:4:2: typed mode requires explicit types: use '): Type'
```

## Native frontend

`gecko fmt` parses `.gk` files with the Gecko frontend and prints them back
with Gecko syntax intact:

```sh
gecko fmt main.gk
gecko fmt -w .
```

The parser produces a Gecko AST and Gecko diagnostics for the frontend
(formatting, validation). Builds do not go through a transpilation step: the
bundled compiler parses `.gk` sources directly, with no intermediate
source in another language and no transpilation fallback.

## Parsing Gecko with the bundled parser package

> Internal API note: the package paths below (`go/parser`, `go/ast`) are
> inherited names that have not been renamed yet; they are not Gecko
> source syntax.

The bundled `go/parser` package understands Gecko syntax. It activates
automatically when the filename passed to `ParseFile`/`ParseExprFrom`
ends in `.gk`, or explicitly with the `parser.Gecko` mode bit for other
names. Without either, only Go syntax is accepted and the AST is
unchanged from a Go-only parse, so tools that parse Go sources are not
affected. Tools that already pass the real filename parse `.gk` inputs
with no code change.

The result uses ordinary `go/ast` nodes: ES imports become import specs
(named imports bind a generated package alias and uses become selector
expressions), interface shapes and classes become struct types (a class
also yields a `New<Name>` constructor and methods with a `this`
receiver), an enum becomes a struct type with a private variant index,
a holder variable with one field per variant and the
`String`/`MarshalText`/`UnmarshalText` methods (a user method with a
generated name replaces the generated one, and `Color.Red` on an enum
declared in the file is rewritten to the holder field), template
strings become string concatenation with `fmt`
calls, shorthand literals become composite literals, arrow functions
become function literals, `throw` becomes `panic`, and `export`
declarations are consumed without a node. Names keep their source
spelling. A few constructs have no exact `go/ast` equivalent and are
approximated: `x?.name`, `x?.[i]` and `x?.()` become `x.name`, `x[i]` and `x()`, `x!` becomes `*x`, `T?`
becomes `*T`, `??` and ternary become function-literal calls so the
fallback stays lazy, and `try`/`catch`/`finally` becomes a
function-literal call with deferred `recover`/`finally`, so
`return`/`break`/`continue` inside `try` do not propagate in the AST.
`print`/`println`/`input`/`quote` stay plain calls to those names.
The export prefix, `default { ... }`, `while`, `in`/`of` iteration
(including the `for (key, value of xs)` pair form) and `range(...)`
parse to the same nodes as the forms they abbreviate
(a range clause with the unused half bound to `_`, a condition-only
`ForStmt`, a plain `range` call), and a bare for-loop name that is
not declared in the file becomes a `DEFINE` in the AST, while one
that already exists stays an assignment to it.
