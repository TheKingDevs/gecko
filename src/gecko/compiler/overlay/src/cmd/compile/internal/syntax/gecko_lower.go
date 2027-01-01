// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of the source code is governed by a BSD-style license
// that can be found in the LICENSE file.

/**
 * This file is injected into cmd/compile/internal/syntax by the direct
 * Gecko-to-binary fork. It lowers Gecko's native print/println calls to
 * calls into the backing fmt package, directly on the compiler AST. No Go
 * source text is generated for the user program.
 */

package syntax

import (
	"internal/geckoalias"
	pathpkg "path"
	"os"
	"strconv"
	"strings"
)

/**
 * print and println format text; they never build an error. The role a
 * call plays is decided by where its value goes, so users never need the
 * fmt package's Print/Sprint/Fprint family:
 *
 *   - statement position: write to stdout, or to a writer first argument
 *     (the Print/Fprint role), returning (int, error);
 *   - string context (typed assignment, string result, concatenation,
 *     untyped var): format without writing (the Sprint role).
 *
 * Where the string context cannot be read from the syntax (an argument
 * whose parameter type is unknown, a composite literal element, ...),
 * the destination can be named explicitly as the first argument:
 * print(string, ...) formats to a string. println adds the trailing
 * newline in both roles, exactly like Sprintln/Fprintln.
 *
 * An error is a value, not a printing destination, so it has its own
 * constructor: error(message, causes...) builds an error whose message
 * is the formatted text. A cause argument is appended to the message
 * when not already present and kept in the chain for errors.Is/As, like
 * %w; a nil cause is dropped. The constructor is a value in every
 * position (return, assignment, argument, composite element), so it
 * needs no destination inference from the syntax. A single argument
 * that is not visibly a string keeps the conversion meaning, so
 * error(err), error(null) and error(SomeError(...)) in migrated
 * standard library sources are untouched and pull in no helpers.
 *
 * throw raises a value: throw err raises err itself, throw `message`
 * (or any string) raises an error built from the message, and any other
 * value is raised as-is for catch to receive. An error interpolated
 * into the thrown template, as in throw `load failed: ${err}`, is kept
 * as the cause, exactly like an explicit cause argument to error(...):
 * the interpolation is evaluated once and the error value itself, not
 * just its text, joins the chain. Interpolating err.Error() instead
 * contributes text only. The same cause rule applies to the message
 * template of error(`load failed: ${err}`).
 *
 * The removed print error idioms (throw print(...), print(error, ...)
 * and print in a known error context) are rejected with a diagnostic
 * teaching the forms above; they are still lowered to the error
 * constructor so the rejection is the only error reported.
 *
 * The migrated runtime sources under src/runtime spell panic as throw
 * (throw ("asan")); that implementation tree cannot import the runtime
 * helpers, so there throw keeps lowering to plain panic. See
 * geckoLowerPrints.
 */
type geckoPrintRole int

const (
	geckoPrintOutput geckoPrintRole = iota
	geckoPrintString
	/**
	 * geckoPrintErrorContext is a rejected print in an error context,
	 * lowered to the error constructor only to avoid cascading type
	 * errors after the diagnostic.
	 */
	geckoPrintErrorContext
)

/**
 * geckoPrintFamilyName reports whether name is a print/input-family
 * builtin whose calls the visitor collects and the lowering pass
 * rewrites. The argument-position case in geckoPrintRoleOf adds
 * string/error (a superset) and the throw case keeps print/println
 * alone, so neither reuses this.
 */
func geckoPrintFamilyName(name string) bool {
	switch name {
	case "print", "println", "quote", "input", "readLine", "inputInt", "parseInt":
		return true
	}
	return false
}

/**
 * geckoStringishBuiltinName reports whether a builtin call is
 * treated as a string value: the static-type and expr-type checks
 * type it string and geckoStringish accepts it. readLine/parseInt
 * return pairs and inputInt an int, so they stay out.
 */
func geckoStringishBuiltinName(name string) bool {
	switch name {
	case "print", "println", "quote", "input":
		return true
	}
	return false
}

type geckoPrintCall struct {
	call    *CallExpr
	parents []Node
	role    geckoPrintRole
	reject  string
}

type geckoDeclType struct {
	name  string
	typ   string
	pos   Pos
	scope Node // enclosing FuncDecl/FuncLit, nil for package level
}

type geckoPrintVisitor struct {
	calls        []geckoPrintCall
	errorCalls   []geckoPrintCall
	throwCalls   []geckoPrintCall
	sprintfCalls []geckoPrintCall
	stack        []Node
	decls        []geckoDeclType
	funcParams   map[string][]string
	fieldTypes   map[string]string
	funcResults  map[string][]string
	p            *parser
}

func (v *geckoPrintVisitor) scope() Node {
	for i := len(v.stack) - 1; i >= 0; i-- {
		switch v.stack[i].(type) {
		case *FuncDecl, *FuncLit:
			return v.stack[i]
		}
	}
	return nil
}

func (v *geckoPrintVisitor) declare(name, typ string, pos Pos, scope Node) {
	if name == "" || name == "_" {
		return
	}
	v.decls = append(v.decls, geckoDeclType{name: name, typ: typ, pos: pos, scope: scope})
}

func (v *geckoPrintVisitor) declareFields(fields []*Field, scope Node) {
	for _, field := range fields {
		if field == nil || field.Name == nil {
			continue
		}
		v.declare(field.Name.Value, geckoTypeString(field.Type), field.Name.Pos(), scope)
	}
}

func geckoFieldTypes(fields []*Field) []string {
	types := make([]string, 0, len(fields))
	for _, field := range fields {
		if field == nil {
			continue
		}
		types = append(types, geckoTypeString(field.Type))
	}
	return types
}

func (v *geckoPrintVisitor) Visit(n Node) Visitor {
	if n == nil {
		v.stack = v.stack[:len(v.stack)-1]
		return nil
	}
	switch node := n.(type) {
	case *CallExpr:
		if sel, ok := node.Fun.(*SelectorExpr); ok {
			/**
			 * A template format spec lowers to _geckoFmt.Sprintf; the
			 * verb-versus-type check runs after the walk, when every
			 * declaration in the file is known.
			 */
			if base, ok := sel.X.(*Name); ok && base.Value == "_geckoFmt" &&
				sel.Sel.Value == "Sprintf" {
				parents := make([]Node, len(v.stack))
				copy(parents, v.stack)
				v.sprintfCalls = append(v.sprintfCalls, geckoPrintCall{call: node, parents: parents})
			}
		}
		if id, ok := node.Fun.(*Name); ok {
			parents := make([]Node, len(v.stack))
			copy(parents, v.stack)
			if geckoPrintFamilyName(id.Value) {
				v.calls = append(v.calls, geckoPrintCall{call: node, parents: parents})
			} else if id.Value == "error" {
				v.errorCalls = append(v.errorCalls, geckoPrintCall{call: node, parents: parents})
			} else if id.Value == "_geckoThrow" {
				// Placeholder produced by geckoThrowStmt for a throw
				// statement; lowered to panic below.
				v.throwCalls = append(v.throwCalls, geckoPrintCall{call: node, parents: parents})
			}
		}
	case *ImportDecl:
		if node.LocalPkgName != nil {
			v.declare(node.LocalPkgName.Value, "package", node.LocalPkgName.Pos(), nil)
		}
	case *TypeDecl:
		if node.Name != nil {
			v.declare(node.Name.Value, "type", node.Name.Pos(), v.scope())
		}
	case *FuncDecl:
		if node.Name != nil && node.Recv == nil {
			v.declare(node.Name.Value, "func", node.Name.Pos(), nil)
		}
		if node.Type != nil {
			v.declareFields(node.Type.ParamList, node)
			v.declareFields(node.Type.ResultList, node)
			if node.Recv != nil {
				v.declareFields([]*Field{node.Recv}, node)
			}
			if node.Name != nil {
				if v.funcParams == nil {
					v.funcParams = make(map[string][]string)
				}
				if _, dup := v.funcParams[node.Name.Value]; dup {
					// Same name in two packages' shapes or a method and a
					// function: the parameter types are not decidable.
					v.funcParams[node.Name.Value] = nil
				} else {
					v.funcParams[node.Name.Value] = geckoFieldTypes(node.Type.ParamList)
				}
				if v.funcResults == nil {
					v.funcResults = make(map[string][]string)
				}
				if _, dup := v.funcResults[node.Name.Value]; dup {
					v.funcResults[node.Name.Value] = nil
				} else {
					v.funcResults[node.Name.Value] = geckoFieldTypes(node.Type.ResultList)
				}
			}
		}
	case *FuncLit:
		if node.Type != nil {
			v.declareFields(node.Type.ParamList, node)
			v.declareFields(node.Type.ResultList, node)
		}
	case *VarDecl:
		typ := geckoTypeString(node.Type)
		if typ == "" && len(node.NameList) == 1 && node.Values != nil {
			typ = geckoLiteralType(node.Values)
		}
		for _, name := range node.NameList {
			if name != nil {
				v.declare(name.Value, typ, name.Pos(), v.scope())
			}
		}
	case *ConstDecl:
		typ := geckoTypeString(node.Type)
		if typ == "" && len(node.NameList) == 1 && node.Values != nil {
			typ = geckoLiteralType(node.Values)
		}
		for _, name := range node.NameList {
			if name != nil {
				v.declare(name.Value, typ, name.Pos(), v.scope())
			}
		}
	case *StructType:
		for _, field := range node.FieldList {
			if field == nil || field.Name == nil {
				continue
			}
			typ := geckoTypeString(field.Type)
			if v.fieldTypes == nil {
				v.fieldTypes = make(map[string]string)
			}
			if prev, dup := v.fieldTypes[field.Name.Value]; dup && prev != typ {
				v.fieldTypes[field.Name.Value] = ""
			} else {
				v.fieldTypes[field.Name.Value] = typ
			}
		}
	case *InterfaceType:
		for _, field := range node.MethodList {
			if field == nil || field.Name == nil {
				continue
			}
			typ := geckoTypeString(field.Type)
			if v.fieldTypes == nil {
				v.fieldTypes = make(map[string]string)
			}
			if prev, dup := v.fieldTypes[field.Name.Value]; dup && prev != typ {
				v.fieldTypes[field.Name.Value] = ""
			} else {
				v.fieldTypes[field.Name.Value] = typ
			}
		}
	}
	v.stack = append(v.stack, n)
	return v
}

/**
 * lookupType returns the declared type of name visible at the call, or ""
 * when it cannot be read from this file's declarations. The second result
 * reports whether a visible declaration exists in this file at all, even
 * when its type is unreadable: a same-file declaration shadows the package
 * graph, whose inferred type must not override it. A package-level
 * declaration is visible wherever it sits in the file, before or after the
 * function or class that uses it; a local one only after its declaration.
 */
func (v *geckoPrintVisitor) lookupType(name string, parents []Node, pos Pos) (string, bool) {
	// Every enclosing function is a visible scope: a closure body can
	// assign to the outer function's named results and locals.
	scopes := make(map[Node]bool)
	for _, parent := range parents {
		switch parent.(type) {
		case *FuncDecl, *FuncLit:
			scopes[parent] = true
		}
	}
	best := ""
	found := false
	bestLocal := false
	bestLine, bestCol := -1, -1
	for _, decl := range v.decls {
		if decl.name != name {
			continue
		}
		if decl.scope != nil && !scopes[decl.scope] {
			continue
		}
		line, col := int(decl.pos.Line()), int(decl.pos.Col())
		if decl.scope != nil &&
			(line > int(pos.Line()) || (line == int(pos.Line()) && col > int(pos.Col()))) {
			continue
		}
		/**
		 * A declaration in the enclosing function shadows the package
		 * one wherever the package declaration sits, and a nearer
		 * local declaration shadows an earlier one.
		 */
		local := decl.scope != nil
		if found && bestLocal && !local {
			continue
		}
		if found && local == bestLocal &&
			(line < bestLine || (line == bestLine && col < bestCol)) {
			continue
		}
		best, found, bestLocal, bestLine, bestCol = decl.typ, true, local, line, col
	}
	return best, found
}

func (v *geckoPrintVisitor) declared(name string, parents []Node, pos Pos) bool {
	for _, decl := range v.decls {
		if decl.name == name && decl.pos.Line() <= pos.Line() {
			return true
		}
	}
	return false
}

/**
 * shadowed reports whether name is declared in this file in a scope
 * visible at the call: a package-level declaration shadows the native
 * error constructor wherever it appears in the file, a local one only
 * inside its function and after its declaration. A declaration in
 * another file of the package cannot be seen from here, so defining a
 * package-level error elsewhere still collides with the constructor,
 * exactly like defining print.
 */
func (v *geckoPrintVisitor) shadowed(name string, parents []Node, pos Pos) bool {
	scopes := make(map[Node]bool)
	for _, parent := range parents {
		switch parent.(type) {
		case *FuncDecl, *FuncLit:
			scopes[parent] = true
		}
	}
	for _, decl := range v.decls {
		if decl.name != name {
			continue
		}
		if decl.scope == nil {
			return true
		}
		if !scopes[decl.scope] {
			continue
		}
		if decl.pos.Line() < pos.Line() ||
			(decl.pos.Line() == pos.Line() && decl.pos.Col() < pos.Col()) {
			return true
		}
	}
	return false
}

/**
 * geckoLiteralType returns the type of a literal initializer, or "" when
 * the initializer is not a literal. It lets `var n = 42` participate in
 * the same static checks as `var n: int = 42`.
 */
func geckoLiteralType(x Expr) string {
	switch x := x.(type) {
	case *BasicLit:
		switch x.Kind {
		case StringLit:
			return "string"
		case IntLit:
			return "int"
		case FloatLit:
			return "float64"
		case RuneLit:
			return "rune"
		case ImagLit:
			return "complex128"
		}
	case *Name:
		switch x.Value {
		case "true", "false":
			return "bool"
		case "nil":
			return "null"
		}
	case *CallExpr:
		// A template lowers to a Sprint/Sprintf concatenation.
		if sel, ok := x.Fun.(*SelectorExpr); ok {
			if base, ok := sel.X.(*Name); ok && base.Value == "_geckoFmt" {
				return "string"
			}
		}
		if id, ok := x.Fun.(*Name); ok && (id.Value == "quote" || id.Value == "input") {
			return "string"
		}
		if id, ok := x.Fun.(*Name); ok && id.Value == "inputInt" {
			return "int"
		}
		if id, ok := x.Fun.(*Name); ok && id.Value == "error" {
			// var errBase = error("base") declares an error, so a
			// later error("wrap", errBase) reads it as a cause.
			return "error"
		}
	case *ParenExpr:
		return geckoLiteralType(x.X)
	case *Operation:
		if x.Op == Add && x.Y != nil &&
			(geckoLiteralType(x.X) == "string" || geckoLiteralType(x.Y) == "string") {
			return "string"
		}
	}
	return ""
}

/**
 * geckoStaticType returns the type spelling of an expression when it can
 * be read from this file alone: literals, declared names, field types and
 * the native constructors. Anything else is "", and callers must accept
 * it rather than guess.
 */
func (v *geckoPrintVisitor) geckoStaticType(x Expr, parents []Node, pos Pos) string {
	switch x := x.(type) {
	case *BasicLit, *Name:
		if name, ok := x.(*Name); ok {
			if typ, found := v.lookupType(name.Value, parents, pos); found {
				/**
				 * A same-file declaration decides, even when its
				 * type is unreadable: the graph's inference for
				 * the same global must not override it.
				 */
				if typ != "" {
					return typ
				}
				return geckoLiteralType(x)
			}
			if v.p != nil && v.p.geckoGraph != nil {
				if typ := v.p.geckoGraphGlobalType(name.Value); typ != "" {
					return typ
				}
			}
		}
		return geckoLiteralType(x)
	case *ParenExpr:
		return v.geckoStaticType(x.X, parents, pos)
	case *SelectorExpr:
		return v.fieldTypes[x.Sel.Value]
	case *IndexExpr:
		typ := v.geckoStaticType(x.X, parents, pos)
		if strings.HasPrefix(typ, "[]") {
			return typ[2:]
		}
		if strings.HasPrefix(typ, "map[") {
			if close := strings.Index(typ, "]"); close >= 0 {
				return typ[close+1:]
			}
		}
		return ""
	case *CallExpr:
		if id, ok := x.Fun.(*Name); ok {
			if strings.HasPrefix(id.Value, "New") && len(id.Value) > 3 &&
				id.Value[3] >= 'A' && id.Value[3] <= 'Z' {
				return "*" + geckoLowerFirst(id.Value[3:])
			}
			if results := v.funcResults[id.Value]; len(results) == 1 {
				return results[0]
			}
			if v.p != nil && v.p.geckoGraph != nil {
				if typ := v.p.geckoGraphResult(id.Value); typ != "" {
					return typ
				}
			}
			if geckoStringishBuiltinName(id.Value) {
				return "string"
			}
			switch id.Value {
			case "_geckoPrintArg", "_geckoEvalArg":
				if len(x.ArgList) == 1 {
					return v.geckoStaticType(x.ArgList[0], parents, pos)
				}
			case "inputInt":
				return "int"
			case "error":
				return "error"
			case "len", "cap":
				return "int"
			case "string", "int", "int8", "int16", "int32", "int64",
				"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
				"byte", "rune", "float32", "float64", "bool",
				"complex64", "complex128":
				return id.Value
			}
		}
		if sel, ok := x.Fun.(*SelectorExpr); ok {
			if base, ok := sel.X.(*Name); ok && base.Value == "_geckoFmt" {
				return "string"
			}
			if results := v.funcResults[sel.Sel.Value]; len(results) == 1 {
				return results[0]
			}
			if v.p != nil && v.p.geckoGraph != nil {
				if typ := v.p.geckoGraphResult(sel.Sel.Value); typ != "" {
					return typ
				}
			}
		}
		return ""
	case *CompositeLit:
		return geckoTypeString(x.Type)
	case *AssertExpr:
		return geckoTypeString(x.Type)
	case *Operation:
		switch x.Op {
		case Eql, Neq, Lss, Leq, Gtr, Geq, AndAnd, OrOr:
			return "bool"
		case Not:
			return "bool"
		case Add, Sub, Mul, Div, Rem, And:
			if x.Y == nil {
				if x.Op == Mul {
					typ := v.geckoStaticType(x.X, parents, pos)
					return strings.TrimPrefix(typ, "*")
				}
				if x.Op == And {
					if typ := v.geckoStaticType(x.X, parents, pos); typ != "" {
						return "*" + typ
					}
				}
				return v.geckoStaticType(x.X, parents, pos)
			}
			left := v.geckoStaticType(x.X, parents, pos)
			right := v.geckoStaticType(x.Y, parents, pos)
			if x.Op == Add && (left == "string" || right == "string") {
				return "string"
			}
			if left == "float64" || right == "float64" ||
				left == "float32" || right == "float32" {
				return "float64"
			}
			if left != "" {
				return left
			}
			return right
		}
	}
	return ""
}

/**
 * geckoPrimitiveCategory classifies a type spelling for format checks.
 * Named types are "named": their underlying type and String/Format
 * methods are not visible here, so they are never rejected.
 */
func geckoPrimitiveCategory(typ string) string {
	switch typ {
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"byte", "rune":
		return "int"
	case "float32", "float64":
		return "float"
	case "complex64", "complex128":
		return "complex"
	case "string", "bool", "error", "null":
		return typ
	case "[]byte":
		return "bytes"
	case "any":
		return "any"
	}
	if strings.HasPrefix(typ, "*") {
		return "pointer"
	}
	if strings.HasPrefix(typ, "[]") || strings.HasPrefix(typ, "map[") ||
		strings.HasPrefix(typ, "chan") || strings.HasPrefix(typ, "func(") {
		return "reference"
	}
	return "named"
}

/**
 * geckoVerbAccepts reports whether a format verb can format a value of
 * the given static type. Only primitive mismatches are rejected; a named
 * type may implement Stringer/Formatter or have a suitable underlying
 * type, and any may hold anything.
 */
func geckoVerbAccepts(verb byte, typ string) bool {
	switch geckoPrimitiveCategory(typ) {
	case "any", "named":
		return true
	}
	category := geckoPrimitiveCategory(typ)
	switch verb {
	case 'v', 'T':
		return true
	case 'd', 'b', 'o', 'O', 'c', 'U':
		return category == "int"
	case 'x', 'X':
		return category == "int" || category == "string" ||
			category == "bytes" || category == "float"
	case 'e', 'E', 'f', 'F', 'g', 'G':
		return category == "float" || category == "complex"
	case 's':
		return category == "string" || category == "bytes" ||
			category == "error" || category == "null"
	case 'q':
		return category == "string" || category == "bytes" ||
			category == "int" || category == "error" || category == "null"
	case 't':
		return category == "bool"
	case 'p':
		return category == "pointer" || category == "reference" ||
			category == "null"
	}
	return true
}

func geckoEnsureFmt(f *File) {
	for _, decl := range f.DeclList {
		if imp, ok := decl.(*ImportDecl); ok && imp.LocalPkgName != nil && imp.LocalPkgName.Value == "_geckoFmt" {
			return
		}
	}
	name := NewName(f.PkgName.Pos(), "_geckoFmt")
	imp := new(ImportDecl)
	imp.pos = name.Pos()
	imp.LocalPkgName = name
	imp.Path = &BasicLit{Value: `"fmt"`, Kind: StringLit, expr: expr{node: node{pos: name.Pos()}}}
	f.DeclList = append([]Decl{imp}, f.DeclList...)
}

func geckoTitle(name string) string {
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

/**
 * geckoCheckComplexity bounds the shapes that make parsing and
 * type checking quadratic or stack-bound: bracket nesting and
 * one operator/selector chain. Flat lists and long statements
 * stay unbounded: generated tables are legitimate code and
 * parse in linear time.
 * It mirrors the frontend limits for sources that reach the
 * compiler directly, scanning once and skipping strings,
 * comments and template text (interpolations are code and are
 * scanned). A file past a limit gets one clear diagnostic
 * instead of hanging the compiler.
 */
func (p *parser) geckoCheckComplexity(src []byte) {
	depth := 0
	chain := 0
	line, col := uint(1), uint(1)
	reported := false
	report := func(msg string) {
		if !reported {
			reported = true
			p.errorAt(p.posAt(line, col), msg)
		}
	}
	// Template literal state: inside backticks, ${ re-enters code
	// and its closing brace returns to template text.
	var templateDepths []int
	inTemplate := false
	i := 0
	advance := func(n int) {
		for ; n > 0 && i < len(src); n-- {
			if src[i] == '\n' {
				line++
				col = 1
			} else {
				col++
			}
			i++
		}
	}
	for i < len(src) && !reported {
		c := src[i]
		if inTemplate {
			switch {
			case c == '\\':
				advance(2)
			case c == '`':
				inTemplate = false
				advance(1)
			case c == '$' && i+1 < len(src) && src[i+1] == '{':
				templateDepths = append(templateDepths, depth)
				inTemplate = false
				depth++
				advance(2)
			default:
				advance(1)
			}
			continue
		}
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				advance(1)
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			advance(2)
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				advance(1)
			}
			advance(2)
		case c == '"' || c == '\'':
			quote := c
			advance(1)
			for i < len(src) && src[i] != quote && src[i] != '\n' {
				if src[i] == '\\' {
					advance(1)
				}
				advance(1)
			}
			advance(1)
		case c == '`':
			inTemplate = true
			advance(1)
		case c == '\n':
			advance(1)
		case c == ' ' || c == '\t' || c == '\r':
			advance(1)
		default:
			switch c {
			case '(', '[', '{':
				depth++
				if depth > 200 {
					report("expression is nested too deeply: split it into named values (nesting is limited to 200 levels)")
				}
				advance(1)
			case ')', ']', '}':
				if c == '}' && len(templateDepths) > 0 && depth == templateDepths[len(templateDepths)-1]+1 {
					templateDepths = templateDepths[:len(templateDepths)-1]
					inTemplate = true
				}
				if depth > 0 {
					depth--
				}
				advance(1)
			case ',':
				chain = 0
				advance(1)
			case ';':
				chain = 0
				advance(1)
			case '+', '-', '*', '/', '%', '<', '>', '&', '|', '^', '.', '?':
				// Assignment and comparison spellings that end a
				// chain rather than extend it.
				if i+1 < len(src) && src[i+1] == '=' && c != '<' && c != '>' {
					chain = 0
					advance(2)
					continue
				}
				chain++
				if chain > 256 {
					report("expression chain is too long: split it into named steps (one chain is limited to 256 operators)")
				}
				advance(1)
				// Two-character operators count once.
				if i < len(src) && (src[i] == '=' || src[i] == '&' || src[i] == '|' || src[i] == '<' || src[i] == '>') {
					advance(1)
				}
			case '=', ':':
				chain = 0
				advance(1)
			default:
				// One identifier, number or other token.
				for i < len(src) {
					d := src[i]
					if d == '_' || d >= 'a' && d <= 'z' || d >= 'A' && d <= 'Z' || d >= '0' && d <= '9' {
						advance(1)
					} else {
						break
					}
				}
				if i < len(src) && src[i] == c {
					advance(1)
				}
			}
		}
	}
}

// geckoImportDecls parses one Gecko ES-style import statement. A combined
// import emits both a default binding and an alias import for named bindings.
func (p *parser) geckoImportDecls(list []Decl) []Decl {
	if !strings.HasSuffix(p.file.Filename(), ".gk") {
		return p.appendGroup(list, p.importDecl)
	}
	if p.tok == _Lparen {
		p.syntaxError("grouped imports are not supported: use import name from \"module\"")
		p.advance(_Semi, _Rparen)
		p.want(_Rparen)
		return list
	}

	pos := p.pos()
	alias := "_geckoImport" + strconv.Itoa(int(pos.Line())) + "_" + strconv.Itoa(int(pos.Col()))
	var def *Name
	names := false

	switch p.tok {
	case _Lbrace:
		p.next()
		names = true
	case _Name:
		def = p.name()
		if p.got(_Comma) {
			if !p.got(_Lbrace) {
				p.syntaxError("expected { after import name")
				p.advance(_Semi)
				return list
			}
			names = true
		}
	default:
		p.syntaxError("invalid import syntax: use import name from \"module\"")
		p.advance(_Semi)
		return list
	}

	if names {
		for p.tok != _EOF && p.tok != _Rbrace {
			if p.got(_Semi) || p.got(_Comma) {
				continue
			}
			if p.tok != _Name {
				p.syntaxError("import name requires an identifier")
				p.advance(_Semi, _Rbrace)
				continue
			}
			name := p.name()
			local := name.Value
			if p.tok == _Name && p.lit == "as" {
				// import { Animal as Bicho }: the local binding is
				// Bicho, the exported name stays Animal.
				p.next()
				if p.tok != _Name {
					p.syntaxError("import alias requires an identifier after 'as': use import { name as local }")
					p.advance(_Semi, _Rbrace)
					continue
				}
				local = p.name().Value
				if p.geckoNamedImportOrig == nil {
					p.geckoNamedImportOrig = make(map[string]string)
				}
				p.geckoNamedImportOrig[local] = name.Value
			}
			if p.geckoNamedImports == nil {
				p.geckoNamedImports = make(map[string]string)
			}
			p.geckoNamedImports[local] = alias + "." + geckoTitle(name.Value)
			if p.tok != _Rbrace && !p.got(_Comma) {
				p.syntaxError("expected , in import name list")
				p.advance(_Semi, _Rbrace)
			}
		}
		p.want(_Rbrace)
	}

	if p.tok == _Name && p.lit == "from" {
		p.next()
	}
	path := p.oliteral()
	if path != nil && path.Kind == StringLit && !path.Bad {
		path.Value = geckoalias.Resolve(p.file.Filename(), path.Value)
	}
	if path == nil {
		p.syntaxError("import requires 'from \"module\"'")
		p.advance(_Semi)
		return list
	}
	if !path.Bad && path.Kind != StringLit {
		p.syntaxErrorAt(path.Pos(), "import path must be a string")
		path.Bad = true
	}

	if def != nil {
		d := new(ImportDecl)
		d.pos = pos
		d.LocalPkgName = def
		d.Path = path
		list = append(list, d)
	}
	if names {
		d := new(ImportDecl)
		d.pos = pos
		d.LocalPkgName = NewName(pos, alias)
		d.Path = path
		list = append(list, d)
	}
	/**
	 * Record what each binding means, so a parent class, a package
	 * call result or a type from another package can be followed
	 * through that package's graph later in the parse.
	 */
	if path != nil && !path.Bad {
		if canonical, err := strconv.Unquote(path.Value); err == nil {
			if p.geckoImportPaths == nil {
				p.geckoImportPaths = make(map[string]string)
			}
			if def != nil {
				p.geckoImportPaths[def.Value] = canonical
			}
			if names {
				p.geckoImportPaths[alias] = canonical
				if p.geckoNamedImportPaths == nil {
					p.geckoNamedImportPaths = make(map[string]string)
				}
				for name, backing := range p.geckoNamedImports {
					if strings.HasPrefix(backing, alias+".") {
						p.geckoNamedImportPaths[name] = canonical
					}
				}
			}
		}
	}
	return list
}

/**
 * geckoEmbeddedType finishes an embedded type whose first name was already
 * consumed while looking for the ':' of a named field. A bare name that
 * came from a named import still resolves to the imported type, exactly
 * as it would in type position.
 */
func (p *parser) geckoEmbeddedType(name *Name) Expr {
	if backing, ok := p.geckoNamedImports[name.Value]; ok && p.tok != _Dot {
		parts := strings.Split(backing, ".")
		if len(parts) == 2 {
			x := Expr(&SelectorExpr{
				X:   NewName(name.Pos(), parts[0]),
				Sel: NewName(name.Pos(), parts[1]),
			})
			if p.tok == _Lbrack {
				x = p.typeInstance(x)
			}
			return x
		}
	}
	return p.qualifiedName(name)
}

/**
 * geckoInterfaceDecl parses a Gecko interface declaration. Gecko
 * interfaces describe named field shapes, so the compiler AST receives
 * a struct type. A member is either a named field, written
 * "name: Type" with an optional tag, or an embedded type, written as
 * the bare type name in the position the embedded field occupies:
 *
 *	interface NamedPoint {
 *		Point
 *		label: string
 *	}
 *
 * The embedded spelling is "T", "*T", "pkg.T", "*pkg.T" or an
 * instantiation of one of those ("Box[int]"), each with an optional
 * tag. It lowers to the anonymous field of the same type in the same
 * position, so field and method promotion, ambiguity errors and the
 * memory layout are exactly those of the embedded field; there is no
 * separate Gecko promotion rule to keep in sync.
 */
func (p *parser) geckoInterfaceDecl() *TypeDecl {
	d := new(TypeDecl)
	d.pos = p.pos()
	d.Name = p.name()
	if p.got(_Lbrack) {
		d.TParamList = p.paramList(nil, nil, _Rbrack, true, false)
	}
	styp := new(StructType)
	styp.pos = p.pos()
	if !p.got(_Lbrace) {
		p.syntaxError("expected { after interface name")
		p.advance(_Semi, _Rbrace)
	}
	for p.tok != _EOF && p.tok != _Rbrace {
		if p.tok == _Semi || p.tok == _Comma {
			p.next()
			continue
		}
		if p.tok == _Star {
			// Embedded pointer type: "*T", "*pkg.T" or "*Box[int]".
			pos := p.pos()
			p.next()
			if p.tok != _Name {
				p.syntaxError("expected embedded type name after * in interface shape: use '*Point' to embed a pointer")
				p.advance(_Semi, _Rbrace)
				continue
			}
			typ := newIndirect(pos, p.qualifiedName(nil))
			tag := p.oliteral()
			p.addField(styp, pos, nil, typ, tag)
		} else if p.tok == _Name {
			name := p.name()
			if p.got(_Colon) {
				typ := p.type_()
				tag := p.oliteral()
				p.addField(styp, name.Pos(), name, typ, tag)
			} else if p.tok == _Semi || p.tok == _Comma || p.tok == _Rbrace ||
				p.tok == _Dot || p.tok == _Lbrack || p.tok == _Literal {
				// Embedded type: "T", "pkg.T" or "Box[int]".
				typ := p.geckoEmbeddedType(name)
				tag := p.oliteral()
				p.addField(styp, name.Pos(), nil, typ, tag)
			} else {
				p.syntaxError("expected : after interface field name, or a bare type name to embed it: use 'name: Type' for a field or 'Point' to embed Point")
				p.advance(_Semi, _Rbrace)
				continue
			}
		} else {
			p.syntaxError("expected interface field name or embedded type: use 'name: Type' for a field or 'Point' to embed Point")
			p.advance(_Semi, _Rbrace)
			continue
		}
		if p.tok != _Rbrace && !p.got(_Semi) && !p.got(_Comma) {
			p.syntaxError("expected , or newline after interface field")
			p.advance(_Semi, _Rbrace)
		}
	}
	p.want(_Rbrace)
	d.Type = styp
	p.geckoNoteStructFields(d.Name.Value, styp)
	if len(d.TParamList) > 0 {
		var params []string
		for _, field := range d.TParamList {
			if field != nil && field.Name != nil {
				params = append(params, field.Name.Value)
			}
		}
		p.geckoShapeParams[d.Name.Value] = params
	}
	return d
}

// geckoUntypedParam marks parameters whose type was omitted in Gecko source.
// It is replaced during whole-file inference or falls back to any.
const geckoUntypedParam = "__geckoUntyped"

type geckoCommonFunc struct {
	decl     *FuncDecl
	name     string
	params   map[string]string
	order    []string
	result   string
	results  []string
	variadic bool
	explicit bool
}

type geckoCommonCtx struct {
	infos      []*geckoCommonFunc
	byName     map[string]*geckoCommonFunc
	funcs      map[string]string
	globals    map[string]string
	classes    *geckoClassTypes
	methods    map[string]string
	pkgFuncs   map[string]string // qualifier.Name -> imported function type
	pkgGlobals map[string]string // qualifier.Name -> imported global type
	enums      map[string]string // Color.Red -> enum type spelling, for variant inference
}

func geckoTypeString(x Expr) string {
	switch x := x.(type) {
	case nil:
		return ""
	case *Name:
		return x.Value
	case *SelectorExpr:
		base := geckoTypeString(x.X)
		if base == "" {
			return ""
		}
		return base + "." + x.Sel.Value
	case *Operation:
		if x.Op == Mul && x.Y == nil {
			elem := geckoTypeString(x.X)
			if elem != "" {
				return "*" + elem
			}
		}
	case *BasicLit:
		return x.Value
	case *ArrayType:
		elem := geckoTypeString(x.Elem)
		if elem == "" {
			return ""
		}
		if x.Len == nil {
			return "[]" + elem
		}
		return "[" + geckoTypeString(x.Len) + "]" + elem
	case *SliceType:
		if elem := geckoTypeString(x.Elem); elem != "" {
			return "[]" + elem
		}
	case *MapType:
		key, value := geckoTypeString(x.Key), geckoTypeString(x.Value)
		if key != "" && value != "" {
			return "map[" + key + "]" + value
		}
	case *ChanType:
		if elem := geckoTypeString(x.Elem); elem != "" {
			switch x.Dir {
			case SendOnly:
				return "chan<- " + elem
			case RecvOnly:
				return "<-chan " + elem
			default:
				return "chan " + elem
			}
		}
	case *FuncType:
		parts := make([]string, 0, len(x.ParamList))
		for _, field := range x.ParamList {
			if field == nil {
				continue
			}
			typ := geckoTypeString(field.Type)
			if typ == "" || typ == geckoUntypedParam {
				/**
				 * An unannotated callback parameter is any, so the
				 * function type itself is known: func run(cb) can
				 * infer cb from an arrow or named function passed
				 * to it instead of falling back to any.
				 */
				typ = "any"
			}
			parts = append(parts, typ)
		}
		out := "func(" + strings.Join(parts, ", ") + ")"
		if len(x.ResultList) == 1 && x.ResultList[0] != nil {
			if typ := geckoTypeString(x.ResultList[0].Type); typ != "" {
				return out + " " + typ
			}
		}
		if len(x.ResultList) > 1 {
			results := make([]string, 0, len(x.ResultList))
			for _, field := range x.ResultList {
				typ := geckoTypeString(field.Type)
				if typ == "" {
					typ = "any"
				}
				results = append(results, typ)
			}
			return out + " (" + strings.Join(results, ", ") + ")"
		}
		return out
	case *DotsType:
		if elem := geckoTypeString(x.Elem); elem != "" {
			return "..." + elem
		}
	case *ParenExpr:
		return geckoTypeString(x.X)
	}
	return ""
}

func geckoKnownType(typ string) bool {
	return typ != "" && typ != "any" && typ != "null" && typ != geckoUntypedParam && !strings.Contains(typ, geckoUntypedParam) && !strings.Contains(typ, geckoInferredElem)
}

func geckoFuncResult(typ string) string {
	if !strings.HasPrefix(typ, "func(") {
		return ""
	}
	end := geckoMatchClose(typ[4:], '(', ')')
	if end < 0 {
		return ""
	}
	rest := strings.TrimSpace(typ[4+end+1:])
	if rest == "" {
		return ""
	}
	if strings.HasPrefix(rest, "(") {
		return "any"
	}
	return rest
}

/**
 * geckoRefineFuncType merges two inferred function types for the
 * same parameter: an any parameter or a missing result yields to
 * the concrete part learned later, so apply(4, twice) refines
 * func(any) into func(int) int once twice is inferred, instead of
 * the first call site pinning the imprecise shape forever.
 */
func geckoRefineFuncType(current, next string) string {
	parse := func(typ string) ([]string, string, bool) {
		if !strings.HasPrefix(typ, "func(") {
			return nil, "", false
		}
		end := geckoMatchClose(typ[4:], '(', ')')
		if end < 0 {
			return nil, "", false
		}
		params := geckoSplitTypeList(typ[5 : 4+end])
		result := strings.TrimSpace(typ[4+end+1:])
		return params, result, true
	}
	curParams, curResult, ok := parse(current)
	if !ok {
		return ""
	}
	nextParams, nextResult, ok := parse(next)
	if !ok || len(curParams) != len(nextParams) {
		return ""
	}
	params := make([]string, len(curParams))
	for i := range curParams {
		switch {
		case curParams[i] == nextParams[i]:
			params[i] = curParams[i]
		case curParams[i] == "any":
			params[i] = nextParams[i]
		case nextParams[i] == "any":
			params[i] = curParams[i]
		default:
			return ""
		}
	}
	result := curResult
	switch {
	case curResult == nextResult:
	case curResult == "" || curResult == "any":
		result = nextResult
	case nextResult == "" || nextResult == "any":
	default:
		return ""
	}
	out := "func(" + strings.Join(params, ", ") + ")"
	if result != "" {
		out += " " + result
	}
	if out == current {
		return ""
	}
	return out
}

func geckoElemType(typ string) string {
	typ = strings.TrimSpace(typ)
	for _, prefix := range []string{"[]", "chan ", "chan<- ", "<-chan "} {
		if strings.HasPrefix(typ, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(typ, prefix))
		}
	}
	if strings.HasPrefix(typ, "[") {
		if end := strings.Index(typ, "]"); end >= 0 {
			return strings.TrimSpace(typ[end+1:])
		}
	}
	if strings.HasPrefix(typ, "map[") {
		if end := strings.Index(typ, "]"); end >= 0 {
			return strings.TrimSpace(typ[end+1:])
		}
	}
	if strings.HasPrefix(typ, "*") {
		return strings.TrimSpace(strings.TrimPrefix(typ, "*"))
	}
	return ""
}

func geckoBinaryType(x *Operation, env map[string]string, ctx *geckoCommonCtx) string {
	left := geckoExprType(x.X, env, ctx)
	right := ""
	if x.Y != nil {
		right = geckoExprType(x.Y, env, ctx)
	}
	if geckoKnownType(left) {
		return left
	}
	if geckoKnownType(right) {
		return right
	}
	return ""
}

func geckoExprType(x Expr, env map[string]string, ctx *geckoCommonCtx) string {
	switch x := x.(type) {
	case nil:
		return ""
	case *BasicLit:
		switch x.Kind {
		case StringLit:
			return "string"
		case IntLit:
			return "int"
		case FloatLit:
			return "float64"
		case RuneLit:
			return "rune"
		}
	case *Name:
		if typ, ok := env[x.Value]; ok {
			return typ
		}
		if ctx != nil {
			if typ, ok := ctx.funcs[x.Value]; ok {
				return typ
			}
		}
		switch x.Value {
		case "true", "false":
			return "bool"
		case "nil", "null":
			return "null"
		}
	case *SelectorExpr:
		if ctx != nil {
			if typ, ok := ctx.enums[geckoTypeString(x)]; ok {
				return typ
			}
			if name, ok := x.X.(*Name); ok {
				key := name.Value + "." + x.Sel.Value
				if typ, ok := ctx.pkgFuncs[key]; ok {
					return typ
				}
				if typ, ok := ctx.pkgGlobals[key]; ok {
					return typ
				}
			}
		}
		return ""
	case *CallExpr:
		if sel, ok := x.Fun.(*SelectorExpr); ok && ctx != nil {
			/**
			 * A package call reads its contract from the package
			 * graph: lib.make(...) infers exactly like a local call,
			 * so a common-mode result or parameter fed by it keeps
			 * the declared type instead of falling back to any.
			 */
			if name, ok := sel.X.(*Name); ok {
				if typ, ok := ctx.pkgFuncs[name.Value+"."+sel.Sel.Value]; ok {
					if result := geckoFuncResult(typ); geckoKnownType(result) {
						return result
					}
				}
				if typ, ok := ctx.pkgGlobals[name.Value+"."+sel.Sel.Value]; ok {
					if result := geckoFuncResult(typ); geckoKnownType(result) {
						return result
					}
				}
			}
			if typ, ok := ctx.methods[sel.Sel.Value]; ok && geckoKnownType(typ) {
				return typ
			}
		}
		if id, ok := x.Fun.(*Name); ok {
			switch id.Value {
			case "error":
				return "error"
			case "len", "cap":
				return "int"
			case "new":
				if len(x.ArgList) > 0 {
					if typ := geckoTypeString(x.ArgList[0]); typ != "" {
						return "*" + typ
					}
				}
			case "make":
				if len(x.ArgList) > 0 {
					return geckoTypeString(x.ArgList[0])
				}
			case "append":
				if len(x.ArgList) > 0 {
					if typ := geckoExprType(x.ArgList[0], env, ctx); geckoKnownType(typ) {
						return typ
					}
				}
			case "recover":
				return "any"
			}
			if ctx != nil && ctx.classes != nil {
				if typ, ok := ctx.classes.ctors[id.Value]; ok {
					return "*" + typ
				}
				if strings.HasPrefix(id.Value, "_geckoNew") {
					return "*" + geckoLowerFirst(strings.TrimPrefix(id.Value, "_geckoNew"))
				}
			}
			if typ, ok := env[id.Value]; ok {
				if result := geckoFuncResult(typ); result != "" {
					return result
				}
			}
			if ctx != nil {
				if callee, ok := ctx.byName[id.Value]; ok && geckoKnownType(callee.result) {
					return callee.result
				}
				if typ, ok := ctx.funcs[id.Value]; ok {
					if result := geckoFuncResult(typ); geckoKnownType(result) {
						return result
					}
				}
			}
		}
	case *Operation:
		switch x.Op {
		case And:
			if x.Y == nil {
				if typ := geckoExprType(x.X, env, ctx); geckoKnownType(typ) {
					return "*" + typ
				}
			}
			return geckoBinaryType(x, env, ctx)
		case Mul:
			if x.Y == nil {
				if typ := geckoExprType(x.X, env, ctx); geckoKnownType(typ) {
					return geckoElemType(typ)
				}
			}
			return geckoBinaryType(x, env, ctx)
		case Recv:
			if x.Y == nil {
				if typ := geckoExprType(x.X, env, ctx); geckoKnownType(typ) {
					return geckoElemType(typ)
				}
			}
		case Eql, Neq, Lss, Leq, Gtr, Geq, OrOr, AndAnd:
			return "bool"
		default:
			return geckoBinaryType(x, env, ctx)
		}
	case *IndexExpr:
		if typ := geckoExprType(x.X, env, ctx); geckoKnownType(typ) {
			return geckoElemType(typ)
		}
	case *SliceExpr:
		return geckoExprType(x.X, env, ctx)
	case *CompositeLit:
		return geckoTypeString(x.Type)
	case *FuncLit:
		return geckoTypeString(x.Type)
	case *ParenExpr:
		return geckoExprType(x.X, env, ctx)
	case *AssertExpr:
		return geckoTypeString(x.Type)
	}
	return ""
}

type geckoInferVisitor struct {
	ctx     *geckoCommonCtx
	info    *geckoCommonFunc
	env     map[string]string
	returns []string
}

func (v *geckoInferVisitor) setParam(name, typ string) bool {
	if v.info == nil || name == "" || !geckoKnownType(typ) {
		return false
	}
	current, ok := v.info.params[name]
	if !ok || geckoKnownType(current) || strings.Contains(current, geckoUntypedParam) {
		return false
	}
	v.info.params[name] = typ
	v.env[name] = typ
	return true
}

func geckoInferOperandParam(v *geckoInferVisitor, x Expr, other string) {
	id, ok := x.(*Name)
	if !ok {
		return
	}
	v.setParam(id.Value, other)
}

func (v *geckoInferVisitor) Visit(n Node) Visitor {
	if n == nil {
		return nil
	}
	if _, ok := n.(*FuncLit); ok {
		return nil
	}
	switch n := n.(type) {
	case *VarDecl:
		if len(n.NameList) == 1 && n.Type != nil {
			if typ := geckoTypeString(n.Type); geckoKnownType(typ) {
				v.env[n.NameList[0].Value] = typ
			}
		}
		if len(n.NameList) == 1 && n.Values != nil {
			if _, list := n.Values.(*ListExpr); !list {
				typ := geckoExprType(n.Values, v.env, v.ctx)
				if geckoKnownType(typ) {
					v.env[n.NameList[0].Value] = typ
				}
			}
		}
	case *ConstDecl:
		if len(n.NameList) == 1 && n.Values != nil {
			if _, list := n.Values.(*ListExpr); !list {
				typ := geckoExprType(n.Values, v.env, v.ctx)
				if geckoKnownType(typ) {
					v.env[n.NameList[0].Value] = typ
				}
			}
		}
	case *AssignStmt:
		if n.Op == Def {
			if id, ok := n.Lhs.(*Name); ok {
				if typ := geckoExprType(n.Rhs, v.env, v.ctx); geckoKnownType(typ) {
					v.env[id.Value] = typ
				}
			}
		} else if n.Op != 0 {
			// Compound assignment (n += 1) pins an untyped parameter to
			// the type of the right-hand side.
			geckoInferOperandParam(v, n.Lhs, geckoExprType(n.Rhs, v.env, v.ctx))
		}
	case *RangeClause:
		// for (part of parts): when the value variable has a
		// known type, an untyped ranged parameter is a slice of it.
		if id, ok := n.X.(*Name); ok {
			if list, ok := n.Lhs.(*ListExpr); ok && len(list.ElemList) == 2 {
				if value, ok := list.ElemList[1].(*Name); ok {
					if typ := v.env[value.Value]; geckoKnownType(typ) {
						v.setParam(id.Value, "[]"+typ)
					}
				}
			}
		}
	case *Operation:
		if n.Y != nil && n.Op != Lss && n.Op != Leq && n.Op != Gtr && n.Op != Geq && n.Op != Eql && n.Op != Neq && n.Op != OrOr && n.Op != AndAnd {
			left := geckoExprType(n.X, v.env, v.ctx)
			right := geckoExprType(n.Y, v.env, v.ctx)
			geckoInferOperandParam(v, n.X, right)
			geckoInferOperandParam(v, n.Y, left)
		}
	case *CallExpr:
		id, ok := n.Fun.(*Name)
		if !ok || v.ctx == nil {
			break
		}
		callee, ok := v.ctx.byName[id.Value]
		if !ok || callee == v.info || len(callee.order) == 0 {
			break
		}
		for i, arg := range n.ArgList {
			if i >= len(callee.order) {
				/**
				 * More arguments than parameters: the last untyped
				 * parameter is variadic (join("g", "e", ...) for
				 * func join(parts) { for (part of parts) }).
				 */
				name := callee.order[len(callee.order)-1]
				if typ := geckoExprType(arg, v.env, v.ctx); geckoKnownType(typ) {
					callee.variadic = true
					current := callee.params[name]
					if elem := geckoElemType(current); geckoKnownType(elem) {
						if joined := v.ctx.classes.join(elem, typ); joined != "" {
							callee.params[name] = "[]" + joined
						}
					} else if !geckoKnownType(current) {
						callee.params[name] = "[]" + typ
					}
				}
				continue
			}
			name := callee.order[i]
			// An annotated parameter keeps its written type; only an
			// untyped common-mode parameter is inferred from calls.
			if i < len(callee.decl.Type.ParamList) &&
				geckoTypeString(callee.decl.Type.ParamList[i].Type) != geckoUntypedParam {
				continue
			}
			if typ := geckoExprType(arg, v.env, v.ctx); geckoKnownType(typ) {
				current := callee.params[name]
				if callee.variadic && i == len(callee.order)-1 {
					if elem := geckoElemType(current); geckoKnownType(elem) {
						if joined := v.ctx.classes.join(elem, typ); joined != "" {
							callee.params[name] = "[]" + joined
						}
					} else if !geckoKnownType(current) {
						callee.params[name] = "[]" + typ
					}
				} else if !geckoKnownType(current) {
					callee.params[name] = typ
				} else if refined := geckoRefineFuncType(current, typ); refined != "" {
					callee.params[name] = refined
				} else if joined := v.ctx.classes.join(current, typ); joined != "" {
					/**
					 * Common-mode calls with two subclasses pin the
					 * parameter to their common base, so dispatch
					 * inside the function is virtual instead of the
					 * first call's concrete type winning by accident.
					 */
					callee.params[name] = joined
				}
			}
		}
	case *ReturnStmt:
		if n.Results != nil {
			if list, ok := n.Results.(*ListExpr); ok {
				parts := make([]string, 0, len(list.ElemList))
				for _, elem := range list.ElemList {
					parts = append(parts, geckoExprType(elem, v.env, v.ctx))
				}
				v.returns = append(v.returns, strings.Join(parts, "\x00"))
			} else {
				v.returns = append(v.returns, geckoExprType(n.Results, v.env, v.ctx))
			}
		}
	}
	return v
}

/**
 * geckoMarkExport records name as exported by this file. Exported
 * identifiers keep their source spelling in the AST; the driver passes
 * the exported names back through the environment so references are
 * title-cased at package boundaries. Marking is idempotent here: the
 * migrated standard library repeats export statements, and the
 * frontend is the layer that rejects a duplicate export in user code.
 */
func (p *parser) geckoMarkExport(name *Name) {
	if name == nil {
		return
	}
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	if p.geckoExports == nil {
		p.geckoExports = make(map[string]bool)
	}
	p.geckoExports[name.Value] = true
	p.geckoNameMap[name.Value] = name.Value
}

/**
 * geckoExportDecl consumes a Gecko export declaration in any of its
 * three spellings, which all mean the same thing:
 *
 *	export { x, y }          // the preferred end-of-file list
 *	export x                 // the legacy single name
 *	export func getId() {}   // declare and export in one step
 *
 * The prefix form accepts func, var, const, type, interface and class
 * declarations, including grouped var/const/type declarations, whose
 * every name is exported. The declaration itself is parsed exactly as
 * written without the prefix; only the export is recorded.
 */
func (p *parser) geckoExportDecl(list []Decl) []Decl {
	p.next() // export
	switch {
	case p.tok == _Func:
		p.next()
		if d := p.funcDeclOrNil(); d != nil {
			p.geckoMarkExport(d.Name)
			list = append(list, d)
		}
		return list
	case p.tok == _Const:
		p.next()
		before := len(list)
		list = p.appendGroup(list, p.constDecl)
		p.geckoMarkDeclNames(list[before:])
		return list
	case p.tok == _Var:
		p.next()
		before := len(list)
		list = p.appendGroup(list, p.varDecl)
		p.geckoMarkDeclNames(list[before:])
		return list
	case p.tok == _Type:
		p.next()
		before := len(list)
		list = p.appendGroup(list, p.typeDecl)
		p.geckoMarkDeclNames(list[before:])
		return list
	case p.tok == _Interface:
		p.next()
		d := p.geckoInterfaceDecl()
		p.geckoMarkExport(d.Name)
		return append(list, d)
	case p.tok == _Name && p.lit == "enum":
		decls := p.geckoEnumDecl()
		if len(decls) > 0 {
			if td, ok := decls[0].(*TypeDecl); ok && td.Name != nil {
				if info := p.geckoEnums[geckoTitle(td.Name.Value)]; info != nil {
					p.geckoMarkExport(NewName(info.pos, info.sourceName))
				}
			}
		}
		return append(list, decls...)
	case p.tok == _Name && p.lit == "class":
		decls := p.geckoClassDecl()
		if len(decls) > 0 {
			if td, ok := decls[0].(*TypeDecl); ok && td.Name != nil {
				if info := p.geckoClassInfo[td.Name.Value]; info != nil {
					p.geckoMarkExport(NewName(info.pos, info.sourceName))
				}
			}
		}
		return append(list, decls...)
	case p.tok == _Lbrace:
		p.next()
		count := 0
		for p.tok != _EOF && p.tok != _Rbrace {
			if p.tok == _Semi || p.tok == _Comma {
				p.next()
				continue
			}
			if p.tok != _Name {
				p.syntaxError("expected a name in export list")
				p.advance(_Semi, _Rbrace)
				continue
			}
			exportedName := p.name()
			p.geckoMarkExport(exportedName)
			count++
			if p.tok == _Name && p.lit == "as" {
				p.syntaxErrorAt(p.pos(), "export rename is not supported: 'export { "+exportedName.Value+" }' exports "+exportedName.Value+" under its own name; rename the declaration, or let importers write 'import { "+exportedName.Value+" as other }'")
				p.advance(_Semi, _Rbrace)
				continue
			}
			if p.tok != _Rbrace && !p.got(_Semi) && !p.got(_Comma) {
				p.syntaxError("expected , or newline in export list")
				p.advance(_Semi, _Rbrace)
			}
		}
		if count == 0 {
			p.syntaxError("export list cannot be empty")
		}
		p.want(_Rbrace)
		if p.tok == _Name && p.lit == "from" {
			p.syntaxErrorAt(p.pos(), "re-export is not supported: import the name first, then export it with 'export { name }'")
			p.advance(_Semi, _Rbrace)
		}
		return list
	case p.tok == _Name:
		p.geckoMarkExport(p.name())
		if p.tok == _Name && (p.lit == "as" || p.lit == "from") {
			p.syntaxErrorAt(p.pos(), "export rename and re-export are not supported: 'export { name }' exports a name under its own name")
			p.advance(_Semi, _Rbrace)
		}
		return list
	default:
		p.syntaxError("export requires a name, a braced list, or a declaration: use 'export { x, y }', 'export x' or 'export func name() { ... }'")
		p.advance(_Semi, _Rbrace)
		return list
	}
}

// geckoMarkDeclNames exports every name a parsed declaration introduces.
func (p *parser) geckoMarkDeclNames(decls []Decl) {
	for _, decl := range decls {
		switch d := decl.(type) {
		case *ConstDecl:
			for _, name := range d.NameList {
				p.geckoMarkExport(name)
			}
		case *VarDecl:
			for _, name := range d.NameList {
				p.geckoMarkExport(name)
			}
		case *TypeDecl:
			p.geckoMarkExport(d.Name)
		case *FuncDecl:
			p.geckoMarkExport(d.Name)
		}
	}
}

// geckoTopDeclNames lists the names one top-level declaration introduces.
func geckoTopDeclNames(decl Decl) []string {
	switch d := decl.(type) {
	case *FuncDecl:
		if d.Recv == nil && d.Name != nil {
			return []string{d.Name.Value}
		}
	case *ConstDecl:
		names := []string{}
		for _, name := range d.NameList {
			names = append(names, name.Value)
		}
		return names
	case *VarDecl:
		names := []string{}
		for _, name := range d.NameList {
			names = append(names, name.Value)
		}
		return names
	case *TypeDecl:
		if d.Name != nil {
			return []string{d.Name.Value}
		}
	case *ImportDecl:
		if d.LocalPkgName != nil {
			return []string{d.LocalPkgName.Value}
		}
	}
	return nil
}

/**
 * geckoWhileStmt parses the while loop, which is its own form and not
 * an alias of for: parentheses are required, the header is a single
 * boolean condition, and init/post clauses belong to for. An empty
 * header is an error; the infinite loop is spelled for (true).
 */
func (p *parser) geckoWhileStmt() Stmt {
	s := new(ForStmt)
	s.pos = p.pos()
	p.want(_For) // while
	if !p.got(_Lparen) {
		p.syntaxErrorAt(s.Pos(), "while requires parentheses: use while (cond) { ... }")
		s.Body = p.blockStmt("while clause")
		return s
	}
	if p.tok == _Rparen {
		p.syntaxErrorAt(s.Pos(), "while requires a condition: use while (cond) { ... }, or for (true) { ... } for an infinite loop")
		p.next()
		s.Body = p.blockStmt("while clause")
		return s
	}
	outer := p.xnest
	p.xnest = -1
	s.Cond = p.expr()
	p.xnest = outer
	if p.tok == _Semi || p.tok == _Assign || p.tok == _Define {
		p.syntaxErrorAt(p.pos(), "while takes a single condition: use for (init; cond; post) { ... } for init and post clauses")
		p.advance(_Rparen, _Rbrace)
	}
	if p.tok == _Name && (p.lit == "in" || p.lit == "of") {
		p.syntaxErrorAt(p.pos(), "while takes a boolean condition, not an iteration: use for (value of xs) { ... } or for (key in xs) { ... }")
		p.advance(_Rparen, _Rbrace)
	}
	p.want(_Rparen)
	if lit, ok := s.Cond.(*BasicLit); ok {
		p.syntaxErrorAt(lit.Pos(), "while condition must be boolean: use while (cond) with a boolean expression")
	}
	if name, ok := s.Cond.(*Name); ok && name.Value == "nil" {
		p.syntaxErrorAt(name.Pos(), "while condition must be boolean: use while (value != null) { ... }")
	}
	if name, ok := s.Cond.(*Name); ok && name.Value == "true" {
		// while (true) is the same infinite loop as for (true).
		s.Cond = nil
	}
	s.Body = p.blockStmt("while clause")
	return s
}

/**
 * geckoInOfClause finishes a for header of the form 'for (target in xs)',
 * 'for (target of xs)' or the pair form 'for (key, value of xs)'. The
 * two prepositions never lie:
 *
 *	in binds the key: the index of a slice, array or string (the byte
 *	offset of each rune), or the key of a map.
 *	of binds the value: the element of a slice or array, the rune of a
 *	string, or the value of a map. With two targets it binds the
 *	key/value pair of each entry, in that order.
 *
 * All three lower to the range clause they abbreviate, so iteration
 * order and per-iteration binding are the range clause's own.
 * A channel has no key and its single range variable is the value, so
 * in/of over a channel is rejected by the type checker instead of
 * silently binding the wrong thing; receive with 'for (v = range ch)'.
 */
func (p *parser) geckoInOfClause(lhs Expr) SimpleStmt {
	keyword := p.lit
	pos := p.pos()
	p.next() // in / of
	targets := []Expr{lhs}
	if list, ok := lhs.(*ListExpr); ok {
		targets = list.ElemList
	}
	if len(targets) > 2 {
		p.syntaxErrorAt(lhs.Pos(), "for (... "+keyword+" ...) binds at most two variables: use 'for (key, value of xs)' to bind both")
		targets = targets[:2]
	}
	if len(targets) == 2 && keyword == "in" {
		p.syntaxErrorAt(lhs.Pos(), "for (key, value in xs) is not Gecko syntax: 'in' binds only the key, use 'for (key, value of xs)' to bind both or 'for (key in xs)' for keys")
	}
	for _, target := range targets {
		switch target.(type) {
		case *Name, *SelectorExpr, *IndexExpr:
		default:
			p.syntaxErrorAt(target.Pos(), "for loop variable must be a name: use 'for (i "+keyword+" xs)' with a variable name, not a literal or expression")
		}
	}
	r := new(RangeClause)
	r.pos = pos
	switch {
	case len(targets) == 2:
		r.Lhs = &ListExpr{ElemList: []Expr{targets[0], targets[1]}}
	case keyword == "in":
		r.Lhs = &ListExpr{ElemList: []Expr{targets[0], NewName(pos, "_")}}
	default:
		r.Lhs = &ListExpr{ElemList: []Expr{NewName(pos, "_"), targets[0]}}
	}
	r.X = p.expr()
	if len(targets) == 2 {
		p.geckoDeclareRangeTargets(targets, r.X)
	} else if keyword == "in" {
		key, _ := p.geckoRangeTypes(r.X)
		if name, ok := targets[0].(*Name); ok {
			p.geckoDeclareVar(name.Value, key)
		}
	} else {
		_, value := p.geckoRangeTypes(r.X)
		if name, ok := targets[0].(*Name); ok {
			p.geckoDeclareVar(name.Value, value)
		}
	}
	return r
}

/**
 * geckoHeaderVarInit parses a statement initializer that starts with var:
 *
 *	for (var i = 0; i < 10; i++)   loop-scoped i, shadowing any outer i
 *	for (var v of xs)               loop-scoped value variable
 *	for (var k in xs)               loop-scoped key variable
 *	for (var k, v of xs)            loop-scoped key/value pair
 *
 * The variable never leaks past the statement and never reuses an outer
 * variable of the same name; that is what the bare-name form is for.
 * A type annotation converts the initializer: var i: number = 0 makes
 * i a number.
 */
func (p *parser) geckoHeaderVarInit(keyword token) SimpleStmt {
	pos := p.pos()
	p.next() // var
	if p.tok != _Name {
		p.syntaxErrorAt(p.pos(), "var in a "+keyword.String()+" initializer requires a name: use '"+keyword.String()+" (var i = 0; ...)'")
		return p.simpleStmt(nil, keyword)
	}
	names := []*Name{p.name()}
	for p.got(_Comma) {
		if p.tok != _Name {
			p.syntaxErrorAt(p.pos(), "expected a name in "+keyword.String()+" initializer")
			break
		}
		names = append(names, p.name())
	}
	if p.tok == _Name && (p.lit == "in" || p.lit == "of") {
		var lhs Expr
		if len(names) == 1 {
			lhs = names[0]
		} else {
			elems := make([]Expr, len(names))
			for i, name := range names {
				elems[i] = name
			}
			lhs = &ListExpr{ElemList: elems}
		}
		clause := p.geckoInOfClause(lhs)
		if r, ok := clause.(*RangeClause); ok {
			r.Def = true
		}
		return clause
	}
	var typ Expr
	if p.got(_Colon) {
		typ = p.type_()
	}
	if !p.gotAssign() {
		p.syntaxErrorAt(pos, "var in a "+keyword.String()+" initializer requires a value: use '"+keyword.String()+" (var i = 0; ...)'")
		stmt := &AssignStmt{Op: Def, Lhs: names[0], Rhs: NewName(pos, "nil")}
		stmt.pos = pos
		for _, name := range names {
			p.geckoDeclareVar(name.Value, nil)
		}
		return stmt
	}
	if p.tok == _Range {
		if len(names) > 1 {
			p.syntaxErrorAt(pos, "for (var key, value = range xs) is not Gecko syntax: use 'for (var key, value of xs)' to bind both, 'for (var value of xs)' for values or 'for (var key in xs)' for keys")
		}
		r := new(RangeClause)
		r.pos = p.pos()
		p.next() // range
		r.Def = true
		if len(names) == 1 {
			r.Lhs = names[0]
		} else {
			elems := make([]Expr, len(names))
			for i, name := range names {
				elems[i] = name
			}
			r.Lhs = &ListExpr{ElemList: elems}
		}
		r.X = p.expr()
		var targets []Expr
		for _, name := range names {
			targets = append(targets, name)
		}
		p.geckoDeclareRangeTargets(targets, r.X)
		return r
	}
	oldExpected := p.geckoExpected
	if typ != nil {
		p.geckoExpected = typ
	}
	values := p.exprList()
	p.geckoExpected = oldExpected
	if typ != nil {
		if len(names) != 1 {
			p.syntaxErrorAt(pos, "a typed var in a "+keyword.String()+" initializer declares one variable: use '"+keyword.String()+" (var i: Type = value; ...)'")
		} else {
			// The annotation converts the initializer, so the loop
			// variable has exactly the annotated type.
			conv := new(CallExpr)
			conv.pos = pos
			conv.Fun = &ParenExpr{X: typ}
			conv.ArgList = []Expr{values}
			values = conv
		}
	}
	var lhs Expr
	if len(names) == 1 {
		lhs = names[0]
	} else {
		elems := make([]Expr, len(names))
		for i, name := range names {
			elems[i] = name
		}
		lhs = &ListExpr{ElemList: elems}
	}
	stmt := &AssignStmt{Op: Def, Lhs: lhs, Rhs: values}
	stmt.pos = pos
	p.geckoDeclareNames(names, typ, values)
	return stmt
}

/**
 * Const bindings.
 *
 * A const whose initializer is a compile-time constant stays a
 * constant: it can size an array, label a case and feed iota lists.
 * A const whose initializer is a value — an arrow function, a call, a
 * composite literal — is an immutable binding initialized once, the
 * JavaScript meaning the spelling promises:
 *
 *	export const Tts = (voz: string, prompt) => { return voz + prompt }
 *
 * It lowers to a variable initialized at declaration, and assigning
 * to it anywhere in the file is a compile error, so the name never
 * lies about mutability.
 */
/**
 * geckoLowerConstBindings gives const its two honest meanings. A const
 * whose initializer is a compile-time constant stays a constant, usable
 * in array lengths, case labels and iota groups. A const whose
 * initializer is a runtime value (an arrow, a call, a composite
 * literal, a variable) is an immutable binding initialized once, the
 * meaning the spelling promises from JavaScript and TypeScript: it
 * lowers to a variable declaration, and the scope pass rejects any
 * reassignment of the name.
 */

/**
 * Typed include: the native embedded-resource declaration.
 *
 *	import embed, { include } from "embed";
 *	const logo: []byte = include("assets/logo.png");
 *	const home: string = include("templates/home.html");
 *	const assets: embed.FS = include("assets", "templates/*.html");
 *
 * Origin decides: only a named binding whose original name is
 * include and whose canonical path is "embed" is the intrinsic,
 * under any local alias. It is valid only as the whole initializer
 * of a single package-level const with one of the three annotated
 * types, which decide representation and cardinality. A valid
 * declaration lowers to a variable of the annotated type carrying
 * the embed pragma the noder already knows, so checkEmbed, the
 * embed configuration and static data are reused unchanged and no
 * new representation travels through the compiler. The inherited
 * //go:embed directive stays for compatibility; docs teach
 * include. An import consumed only by the intrinsic is blanked
 * after lowering, so it counts as used exactly as written. This
 * Go spelling is the stage0 mirror of the migrated parser; keep
 * the two in step.
 */
func (p *parser) geckoIncludeAliases() map[string]bool {
	aliases := make(map[string]bool)
	for local, backing := range p.geckoNamedImports {
		if p.geckoNamedImportPaths[local] != "embed" {
			continue
		}
		orig := local
		if renamed, ok := p.geckoNamedImportOrig[local]; ok {
			orig = renamed
		}
		if orig != "include" {
			continue
		}
		if dot := strings.Index(backing, "."); dot > 0 {
			aliases[backing[:dot]] = true
		}
	}
	return aliases
}

func geckoIsIncludeCall(x Expr, aliases map[string]bool) bool {
	call, ok := x.(*CallExpr)
	if !ok {
		return false
	}
	sel, isSel := call.Fun.(*SelectorExpr)
	if !isSel || sel.Sel == nil || sel.Sel.Value != "Include" {
		return false
	}
	name, isName := sel.X.(*Name)
	return isName && aliases[name.Value]
}

func (p *parser) geckoIsDefaultIncludeSelector(sel *SelectorExpr) bool {
	if sel == nil || sel.Sel == nil || sel.Sel.Value != "include" {
		return false
	}
	name, ok := sel.X.(*Name)
	return ok && p.geckoImportPaths[name.Value] == "embed"
}

func geckoValidEmbedPattern(pattern string) bool {
	glob := strings.TrimPrefix(pattern, "all:")
	if glob == "" || glob == "." || strings.Contains(glob, "\\") {
		return false
	}
	for _, part := range strings.Split(glob, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	_, err := pathpkg.Match(glob, "")
	return err == nil
}

func (p *parser) geckoIncludeTypeKind(typ Expr) string {
	if typ == nil {
		return ""
	}
	if name, ok := typ.(*Name); ok && name.Value == "string" {
		return "string"
	}
	if slice, ok := typ.(*SliceType); ok {
		if elem, isName := slice.Elem.(*Name); isName && elem.Value == "byte" {
			return "bytes"
		}
		return ""
	}
	if sel, ok := typ.(*SelectorExpr); ok && sel.Sel != nil && sel.Sel.Value == "FS" {
		if name, isName := sel.X.(*Name); isName && p.geckoImportPaths[name.Value] == "embed" {
			return "fs"
		}
	}
	return ""
}

type geckoIncludeScanner struct {
	p          *parser
	aliases    map[string]bool
	candidates map[*CallExpr]bool
	callFuns   map[*SelectorExpr]bool
	selectors  []*SelectorExpr
}

func (v *geckoIncludeScanner) Visit(n Node) Visitor {
	if _, ok := n.(*ImportDecl); ok {
		return nil
	}
	if call, ok := n.(*CallExpr); ok {
		if funSel, isFunSel := call.Fun.(*SelectorExpr); isFunSel {
			v.callFuns[funSel] = true
		}
		if geckoIsIncludeCall(call, v.aliases) && !v.candidates[call] {
			v.p.errorAt(call.Pos(), "include is only valid as a typed package-level const: write const name: []byte = include(\"assets/logo.png\"), const name: string = include(\"templates/home.html\") or const name: embed.FS = include(\"assets\")")
		}
		if sel, isSel := call.Fun.(*SelectorExpr); isSel && v.p.geckoIsDefaultIncludeSelector(sel) {
			v.p.errorAt(call.Pos(), "embed.include is not the intrinsic: import it by name, import embed, { include } from \"embed\", then write const name: embed.FS = include(\"assets\")")
		}
		return v
	}
	if sel, ok := n.(*SelectorExpr); ok {
		v.selectors = append(v.selectors, sel)
	}
	return v
}

func (p *parser) geckoCheckBareIncludeSelectors(scanner *geckoIncludeScanner) {
	for _, sel := range scanner.selectors {
		if scanner.callFuns[sel] {
			continue
		}
		if sel.Sel != nil && sel.Sel.Value == "Include" {
			if name, isName := sel.X.(*Name); isName && scanner.aliases[name.Value] {
				p.errorAt(sel.Pos(), "include is only valid as a typed package-level const: write const name: []byte = include(\"assets/logo.png\"), const name: string = include(\"templates/home.html\") or const name: embed.FS = include(\"assets\")")
				continue
			}
		}
		if p.geckoIsDefaultIncludeSelector(sel) {
			p.errorAt(sel.Pos(), "embed.include is not the intrinsic: import it by name, import embed, { include } from \"embed\", then write const name: embed.FS = include(\"assets\")")
		}
	}
}

type geckoNameCollector struct {
	names map[string]bool
}

func (v *geckoNameCollector) Visit(n Node) Visitor {
	if _, ok := n.(*ImportDecl); ok {
		return nil
	}
	if name, ok := n.(*Name); ok {
		v.names[name.Value] = true
	}
	return v
}


type geckoEmbedExistsCollector struct {
	p       *parser
	fsNames map[string]bool
}

func (v *geckoEmbedExistsCollector) Visit(n Node) Visitor {
	switch d := n.(type) {
	case *Field:
		if d.Name != nil && v.p.geckoIncludeTypeKind(d.Type) == "fs" {
			v.fsNames[d.Name.Value] = true
		}
	case *VarDecl:
		if v.p.geckoIncludeTypeKind(d.Type) == "fs" {
			for _, name := range d.NameList {
				v.fsNames[name.Value] = true
			}
		} else if value, isName := d.Values.(*Name); isName && v.fsNames[value.Value] && len(d.NameList) == 1 {
			v.fsNames[d.NameList[0].Value] = true
		}
	case *ConstDecl:
		if v.p.geckoIncludeTypeKind(d.Type) == "fs" {
			for _, name := range d.NameList {
				v.fsNames[name.Value] = true
			}
		} else if value, isName := d.Values.(*Name); isName && v.fsNames[value.Value] && len(d.NameList) == 1 {
			v.fsNames[d.NameList[0].Value] = true
		}
	case *AssignStmt:
		if d.Op == Def {
			if value, isName := d.Rhs.(*Name); isName && v.fsNames[value.Value] {
				if target, isTarget := d.Lhs.(*Name); isTarget {
					v.fsNames[target.Value] = true
				}
			}
		}
	}
	return v
}

type geckoEmbedExistsRewriter struct {
	fsNames map[string]bool
}

func (v *geckoEmbedExistsRewriter) Visit(n Node) Visitor {
	if sel, ok := n.(*SelectorExpr); ok && sel.Sel != nil && sel.Sel.Value == "exists" {
		if name, isName := sel.X.(*Name); isName && v.fsNames[name.Value] {
			sel.Sel.Value = "Exists"
		}
	}
	return v
}

/**
 * geckoRewriteEmbedExists maps the written assets.exists(name) to
 * the exported method spelling. Only a receiver declared with
 * type embed.FS in this file, or in another file of the package
 * through the driver's metadata, is rewritten: a user type with
 * its own exists method keeps its spelling.
 */
func (p *parser) geckoRewriteEmbedExists(f *File) {
	fsNames := geckoEnvNamesForFile(geckoBuildMetadata("packageEmbedFS", "GECKO_PACKAGE_EMBED_FS"), p.file.Filename())
	Walk(f, &geckoEmbedExistsCollector{p: p, fsNames: fsNames})
	Walk(f, &geckoEmbedExistsCollector{p: p, fsNames: fsNames})
	if len(fsNames) > 0 {
		Walk(f, &geckoEmbedExistsRewriter{fsNames: fsNames})
	}
}

func (p *parser) geckoLowerIncludes(f *File) {
	p.geckoRewriteEmbedExists(f)
	aliases := p.geckoIncludeAliases()
	candidates := make(map[*CallExpr]bool)
	if len(aliases) == 0 {
		// Still teach the named-import form for embed.include.
		scanner := &geckoIncludeScanner{p: p, aliases: aliases, candidates: candidates, callFuns: make(map[*SelectorExpr]bool)}
		Walk(f, scanner)
		p.geckoCheckBareIncludeSelectors(scanner)
		return
	}
	for i, decl := range f.DeclList {
		constDecl, ok := decl.(*ConstDecl)
		if !ok || constDecl.Values == nil {
			continue
		}
		call, isCall := constDecl.Values.(*CallExpr)
		if !isCall || !geckoIsIncludeCall(call, aliases) {
			continue
		}
		candidates[call] = true
		declName := "name"
		if len(constDecl.NameList) == 1 && constDecl.NameList[0] != nil {
			declName = constDecl.NameList[0].Value
		}
		if constDecl.Group != nil {
			p.errorAt(call.Pos(), "include requires a single package-level const declaration, not a grouped const: write const "+declName+": embed.FS = include(\"assets\") on its own")
			continue
		}
		if len(constDecl.NameList) != 1 {
			p.errorAt(call.Pos(), "include requires exactly one name: write const "+declName+": []byte = include(\"assets/logo.png\")")
			continue
		}
		kind := p.geckoIncludeTypeKind(constDecl.Type)
		if kind == "" {
			p.errorAt(call.Pos(), "include requires an annotated type of []byte, string or embed.FS: write const "+declName+": []byte = include(\"assets/logo.png\"), const "+declName+": string = include(\"templates/home.html\") or const "+declName+": embed.FS = include(\"assets\")")
			continue
		}
		if call.HasDots || len(call.ArgList) == 0 {
			p.errorAt(call.Pos(), "include(...) takes one or more literal patterns: write include(\"assets/logo.png\")")
			continue
		}
		if kind != "fs" && len(call.ArgList) != 1 {
			p.errorAt(call.Pos(), "include for "+declName+" takes exactly one pattern with type "+kind+": use embed.FS to embed several patterns")
			continue
		}
		patterns := []string{}
		valid := true
		for _, arg := range call.ArgList {
			lit, isLit := arg.(*BasicLit)
			if !isLit || lit.Kind != StringLit || lit.Bad || !strings.HasPrefix(lit.Value, "\"") {
				p.errorAt(arg.Pos(), "include patterns must be string literals written in the declaration: write include(\"assets/logo.png\"), not a variable, template or expression")
				valid = false
				break
			}
			pattern, err := strconv.Unquote(lit.Value)
			if err != nil || !geckoValidEmbedPattern(pattern) {
				p.errorAt(arg.Pos(), "invalid include pattern "+lit.Value+" in "+declName+": use a canonical relative path like \"assets/logo.png\" or \"assets/*.png\", with no leading or trailing slash, no \".\" or \"..\" element and no backslash")
				valid = false
				break
			}
			patterns = append(patterns, pattern)
		}
		if !valid {
			continue
		}
		varDecl := new(VarDecl)
		varDecl.pos = constDecl.Pos()
		varDecl.NameList = constDecl.NameList
		varDecl.Type = constDecl.Type
		if p.pragh != nil {
			quoted := []string{}
			for _, pattern := range patterns {
				quoted = append(quoted, strconv.Quote(pattern))
			}
			varDecl.Pragma = p.pragh(call.Pos(), true, "go:embed "+strings.Join(quoted, " "), constDecl.Pragma)
		} else {
			varDecl.Pragma = constDecl.Pragma
		}
		f.DeclList[i] = varDecl
		if p.geckoConstDecls == nil {
			p.geckoConstDecls = make(map[Decl]bool)
		}
		p.geckoConstDecls[varDecl] = true
	}
	scanner := &geckoIncludeScanner{p: p, aliases: aliases, candidates: candidates, callFuns: make(map[*SelectorExpr]bool)}
	Walk(f, scanner)
	p.geckoCheckBareIncludeSelectors(scanner)
	/**
	 * An import consumed only by the intrinsic counts as used:
	 * blank the alias (and a default binding nothing else names)
	 * so the type checker keeps the embed import for the pragma
	 * without reporting it unused.
	 */
	used := make(map[string]bool)
	Walk(f, &geckoNameCollector{names: used})
	for _, topDecl := range f.DeclList {
		imp, ok := topDecl.(*ImportDecl)
		if !ok || imp.LocalPkgName == nil || imp.Path == nil {
			continue
		}
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "embed" {
			continue
		}
		if !used[imp.LocalPkgName.Value] {
			imp.LocalPkgName = NewName(imp.LocalPkgName.Pos(), "_")
		}
	}
}

func (p *parser) geckoLowerConstBindings(f *File) {
	p.geckoLowerIncludes(f)
	/**
	 * Collect the names known to be variables in this file (plus the
	 * package's other files, supplied by the driver), so a const
	 * initialized from a variable becomes an immutable binding. A
	 * name that is neither a known variable nor a known constant is
	 * assumed constant: it may be a constant from another file, and
	 * if it is really a variable the type checker rejects the const
	 * declaration loudly, exactly as before this lowering existed.
	 */
	globalVars := make(map[string]bool)
	for name := range geckoEnvNamesForFile(geckoBuildMetadata("packageVars", "GECKO_PACKAGE_VARS"), p.file.Filename()) {
		globalVars[name] = true
	}
	for _, decl := range f.DeclList {
		if varDecl, ok := decl.(*VarDecl); ok {
			for _, name := range varDecl.NameList {
				globalVars[name.Value] = true
			}
		}
	}
	/**
	 * Each const declaration is judged against the variables visible
	 * where it stands: top-level consts against package variables,
	 * local consts against their function's variables and parameters.
	 * A file-wide name set would misjudge a const that shares a name
	 * with an unrelated local elsewhere in the file.
	 */
	declVars := make(map[*ConstDecl]map[string]bool)
	decls := []*ConstDecl{}
	for _, decl := range f.DeclList {
		if constDecl, ok := decl.(*ConstDecl); ok {
			decls = append(decls, constDecl)
			declVars[constDecl] = globalVars
		}
	}
	Walk(f, &geckoFuncConstCollector{decls: &decls, declVars: declVars, globalVars: globalVars})
	// A group using iota stays constant as a whole: iota has no
	// meaning in a variable group.
	groupIota := make(map[*Group]bool)
	for _, decl := range decls {
		if decl.Group != nil && decl.Values != nil && geckoExprMentionsName(decl.Values, "iota") {
			groupIota[decl.Group] = true
		}
	}
	if p.geckoConstDecls == nil {
		p.geckoConstDecls = make(map[Decl]bool)
	}
	// Replace non-constant const declarations with variable
	// declarations in place, at the top level and inside bodies.
	var replace func(list []Decl) []Decl
	replace = func(list []Decl) []Decl {
		for i, decl := range list {
			constDecl, ok := decl.(*ConstDecl)
			if !ok {
				continue
			}
			if constDecl.Values == nil || groupIota[constDecl.Group] ||
				geckoConstExpr(constDecl.Values, declVars[constDecl]) {
				p.geckoConstDecls[constDecl] = true
				continue
			}
			varDecl := new(VarDecl)
			varDecl.pos = constDecl.Pos()
			varDecl.Group = constDecl.Group
			varDecl.Pragma = constDecl.Pragma
			varDecl.NameList = constDecl.NameList
			varDecl.Type = constDecl.Type
			varDecl.Values = constDecl.Values
			list[i] = varDecl
			p.geckoConstDecls[varDecl] = true
		}
		return list
	}
	f.DeclList = replace(f.DeclList)
	Walk(f, &geckoConstStmtReplacer{replace: replace})
}

// geckoFuncConstCollector finds const declarations inside function
// bodies and records the variable names visible in each function.
type geckoFuncConstCollector struct {
	decls      *[]*ConstDecl
	declVars   map[*ConstDecl]map[string]bool
	globalVars map[string]bool
}

func (v *geckoFuncConstCollector) Visit(n Node) Visitor {
	var body *BlockStmt
	var typ *FuncType
	switch n := n.(type) {
	case *FuncDecl:
		body, typ = n.Body, n.Type
	case *FuncLit:
		body, typ = n.Body, n.Type
	default:
		return v
	}
	if body == nil {
		return v
	}
	varNames := make(map[string]bool)
	for name := range v.globalVars {
		varNames[name] = true
	}
	if typ != nil {
		for _, field := range typ.ParamList {
			if field != nil && field.Name != nil {
				varNames[field.Name.Value] = true
			}
		}
	}
	local := []*ConstDecl{}
	Walk(body, &geckoLocalNameCollector{decls: &local, varNames: varNames})
	for _, decl := range local {
		if _, seen := v.declVars[decl]; !seen {
			*v.decls = append(*v.decls, decl)
			v.declVars[decl] = varNames
		}
	}
	return v
}

type geckoLocalNameCollector struct {
	decls    *[]*ConstDecl
	varNames map[string]bool
}

func (v *geckoLocalNameCollector) Visit(n Node) Visitor {
	switch n := n.(type) {
	case *ConstDecl:
		*v.decls = append(*v.decls, n)
	case *VarDecl:
		for _, name := range n.NameList {
			v.varNames[name.Value] = true
		}
	case *AssignStmt:
		if n.Op == Def {
			for _, name := range geckoLhsNames(n.Lhs) {
				v.varNames[name.Value] = true
			}
		}
	case *RangeClause:
		if n.Def {
			for _, name := range geckoLhsNames(n.Lhs) {
				v.varNames[name.Value] = true
			}
		}
	case *FuncLit:
		if n.Type != nil {
			for _, field := range n.Type.ParamList {
				if field != nil && field.Name != nil {
					v.varNames[field.Name.Value] = true
				}
			}
		}
	}
	return v
}

type geckoConstStmtReplacer struct {
	replace func([]Decl) []Decl
}

func (v *geckoConstStmtReplacer) Visit(n Node) Visitor {
	if stmt, ok := n.(*DeclStmt); ok {
		stmt.DeclList = v.replace(stmt.DeclList)
	}
	return v
}

// geckoExprMentionsName reports whether x mentions the given name.
func geckoExprMentionsName(x Expr, name string) bool {
	found := false
	Walk(x, &geckoNameFinder{name: name, found: &found})
	return found
}

type geckoNameFinder struct {
	name  string
	found *bool
}

func (v *geckoNameFinder) Visit(n Node) Visitor {
	if name, ok := n.(*Name); ok && name.Value == v.name {
		*v.found = true
	}
	return v
}

/**
 * geckoConstExpr reports whether x is a compile-time constant
 * expression. A name that is a known variable makes it a runtime
 * value; any other name is assumed constant (it may come from
 * another file of the package), and the type checker stays the
 * authority that rejects a variable in a constant declaration.
 * Calls, arrows, composite literals, indexing and field access on a
 * variable are runtime values, so a const holding one becomes an
 * immutable binding instead of a constant.
 */
func geckoConstExpr(x Expr, varNames map[string]bool) bool {
	switch x := x.(type) {
	case *BasicLit:
		return true
	case *Name:
		switch x.Value {
		case "true", "false", "nil", "iota":
			return true
		}
		return !varNames[x.Value]
	case *ParenExpr:
		return geckoConstExpr(x.X, varNames)
	case *Operation:
		if !geckoConstExpr(x.X, varNames) {
			return false
		}
		return x.Y == nil || geckoConstExpr(x.Y, varNames)
	case *SelectorExpr:
		// pkg.Name may be a constant from another package; a field
		// of a known variable is a runtime value.
		if name, ok := x.X.(*Name); ok {
			return !varNames[name.Value]
		}
		return false
	case *CallExpr:
		if sel, ok := x.Fun.(*SelectorExpr); ok {
			// unsafe.Sizeof, unsafe.Alignof and unsafe.Offsetof are
			// compile-time constants.
			if pkg, ok := sel.X.(*Name); ok && pkg.Value == "unsafe" {
				switch sel.Sel.Value {
				case "Sizeof", "Alignof", "Offsetof":
					return true
				}
			}
			if len(x.ArgList) == 1 && sel.Sel.Value != "" &&
				sel.Sel.Value[0] >= 'A' && sel.Sel.Value[0] <= 'Z' {
				/**
				 * A conversion to a qualified named type
				 * (big.Word(0)) is a constant when its argument
				 * is; a real function call is rejected by the
				 * type checker in a const declaration.
				 */
				return geckoConstExpr(x.ArgList[0], varNames)
			}
			return false
		}
		name, ok := x.Fun.(*Name)
		if !ok {
			return false
		}
		if len(x.ArgList) == 1 && name.Value != "" &&
			name.Value[0] >= 'A' && name.Value[0] <= 'Z' {
			/**
			 * A conversion to a named type (Errno(0x55)) is a
			 * constant when its argument is; if the name is really
			 * a function, the type checker rejects the const
			 * declaration loudly.
			 */
			return geckoConstExpr(x.ArgList[0], varNames)
		}
		switch name.Value {
		case "len", "cap":
			/**
			 * The length of an array is a constant and of a slice
			 * is not; only the type checker knows which, so this
			 * stays a constant declaration and it decides loudly.
			 */
			return true
		case "min", "max", "real", "imag", "complex",
			"bool", "byte", "rune", "string", "int", "int8", "int16",
			"int32", "int64", "uint", "uint8", "uint16", "uint32",
			"uint64", "uintptr", "float32", "float64", "complex64",
			"complex128":
		default:
			return false
		}
		for _, arg := range x.ArgList {
			if !geckoConstExpr(arg, varNames) {
				return false
			}
		}
		return true
	case *ListExpr:
		for _, elem := range x.ElemList {
			if !geckoConstExpr(elem, varNames) {
				return false
			}
		}
		return true
	}
	return false
}

/**
 * Loop variable scope resolution.
 *
 * A bare name in a for header reuses the variable it names when one is
 * already declared in an enclosing scope, and creates a loop-scoped
 * variable when none is:
 *
 *	var i = 99
 *	for (i = 0; i < 3; i++) {}   // reuses i; i is 3 after the loop
 *	for (j = 0; j < 3; j++) {}   // creates j for the loop only
 *	for (user of users) {}        // creates user, unless one exists
 *
 * The parser cannot know package-level declarations from other files
 * while parsing one file, so this pass runs after the whole file is
 * parsed, with the package's other top-level names supplied by the
 * driver through GECKO_PACKAGE_GLOBALS. A header that would create
 * some variables and reuse others is rejected instead of guessing:
 * declare the new ones before the loop.
 */
type geckoScope struct {
	parent *geckoScope
	names  map[string]bool
}

func (s *geckoScope) child() *geckoScope {
	return &geckoScope{parent: s, names: make(map[string]bool)}
}

func (s *geckoScope) declare(name string) {
	if name != "" && name != "_" {
		if _, ok := s.names[name]; !ok {
			s.names[name] = false
		}
	}
}

func (s *geckoScope) declareConst(name string) {
	if name != "" && name != "_" {
		s.names[name] = true
	}
}

func (s *geckoScope) visible(name string) bool {
	_, found := s.lookup(name)
	return found
}

// lookup returns the nearest binding of name and whether it is const.
func (s *geckoScope) lookup(name string) (isConst, found bool) {
	for scope := s; scope != nil; scope = scope.parent {
		if isConst, found = scope.names[name]; found {
			return isConst, true
		}
	}
	return false, false
}

func (p *parser) geckoResolveLoopScopes(f *File) {
	fileScope := &geckoScope{names: make(map[string]bool)}
	packageConsts := geckoEnvNamesForFile(geckoBuildMetadata("packageConsts", "GECKO_PACKAGE_CONSTS"), p.file.Filename())
	for name := range p.geckoPackageGlobals {
		if packageConsts[name] {
			fileScope.declareConst(name)
		} else {
			fileScope.declare(name)
		}
	}
	for _, decl := range f.DeclList {
		for _, name := range geckoTopDeclNames(decl) {
			if p.geckoConstDecls[decl] {
				fileScope.declareConst(name)
			} else {
				fileScope.declare(name)
			}
		}
	}
	// Class source names are top-level declarations too; the lowered
	// type name is private and never written in a for header.
	for _, info := range p.geckoClassInfo {
		if info != nil {
			fileScope.declare(info.sourceName)
		}
	}
	for _, decl := range f.DeclList {
		p.geckoResolveDecl(decl, fileScope)
	}
}

func (p *parser) geckoResolveDecl(decl Decl, scope *geckoScope) {
	switch d := decl.(type) {
	case *FuncDecl:
		fnScope := scope.child()
		if d.Recv != nil && d.Recv.Name != nil {
			fnScope.declare(d.Recv.Name.Value)
		}
		for _, field := range d.TParamList {
			if field != nil && field.Name != nil {
				fnScope.declare(field.Name.Value)
			}
		}
		if d.Type != nil {
			geckoDeclareFields(fnScope, d.Type.ParamList)
			geckoDeclareFields(fnScope, d.Type.ResultList)
		}
		if d.Body != nil {
			p.geckoResolveBlock(d.Body, fnScope)
		}
	case *VarDecl:
		p.geckoResolveExpr(d.Values, scope)
	case *ConstDecl:
		p.geckoResolveExpr(d.Values, scope)
	case *TypeDecl:
		p.geckoResolveExpr(d.Type, scope)
	}
}

func geckoDeclareFields(scope *geckoScope, fields []*Field) {
	for _, field := range fields {
		if field != nil && field.Name != nil {
			scope.declare(field.Name.Value)
		}
	}
}

// geckoResolveExpr finds function literals inside an expression and
// resolves the loops in their bodies with their parameters in scope.
func (p *parser) geckoResolveExpr(x Expr, scope *geckoScope) {
	if x == nil {
		return
	}
	Walk(x, &geckoFuncLitResolver{p: p, scope: scope})
}

type geckoFuncLitResolver struct {
	p     *parser
	scope *geckoScope
}

func (v *geckoFuncLitResolver) Visit(n Node) Visitor {
	lit, ok := n.(*FuncLit)
	if !ok {
		return v
	}
	fnScope := v.scope.child()
	if lit.Type != nil {
		geckoDeclareFields(fnScope, lit.Type.ParamList)
		geckoDeclareFields(fnScope, lit.Type.ResultList)
	}
	if lit.Body != nil {
		v.p.geckoResolveBlock(lit.Body, fnScope)
	}
	return nil
}

func (p *parser) geckoResolveBlock(block *BlockStmt, scope *geckoScope) {
	if block == nil {
		return
	}
	child := scope.child()
	for _, stmt := range block.List {
		p.geckoResolveStmt(stmt, child)
	}
}

func (p *parser) geckoResolveStmt(stmt Stmt, scope *geckoScope) {
	switch s := stmt.(type) {
	case nil:
	case *BlockStmt:
		p.geckoResolveBlock(s, scope)
	case *DeclStmt:
		for _, decl := range s.DeclList {
			p.geckoResolveDecl(decl, scope)
			for _, name := range geckoTopDeclNames(decl) {
				if p.geckoConstDecls[decl] {
					scope.declareConst(name)
				} else {
					scope.declare(name)
				}
			}
		}
	case *AssignStmt:
		p.geckoResolveExpr(s.Rhs, scope)
		p.geckoResolveExpr(s.Lhs, scope)
		if s.Op != Def {
			p.geckoCheckConstAssign(s.Lhs, scope)
		}
		if s.Op == Def {
			for _, name := range geckoLhsNames(s.Lhs) {
				scope.declare(name.Value)
			}
		}
	case *ForStmt:
		loopScope := scope.child()
		if s.Init != nil {
			p.geckoResolveForInit(s.Init, scope, loopScope)
		}
		p.geckoResolveExpr(s.Cond, loopScope)
		if s.Post != nil {
			p.geckoResolveStmt(s.Post, loopScope)
		}
		p.geckoResolveBlock(s.Body, loopScope)
	case *IfStmt:
		ifScope := scope.child()
		if s.Init != nil {
			p.geckoResolveStmt(s.Init, ifScope)
		}
		p.geckoResolveExpr(s.Cond, ifScope)
		p.geckoResolveBlock(s.Then, ifScope)
		if s.Else != nil {
			p.geckoResolveStmt(s.Else, ifScope)
		}
	case *SwitchStmt:
		switchScope := scope.child()
		if s.Init != nil {
			p.geckoResolveStmt(s.Init, switchScope)
		}
		if guard, ok := s.Tag.(*TypeSwitchGuard); ok {
			p.geckoResolveExpr(guard.X, switchScope)
			if guard.Lhs != nil {
				switchScope.declare(guard.Lhs.Value)
			}
		} else {
			p.geckoResolveExpr(s.Tag, switchScope)
		}
		for _, clause := range s.Body {
			clauseScope := switchScope.child()
			p.geckoResolveExpr(clause.Cases, switchScope)
			for _, inner := range clause.Body {
				p.geckoResolveStmt(inner, clauseScope)
			}
		}
	case *SelectStmt:
		for _, clause := range s.Body {
			clauseScope := scope.child()
			if clause.Comm != nil {
				p.geckoResolveStmt(clause.Comm, clauseScope)
			}
			for _, inner := range clause.Body {
				p.geckoResolveStmt(inner, clauseScope)
			}
		}
	case *LabeledStmt:
		p.geckoResolveStmt(s.Stmt, scope)
	case *ReturnStmt:
		p.geckoResolveExpr(s.Results, scope)
	case *ExprStmt:
		p.geckoResolveExpr(s.X, scope)
	case *SendStmt:
		p.geckoResolveExpr(s.Chan, scope)
		p.geckoResolveExpr(s.Value, scope)
	case *CallStmt:
		p.geckoResolveExpr(s.Call, scope)
	}
}

// geckoLhsNames lists the plain names on the left of an assignment or
// range clause; selector and index targets are not declarations.
func geckoLhsNames(lhs Expr) []*Name {
	switch x := lhs.(type) {
	case *Name:
		return []*Name{x}
	case *ListExpr:
		names := []*Name{}
		for _, elem := range x.ElemList {
			if name, ok := elem.(*Name); ok {
				names = append(names, name)
			}
		}
		return names
	}
	return nil
}

// geckoCheckConstAssign rejects assigning to a const binding. The
// check is scoped, so a local variable shadowing a const is fine.
func (p *parser) geckoCheckConstAssign(lhs Expr, scope *geckoScope) {
	for _, name := range geckoLhsNames(lhs) {
		if isConst, found := scope.lookup(name.Value); found && isConst {
			p.syntaxErrorAt(name.Pos(), "cannot assign to const \""+name.Value+"\": const bindings are immutable, use 'var "+name.Value+" = ...' for a variable")
		}
	}
}

/**
 * geckoResolveForInit decides, for one for initializer, whether its
 * bare names reuse enclosing variables or declare loop-scoped ones.
 * The var form and := already declare; they only register their names
 * for the condition, post statement and body.
 */
func (p *parser) geckoResolveForInit(init SimpleStmt, scope, loopScope *geckoScope) {
	switch s := init.(type) {
	case *RangeClause:
		p.geckoResolveExpr(s.X, scope)
		if !s.Def {
			p.geckoCheckConstAssign(s.Lhs, scope)
		}
		names := geckoLhsNames(s.Lhs)
		if s.Def {
			for _, name := range names {
				loopScope.declare(name.Value)
			}
			return
		}
		if p.geckoDecideLoopNames(names, geckoLhsTargets(s.Lhs), scope, loopScope) {
			s.Def = true
		}
	case *AssignStmt:
		p.geckoResolveExpr(s.Rhs, scope)
		if s.Op != Def {
			p.geckoCheckConstAssign(s.Lhs, scope)
		}
		names := geckoLhsNames(s.Lhs)
		if s.Op == Def {
			for _, name := range names {
				loopScope.declare(name.Value)
			}
			return
		}
		if s.Op == 0 && len(names) > 0 && p.geckoDecideLoopNames(names, geckoLhsTargets(s.Lhs), scope, loopScope) {
			s.Op = Def
		}
	default:
		p.geckoResolveStmt(init, loopScope)
	}
}

/**
 * geckoDecideLoopNames reports whether the names should be declared
 * for the loop. All of them must agree: every name already visible
 * means reuse, none visible means create. A mix, or a new name next
 * to a selector/index target that cannot be created, is an error
 * teaching the explicit declaration.
 */
func (p *parser) geckoDecideLoopNames(names []*Name, targets int, scope, loopScope *geckoScope) bool {
	plain := []*Name{}
	for _, name := range names {
		if name.Value != "_" {
			plain = append(plain, name)
		}
	}
	if len(plain) == 0 {
		return false
	}
	visible := 0
	for _, name := range plain {
		if scope.visible(name.Value) {
			visible++
		}
	}
	if visible == len(plain) {
		return false
	}
	if visible > 0 || targets > len(plain) {
		for _, name := range plain {
			if !scope.visible(name.Value) {
				p.syntaxErrorAt(name.Pos(), "for loop variable \""+name.Value+"\" is not declared, while the other loop targets are: declare it before the loop with 'var "+name.Value+" = ...', or use 'var' in the header to declare every loop variable")
			}
		}
		return false
	}
	for _, name := range plain {
		loopScope.declare(name.Value)
	}
	return true
}

// geckoLhsTargets counts assignment targets that are not the blank
// identifier, plain names and selector/index targets alike.
func geckoLhsTargets(lhs Expr) int {
	switch x := lhs.(type) {
	case *Name:
		if x.Value == "_" {
			return 0
		}
		return 1
	case *ListExpr:
		count := 0
		for _, elem := range x.ElemList {
			count += geckoLhsTargets(elem)
		}
		return count
	case nil:
		return 0
	default:
		return 1
	}
}

/**
 * geckoLowerRangeCalls rewrites the range(...) builtin to its runtime
 * helper. range(stop) counts 0, 1, ..., stop-1; range(start, stop)
 * counts from start; range(start, stop, step) steps by step, counting
 * down when step is negative. The result is a []int the caller owns,
 * so it composes like any slice: len, indexing, for (v of range(5)).
 * A declaration named range in the same file shadows the builtin.
 */
func (p *parser) geckoLowerRangeCalls(f *File) {
	shadowed := false
	Walk(f, &geckoRangeShadowCheck{shadowed: &shadowed})
	if shadowed {
		return
	}
	Walk(f, &geckoRangeRewriter{p: p})
}

type geckoRangeShadowCheck struct {
	shadowed *bool
}

func (v *geckoRangeShadowCheck) Visit(n Node) Visitor {
	switch d := n.(type) {
	case *FuncDecl:
		if d.Recv == nil && d.Name != nil && d.Name.Value == "range" {
			*v.shadowed = true
		}
	case *VarDecl:
		for _, name := range d.NameList {
			if name.Value == "range" {
				*v.shadowed = true
			}
		}
	case *ConstDecl:
		for _, name := range d.NameList {
			if name.Value == "range" {
				*v.shadowed = true
			}
		}
	case *AssignStmt:
		if d.Op == Def {
			for _, name := range geckoLhsNames(d.Lhs) {
				if name.Value == "range" {
					*v.shadowed = true
				}
			}
		}
	case *Field:
		if d.Name != nil && d.Name.Value == "range" {
			*v.shadowed = true
		}
	}
	return v
}

type geckoRangeRewriter struct {
	p *parser
}

func (v *geckoRangeRewriter) Visit(n Node) Visitor {
	call, ok := n.(*CallExpr)
	if !ok {
		return v
	}
	name, ok := call.Fun.(*Name)
	if !ok || name.Value != "range" {
		return v
	}
	if len(call.ArgList) < 1 || len(call.ArgList) > 3 || call.HasDots {
		v.p.syntaxErrorAt(call.Pos(), "range(...) takes 1 to 3 arguments: use range(stop), range(start, stop) or range(start, stop, step)")
		return v
	}
	name.Value = "_geckoRange"
	v.p.geckoUseRuntime = true
	return v
}

/**
 * geckoResolveUntypedParams replaces the inference sentinel that
 * whole-file inference did not claim: class and free-standing method
 * parameters and function-literal parameters, which the language
 * defines as any when unannotated. Without this pass the sentinel
 * reached the type checker as an undefined identifier.
 */
func geckoResolveUntypedParams(f *File) {
	Walk(f, &geckoUntypedResolver{})
}

type geckoUntypedResolver struct{}

func (v *geckoUntypedResolver) Visit(n Node) Visitor {
	if ft, ok := n.(*FuncType); ok {
		for _, field := range ft.ParamList {
			if field != nil && geckoTypeString(field.Type) == geckoUntypedParam {
				field.Type = NewName(field.Pos(), "any")
			}
		}
		for _, field := range ft.ResultList {
			if field != nil && strings.Contains(geckoTypeString(field.Type), geckoUntypedParam) {
				field.Type = NewName(field.Pos(), "any")
			}
		}
	}
	return v
}

/**
 * geckoApplyClassExports promotes an exported class to its source
 * spelling. The class declaration lowers to a private type name, so
 * without this pass an export written after the class left references
 * to the class name pointing at a type that does not exist, and the
 * type stayed private to its package either way. Renaming through
 * the name map also rewrites the generated receivers, constructor
 * body and parent embedding that mention the private name.
 */
func (p *parser) geckoApplyClassExports() {
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	for _, info := range p.geckoClassInfo {
		if info == nil {
			continue
		}
		if p.geckoExports[info.sourceName] || p.geckoExportedFields[info.sourceName] ||
			(p.geckoGraph != nil && p.geckoGraph.byClass[info.sourceName] != nil &&
				p.geckoGraph.byClass[info.sourceName].Exported) {
			p.geckoNameMap[info.sourceName] = info.sourceName
			p.geckoNameMap[geckoLowerFirst(info.sourceName)] = info.sourceName
			info.typeName = info.sourceName
			info.id = info.typeName
			info.embedName = info.typeName
			info.exported = true
		}
	}
}

func geckoFuncTypeString(info *geckoCommonFunc) string {
	if info == nil || info.decl == nil || info.decl.Type == nil {
		return ""
	}
	parts := make([]string, 0, len(info.order))
	for i, name := range info.order {
		typ := info.params[name]
		if !geckoKnownType(typ) {
			typ = "any"
		}
		if info.variadic && i == len(info.order)-1 {
			typ = "..." + geckoElemType(typ)
		}
		parts = append(parts, typ)
	}
	out := "func(" + strings.Join(parts, ", ") + ")"
	if len(info.results) > 1 {
		return out + " (" + strings.Join(info.results, ", ") + ")"
	}
	result := info.result
	if result == "" && info.decl.Type.ResultList != nil && len(info.decl.Type.ResultList) > 0 {
		result = geckoTypeString(info.decl.Type.ResultList[0].Type)
	}
	if result == "" || result == geckoUntypedParam {
		return out
	}
	return out + " " + result
}

func geckoRebuildFuncTypes(ctx *geckoCommonCtx) {
	for _, info := range ctx.infos {
		ctx.funcs[info.name] = geckoFuncTypeString(info)
	}
}

/**
 * geckoCommonGraphContracts feeds common-mode inference the
 * contracts of the rest of the package and of imported packages
 * from their graphs: function and arrow-binding signatures,
 * typed globals and class method results. A call through a
 * package (lib.make(...)), a named import, a renamed import or a
 * sibling file then infers the same type a local call would,
 * instead of degrading the parameter or result it feeds to any.
 * A contract the graph cannot spell stays unknown and inference
 * does not guess.
 */
func (p *parser) geckoCommonGraphContracts(ctx *geckoCommonCtx) {
	if ctx.methods == nil {
		ctx.methods = make(map[string]string)
	}
	contract := func(graph *geckoPackageGraph, params, results []string) string {
		var ps, rs []string
		for _, param := range params {
			ps = append(ps, p.geckoGraphTypeIn(graph, param))
		}
		for _, result := range results {
			rs = append(rs, p.geckoGraphTypeIn(graph, result))
		}
		typ := "func(" + strings.Join(ps, ", ") + ")"
		if len(rs) == 1 {
			typ += " " + rs[0]
		} else if len(rs) > 1 {
			typ += " (" + strings.Join(rs, ", ") + ")"
		}
		return typ
	}
	collect := func(graph *geckoPackageGraph, qualifier string) {
		if graph == nil {
			return
		}
		for i := range graph.Funcs {
			fn := &graph.Funcs[i]
			name := p.geckoMemberSpelling(fn.Name, fn.Exported)
			typ := contract(graph, fn.Params, fn.Results)
			if qualifier == "" {
				if _, dup := ctx.funcs[name]; !dup {
					ctx.funcs[name] = typ
				}
			} else if fn.Exported {
				// Inference runs before name rewriting, so the
				// selector still carries the written spelling.
				ctx.pkgFuncs[qualifier+"."+name] = typ
				ctx.pkgFuncs[qualifier+"."+fn.Name] = typ
			}
		}
		for i := range graph.Globals {
			global := &graph.Globals[i]
			name := p.geckoMemberSpelling(global.Name, global.Exported)
			if len(global.Params) > 0 || len(global.Results) > 0 {
				typ := contract(graph, global.Params, global.Results)
				if qualifier == "" {
					if _, dup := ctx.funcs[name]; !dup {
						ctx.funcs[name] = typ
					}
				} else if global.Exported {
					ctx.pkgFuncs[qualifier+"."+name] = typ
					ctx.pkgFuncs[qualifier+"."+global.Name] = typ
				}
			} else if global.Type != "" && global.Type != "func" {
				typ := p.geckoGraphTypeIn(graph, global.Type)
				if qualifier == "" {
					if _, dup := ctx.globals[name]; !dup && geckoKnownType(typ) {
						ctx.globals[name] = typ
					}
				} else if global.Exported {
					ctx.pkgGlobals[qualifier+"."+name] = typ
					ctx.pkgGlobals[qualifier+"."+global.Name] = typ
				}
			}
		}
		for i := range graph.Classes {
			class := &graph.Classes[i]
			if qualifier != "" && !class.Exported {
				continue
			}
			for _, method := range class.Methods {
				if len(method.Results) != 1 {
					continue
				}
				name := p.geckoMemberSpelling(method.Name, method.Exported)
				typ := p.geckoGraphTypeIn(graph, method.Results[0])
				if !geckoKnownType(typ) {
					continue
				}
				for _, key := range []string{name, method.Name} {
					if prev, dup := ctx.methods[key]; dup && prev != typ {
						ctx.methods[key] = "any"
					} else if !dup {
						ctx.methods[key] = typ
					}
				}
			}
		}
	}
	collect(p.geckoGraph, "")
	seenPath := make(map[string]bool)
	for _, path := range p.geckoImportPaths {
		if seenPath[path] {
			continue
		}
		seenPath[path] = true
		graph := p.geckoGraphs[path]
		if graph == nil || graph == p.geckoGraph {
			continue
		}
		qualifier := p.geckoQualifierForPath(path)
		if qualifier == "" {
			continue
		}
		collect(graph, qualifier)
	}
	// Named imports bind the contract under the local name,
	// renamed or not.
	for local, backing := range p.geckoNamedImports {
		if typ, ok := ctx.pkgFuncs[backing]; ok {
			ctx.funcs[local] = typ
		}
		if typ, ok := ctx.pkgGlobals[backing]; ok {
			ctx.globals[local] = typ
		}
	}
}

func (p *parser) geckoInferCommonTypes(f *File) {
	ctx := &geckoCommonCtx{
		byName:     make(map[string]*geckoCommonFunc),
		funcs:      make(map[string]string),
		globals:    make(map[string]string),
		classes:    p.geckoClassTypes(),
		methods:    p.geckoMethodResults,
		pkgFuncs:   make(map[string]string),
		pkgGlobals: make(map[string]string),
		enums:      p.geckoEnumVariantTypes(),
	}
	p.geckoCommonGraphContracts(ctx)
	hasUntyped := false
	for _, decl := range f.DeclList {
		if vd, ok := decl.(*VarDecl); ok && len(vd.NameList) == 1 {
			if lit, ok := vd.Values.(*FuncLit); ok && lit.Type != nil && lit.Body != nil {
				/**
				 * A top-level arrow binding (export const Tts =
				 * (voz: string, prompt) => { ... }) infers its
				 * untyped parameters and result exactly like a
				 * function declaration of the same name.
				 */
				fn := new(FuncDecl)
				fn.pos = vd.Pos()
				fn.Name = vd.NameList[0]
				fn.Type = lit.Type
				fn.Body = lit.Body
				info := &geckoCommonFunc{decl: fn, name: fn.Name.Value, params: make(map[string]string)}
				for _, field := range fn.Type.ParamList {
					if field == nil || field.Name == nil {
						continue
					}
					name := field.Name.Value
					info.order = append(info.order, name)
					typ := geckoTypeString(field.Type)
					if typ == geckoUntypedParam {
						hasUntyped = true
						typ = ""
					}
					info.params[name] = typ
				}
				if fn.Type.ResultList != nil && len(fn.Type.ResultList) > 0 &&
					strings.Contains(geckoTypeString(fn.Type.ResultList[0].Type), geckoUntypedParam) {
					/**
					 * The arrow's result was guessed from untyped
					 * parameters at parse time; infer it for real
					 * from the body and call sites instead.
					 */
					fn.Type.ResultList = nil
				}
				if fn.Type.ResultList == nil {
					hasUntyped = true
				} else if len(fn.Type.ResultList) > 0 {
					for _, field := range fn.Type.ResultList {
						if field != nil {
							info.results = append(info.results, geckoTypeString(field.Type))
						}
					}
					if typ := geckoTypeString(fn.Type.ResultList[0].Type); typ != "" {
						info.result = typ
						info.explicit = true
					}
				}
				ctx.infos = append(ctx.infos, info)
				ctx.byName[info.name] = info
			}
			// Package-level vars (var counterN = 0) are visible inside
			// every function body during inference.
			typ := ""
			if vd.Type != nil {
				typ = geckoTypeString(vd.Type)
			} else if vd.Values != nil {
				if _, list := vd.Values.(*ListExpr); !list {
					typ = geckoExprType(vd.Values, ctx.globals, ctx)
				}
			}
			if geckoKnownType(typ) {
				ctx.globals[vd.NameList[0].Value] = typ
			}
			continue
		}
		fn, ok := decl.(*FuncDecl)
		if !ok || fn.Name == nil || fn.Body == nil || fn.Recv != nil || fn.Type == nil {
			continue
		}
		info := &geckoCommonFunc{decl: fn, name: fn.Name.Value, params: make(map[string]string)}
		for _, field := range fn.Type.ParamList {
			if field == nil || field.Name == nil {
				continue
			}
			name := field.Name.Value
			info.order = append(info.order, name)
			typ := geckoTypeString(field.Type)
			if typ == geckoUntypedParam {
				hasUntyped = true
				typ = ""
			}
			info.params[name] = typ
		}
		if fn.Type.ResultList == nil {
			/**
			 * A missing result list is inferred from return statements in
			 * common mode, even when every parameter is explicitly typed
			 * (func find(id: int) { return new User(...); return null }).
			 */
			hasUntyped = true
		}
		if fn.Type.ResultList != nil && len(fn.Type.ResultList) > 0 {
			for _, field := range fn.Type.ResultList {
				if field != nil {
					info.results = append(info.results, geckoTypeString(field.Type))
				}
			}
			if typ := geckoTypeString(fn.Type.ResultList[0].Type); typ != "" {
				info.result = typ
				info.explicit = true
			}
		}
		ctx.infos = append(ctx.infos, info)
		ctx.byName[info.name] = info
	}
	if !hasUntyped {
		return
	}
	geckoRebuildFuncTypes(ctx)

	for pass := 0; pass < 12; pass++ {
		before := make([]string, len(ctx.infos))
		for i, info := range ctx.infos {
			before[i] = geckoFuncTypeString(info)
		}
		for _, info := range ctx.infos {
			env := make(map[string]string)
			for name, typ := range ctx.globals {
				env[name] = typ
			}
			for name, typ := range info.params {
				if geckoKnownType(typ) {
					env[name] = typ
				}
			}
			v := &geckoInferVisitor{ctx: ctx, info: info, env: env}
			Walk(info.decl.Body, v)
			if !info.explicit && len(v.returns) > 0 {
				// Resolve per result position so multi-value returns
				// (return label, ok) infer each result independently.
				var resolved []string
				for _, typ := range v.returns {
					parts := strings.Split(typ, "\x00")
					if resolved == nil {
						resolved = make([]string, len(parts))
					}
					if len(parts) != len(resolved) {
						continue
					}
					for i, part := range parts {
						if part != "null" && !geckoKnownType(part) {
							continue
						}
						if resolved[i] == "" {
							resolved[i] = part
						} else if resolved[i] != part {
							// null/nil returns type as any; they must not
							// downgrade a concrete nullable result.
							if part == "null" && (strings.HasPrefix(resolved[i], "*") || strings.HasPrefix(resolved[i], "[]") || strings.HasPrefix(resolved[i], "map[") || strings.HasPrefix(resolved[i], "func(")) {
								continue
							}
							if resolved[i] == "null" && (strings.HasPrefix(part, "*") || strings.HasPrefix(part, "[]") || strings.HasPrefix(part, "map[") || strings.HasPrefix(part, "func(")) {
								resolved[i] = part
								continue
							}
							if joined := ctx.classes.join(resolved[i], part); joined != "" {
								resolved[i] = joined
								continue
							}
							resolved[i] = "any"
						}
					}
				}
				for i, typ := range resolved {
					if typ == "null" {
						resolved[i] = "any"
					}
				}
				complete := len(resolved) > 0
				for _, typ := range resolved {
					if typ == "" {
						complete = false
					}
				}
				if complete {
					info.results = resolved
					info.result = resolved[0]
				}
			}
		}
		geckoRebuildFuncTypes(ctx)
		unchanged := true
		for i, info := range ctx.infos {
			if geckoFuncTypeString(info) != before[i] {
				unchanged = false
				break
			}
		}
		if unchanged {
			break
		}
	}

	for _, info := range ctx.infos {
		fields := info.decl.Type.ParamList
		for i, field := range fields {
			if field == nil || field.Name == nil {
				continue
			}
			if geckoTypeString(field.Type) != geckoUntypedParam {
				continue // explicit type: inference must not rewrite it
			}
			typ := info.params[field.Name.Value]
			if !geckoKnownType(typ) {
				typ = "any"
			}
			if info.variadic && i == len(fields)-1 {
				dots := new(DotsType)
				dots.pos = field.Pos()
				dots.Elem = geckoTypeExpr(field.Pos(), geckoElemType(typ))
				field.Type = dots
			} else {
				field.Type = geckoTypeExpr(field.Pos(), typ)
			}
		}
		if info.decl.Type.ResultList == nil && len(info.results) > 0 {
			for _, typ := range info.results {
				info.decl.Type.ResultList = append(info.decl.Type.ResultList,
					geckoFieldNode(info.decl.Pos(), "", typ))
			}
		}
	}
}

/**
 * geckoWrapEvalArgs wraps each argument in an identity call so the
 * arguments evaluate strictly left to right. Function calls are evaluated
 * in lexical order, but a plain operand (a dereference, an index, a field
 * read) may be evaluated before an earlier argument's call: without the
 * wrapper, println(set(100), *i, set(7)) could read *i after set(7) ran.
 * The wrapper is the identity on any, so writer detection and null
 * normalization still happen in the print helpers, after evaluation.
 * A lone spread (println(xs...)) or lone call (println(pair()), which may
 * return several values) is left alone: there is no later argument whose
 * side effects could be observed early, and wrapping would break the
 * multi-value form.
 */
func geckoWrapEvalArgs(call *CallExpr) {
	if call.HasDots || len(call.ArgList) < 2 {
		return
	}
	for i, arg := range call.ArgList {
		pos := arg.Pos()
		wrapper := NewName(pos, "_geckoEvalArg")
		call.ArgList[i] = &CallExpr{Fun: wrapper, ArgList: []Expr{arg}, expr: expr{node: node{pos: pos}}}
	}
}

// geckoRoleForType maps a declared type spelling to a print role.
func geckoRoleForType(typ string) (geckoPrintRole, bool) {
	switch strings.TrimPrefix(typ, "...") {
	case "string":
		return geckoPrintString, true
	case "error":
		return geckoPrintErrorContext, true
	}
	return geckoPrintOutput, false
}

// geckoListIndex returns the position of call inside a ListExpr, or -1.
func geckoListIndex(list *ListExpr, call *CallExpr) int {
	for i, elem := range list.ElemList {
		if elem == Expr(call) {
			return i
		}
		if paren, ok := elem.(*ParenExpr); ok && paren.X == Expr(call) {
			return i
		}
	}
	return -1
}

// geckoResultTypes returns the result type spellings of the function
// enclosing the call, or nil when there is none.
func geckoResultTypes(parents []Node) []string {
	for i := len(parents) - 1; i >= 0; i-- {
		switch fn := parents[i].(type) {
		case *FuncDecl:
			if fn.Type == nil {
				return nil
			}
			return geckoFieldTypes(fn.Type.ResultList)
		case *FuncLit:
			if fn.Type == nil {
				return nil
			}
			return geckoFieldTypes(fn.Type.ResultList)
		}
	}
	return nil
}

/**
 * geckoStringish reports whether expr is visibly a string: a string
 * literal, a template (already lowered to concatenation or a Sprint
 * call), a quote/print call, or a name declared as string.
 */
func (v *geckoPrintVisitor) geckoStringish(expr Expr, parents []Node, pos Pos) bool {
	switch x := expr.(type) {
	case *BasicLit:
		return x.Kind == StringLit
	case *Name:
		typ, _ := v.lookupType(x.Value, parents, pos)
		return typ == "string"
	case *ParenExpr:
		return v.geckoStringish(x.X, parents, pos)
	case *Operation:
		return x.Op == Add && (v.geckoStringish(x.X, parents, pos) || v.geckoStringish(x.Y, parents, pos))
	case *CallExpr:
		if id, ok := x.Fun.(*Name); ok && geckoStringishBuiltinName(id.Value) {
			return true
		}
		if sel, ok := x.Fun.(*SelectorExpr); ok {
			if base, ok := sel.X.(*Name); ok && base.Value == "_geckoFmt" {
				return sel.Sel.Value == "Sprint" || sel.Sel.Value == "Sprintf"
			}
		}
	}
	return false
}

// geckoLhsType returns the declared type spelling of an assignment
// target, or "" when it cannot be read from this file.
func (v *geckoPrintVisitor) geckoLhsType(lhs Expr, parents []Node, pos Pos) string {
	switch x := lhs.(type) {
	case *Name:
		typ, _ := v.lookupType(x.Value, parents, pos)
		return typ
	case *SelectorExpr:
		return v.fieldTypes[x.Sel.Value]
	case *IndexExpr:
		// errs[i] = print(...) with errs declared []error: rejected.
		typ := v.geckoLhsType(x.X, parents, pos)
		if strings.HasPrefix(typ, "[]") {
			return typ[2:]
		}
		if strings.HasPrefix(typ, "map[") {
			if close := strings.Index(typ, "]"); close >= 0 {
				return typ[close+1:]
			}
		}
		return ""
	case *ParenExpr:
		return v.geckoLhsType(x.X, parents, pos)
	}
	return ""
}

/**
 * geckoPrintRoleOf decides which role a print/println call plays from
 * its syntactic context. The parser has no type information, so only
 * contexts whose destination type is spelled in the source pick the
 * string role; anything else keeps the historical output role returning
 * (int, error), which is also what a statement or a two-value
 * assignment expects. Ambiguous string positions name the destination
 * explicitly instead: print(string, ...).
 *
 * A context that spells an error destination is the removed idiom: it
 * records a diagnostic teaching error(...) / throw with a template in
 * pc.reject and lowers to the error constructor, so the diagnostic is
 * the only error the program reports.
 */
func (v *geckoPrintVisitor) geckoPrintRoleOf(pc *geckoPrintCall) geckoPrintRole {
	call := pc.call
	pos := call.Pos()
	name := "print"
	if id, ok := call.Fun.(*Name); ok {
		name = id.Value
	}
	rejectErrorContext := func() {
		pc.reject = name + "(...) does not build an error; use error(...) instead"
	}
	roleFor := func(typ string) (geckoPrintRole, bool) {
		role, ok := geckoRoleForType(typ)
		if ok && role == geckoPrintErrorContext {
			rejectErrorContext()
		}
		return role, ok
	}
	/**
	 * Explicit destination: print(string, ...) formats to a string.
	 * print(error, ...) is the removed idiom. A user declaration named
	 * string/error shadows the destination spelling.
	 */
	if len(call.ArgList) > 0 {
		if id, ok := call.ArgList[0].(*Name); ok && (id.Value == "string" || id.Value == "error") &&
			!v.declared(id.Value, pc.parents, pos) {
			call.ArgList = call.ArgList[1:]
			if id.Value == "string" {
				return geckoPrintString
			}
			pc.reject = name + "(error, ...) is not supported: " + name +
				" does not build an error; use error(...) instead"
			return geckoPrintErrorContext
		}
	}
	// Nearest structural parent, skipping parentheses.
	parents := pc.parents
	for len(parents) > 0 {
		if _, ok := parents[len(parents)-1].(*ParenExpr); ok {
			parents = parents[:len(parents)-1]
			continue
		}
		break
	}
	if len(parents) == 0 {
		return geckoPrintOutput
	}
	parent := parents[len(parents)-1]
	switch p := parent.(type) {
	case *ExprStmt:
		return geckoPrintOutput
	case *ReturnStmt:
		results := geckoResultTypes(pc.parents)
		if list, ok := p.Results.(*ListExpr); ok {
			if i := geckoListIndex(list, call); i >= 0 && i < len(results) {
				if role, ok := roleFor(results[i]); ok {
					return role
				}
			}
			return geckoPrintOutput
		}
		if len(results) == 1 {
			if role, ok := roleFor(results[0]); ok {
				return role
			}
		}
		// return println(w, x) forwarding the (int, error) pair, and
		// every other shape, keep the output role.
		return geckoPrintOutput
	case *AssignStmt:
		if p.Op != 0 {
			// msg += print(...) appends formatted text.
			if p.Op == Add && v.geckoLhsType(p.Lhs, pc.parents, pos) == "string" {
				return geckoPrintString
			}
			return geckoPrintOutput
		}
		if list, ok := p.Rhs.(*ListExpr); ok {
			i := geckoListIndex(list, call)
			if lhs, ok := p.Lhs.(*ListExpr); ok && i >= 0 && i < len(lhs.ElemList) {
				if role, ok := roleFor(v.geckoLhsType(lhs.ElemList[i], pc.parents, pos)); ok {
					return role
				}
			}
			return geckoPrintOutput
		}
		if _, ok := p.Lhs.(*ListExpr); ok {
			// n, err = println(w, x): the (int, error) pair.
			return geckoPrintOutput
		}
		if role, ok := roleFor(v.geckoLhsType(p.Lhs, pc.parents, pos)); ok {
			return role
		}
		return geckoPrintOutput
	case *VarDecl:
		if len(p.NameList) > 1 {
			return geckoPrintOutput
		}
		if role, ok := roleFor(geckoTypeString(p.Type)); ok {
			return role
		}
		if p.Type == nil {
			// var msg = print(...) formats to a string.
			return geckoPrintString
		}
		return geckoPrintOutput
	case *Operation:
		other := p.X
		if other == Expr(call) {
			other = p.Y
		}
		if (p.Op == Add || p.Op == Eql || p.Op == Neq) && other != nil &&
			v.geckoStringish(other, pc.parents, pos) {
			return geckoPrintString
		}
		return geckoPrintOutput
	case *CallExpr:
		// Argument position.
		if id, ok := p.Fun.(*Name); ok {
			switch id.Value {
			case "_geckoThrow":
				// throw print(...) is the removed idiom.
				pc.reject = "throw " + name + "(...) is not supported: " + name +
					" does not build an error; use throw `message: ${err}` or throw error(...) instead"
				return geckoPrintErrorContext
			case "panic":
				pc.reject = "panic(" + name + "(...)) is not supported: " + name +
					" does not build an error; use panic(error(...)) or throw a template string instead"
				return geckoPrintErrorContext
			case "print", "println", "quote", "input", "readLine", "inputInt", "parseInt", "string", "error":
				// Nested formatting, a string conversion, or the
				// message of the error constructor: format to text.
				return geckoPrintString
			}
			// A function declared in this file: its parameter type
			// at this position decides.
			if params, ok := v.funcParams[id.Value]; ok && params != nil {
				for i, arg := range p.ArgList {
					if arg == Expr(call) || (func() bool {
						paren, ok := arg.(*ParenExpr)
						return ok && paren.X == Expr(call)
					})() {
						j := i
						if j >= len(params) {
							j = len(params) - 1
						}
						if j >= 0 {
							if role, ok := roleFor(params[j]); ok {
								return role
							}
						}
					}
				}
			}
		}
		if sel, ok := p.Fun.(*SelectorExpr); ok {
			// A template interpolation or quote(...) formats the
			// value to text.
			if base, ok := sel.X.(*Name); ok && base.Value == "_geckoFmt" &&
				(sel.Sel.Value == "Sprint" || sel.Sel.Value == "Sprintf") {
				return geckoPrintString
			}
			/**
			 * errors.Is(err, target) / errors.As(err, &target) /
			 * errors.Join(errs...): the argument is an error by
			 * construction.
			 */
			if ((sel.Sel.Value == "Is" || sel.Sel.Value == "As") &&
				len(p.ArgList) > 0 && p.ArgList[0] == Expr(call)) ||
				(sel.Sel.Value == "Join" && func() bool {
					base, ok := sel.X.(*Name)
					return ok && base.Value == "errors"
				}()) {
				rejectErrorContext()
				return geckoPrintErrorContext
			}
			if params, ok := v.funcParams[sel.Sel.Value]; ok && params != nil {
				for i, arg := range p.ArgList {
					if arg == Expr(call) && i < len(params) {
						if role, ok := roleFor(params[i]); ok {
							return role
						}
					}
				}
			}
		}
		return geckoPrintOutput
	case *CompositeLit:
		// []error{print(...)} / map[string]error{...: print(...)}:
		// the element type is spelled in the literal.
		if role, ok := roleFor(geckoElemType(geckoTypeString(p.Type))); ok {
			return role
		}
		return geckoPrintOutput
	case *KeyValueExpr:
		if len(parents) >= 2 {
			if grand, ok := parents[len(parents)-2].(*CompositeLit); ok {
				if role, ok := roleFor(geckoElemType(geckoTypeString(grand.Type))); ok {
					return role
				}
			}
		}
		if key, ok := p.Key.(*Name); ok {
			if role, ok := roleFor(v.fieldTypes[key.Value]); ok {
				return role
			}
		}
		return geckoPrintOutput
	case *ListExpr:
		/**
		 * A list element whose container decides: return and
		 * assignment lists are handled by their own parents above
		 * only when the call is a direct element, so look through.
		 */
		if len(parents) >= 2 {
			switch grand := parents[len(parents)-2].(type) {
			case *ReturnStmt:
				results := geckoResultTypes(pc.parents)
				if i := geckoListIndex(p, call); i >= 0 && i < len(results) {
					if role, ok := roleFor(results[i]); ok {
						return role
					}
				}
			case *AssignStmt:
				if lhs, ok := grand.Lhs.(*ListExpr); ok {
					if i := geckoListIndex(p, call); i >= 0 && i < len(lhs.ElemList) {
						if role, ok := roleFor(v.geckoLhsType(lhs.ElemList[i], pc.parents, pos)); ok {
							return role
						}
					}
				}
			case *VarDecl:
				if role, ok := roleFor(geckoTypeString(grand.Type)); ok {
					return role
				}
				if grand.Type == nil {
					return geckoPrintString
				}
			}
		}
		return geckoPrintOutput
	}
	return geckoPrintOutput
}

/**
 * geckoTemplateRewrite binds every interpolation of a message template
 * to a temporary, in source order, so the value is evaluated once and
 * can join the error chain when it is itself an error. Only the
 * template shape the parser produces is rewritten: string literals,
 * concatenation, parentheses and the _geckoFmt Sprint/Sprintf leaves
 * an interpolation (or quote) lowers to. Anything else is an opaque
 * operand evaluated in place, and an error hidden inside it (for
 * example throw load(`failed: ${err}`)) contributes its text only;
 * pass it as an explicit cause to error(...) to keep the chain.
 */
type geckoTemplateRewrite struct {
	temps      []Stmt
	candidates []Expr
	next       int
}

func (r *geckoTemplateRewrite) bind(pos Pos, value Expr) Expr {
	name := "_geckoInterp" + strconv.Itoa(r.next)
	r.next++
	/**
	 * The identity wrapper gives the temporary the any type, so an
	 * interpolation that is null binds as a nil any instead of the
	 * invalid short declaration `_geckoInterp0 := nil`.
	 */
	wrapped := geckoCallNode(pos, NewName(pos, "_geckoEvalArg"), []Expr{value})
	r.temps = append(r.temps, geckoDefineNode(pos, name, wrapped))
	r.candidates = append(r.candidates, NewName(pos, name))
	return NewName(pos, name)
}

func (r *geckoTemplateRewrite) rewrite(expr Expr) Expr {
	switch x := expr.(type) {
	case *ParenExpr:
		x.X = r.rewrite(x.X)
		return x
	case *Operation:
		if x.Op == Add && x.Y != nil {
			x.X = r.rewrite(x.X)
			x.Y = r.rewrite(x.Y)
		}
		return x
	case *CallExpr:
		if name, ok := x.Fun.(*Name); ok && len(x.ArgList) == 1 &&
			(name.Value == "_geckoPrintArg" || name.Value == "_geckoEvalArg") {
			/**
			 * The null-normalizing wrapper around an interpolation:
			 * bind the value inside it, so an error there (including
			 * one nested in an inner template) still joins the chain
			 * instead of arriving as rendered text.
			 */
			x.ArgList[0] = r.bind(x.Pos(), r.rewrite(x.ArgList[0]))
			return x
		}
		sel, ok := x.Fun.(*SelectorExpr)
		if !ok || len(x.ArgList) == 0 {
			return x
		}
		base, ok := sel.X.(*Name)
		if !ok || base.Value != "_geckoFmt" ||
			(sel.Sel.Value != "Sprint" && sel.Sel.Value != "Sprintf") {
			return x
		}
		/**
		 * The interpolated value is the last argument; any earlier
		 * Sprintf arguments are the format and dynamic width or
		 * precision. A nested template rewrites inside first, so its
		 * own interpolations keep their causes.
		 */
		last := len(x.ArgList) - 1
		x.ArgList[last] = r.bind(x.Pos(), r.rewrite(x.ArgList[last]))
		return x
	}
	return expr
}

// geckoAnySlice builds a []any literal, or nil for no elements.
func geckoAnySlice(pos Pos, elems []Expr) Expr {
	if len(elems) == 0 {
		return NewName(pos, "nil")
	}
	typ := new(SliceType)
	typ.pos = pos
	typ.Elem = NewName(pos, "any")
	lit := new(CompositeLit)
	lit.pos = pos
	lit.Type = typ
	lit.ElemList = elems
	lit.Rbrace = pos
	return lit
}

/**
 * geckoErrorTemplateCall builds the error for a message template whose
 * interpolations were bound by geckoTemplateRewrite, plus any explicit
 * cause arguments, bound to temporaries in source order after the
 * interpolations.
 */
func geckoErrorTemplateCall(pos Pos, rw *geckoTemplateRewrite, message Expr, rest []Expr) Expr {
	body := append([]Stmt{}, rw.temps...)
	var restNames []Expr
	for _, arg := range rest {
		name := "_geckoInterp" + strconv.Itoa(rw.next)
		rw.next++
		// Same any-typed binding as bind: a null cause must compile
		// and then be dropped by the helper, not fail as `:= nil`.
		wrapped := geckoCallNode(pos, NewName(pos, "_geckoEvalArg"), []Expr{arg})
		body = append(body, geckoDefineNode(pos, name, wrapped))
		restNames = append(restNames, NewName(pos, name))
	}
	result := geckoCallNode(pos, NewName(pos, "_geckoErrorTemplate"), []Expr{
		message,
		geckoAnySlice(pos, rw.candidates),
		geckoAnySlice(pos, restNames),
	})
	body = append(body, geckoReturnNode(pos, result))
	return geckoClosure(pos, "error", body)
}

/**
 * geckoLowerErrorCall lowers the error(message, causes...) constructor.
 * It reports whether the call was lowered: a declaration named error
 * visible in this file shadows the constructor and keeps its meaning.
 */
func (v *geckoPrintVisitor) geckoLowerErrorCall(p *parser, pc geckoPrintCall) bool {
	call := pc.call
	pos := call.Pos()
	if v.shadowed("error", pc.parents, pos) {
		return false
	}
	if len(call.ArgList) == 0 {
		p.errorAt(pos, "error(...) requires a message; use error(`message`) or error(`message`, cause)")
		call.Fun = NewName(pos, "_geckoError")
		call.ArgList = []Expr{geckoStringLit("", pos)}
		return true
	}
	message := call.ArgList[0]
	if len(call.ArgList) == 1 && !v.geckoStringish(message, pc.parents, pos) {
		// error(err) / error(null) / error(SomeError(...)): the
		// conversion spelling, left exactly as written.
		return false
	}
	/**
	 * Causes are errors: a cause whose type is visibly not an error is
	 * a compile error, not text glued onto the message. A null cause
	 * is accepted and dropped by the helper; a cause of unknown or
	 * named type may implement error and is left to run time.
	 */
	for _, cause := range call.ArgList[1:] {
		if typ := v.geckoStaticType(cause, pc.parents, cause.Pos()); typ != "" {
			switch geckoPrimitiveCategory(typ) {
			case "error", "null", "any", "named", "pointer":
			default:
				p.errorAt(cause.Pos(), "error(...) cause must be an error, not "+typ+
					": interpolate it into the message or pass an error value")
			}
		}
	}
	if v.geckoStringish(message, pc.parents, pos) {
		rw := new(geckoTemplateRewrite)
		rewritten := rw.rewrite(message)
		if len(rw.candidates) > 0 {
			closure := geckoErrorTemplateCall(pos, rw, rewritten, call.ArgList[1:])
			*call = *closure.(*CallExpr)
			return true
		}
	}
	call.Fun = NewName(pos, "_geckoError")
	geckoWrapEvalArgs(call)
	return true
}

/**
 * geckoLowerThrowCall lowers a throw statement, parsed as a placeholder
 * _geckoThrow(value) call, to panic with the thrown value converted:
 * a string or template becomes an error (keeping an interpolated error
 * as cause), an error value is raised unchanged, and any other value
 * is raised as-is. The string/error decision for a value whose type is
 * not spelled in the source is made by _geckoThrowValue at run time,
 * so throw msg and throw load() behave like throw `message` when they
 * produce a string, and like throw err when they produce an error.
 */
func (v *geckoPrintVisitor) geckoLowerThrowCall(pc geckoPrintCall) {
	call := pc.call
	pos := call.Pos()
	call.Fun = NewName(pos, "panic")
	if len(call.ArgList) != 1 {
		return
	}
	arg := call.ArgList[0]
	if inner, ok := arg.(*CallExpr); ok {
		if id, ok := inner.Fun.(*Name); ok {
			switch id.Value {
			case "print", "println":
				// Rejected in geckoPrintRoleOf; lower to the error
				// constructor so no cascading type error follows.
				inner.Fun = NewName(inner.Pos(), "_geckoError")
				geckoWrapEvalArgs(inner)
				return
			case "error":
				// throw error(...) raises the constructed error;
				// the constructor lowering handles the call itself.
				if !v.shadowed("error", pc.parents, pos) {
					return
				}
			}
		}
	}
	if v.geckoStringish(arg, pc.parents, pos) {
		rw := new(geckoTemplateRewrite)
		rewritten := rw.rewrite(arg)
		if len(rw.candidates) > 0 {
			call.ArgList[0] = geckoErrorTemplateCall(pos, rw, rewritten, nil)
			return
		}
		call.ArgList[0] = geckoCallNode(pos, NewName(pos, "_geckoError"), []Expr{arg})
		return
	}
	call.ArgList[0] = geckoCallNode(pos, NewName(pos, "_geckoThrowValue"), []Expr{arg})
}

/**
 * geckoLowerPrints lowers print/println/quote/input calls, the
 * error(...) constructor and throw statements. It reports whether any
 * call was lowered (runtime helpers are needed) and whether the lowered
 * code references _geckoFmt directly (quote and templates only; print
 * and println go through the helpers, which import fmt themselves).
 */
/**
 * geckoValidateSprintfCalls checks each template format spec against the
 * interpolated value's static type, so `${"abc":05d}` is a compile error
 * instead of fmt's %!d(string=...) at run time. Dynamic width/precision
 * arguments must likewise be integers when their type is known. Specs
 * with explicit argument indexes are left to fmt: the value argument is
 * not necessarily the last one there.
 */
func (v *geckoPrintVisitor) geckoValidateSprintfCalls(p *parser) {
	for _, pc := range v.sprintfCalls {
		call := pc.call
		if len(call.ArgList) < 2 {
			continue
		}
		lit, ok := call.ArgList[0].(*BasicLit)
		if !ok || lit.Kind != StringLit {
			continue
		}
		format, err := strconv.Unquote(lit.Value)
		if err != nil || len(format) < 2 || format[0] != '%' ||
			strings.Contains(format, "[") {
			continue
		}
		spec := format[1:]
		verb := spec[len(spec)-1]
		if geckoValidateFormatSpec(spec, len(call.ArgList)-2) != "" {
			continue // already reported when the template was parsed
		}
		for _, arg := range call.ArgList[1 : len(call.ArgList)-1] {
			if typ := v.geckoStaticType(arg, pc.parents, arg.Pos()); typ != "" &&
				geckoPrimitiveCategory(typ) != "int" &&
				geckoPrimitiveCategory(typ) != "any" &&
				geckoPrimitiveCategory(typ) != "named" {
				p.errorAt(arg.Pos(), "invalid template format spec "+
					strconv.Quote(spec)+": dynamic width/precision must be an integer, not "+typ)
			}
		}
		value := call.ArgList[len(call.ArgList)-1]
		if typ := v.geckoStaticType(value, pc.parents, value.Pos()); typ != "" &&
			!geckoVerbAccepts(verb, typ) {
			p.errorAt(value.Pos(), "invalid template format spec "+
				strconv.Quote(spec)+": verb "+string([]byte{verb})+
				" does not accept "+typ)
		}
	}
}

func geckoLowerPrints(p *parser, f *File) (lowered, needsFmt bool) {
	v := &geckoPrintVisitor{p: p}
	v.geckoSeedGraphFieldTypes()
	Walk(f, v)
	v.geckoValidateSprintfCalls(p)
	if len(v.calls) == 0 && len(v.errorCalls) == 0 && len(v.throwCalls) == 0 {
		return false, false
	}

	for i := range v.calls {
		if id, ok := v.calls[i].call.Fun.(*Name); ok && (id.Value == "print" || id.Value == "println") {
			v.calls[i].role = v.geckoPrintRoleOf(&v.calls[i])
			if v.calls[i].reject != "" {
				p.errorAt(v.calls[i].call.Pos(), v.calls[i].reject)
			}
		}
	}
	/**
	 * The migrated runtime implementation spells panic as throw and
	 * cannot import the helpers the error conversion needs, so its
	 * throw stays plain panic. The path check keeps a user package
	 * that merely happens to be named runtime on the language rule
	 * unless it also lives in a src/runtime directory.
	 */
	runtimeImpl := f.PkgName != nil && f.PkgName.Value == "runtime" &&
		strings.Contains(p.file.Filename(), "/src/runtime/")
	for _, pc := range v.throwCalls {
		if runtimeImpl {
			pc.call.Fun = NewName(pc.call.Pos(), "panic")
			continue
		}
		v.geckoLowerThrowCall(pc)
		lowered = true
	}
	for _, pc := range v.errorCalls {
		if v.geckoLowerErrorCall(p, pc) {
			lowered = true
		}
	}

	name := NewName(f.PkgName.Pos(), "_geckoFmt")
	for _, pc := range v.calls {
		call := pc.call
		id, ok := call.Fun.(*Name)
		if !ok {
			continue
		}
		if !geckoPrintFamilyName(id.Value) {
			// Already consumed by throw lowering.
			continue
		}
		lowered = true
		switch id.Value {
		case "input", "readLine", "inputInt", "parseInt":
			/**
			 * The native input family: input(prompt?) is a line or a
			 * thrown EOF, readLine(prompt?) is the (string, error)
			 * pair, inputInt(prompt?) is an integer or a thrown EOF
			 * or invalid integer, and parseInt(text) is the
			 * (int, error) conversion. A declaration with one of
			 * these names in this file shadows the native, like
			 * quote. See _geckoInput and the gecko/input package.
			 */
			if v.shadowed(id.Value, pc.parents, id.Pos()) {
				continue
			}
			if id.Value == "parseInt" && len(call.ArgList) != 1 {
				p.errorAt(id.Pos(), "parseInt(...) requires exactly one argument: use parseInt(text)")
				if len(call.ArgList) == 0 {
					call.ArgList = []Expr{geckoStringLit("", id.Pos())}
				} else {
					call.ArgList = call.ArgList[:1]
				}
			}
			helper := "_geckoInput"
			switch id.Value {
			case "readLine":
				helper = "_geckoReadLine"
			case "inputInt":
				helper = "_geckoInputInt"
			case "parseInt":
				helper = "_geckoParseInt"
			}
			call.Fun = NewName(id.Pos(), helper)
			p.geckoUseInput = true
			geckoWrapEvalArgs(call)
			continue
		}
		if id.Value == "print" || id.Value == "println" {
			/**
			 * The parser has no type information, so whether the first
			 * argument is a writer is decided at run time by the helper,
			 * exactly like the bridge: a first argument implementing
			 * Write([]byte) (int, error) is the output target (os.Stdout,
			 * os.Stderr, a bytes.Buffer, an http.ResponseWriter, ...),
			 * even when it is the only argument. Anything else prints to
			 * stdout. See _geckoSplitWriter.
			 */
			helper := "_geckoPrint"
			switch pc.role {
			case geckoPrintString:
				helper = "_geckoSprint"
				if id.Value == "println" {
					helper = "_geckoSprintln"
				}
			case geckoPrintErrorContext:
				// Rejected above; the error constructor keeps the
				// rest of the program type-checking.
				helper = "_geckoError"
			default:
				if id.Value == "println" {
					helper = "_geckoPrintln"
				}
			}
			call.Fun = NewName(id.Pos(), helper)
			geckoWrapEvalArgs(call)
			continue
		}
		// quote(value) quotes one string value. A declaration named
		// quote in this file shadows the builtin, like error.
		if v.shadowed("quote", pc.parents, id.Pos()) {
			continue
		}
		if len(call.ArgList) != 1 {
			p.errorAt(id.Pos(), "quote(...) requires exactly one argument: use quote(value)")
			if len(call.ArgList) == 0 {
				call.ArgList = []Expr{geckoStringLit("", id.Pos())}
			} else {
				call.ArgList = call.ArgList[:1]
			}
		} else if typ := v.geckoStaticType(call.ArgList[0], pc.parents, id.Pos()); typ != "" {
			switch geckoPrimitiveCategory(typ) {
			case "string", "bytes", "error", "any", "named":
			default:
				p.errorAt(call.ArgList[0].Pos(),
					"quote(...) requires a string argument, not "+typ)
			}
		}
		needsFmt = true
		sel := new(SelectorExpr)
		sel.pos = id.Pos()
		sel.X = name
		// quote(x) is fmt.Sprintf("%q", x).
		sel.Sel = NewName(id.Pos(), "Sprintf")
		spec := geckoBasicLit(`"%q"`, id.Pos())
		call.ArgList = append([]Expr{spec}, call.ArgList...)
		call.Fun = sel
		for i := 1; i < len(call.ArgList); i++ {
			arg := call.ArgList[i]
			pos := arg.Pos()
			wrapper := NewName(pos, "_geckoPrintArg")
			call.ArgList[i] = &CallExpr{Fun: wrapper, ArgList: []Expr{arg}, expr: expr{node: node{pos: pos}}}
		}
	}
	return lowered, needsFmt
}

/**
 * geckoSwitchStmt parses a Gecko switch. Statements before the first case
 * clause run once before matching and are scoped to the whole switch, so
 * they lower to a block wrapping the switch statement.
 */
func (p *parser) geckoSwitchStmt() Stmt {
	s := new(SwitchStmt)
	s.pos = p.pos()

	s.Init, s.Tag, _ = p.header(_Switch)

	if !p.got(_Lbrace) {
		p.syntaxError("missing { after switch clause")
		p.advance(_Case, _Default, _Rbrace)
	}
	// stmtList stops at the first case/default, which is exactly the
	// pre-case statement sequence Gecko allows here.
	pre := p.stmtList()
	for p.tok != _EOF && p.tok != _Rbrace {
		s.Body = append(s.Body, p.caseClause())
	}
	s.Rbrace = p.pos()
	p.want(_Rbrace)
	p.geckoPopVarScope()

	if len(pre) == 0 {
		return s
	}
	block := geckoBlockNode(s.Pos(), append(pre, s))
	// Scope positions must be monotonic: the block ends where the
	// switch ends, not where it starts.
	block.Rbrace = s.Rbrace
	return block
}

/**
 * geckoSplitTopCommas splits s on commas that are not nested in brackets
 * or quotes. Template format specs use it for dynamic width/precision:
 * ${price:*.*f, width, 3}.
 */
func geckoSplitTopCommas(s string) []string {
	parts := []string{}
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote != '`' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

/**
 * geckoClosure wraps statements in an immediately invoked
 * func() resultType ("any" for null-safety lowering, the same shape
 * produced by the frontend's textual lowering, "error" for the
 * error constructor), so the body can return early.
 */
func geckoClosure(pos Pos, resultType string, body []Stmt) Expr {
	ft := new(FuncType)
	ft.pos = pos
	ft.ResultList = []*Field{{Type: NewName(pos, resultType), node: node{pos: pos}}}
	lit := &FuncLit{Type: ft, Body: &BlockStmt{List: body, Rbrace: pos, stmt: stmt{node: node{pos: pos}}}, expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	call := &CallExpr{Fun: lit, expr: expr{node: node{pos: pos}}}
	call.pos = pos
	return call
}

// geckoVoidClosure wraps statements in an immediately invoked func() with no
// results. It is the AST shape used by Gecko try/catch/finally lowering.
func geckoVoidClosure(pos Pos, body []Stmt) Expr {
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	lit := &FuncLit{Type: ft, Body: geckoBlockNode(pos, body), expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	return geckoCallNode(pos, lit, nil)
}

// geckoArrowLit builds a Go function literal from a Gecko `(params) => body`
// expression. Common-mode parameters are untyped in Gecko and become any.
func (p *parser) geckoArrowLit(pos Pos, parts []Expr, fields []*Field, results []*Field) Expr {
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	params := fields
	if params == nil {
		params = []*Field{}
		for _, part := range parts {
			name, ok := part.(*Name)
			if !ok {
				p.syntaxError("arrow parameter must be an identifier")
				continue
			}
			params = append(params, geckoFieldExpr(name.Pos(), name.Value, NewName(name.Pos(), geckoUntypedParam)))
		}
	}
	ft.ParamList = params
	paramTypes := make(map[string]string)
	for _, field := range params {
		if field != nil && field.Name != nil {
			paramTypes[field.Name.Value] = geckoTypeString(field.Type)
		}
	}

	var body *BlockStmt
	if p.tok == _Lbrace {
		ft.ResultList = results
		frame := p.geckoPushTryFrame(ft, false)
		body = p.funcBody()
		p.geckoPopTryFrame()
		inferred := geckoInferResult(body, paramTypes, nil, nil, p.geckoClassTypes())
		p.geckoFinishTryFrame(frame, body, inferred)
		if results == nil && ft.ResultList == nil {
			for _, typ := range geckoInferResults(body, paramTypes, nil, nil, p.geckoClassTypes()) {
				ft.ResultList = append(ft.ResultList, geckoFieldNode(pos, "", typ))
			}
		}
	} else {
		p.geckoPushVarScope()
		p.geckoDeclareFields(ft)
		oldExpected := p.geckoExpected
		if len(results) == 1 && results[0] != nil {
			p.geckoExpected = results[0].Type
		}
		x := p.expr()
		p.geckoExpected = oldExpected
		p.geckoPopVarScope()
		body = geckoBlockNode(pos, []Stmt{geckoReturnNode(x.Pos(), x)})
		if results != nil {
			ft.ResultList = results
		} else {
			ft.ResultList = []*Field{geckoFieldNode(pos, "", geckoExprResultType(x, paramTypes, nil, nil, p.geckoClassTypes()))}
		}
	}

	lit := &FuncLit{Type: ft, Body: body, expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	return lit
}

func geckoBinaryNode(pos Pos, op Operator, x, y Expr) *Operation {
	o := &Operation{Op: op, X: x, Y: y}
	o.pos = pos
	return o
}

func geckoDeferNode(pos Pos, call Expr) *CallStmt {
	s := new(CallStmt)
	s.pos = pos
	s.stmt.node.pos = pos
	s.Tok = Defer
	s.Call = call
	return s
}

/**
 * geckoThrowStmt parses Gecko's prefix `throw expr` as a placeholder
 * _geckoThrow(expr) call. geckoLowerThrowCall turns it into panic with
 * the value converted (a string becomes an error); keeping throw
 * distinct from a written panic(...) is what lets panic keep its
 * legacy meaning while throw gains the error conversion.
 */
func (p *parser) geckoThrowStmt() Stmt {
	pos := p.pos()
	p.next() // throw
	arg := p.expr()
	s := new(ExprStmt)
	s.pos = pos
	s.simpleStmt.stmt.node.pos = pos
	s.X = geckoCallNode(pos, NewName(pos, "_geckoThrow"), []Expr{arg})
	return s
}

/**
 * A geckoTryFrame is one enclosing function (declaration, literal, arrow,
 * class method or constructor) whose body is being parsed. A return inside
 * a try clause cannot return from the try closure directly: it assigns the
 * function's named results, records an action and returns from the
 * closure, and the statement after the try performs the real return once
 * catch and finally have run. The frame owns the result fields so the
 * transform can name them, or create them when the result type is inferred
 * from the body (common-mode functions, arrows and methods).
 */
type geckoTryFrame struct {
	ft          *FuncType // nil for a constructor
	ctor        bool
	known       bool // results were annotated, even when void
	named       bool // every annotated result already had a name
	placeholder bool // result fields were created for a try return
	nakedOnly   bool // placeholder came from a valueless return alone
	paramTypes  map[string]string
	classes     *geckoClassTypes
	id          int
}

func (p *parser) geckoPushTryFrame(ft *FuncType, ctor bool) *geckoTryFrame {
	p.geckoTryCounter++
	frame := &geckoTryFrame{ft: ft, ctor: ctor, id: p.geckoTryCounter, classes: p.geckoClassTypes()}
	if ft != nil {
		frame.known = ft.ResultList != nil
		frame.named = frame.known
		for _, field := range ft.ResultList {
			if field == nil || field.Name == nil || field.Name.Value == "_" {
				frame.named = false
			}
		}
		frame.paramTypes = make(map[string]string)
		for _, field := range ft.ParamList {
			if field != nil && field.Name != nil {
				frame.paramTypes[field.Name.Value] = geckoTypeString(field.Type)
			}
		}
	}
	p.geckoTryStack = append(p.geckoTryStack, frame)
	p.geckoPushVarScope()
	p.geckoDeclareFields(ft)
	return frame
}

func (p *parser) geckoPopTryFrame() {
	if len(p.geckoTryStack) > 0 {
		p.geckoTryStack = p.geckoTryStack[:len(p.geckoTryStack)-1]
	}
	p.geckoPopVarScope()
}

func (p *parser) geckoCurrentTryFrame() *geckoTryFrame {
	if len(p.geckoTryStack) == 0 {
		return nil
	}
	return p.geckoTryStack[len(p.geckoTryStack)-1]
}

/**
 * geckoEnsureResults names the frame's result fields and returns their
 * names for a return inside try with the given value expressions. Arity
 * mismatches are diagnosed here, in the same terms the compiler uses for
 * a return outside try, instead of leaking the closure's void signature.
 */
func (f *geckoTryFrame) geckoEnsureResults(p *parser, exprs []Expr, pos Pos) []string {
	if f.ft.ResultList == nil && f.known {
		// An annotated void result also has no result list; a value
		// returned from try must not be dropped in silence.
		if len(exprs) > 0 {
			p.errorAt(pos, "too many return values")
		}
		return nil
	}
	if f.ft.ResultList == nil {
		count := len(exprs)
		if count == 0 {
			count = 1
			f.nakedOnly = true
		} else {
			f.nakedOnly = false
		}
		f.placeholder = true
		for i := 0; i < count; i++ {
			typ := "any"
			if i < len(exprs) {
				typ = geckoExprResultType(exprs[i], f.paramTypes, nil, nil, f.classes)
			}
			name := "_geckoRet" + strconv.Itoa(f.id) + "_" + strconv.Itoa(i)
			f.ft.ResultList = append(f.ft.ResultList, geckoFieldNode(pos, name, typ))
		}
	} else if len(exprs) == 0 {
		if len(f.ft.ResultList) > 0 && !f.named && !f.placeholder {
			p.errorAt(pos, "not enough return values")
		}
	} else if len(exprs) != len(f.ft.ResultList) &&
		!(len(exprs) == 1 && len(f.ft.ResultList) > 1) {
		if len(exprs) > len(f.ft.ResultList) {
			p.errorAt(pos, "too many return values")
		} else {
			p.errorAt(pos, "not enough return values")
		}
	}
	names := make([]string, len(f.ft.ResultList))
	for i, field := range f.ft.ResultList {
		if field.Name == nil || field.Name.Value == "_" {
			name := "_geckoRet" + strconv.Itoa(f.id) + "_" + strconv.Itoa(i)
			field.Name = NewName(pos, name)
		}
		names[i] = field.Name.Value
	}
	return names
}

/**
 * geckoFinishTryFrame settles an inferred result after the body is parsed
 * and appends the naked return the compiler's missing-return analysis
 * cannot see through a terminating try. inferred is the result type the
 * caller read from ordinary returns in the body, or "".
 */
func (p *parser) geckoFinishTryFrame(frame *geckoTryFrame, body *BlockStmt, inferred string) {
	if frame == nil || frame.ctor || frame.ft == nil || body == nil {
		return
	}
	if frame.placeholder {
		if frame.nakedOnly && inferred == "" {
			/**
			 * Only a valueless return inside try: the function is
			 * void after all, and the generated naked return is
			 * already the right shape for it.
			 */
			frame.ft.ResultList = nil
			frame.placeholder = false
		} else if inferred != "" && len(frame.ft.ResultList) == 1 {
			current := geckoTypeString(frame.ft.ResultList[0].Type)
			if current == "any" {
				frame.ft.ResultList[0].Type = geckoTypeExpr(body.Pos(), inferred)
			} else if current != inferred {
				frame.ft.ResultList[0].Type = NewName(body.Pos(), "any")
			}
		}
	}
	if len(frame.ft.ResultList) == 0 || len(body.List) == 0 {
		return
	}
	if _, ok := body.List[len(body.List)-1].(*ReturnStmt); ok {
		return
	}
	if p.geckoStmtListTerminates(body.List) &&
		p.geckoStmtListNeedsTryReturn(body.List) {
		for i, field := range frame.ft.ResultList {
			if field.Name == nil || field.Name.Value == "_" {
				name := "_geckoRet" + strconv.Itoa(frame.id) + "_" + strconv.Itoa(i)
				field.Name = NewName(body.Rbrace, name)
			}
		}
		body.List = append(body.List, geckoReturnNode(body.Rbrace, nil))
	}
}

/**
 * geckoStmtListTerminates reports whether a statement list certainly
 * returns or throws, conservatively: only shapes the try lowering itself
 * produces or plainly sees are counted.
 */
func (p *parser) geckoStmtListTerminates(list []Stmt) bool {
	for _, stmt := range list {
		if p.geckoStmtTerminates(stmt) {
			return true
		}
	}
	return false
}

func (p *parser) geckoStmtTerminates(stmt Stmt) bool {
	switch s := stmt.(type) {
	case *ReturnStmt:
		return true
	case *ExprStmt:
		if call, ok := s.X.(*CallExpr); ok {
			if id, ok := call.Fun.(*Name); ok &&
				(id.Value == "panic" || id.Value == "_geckoThrow") {
				return true
			}
		}
	case *BlockStmt:
		if p.geckoTerminatingTry[s] {
			return true
		}
		return p.geckoStmtListTerminates(s.List)
	case *IfStmt:
		if s.Else == nil {
			return false
		}
		return p.geckoStmtListTerminates(s.Then.List) &&
			p.geckoStmtTerminates(s.Else)
	case *LabeledStmt:
		return p.geckoStmtTerminates(s.Stmt)
	case *SwitchStmt:
		hasDefault := false
		for _, clause := range s.Body {
			if clause.Cases == nil {
				hasDefault = true
			}
			if !p.geckoStmtListTerminates(clause.Body) {
				return false
			}
		}
		return hasDefault && len(s.Body) > 0
	}
	return false
}

/**
 * geckoStmtListNeedsTryReturn reports whether the list's termination
 * depends on a terminating try, which the compiler's own missing-return
 * analysis cannot see through the closure. A body ending in panic or an
 * ordinary return needs no appended return.
 */
func (p *parser) geckoStmtListNeedsTryReturn(list []Stmt) bool {
	for _, stmt := range list {
		if p.geckoStmtTerminates(stmt) && p.geckoStmtNeedsTryReturn(stmt) {
			return true
		}
	}
	return false
}

func (p *parser) geckoStmtNeedsTryReturn(stmt Stmt) bool {
	switch s := stmt.(type) {
	case *BlockStmt:
		if p.geckoTerminatingTry[s] {
			return true
		}
		return p.geckoStmtListNeedsTryReturn(s.List)
	case *IfStmt:
		return s.Else != nil &&
			(p.geckoStmtListNeedsTryReturn(s.Then.List) ||
				p.geckoStmtNeedsTryReturn(s.Else))
	case *LabeledStmt:
		return p.geckoStmtNeedsTryReturn(s.Stmt)
	case *SwitchStmt:
		for _, clause := range s.Body {
			if p.geckoStmtListNeedsTryReturn(clause.Body) {
				return true
			}
		}
	}
	return false
}

type geckoTryScope struct {
	kind  string // for, switch, select or block
	label string
}

type geckoTryAction struct {
	code int
	stmt Stmt // executed after the try closure: return, break, continue or goto
}

/**
 * A geckoTryTransform rewrites the control flow that escapes one try
 * statement. An escaping return/break/continue/goto becomes: assign the
 * results (for return), record the action, return from the closure. The
 * generated block after the closure then performs the recorded action in
 * the enclosing function, loop or switch, after catch and finally ran.
 * Branches whose target is inside the same clause, and everything inside
 * a nested function literal, are left alone; a nested try has already
 * rewritten its own escapes into actions this transform then sees.
 */
type geckoTryTransform struct {
	p              *parser
	frame          *geckoTryFrame
	actionName     string
	finallyName    string
	actions        []geckoTryAction
	partLabels     map[string]bool
	otherLabels    map[string]bool
	inFinally      bool
	finallyEscaped bool
}

func (t *geckoTryTransform) escape(pos Pos, pre []Stmt, stmt Stmt) Stmt {
	code := len(t.actions) + 1
	t.actions = append(t.actions, geckoTryAction{code: code, stmt: stmt})
	list := append([]Stmt{}, pre...)
	if t.inFinally {
		t.finallyEscaped = true
		list = append(list, geckoAssignNode(pos,
			NewName(pos, t.finallyName), NewName(pos, "true")))
	}
	codeLit := &BasicLit{Value: strconv.Itoa(code), Kind: IntLit}
	codeLit.pos = pos
	list = append(list,
		geckoAssignNode(pos, NewName(pos, t.actionName), codeLit),
		geckoReturnNode(pos, nil))
	return geckoBlockNode(pos, list)
}

func (t *geckoTryTransform) transformReturn(s *ReturnStmt) Stmt {
	pos := s.Pos()
	if t.p.geckoGeneratedReturns[s] {
		// The action return of a nested try: its results were already
		// assigned there, so this try only records the escape again.
		return t.escape(pos, nil, s)
	}
	var exprs []Expr
	if s.Results != nil {
		if list, ok := s.Results.(*ListExpr); ok {
			exprs = list.ElemList
		} else {
			exprs = []Expr{s.Results}
		}
	}
	if t.frame == nil {
		t.p.errorAt(pos, "return inside try outside a function")
		return t.escape(pos, nil, geckoReturnNode(pos, nil))
	}
	if t.frame.ctor {
		if len(exprs) > 0 {
			t.p.errorAt(pos, "constructor cannot return a value")
		}
		return t.escape(pos, nil,
			geckoReturnNode(pos, NewName(pos, "_geckoThis")))
	}
	names := t.frame.geckoEnsureResults(t.p, exprs, pos)
	var pre []Stmt
	if len(exprs) == 1 && len(names) > 1 {
		lhs := &ListExpr{ElemList: make([]Expr, len(names))}
		lhs.pos = pos
		for i, name := range names {
			lhs.ElemList[i] = NewName(pos, name)
		}
		pre = append(pre, geckoAssignNode(pos, lhs, exprs[0]))
	} else {
		for i, expr := range exprs {
			if i >= len(names) {
				break
			}
			pre = append(pre, geckoAssignNode(pos, NewName(pos, names[i]), expr))
		}
	}
	return t.escape(pos, pre, geckoReturnNode(pos, nil))
}

func (t *geckoTryTransform) transformBranch(s *BranchStmt, scopes []geckoTryScope) Stmt {
	pos := s.Pos()
	label := ""
	if s.Label != nil {
		label = s.Label.Value
	}
	branch := func() Stmt {
		b := new(BranchStmt)
		b.pos = pos
		b.stmt.node.pos = pos
		b.Tok = s.Tok
		b.Label = s.Label
		return b
	}
	findLabel := func(kind string) bool {
		for _, scope := range scopes {
			if scope.label == label && (kind == "" || scope.kind == kind) {
				return true
			}
		}
		return false
	}
	hasKind := func(kinds ...string) bool {
		for _, scope := range scopes {
			for _, kind := range kinds {
				if scope.kind == kind {
					return true
				}
			}
		}
		return false
	}
	switch s.Tok {
	case _Break:
		if label != "" && findLabel("") {
			return s
		}
		if label == "" && hasKind("for", "switch", "select") {
			return s
		}
		return t.escape(pos, nil, branch())
	case _Continue:
		if label != "" && findLabel("for") {
			return s
		}
		if label == "" && hasKind("for") {
			return s
		}
		return t.escape(pos, nil, branch())
	case _Goto:
		if t.partLabels[label] {
			return s
		}
		if t.otherLabels[label] {
			t.p.errorAt(pos, "goto "+label+" crosses a try clause boundary")
			return t.escape(pos, nil, &EmptyStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}})
		}
		return t.escape(pos, nil, branch())
	case _Fallthrough:
		if hasKind("switch") {
			return s
		}
		t.p.errorAt(pos, "fallthrough inside try is not supported")
		return t.escape(pos, nil, &EmptyStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}})
	}
	return s
}

func (t *geckoTryTransform) transformList(list []Stmt, scopes []geckoTryScope) []Stmt {
	for i, stmt := range list {
		list[i] = t.transformStmt(stmt, scopes, "")
	}
	return list
}

func (t *geckoTryTransform) transformStmt(stmt Stmt, scopes []geckoTryScope, label string) Stmt {
	switch s := stmt.(type) {
	case *ReturnStmt:
		return t.transformReturn(s)
	case *BranchStmt:
		return t.transformBranch(s, scopes)
	case *BlockStmt:
		inner := scopes
		if label != "" {
			inner = append(append([]geckoTryScope{}, scopes...),
				geckoTryScope{kind: "block", label: label})
		}
		s.List = t.transformList(s.List, inner)
		return s
	case *IfStmt:
		s.Then.List = t.transformList(s.Then.List, scopes)
		if s.Else != nil {
			s.Else = t.transformStmt(s.Else, scopes, "")
		}
		return s
	case *ForStmt:
		inner := append(append([]geckoTryScope{}, scopes...),
			geckoTryScope{kind: "for", label: label})
		s.Body.List = t.transformList(s.Body.List, inner)
		return s
	case *SwitchStmt:
		inner := append(append([]geckoTryScope{}, scopes...),
			geckoTryScope{kind: "switch", label: label})
		for _, clause := range s.Body {
			clause.Body = t.transformList(clause.Body, inner)
		}
		return s
	case *SelectStmt:
		inner := append(append([]geckoTryScope{}, scopes...),
			geckoTryScope{kind: "select", label: label})
		for _, clause := range s.Body {
			clause.Body = t.transformList(clause.Body, inner)
		}
		return s
	case *LabeledStmt:
		s.Stmt = t.transformStmt(s.Stmt, scopes, s.Label.Value)
		return s
	}
	return stmt
}

// geckoCollectLabels lists the labels defined in one try clause, without
// descending into nested function literals.
func geckoCollectLabels(list []Stmt, labels map[string]bool) {
	for _, stmt := range list {
		switch s := stmt.(type) {
		case *LabeledStmt:
			labels[s.Label.Value] = true
			geckoCollectLabels([]Stmt{s.Stmt}, labels)
		case *BlockStmt:
			geckoCollectLabels(s.List, labels)
		case *IfStmt:
			geckoCollectLabels(s.Then.List, labels)
			if s.Else != nil {
				geckoCollectLabels([]Stmt{s.Else}, labels)
			}
		case *ForStmt:
			geckoCollectLabels(s.Body.List, labels)
		case *SwitchStmt:
			for _, clause := range s.Body {
				geckoCollectLabels(clause.Body, labels)
			}
		case *SelectStmt:
			for _, clause := range s.Body {
				geckoCollectLabels(clause.Body, labels)
			}
		}
	}
}

/**
 * geckoTryStmt lowers try/catch/finally to a deferred-recover closure. The
 * catch defer is registered after the finally defer so recover runs before
 * cleanup on LIFO defer order. Control flow escaping the clause (return,
 * break, continue, goto) is rewritten by geckoTryTransform into an action
 * performed after the closure, so finally runs on every exit path and no
 * branch ever crosses the closure boundary.
 */
func (p *parser) geckoTryStmt() Stmt {
	pos := p.pos()
	p.next() // try
	body := p.blockStmt("try clause")

	var catchBody *BlockStmt
	var catchName string
	if p.tok == _Name && p.lit == "catch" {
		p.next()
		p.want(_Lparen)
		if p.tok != _Name {
			p.syntaxError("expected catch variable")
		} else {
			name := p.name()
			catchName = name.Value
			if catchName == "_" {
				catchName = "_geckoErr"
			}
		}
		p.want(_Rparen)
		catchBody = p.blockStmt("catch clause")
	}

	var finallyBody *BlockStmt
	if p.tok == _Name && p.lit == "finally" {
		p.next()
		finallyBody = p.blockStmt("finally clause")
	}

	terminating := p.geckoStmtListTerminates(body.List) &&
		(catchBody == nil || p.geckoStmtListTerminates(catchBody.List))
	if finallyBody != nil && p.geckoStmtListTerminates(finallyBody.List) {
		terminating = true
	}

	p.geckoTryCounter++
	id := strconv.Itoa(p.geckoTryCounter)
	transform := &geckoTryTransform{
		p:           p,
		frame:       p.geckoCurrentTryFrame(),
		actionName:  "_geckoTryAction" + id,
		finallyName: "_geckoTryFinally" + id,
	}
	labels := map[string]bool{}
	geckoCollectLabels(body.List, labels)
	if catchBody != nil {
		geckoCollectLabels(catchBody.List, labels)
	}
	if finallyBody != nil {
		geckoCollectLabels(finallyBody.List, labels)
	}
	transformPart := func(list []Stmt, inFinally bool) []Stmt {
		part := map[string]bool{}
		geckoCollectLabels(list, part)
		other := map[string]bool{}
		for label := range labels {
			if !part[label] {
				other[label] = true
			}
		}
		transform.partLabels = part
		transform.otherLabels = other
		transform.inFinally = inFinally
		return transform.transformList(list, nil)
	}
	body.List = transformPart(body.List, false)
	if catchBody != nil {
		catchBody.List = transformPart(catchBody.List, false)
	}
	if finallyBody != nil {
		finallyBody.List = transformPart(finallyBody.List, true)
	}
	transform.inFinally = false

	list := []Stmt{}
	if finallyBody != nil {
		list = append(list, geckoDeferNode(pos, geckoVoidClosure(pos, finallyBody.List)))
	}
	if catchBody != nil {
		if catchName == "" {
			catchName = "_geckoErr"
		}
		init := geckoDefineNode(pos, catchName, geckoCallNode(pos, NewName(pos, "recover"), nil))
		cond := geckoBinaryNode(pos, Neq, NewName(pos, catchName), NewName(pos, "nil"))
		ifStmt := new(IfStmt)
		ifStmt.pos = pos
		ifStmt.stmt.node.pos = pos
		ifStmt.Init = init
		ifStmt.Cond = cond
		ifStmt.Then = catchBody
		list = append(list, geckoDeferNode(pos, geckoVoidClosure(pos, []Stmt{ifStmt})))
	}
	list = append(list, body.List...)

	call := &ExprStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}},
		X: geckoVoidClosure(pos, list)}
	call.pos = pos
	if len(transform.actions) == 0 && !terminating {
		return call
	}

	var block []Stmt
	if len(transform.actions) > 0 {
		/**
		 * A terminating try with no escape still needs the block
		 * below for its terminating mark, but no action variable:
		 * defining one would be declared and not used.
		 */
		zero := &BasicLit{Value: "0", Kind: IntLit}
		zero.pos = pos
		block = append(block, geckoDefineNode(pos, transform.actionName, zero))
	}
	if transform.finallyEscaped {
		block = append(block, geckoDefineNode(pos, transform.finallyName,
			NewName(pos, "false")))
		/**
		 * A return/break/continue in finally replaces an exception in
		 * flight. The wrapper recovers it only when the finally clause
		 * itself escaped; a throw from finally still propagates.
		 */
		recoverInit := geckoDefineNode(pos, "_geckoTryPanic"+id,
			geckoCallNode(pos, NewName(pos, "recover"), nil))
		cond := geckoBinaryNode(pos, AndAnd,
			geckoBinaryNode(pos, Neq, NewName(pos, "_geckoTryPanic"+id), NewName(pos, "nil")),
			geckoUnaryNode(pos, Not, NewName(pos, transform.finallyName)))
		panicStmt := &ExprStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}},
			X: geckoCallNode(pos, NewName(pos, "panic"),
				[]Expr{NewName(pos, "_geckoTryPanic"+id)})}
		ifStmt := new(IfStmt)
		ifStmt.pos = pos
		ifStmt.stmt.node.pos = pos
		ifStmt.Init = recoverInit
		ifStmt.Cond = cond
		ifStmt.Then = geckoBlockNode(pos, []Stmt{panicStmt})
		wrapped := geckoVoidClosure(pos, []Stmt{
			geckoDeferNode(pos, geckoVoidClosure(pos, []Stmt{ifStmt})),
			call,
		})
		wrappedStmt := &ExprStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}},
			X: wrapped}
		wrappedStmt.pos = pos
		block = append(block, wrappedStmt)
	} else {
		block = append(block, call)
	}
	for _, action := range transform.actions {
		if ret, ok := action.stmt.(*ReturnStmt); ok {
			if p.geckoGeneratedReturns == nil {
				p.geckoGeneratedReturns = make(map[*ReturnStmt]bool)
			}
			p.geckoGeneratedReturns[ret] = true
		}
		codeLit := &BasicLit{Value: strconv.Itoa(action.code), Kind: IntLit}
		codeLit.pos = pos
		ifStmt := new(IfStmt)
		ifStmt.pos = pos
		ifStmt.stmt.node.pos = pos
		ifStmt.Cond = geckoBinaryNode(pos, Eql,
			NewName(pos, transform.actionName), codeLit)
		ifStmt.Then = geckoBlockNode(pos, []Stmt{action.stmt})
		block = append(block, ifStmt)
	}
	result := geckoBlockNode(pos, block)
	result.Rbrace = pos
	if terminating {
		if p.geckoTerminatingTry == nil {
			p.geckoTerminatingTry = make(map[*BlockStmt]bool)
		}
		p.geckoTerminatingTry[result] = true
	}
	return result
}

func geckoDefineV(pos Pos, x Expr) *AssignStmt {
	s := new(AssignStmt)
	s.pos = pos
	s.simpleStmt.stmt.node.pos = pos
	s.Op = Def
	s.Lhs = NewName(pos, "_geckoV")
	s.Rhs = x
	if name, ok := x.(*Name); ok && name.Value == "nil" {
		/**
		 * `null ?? fallback`, `null?.name` and `null!` bind the null
		 * literal itself: the identity wrapper gives _geckoV the any
		 * type instead of the invalid `_geckoV := nil`.
		 */
		s.Rhs = geckoCallNode(pos, NewName(pos, "_geckoEvalArg"), []Expr{x})
	}
	return s
}

func geckoIfThen(pos Pos, cond Expr, then Stmt) *IfStmt {
	s := new(IfStmt)
	s.pos = pos
	s.stmt.node.pos = pos
	s.Cond = cond
	s.Then = &BlockStmt{List: []Stmt{then}, Rbrace: pos, stmt: stmt{node: node{pos: pos}}}
	return s
}

func geckoIsNilCall(pos Pos) Expr {
	return &CallExpr{
		expr:    expr{node: node{pos: pos}},
		Fun:     NewName(pos, "_geckoIsNil"),
		ArgList: []Expr{NewName(pos, "_geckoV")},
	}
}

// geckoCoalesce lowers `lhs ?? rhs` to a nil-checking closure.
func geckoCoalesce(pos Pos, lhs, rhs Expr) Expr {
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), geckoReturnNode(pos, rhs)),
		geckoReturnNode(pos, NewName(pos, "_geckoV")),
	}
	return geckoClosure(pos, "any", body)
}

/**
 * geckoOptChain lowers `lhs?.member...`, `lhs?.[index]` and
 * `lhs?.(args)` to a nil-short-circuiting closure.
 * The member expression already refers to the closure-local `_geckoV`.
 */
func geckoOptChain(pos Pos, lhs, member Expr) Expr {
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), geckoReturnNode(pos, NewName(pos, "nil"))),
		geckoReturnNode(pos, member),
	}
	return geckoClosure(pos, "any", body)
}

func geckoUnwrapPanic(pos Pos) Stmt {
	panicArg := geckoBasicLit(strconv.Quote("attempt to unwrap null"), pos)
	return &ExprStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}, X: &CallExpr{
		expr:    expr{node: node{pos: pos}},
		Fun:     NewName(pos, "panic"),
		ArgList: []Expr{panicArg},
	}}
}

// geckoUnwrap lowers a postfix `lhs!` to a nil-panicking closure.
func geckoUnwrap(pos Pos, lhs Expr) Expr {
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), geckoUnwrapPanic(pos)),
		geckoReturnNode(pos, &CallExpr{
			expr:    expr{node: node{pos: pos}},
			Fun:     NewName(pos, "_geckoUnwrap"),
			ArgList: []Expr{NewName(pos, "_geckoV")},
		}),
	}
	return geckoClosure(pos, "any", body)
}

/**
 * geckoUnwrapChain lowers `lhs!.member...`, `lhs![index]` and `lhs!()`
 * with the member chain inside the nil-checking closure, where _geckoV
 * still has the optional's static type. Lowering the unwrap alone would
 * produce an any, and a selector on any does not compile, so the chain
 * must be parsed against _geckoV exactly like an optional chain.
 */
func geckoUnwrapChain(pos Pos, lhs, member Expr) Expr {
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), geckoUnwrapPanic(pos)),
		geckoReturnNode(pos, member),
	}
	return geckoClosure(pos, "any", body)
}

// geckoTernary lowers `cond ? then : else` to a closure. The format-spec
// splitter in geckoSplitSpec keeps template colons out of the parser path.
func geckoTernary(pos Pos, cond, thenExpr, elseExpr Expr) Expr {
	return &CallExpr{
		expr:    expr{node: node{pos: pos}},
		Fun:     NewName(pos, "_geckoTernary"),
		ArgList: []Expr{cond, thenExpr, elseExpr},
	}
}

/**
 * geckoInputHelpers is the native input family, injected only into
 * files that call it (see geckoEnsureRuntimeHelpers). The line
 * contract itself lives in the gecko/input package, which owns the
 * shared buffered reader per source; these helpers add the prompt,
 * the reader-first-argument rule and the throwing forms.
 */
const geckoInputHelpers = `
// _geckoInputReader splits the native input arguments: a first
// argument implementing Read([]byte) (int, error) is the source
// (os.Stdin, a strings.Reader in a test, a connection) and the rest
// is the prompt, mirroring the print writer rule. Without one, the
// source is stdin, so input(reader) is how a test or a pipeline
// feeds a program without rewriting it.
func _geckoInputReader(args []any) (_geckoIO.Reader, []any) {
	if len(args) > 0 {
		if reader, ok := args[0].(_geckoIO.Reader); ok {
			return reader, args[1:]
		}
	}
	return _geckoOS.Stdin, args
}

// _geckoInputPrompt prints the prompt to stdout, formatted like print.
func _geckoInputPrompt(args []any) {
	for _, part := range args {
		_geckoOS.Stdout.WriteString(_geckoSprint(part))
	}
}

// _geckoReadLine is readLine(reader?, prompt?): the (string, error)
// pair. End of input before any byte is io.EOF, an empty Enter is
// ("", nil), and a read failure is returned as it is.
func _geckoReadLine(args ...any) (string, error) {
	reader, prompt := _geckoInputReader(args)
	_geckoInputPrompt(prompt)
	return _geckoInputPkg.ReadLine(reader)
}

// _geckoThrowInput raises a read failure as a thrown error: EOF
// wraps io.EOF so errors.Is tells it from a real read failure, and
// neither is ever a silent empty string.
func _geckoThrowInput(name string, err error) {
	if err == _geckoIO.EOF {
		panic(_geckoWrapError(name+": end of input", []error{err}))
	}
	panic(_geckoWrapError(name+": read failed", []error{err}))
}

// _geckoInput is input(reader?, prompt?): one line as a string, with
// only its terminator removed. EOF and read failures throw.
func _geckoInput(args ...any) string {
	line, err := _geckoReadLine(args...)
	if err != nil {
		_geckoThrowInput("input", err)
	}
	return line
}

// _geckoParseInt is parseInt(text): the (int, error) conversion.
func _geckoParseInt(text string) (int, error) {
	return _geckoInputPkg.ParseInt(text)
}

// _geckoInputInt is inputInt(reader?, prompt?): one line parsed as a
// decimal integer. EOF, a read failure and a line that is not an
// integer all throw, each saying which it was.
func _geckoInputInt(args ...any) int {
	line, err := _geckoReadLine(args...)
	if err != nil {
		_geckoThrowInput("inputInt", err)
	}
	value, err := _geckoInputPkg.ParseInt(line)
	if err != nil {
		panic(_geckoWrapError("inputInt", []error{err}))
	}
	return value
}
`

/**
 * geckoEnsureRuntimeHelpers injects the reflection helpers used by lowered
 * null-safety expressions. They come from a small auxiliary parser so the
 * compiler never needs a generated Go file on disk.
 */
func geckoEnsureRuntimeHelpers(p *parser, f *File) {
	/**
	 * Helpers are injected per file, so their names carry a per-file
	 * suffix: two files of one package using print/ternary/null-safety
	 * would otherwise redeclare the same helpers.
	 */
	hash := uint32(2166136261)
	for _, c := range []byte(p.file.Filename()) {
		hash ^= uint32(c)
		hash *= 16777619
	}
	suffix := "_" + strconv.FormatUint(uint64(hash), 16)
	rewrites := make(map[string]string)
	for _, helper := range []string{
		"_geckoTernary", "_geckoIsNil", "_geckoUnwrap",
		"_geckoInput", "_geckoReadLine", "_geckoInputInt", "_geckoParseInt",
		"_geckoInputReader", "_geckoInputPrompt", "_geckoThrowInput",
		"_geckoSprint", "_geckoEvalArg", "_geckoPrintArg",
		"_geckoWriteTarget", "_geckoSplitWriter", "_geckoNormalizePrintArgs",
		"_geckoPrint", "_geckoPrintln", "_geckoSprintln",
		"_geckoWrappedError", "_geckoWrapError", "_geckoMakeError",
		"_geckoError", "_geckoErrorTemplate", "_geckoThrowValue",
		"_geckoRange",
	} {
		rewrites[helper] = helper + suffix
	}
	for _, decl := range f.DeclList {
		if fd, ok := decl.(*FuncDecl); ok && fd.Name != nil && fd.Name.Value == rewrites["_geckoIsNil"] {
			return
		}
	}
	Walk(f, &geckoNameRewriter{names: rewrites})
	/**
	 * The helpers are parsed as part of the user file so their positions have
	 * a real file base. //go:noinline keeps them out of unified export data,
	 * which otherwise loses the synthetic position base during inlining.
	 */
	/**
	 * The input helpers import gecko/input, so they are only injected
	 * into files that call the native input family: a standard library
	 * file using print must not gain an import that could cycle back
	 * into the packages gecko/input itself uses.
	 */
	helpers := "package geckohelpers\n\n" +
		"import _geckoHelperFmt \"fmt\"\n" +
		"import _geckoReflect \"reflect\"\n" +
		"import _geckoStrings \"strings\"\n"
	if p.geckoUseInput {
		helpers += "import _geckoIO \"io\"\n" +
			"import _geckoOS \"os\"\n" +
			"import _geckoInputPkg \"gecko/input\"\n"
	}
	helpers += `

//go:noinline
func _geckoTernary(cond bool, thenValue any, elseValue any) any {
	if cond {
		return thenValue
	}
	return elseValue
}

//go:noinline
func _geckoIsNil(v any) bool {
	if v == nil {
		return true
	}
	rv := _geckoReflect.ValueOf(v)
	switch rv.Kind() {
	case _geckoReflect.Chan, _geckoReflect.Func, _geckoReflect.Interface, _geckoReflect.Map, _geckoReflect.Ptr, _geckoReflect.Slice:
		return rv.IsNil()
	}
	return false
}

//go:noinline
func _geckoUnwrap(v any) any {
	if _geckoIsNil(v) {
		panic("attempt to unwrap null")
	}
	rv := _geckoReflect.ValueOf(v)
	if rv.Kind() == _geckoReflect.Ptr {
		return rv.Elem().Interface()
	}
	return v
}

// _geckoSprint is print in a string context: it formats exactly like
// print (null renders as "null") and writes nothing. A writer argument
// is a value here, not a destination: the role was decided by context.
func _geckoSprint(args ...any) string {
	_geckoNormalizePrintArgs(args)
	return _geckoHelperFmt.Sprint(args...)
}

// _geckoSprintln is println in a string context, trailing newline and
// operand spacing included, like fmt.Sprintln.
func _geckoSprintln(args ...any) string {
	_geckoNormalizePrintArgs(args)
	return _geckoHelperFmt.Sprintln(args...)
}

// _geckoWrappedError is the error built by the error constructor and
// by throwing a string. causes keeps the chain errors.Is/As walk,
// like %w.
type _geckoWrappedError struct {
	msg    string
	causes []error
}

func (e *_geckoWrappedError) Error() string { return e.msg }

func (e *_geckoWrappedError) Unwrap() []error { return e.causes }

// _geckoWrapError finishes an error message with its causes: a cause
// is appended to the message when the text does not already contain
// it, and kept in the chain either way.
func _geckoWrapError(msg string, causes []error) error {
	for _, cause := range causes {
		text := cause.Error()
		if msg == "" {
			msg = text
		} else if !_geckoStrings.Contains(msg, text) {
			msg += ": " + text
		}
	}
	return &_geckoWrappedError{msg: msg, causes: causes}
}

// _geckoMakeError builds an error from formatted values and causes.
// An argument that is itself an error is a cause, not a value. A nil
// error argument is dropped, so passing a possibly-nil cause is safe
// either way.
func _geckoMakeError(args []any) error {
	var values []any
	var causes []error
	for _, arg := range args {
		if arg == nil || _geckoIsNil(arg) {
			continue
		}
		if cause, ok := arg.(error); ok {
			causes = append(causes, cause)
			continue
		}
		values = append(values, arg)
	}
	_geckoNormalizePrintArgs(values)
	return _geckoWrapError(_geckoHelperFmt.Sprint(values...), causes)
}

// _geckoError is the error(message, causes...) constructor. A single
// error argument is that error unchanged and a single nil is nil, so
// the conversion spelling error(err) / error(null) keeps its meaning.
//
//go:noinline
func _geckoError(args ...any) error {
	if len(args) == 1 {
		if args[0] == nil {
			return nil
		}
		if err, ok := args[0].(error); ok {
			return err
		}
	}
	return _geckoMakeError(args)
}

// _geckoErrorTemplate builds the error for a message template.
// interpolated holds every interpolation value: one that is itself an
// error joins the chain as a cause, the rest only contributed text.
// rest holds the explicit arguments after the message, treated like
// _geckoMakeError arguments.
//
//go:noinline
func _geckoErrorTemplate(msg string, interpolated []any, rest []any) error {
	var causes []error
	for _, value := range interpolated {
		if cause, ok := value.(error); ok && cause != nil && !_geckoIsNil(cause) {
			causes = append(causes, cause)
		}
	}
	values := []any{msg}
	for _, arg := range rest {
		if arg == nil || _geckoIsNil(arg) {
			continue
		}
		if cause, ok := arg.(error); ok {
			causes = append(causes, cause)
			continue
		}
		values = append(values, arg)
	}
	_geckoNormalizePrintArgs(values)
	return _geckoWrapError(_geckoHelperFmt.Sprint(values...), causes)
}

// _geckoThrowValue converts a thrown value whose type is not spelled
// in the source: a string becomes an error, an error is raised
// unchanged, and any other value is raised as-is for catch.
//
//go:noinline
func _geckoThrowValue(value any) any {
	switch thrown := value.(type) {
	case string:
		return _geckoError(thrown)
	case error:
		return thrown
	}
	return value
}

// _geckoEvalArg is the identity. print/println/input arguments are
// wrapped in it at lowering time so each argument is a call and the
// arguments evaluate strictly left to right; see geckoWrapEvalArgs.
//
//go:noinline
func _geckoEvalArg(v any) any {
	return v
}

//go:noinline
func _geckoPrintArg(v any) any {
	if _geckoIsNil(v) {
		return "null"
	}
	return v
}

type _geckoWriteTarget interface {
	Write(p []byte) (int, error)
}

// _geckoSplitWriter implements the documented print/println writer rule,
// matching the bridge: when the first argument implements
// Write([]byte) (int, error) it is the output target and the remaining
// arguments are the values; otherwise everything prints to stdout. This
// also applies to a lone writer argument, so println(w) writes just the
// newline to w; print a writer value itself by converting it first.
func _geckoSplitWriter(args []any) (_geckoWriteTarget, []any) {
	if len(args) > 0 {
		if w, ok := args[0].(_geckoWriteTarget); ok {
			return w, args[1:]
		}
	}
	return nil, args
}

func _geckoNormalizePrintArgs(args []any) {
	for i, arg := range args {
		args[i] = _geckoPrintArg(arg)
	}
}

//go:noinline
func _geckoPrint(args ...any) (int, error) {
	w, rest := _geckoSplitWriter(args)
	_geckoNormalizePrintArgs(rest)
	if w != nil {
		return _geckoHelperFmt.Fprint(w, rest...)
	}
	return _geckoHelperFmt.Print(rest...)
}

//go:noinline
func _geckoPrintln(args ...any) (int, error) {
	w, rest := _geckoSplitWriter(args)
	_geckoNormalizePrintArgs(rest)
	if w != nil {
		return _geckoHelperFmt.Fprintln(w, rest...)
	}
	return _geckoHelperFmt.Println(rest...)
}

// _geckoRange is the range(...) builtin: range(stop) counts from 0,
// range(start, stop) from start, and range(start, stop, step) steps
// by step, counting down for a negative step. The result is a fresh
// []int; a step of zero, or a count too large to materialize, panics
// instead of looping forever or exhausting memory silently.
//
//go:noinline
func _geckoRange(args ...int) []int {
	start, stop, step := 0, 0, 1
	switch len(args) {
	case 1:
		stop = args[0]
	case 2:
		start, stop = args[0], args[1]
	case 3:
		start, stop, step = args[0], args[1], args[2]
	default:
		panic("range(...) takes 1 to 3 arguments: use range(stop), range(start, stop) or range(start, stop, step)")
	}
	if step == 0 {
		panic("range(...) step cannot be zero")
	}
	values := []int{}
	for value := start; (step > 0 && value < stop) || (step < 0 && value > stop); value += step {
		if len(values) >= 1<<27 {
			panic("range(...) is too large to materialize as a slice")
		}
		values = append(values, value)
	}
	return values
}
`
	if p.geckoUseInput {
		helpers += geckoInputHelpers
	}
	var q parser
	helperSrc := strings.Repeat("\n", int(f.EOF.Line())+2) + helpers
	q.init(f.PkgName.Pos().Base(), strings.NewReader(helperSrc), func(error) {}, p.pragh, 0)
	q.next()
	hf := q.fileOrNil()
	if hf == nil {
		return
	}
	/**
	 * The helpers are parsed as part of the user file, so their imports
	 * went through the project's alias map: a project aliasing "strings"
	 * to a local package would silently rebind _geckoStrings. Pin the
	 * helper imports back to the standard library paths they name.
	 */
	for _, decl := range hf.DeclList {
		imp, ok := decl.(*ImportDecl)
		if !ok || imp.LocalPkgName == nil || imp.Path == nil {
			continue
		}
		switch imp.LocalPkgName.Value {
		case "_geckoIO":
			imp.Path.Value = `"io"`
		case "_geckoInputPkg":
			imp.Path.Value = `"gecko/input"`
		case "_geckoHelperFmt":
			imp.Path.Value = `"fmt"`
		case "_geckoOS":
			imp.Path.Value = `"os"`
		case "_geckoReflect":
			imp.Path.Value = `"reflect"`
		case "_geckoStrings":
			imp.Path.Value = `"strings"`
		}
	}
	Walk(hf, &geckoNameRewriter{names: rewrites})
	f.DeclList = append(f.DeclList, hf.DeclList...)
}

/**
 * geckoTemplateLit lowers a raw backtick string containing ${...} to string
 * concatenation and fmt calls, directly on the compiler AST. Each
 * interpolated value goes through _geckoPrintArg, the same normalization
 * print applies, so a null value renders as "null" in a template exactly
 * as it does in print(null) instead of fmt's <nil>.
 */
func (p *parser) geckoTemplateLit(lit *BasicLit) Expr {
	p.geckoUseFmt = true
	p.geckoUseRuntime = true
	body := lit.Value[1 : len(lit.Value)-1]
	parts := []Expr{}
	segment := 0

	for i := 0; i < len(body); {
		open := strings.Index(body[i:], "${")
		if open < 0 {
			break
		}
		open += i
		if open > segment {
			parts = append(parts, geckoStringLit(body[segment:open], lit.Pos()))
		}
		close, found := geckoTemplateClose(body, open+2)
		if !found {
			p.errorAt(geckoOffsetPos(lit, open+1), "unterminated template interpolation")
			return lit
		}
		inner := body[open+2 : close]
		exprSrc, spec, exprOff, specOff := geckoSplitSpec(inner)
		exprPos := geckoOffsetPos(lit, open+3+exprOff)
		x := p.geckoTemplateExpr(exprSrc, exprPos)
		// The interpolation position is the value's position, so a type
		// error inside it points into the template, not at its start.
		x = geckoCallNode(exprPos, NewName(exprPos, "_geckoPrintArg"), []Expr{x})
		fmtName := NewName(exprPos, "_geckoFmt")
		method := "Sprint"
		args := []Expr{x}
		if specOff >= 0 {
			method = "Sprintf"
			// Dynamic width/precision follow the spec, comma-separated:
			// ${price:*.*f, width, 3} is Sprintf("%*.*f", width, 3, price).
			fields := geckoSplitTopCommas(spec)
			specText := strings.TrimSpace(fields[0])
			specPos := geckoOffsetPos(lit, open+3+specOff)
			if msg := geckoValidateFormatSpec(specText, len(fields)-1); msg != "" {
				p.errorAt(specPos, msg)
				specText = "v"
			}
			format := geckoBasicLit(strconv.Quote("%"+specText), specPos)
			args = []Expr{format}
			for _, field := range fields[1:] {
				args = append(args, p.geckoTemplateExpr(field, specPos))
			}
			args = append(args, x)
		}
		sel := &SelectorExpr{expr: expr{node: node{pos: exprPos}}, X: fmtName, Sel: NewName(exprPos, method)}
		parts = append(parts, &CallExpr{expr: expr{node: node{pos: exprPos}}, Fun: sel, ArgList: args})
		i = close + 1
		segment = i
	}

	if len(parts) == 0 {
		return lit
	}
	if segment < len(body) {
		parts = append(parts, geckoStringLit(body[segment:], lit.Pos()))
	}
	result := parts[0]
	for _, part := range parts[1:] {
		op := &Operation{Op: Add, X: result, Y: part}
		op.pos = lit.Pos()
		result = op
	}
	return result
}

// geckoOffsetPos returns the source position of the byte at offset in a
// template literal's raw value, counting from the opening backtick.
func geckoOffsetPos(lit *BasicLit, offset int) Pos {
	line, col := lit.Pos().Line(), lit.Pos().Col()
	for i := 0; i < offset && i < len(lit.Value); i++ {
		if lit.Value[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return MakePos(lit.Pos().Base(), line, col)
}

/**
 * geckoValidateFormatSpec checks one template format spec (without the
 * leading '%') against the format grammar: flags, width, precision,
 * explicit argument indexes and one verb, with dynamic width/precision
 * stars matching the comma-separated arguments after the spec. It returns
 * the diagnostic message, or "" when the spec is valid. The frontend
 * reports the same malformed specs with a source frame; this is the
 * compiler's own check for sources that bypass the frontend, and the
 * verb-versus-type check happens later, where declared types are known.
 */
func geckoValidateFormatSpec(spec string, dynamic int) string {
	malformed := "invalid template format spec " + strconv.Quote(spec)
	if spec == "" {
		return "invalid template format spec: empty spec after ':'"
	}
	i := 0
	stars := 0
	parseIndex := func() bool {
		if i >= len(spec) || spec[i] != '[' {
			return true
		}
		j := i + 1
		value := 0
		for j < len(spec) && spec[j] >= '0' && spec[j] <= '9' {
			value = value*10 + int(spec[j]-'0')
			j++
		}
		if j == i+1 || j >= len(spec) || spec[j] != ']' ||
			value < 1 || value > dynamic+1 {
			return false
		}
		i = j + 1
		return true
	}
	for i < len(spec) && strings.ContainsRune("#0+- ", rune(spec[i])) {
		i++
	}
	parseStarOrDigits := func() bool {
		if !parseIndex() {
			return false
		}
		if i < len(spec) && spec[i] == '*' {
			stars++
			i++
			return true
		}
		for i < len(spec) && spec[i] >= '0' && spec[i] <= '9' {
			i++
		}
		return true
	}
	if !parseStarOrDigits() {
		return malformed
	}
	if i < len(spec) && spec[i] == '.' {
		i++
		if !parseStarOrDigits() {
			return malformed
		}
	}
	if !parseIndex() {
		return malformed
	}
	if i != len(spec)-1 {
		return malformed
	}
	verb := spec[i]
	if verb == 'w' {
		return "invalid template format spec " + strconv.Quote(spec) +
			": the w verb has no template spelling; interpolate the cause or pass it as a cause argument to error(...)"
	}
	if !strings.ContainsRune("vTtbcdoOqUxXeEfFgGsp", rune(verb)) {
		return "invalid template format spec " + strconv.Quote(spec) +
			": unknown verb " + strconv.Quote(string([]byte{verb}))
	}
	if stars != dynamic {
		noun := "dynamic arguments"
		if stars == 1 {
			noun = "dynamic argument"
		}
		return "invalid template format spec " + strconv.Quote(spec) +
			": requires " + strconv.Itoa(stars) + " " + noun +
			" after the spec, found " + strconv.Itoa(dynamic)
	}
	return ""
}

func geckoBasicLit(value string, pos Pos) *BasicLit {
	b := &BasicLit{Value: value, Kind: StringLit}
	b.pos = pos
	return b
}

func geckoStringLit(s string, pos Pos) *BasicLit {
	return geckoBasicLit(strconv.Quote(s), pos)
}

// geckoTemplateClose finds the closing } of an interpolation, ignoring braces
// inside quoted strings and nested expressions.
func geckoTemplateClose(s string, start int) (int, bool) {
	depth := 0
	var quote byte
	for i := start; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '{', '[', '(':
			depth++
		case '}':
			if depth == 0 {
				return i, true
			}
			depth--
		case ')', ']':
			if depth > 0 {
				depth--
			}
		}
	}
	return 0, false
}

/**
 * geckoSplitSpec separates a format spec after a top-level colon. A ternary
 * colon is not a format spec; nested colons (slices, maps, templates) are
 * skipped by tracking bracket depth. The returned offsets locate the
 * trimmed expression and spec inside the interpolation for diagnostics;
 * specOff is -1 when there is no spec colon.
 */
func geckoSplitSpec(s string) (expr, spec string, exprOff, specOff int) {
	depth := 0
	var quote byte
	ternary := false
	trim := func(part string, off int) (string, int) {
		lead := len(part) - len(strings.TrimLeft(part, " \t\r\n"))
		return strings.TrimSpace(part), off + lead
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			if depth > 0 {
				depth--
			}
		case '?':
			if depth == 0 {
				ternary = true
			}
		case ':':
			if depth == 0 && !ternary {
				expr, exprOff = trim(s[:i], 0)
				spec, specOff = trim(s[i+1:], i+1)
				return expr, spec, exprOff, specOff
			}
		}
	}
	expr, exprOff = trim(s, 0)
	return expr, "", exprOff, -1
}

/**
 * geckoTemplateExpr parses one interpolation expression with a sub-parser
 * whose positions map back into the template. A malformed expression
 * (`${1 +}`) or trailing tokens (`${1 2}`) are one clear diagnostic at the
 * interpolation, with a placeholder value so the backend never sees a bad
 * expression node.
 */
func (p *parser) geckoTemplateExpr(src string, pos Pos) Expr {
	src = strings.TrimSpace(src)
	if src == "" {
		p.errorAt(pos, "empty template expression")
		return geckoStringLit("", pos)
	}
	var firstErr error
	var q parser
	q.init(p.file, strings.NewReader(src), func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}, nil, 0)
	// Map the sub-parser's (1,1)-based positions onto the interpolation.
	q.base = NewLineBase(MakePos(p.file, 1, 1), p.file.Filename(), p.file.trimmed,
		pos.RelLine(), pos.RelCol())
	/**
	 * The interpolation is part of the enclosing file and scope: class
	 * constructors, named imports and the method receiver must resolve
	 * the same way they do outside the template.
	 */
	q.geckoClasses = p.geckoClasses
	q.geckoClassInfo = p.geckoClassInfo
	q.geckoMethodResults = p.geckoMethodResults
	q.geckoNamedImports = p.geckoNamedImports
	q.geckoReceiver = p.geckoReceiver
	q.geckoParent = p.geckoParent
	q.geckoExpected = p.geckoExpected
	q.next()
	x := q.expr()
	if q.geckoUseRuntime {
		p.geckoUseRuntime = true
	}
	if q.geckoUseInput {
		p.geckoUseInput = true
	}
	if q.geckoUseFmt {
		p.geckoUseFmt = true
	}
	if firstErr != nil {
		if e, ok := firstErr.(Error); ok {
			p.errorAt(e.Pos, "invalid template expression: "+e.Msg)
		} else {
			p.errorAt(pos, "invalid template expression: "+firstErr.Error())
		}
		return geckoStringLit("", pos)
	}
	if q.tok != _EOF && !(q.tok == _Semi && (q.lit == "EOF" || q.lit == "newline")) {
		what := q.lit
		if what == "" {
			what = q.tok.String()
		}
		p.errorAt(q.pos(), "invalid template expression: unexpected "+
			strconv.Quote(what)+" after expression")
		// Keep the parsed expression so names it uses do not cascade
		// into declared-and-not-used errors.
		if x != nil {
			return x
		}
		return geckoStringLit("", pos)
	}
	if x == nil {
		p.errorAt(pos, "invalid template expression")
		return geckoStringLit("", pos)
	}
	return x
}

/**
 * geckoClassInfo is one class known to the file being parsed, in
 * lowered names: Animal is the struct type animal, its constructor is
 * NewAnimal and Dog extends Animal records parent animal. A class of
 * another package is known through that package's graph: its type
 * spelling here is the qualified lib.Animal, its identity is the
 * canonical import path plus the class name, and its declarations
 * stay in its own package, where its dispatch slots and bind helper
 * are generated. The decl pointers let the inheritance pass
 * (gecko_inherit.go) add dispatch slots, bind them in constructors
 * and read method signatures after the whole file is known, when
 * children are visible too.
 */
type geckoClassInfo struct {
	id              string // canonical identity: type name here, or import path + "#" + class name
	sourceName      string
	typeName        string // spelling usable in this file: animal, Animal or lib.Animal
	ctorName        string
	pkgPath         string // canonical import path of the defining package, "" for this package
	qualifier       string // local package binding for an imported class, "" for this package
	embedName       string // embedded field name: animal, Animal
	parent          string // parent identity, resolved by the inheritance pass
	parentSource    string // parent as written: Animal or lib.Animal
	parentType      string // parent spelling usable in this file
	parentEmbed     string
	parentQual      string
	ctorParams      int
	ctorParamTypes  []string
	pos             Pos
	structDecl      *TypeDecl
	ctorDecl        *FuncDecl
	methods         []*FuncDecl
	methodSources   map[*FuncDecl]string // method decl -> name as written
	overrideMethods map[string]bool      // source names written with the override modifier
	fieldSources    map[string]string    // lowered field name -> name as written
	children        []*geckoClassInfo
	root            *geckoClassInfo
	hierarchy       bool
	open            bool // can be subclassed: has children here, or is exported
	exported        bool
	/**
	 * synthetic marks a class declared in another file, known only
	 * through a package graph: it has no declarations in this file,
	 * so helpers for it are generated where it is declared, not here.
	 */
	synthetic      bool
	file           string
	graph          *geckoPackageGraph
	graphFields    []geckoFieldInfo
	resultsUnknown map[string]bool
}

/**
 * geckoClassTypes is the class graph of one file in the form type
 * inference needs before the inheritance pass runs: constructor name to
 * class type, and class type to parent type ("" for a root, and a parent
 * declared in another file still appears by name).
 */
type geckoClassTypes struct {
	ctors   map[string]string
	parents map[string]string
	enums   map[string]string // Color.Red -> enum type spelling
}

func (p *parser) geckoClassTypes() *geckoClassTypes {
	classes := &geckoClassTypes{
		ctors:   make(map[string]string),
		parents: make(map[string]string),
		enums:   p.geckoEnumVariantTypes(),
	}
	for _, info := range p.geckoClassInfo {
		if info == nil {
			continue
		}
		classes.ctors[info.ctorName] = info.typeName
		classes.parents[info.typeName] = info.parent
	}
	return classes
}

// classPtr reads a "*Dog" or "*dog" spelling as the lowered class type
// name, or "" when the type is not a pointer to a class of this file.
func (c *geckoClassTypes) classPtr(typ string) string {
	if c == nil || !strings.HasPrefix(typ, "*") {
		return ""
	}
	name := geckoLowerFirst(strings.TrimSpace(strings.TrimPrefix(typ, "*")))
	if _, ok := c.parents[name]; ok {
		return name
	}
	return ""
}

/**
 * join returns the common base pointer type of two class pointer types:
 * join(*dog, *cat) is *animal when both extend Animal. It is "" when
 * either side is not a class pointer of this file or they share no
 * ancestor, leaving the caller to fall back to any.
 */
func (c *geckoClassTypes) join(a, b string) string {
	left, right := c.classPtr(a), c.classPtr(b)
	if left == "" || right == "" {
		return ""
	}
	ancestors := make(map[string]bool)
	for name := left; name != ""; name = c.parents[name] {
		if ancestors[name] {
			break
		}
		ancestors[name] = true
	}
	seen := make(map[string]bool)
	for name := right; name != ""; name = c.parents[name] {
		if seen[name] {
			break
		}
		seen[name] = true
		if ancestors[name] {
			return "*" + name
		}
	}
	return ""
}

type geckoNameRewriter struct {
	names map[string]string
}

func (v *geckoNameRewriter) Visit(n Node) Visitor {
	if name, ok := n.(*Name); ok {
		if replacement, ok := v.names[name.Value]; ok {
			name.Value = replacement
		}
	}
	return v
}

func geckoParseExportedFields(raw string) map[string]bool {
	if raw == "" {
		return nil
	}
	fields := make(map[string]bool)
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			fields[name] = true
		}
	}
	return fields
}

/**
 * geckoInGoroot reports whether filename is a standard-library source
 * inside the bundled goroot, where user-package environment context
 * (exported fields, package globals) must never apply.
 */
func geckoInGoroot(filename string) bool {
	slash := strings.ReplaceAll(filename, "\\", "/")
	if strings.Contains(slash, "/libexec/gecko/src/") ||
		strings.Contains(slash, "/libexec/gecko/goroot/src/") ||
		strings.Contains(slash, "/goroot/src/") {
		return true
	}
	goroot := strings.TrimSuffix(strings.ReplaceAll(os.Getenv("GOROOT"), "\\", "/"), "/")
	return goroot != "" && strings.HasPrefix(slash, goroot+"/src/")
}

/**
 * geckoEnvNamesForFile reads a driver-supplied name set scoped by
 * package directory: entries are "dir=name1,name2" separated by ';',
 * with dir relative to the staged work module ('.' for the root
 * package). A plain comma list without directories applies to every
 * file, which is how the direct compiler gate passes a single
 * package. Standard-library files get no names at all.
 */
func geckoEnvNamesForFile(raw string, filename string) map[string]bool {
	names := make(map[string]bool)
	if raw == "" || geckoInGoroot(filename) {
		return names
	}
	dir := geckoStagedDir(filename)
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if eq := strings.Index(entry, "="); eq >= 0 {
			entryDir := strings.TrimPrefix(entry[:eq], "./")
			if entryDir != dir && !strings.HasSuffix(dir, "/"+entryDir) {
				continue
			}
			entry = entry[eq+1:]
		}
		for name := range geckoParseExportedFields(entry) {
			names[name] = true
		}
	}
	return names
}

/**
 * geckoRewriteExportedFields mirrors the bridge's NameMap: fields exported by
 * another package keep their source spelling in Gecko but need Go's exported
 * spelling in the compiler AST. Identifiers with an explicit local mapping are
 * left alone.
 */
func geckoRewriteExportedFields(n Node, names map[string]string, exported map[string]bool) {
	if n == nil || len(exported) == 0 {
		return
	}
	rewrites := make(map[string]string)
	for name := range exported {
		if mapped, ok := names[name]; !ok || mapped == name {
			rewrites[name] = geckoTitle(name)
		}
	}
	Walk(n, &geckoNameRewriter{names: rewrites})
}

func geckoRewriteNames(n Node, names map[string]string) {
	if n == nil || len(names) == 0 {
		return
	}
	Walk(n, &geckoNameRewriter{names: names})
}

func geckoLowerFirst(name string) string {
	if name == "" {
		return name
	}
	return strings.ToLower(name[:1]) + name[1:]
}

/**
 * geckoMemberName is the compiled spelling of a class field or
 * method: the source spelling, unchanged. A PascalCase member is
 * therefore exported, like a shape field, so it can satisfy a
 * standard-library interface (Close, ServeHTTP, Error) and be seen
 * by encoding/json; a lowercase member stays private until an
 * export statement promotes it. Lowering PascalCase members also
 * poisoned the name map: defining Close() rewrote every selector
 * in the file, so an unrelated file.Close() became file.close().
 */
func geckoMemberName(name string) string {
	return name
}

func geckoCtorName(typeName string) string {
	if typeName == "" {
		return ""
	}
	return "New" + strings.ToUpper(typeName[:1]) + typeName[1:]
}

func geckoIsClassModifier(text string) bool {
	switch text {
	case "public", "private", "protected", "readonly", "override":
		return true
	}
	return false
}

/**
 * geckoExprTypeName is the written type of a field or constructor
 * parameter as a string, qualifier included: a promoted field of
 * type *lib.Animal keeps its package, or the generated struct
 * field names a type that does not exist here.
 */
func geckoExprTypeName(x Expr) string {
	if typ := geckoTypeString(x); typ != "" {
		return typ
	}
	return "any"
}

func geckoMatchClose(s string, open, close byte) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func geckoSplitTypeList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := []string{}
	start, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

func geckoTypeExpr(pos Pos, name string) Expr {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "...") {
		t := new(DotsType)
		t.pos = pos
		t.expr.node.pos = pos
		t.Elem = geckoTypeExpr(pos, strings.TrimSpace(name[3:]))
		return t
	}
	if strings.HasPrefix(name, "*") {
		return geckoUnaryNode(pos, Mul, geckoTypeExpr(pos, strings.TrimSpace(strings.TrimPrefix(name, "*"))))
	}
	if strings.HasPrefix(name, "[]") {
		t := new(SliceType)
		t.pos = pos
		t.expr.node.pos = pos
		t.Elem = geckoTypeExpr(pos, strings.TrimSpace(strings.TrimPrefix(name, "[]")))
		return t
	}
	if strings.HasPrefix(name, "map[") {
		if end := geckoMatchClose(name[3:], '[', ']'); end >= 0 {
			key := strings.TrimSpace(name[4 : 3+end])
			value := strings.TrimSpace(name[3+end+1:])
			t := new(MapType)
			t.pos = pos
			t.Key = geckoTypeExpr(pos, key)
			t.Value = geckoTypeExpr(pos, value)
			return t
		}
	}
	for _, prefix := range []string{"chan<- ", "<-chan ", "chan "} {
		if strings.HasPrefix(name, prefix) {
			t := new(ChanType)
			t.pos = pos
			t.Elem = geckoTypeExpr(pos, strings.TrimSpace(strings.TrimPrefix(name, prefix)))
			switch prefix {
			case "chan<- ":
				t.Dir = SendOnly
			case "<-chan ":
				t.Dir = RecvOnly
			}
			return t
		}
	}
	if strings.HasPrefix(name, "func(") {
		if end := geckoMatchClose(name[4:], '(', ')'); end >= 0 {
			ft := new(FuncType)
			ft.pos = pos
			ft.expr.node.pos = pos
			for _, part := range geckoSplitTypeList(name[5 : 4+end]) {
				ft.ParamList = append(ft.ParamList, geckoFieldExpr(pos, "", geckoTypeExpr(pos, part)))
			}
			result := strings.TrimSpace(name[4+end+1:])
			if result != "" {
				if strings.HasPrefix(result, "(") && strings.HasSuffix(result, ")") {
					for _, part := range geckoSplitTypeList(result[1 : len(result)-1]) {
						ft.ResultList = append(ft.ResultList, geckoFieldExpr(pos, "", geckoTypeExpr(pos, part)))
					}
				} else {
					ft.ResultList = []*Field{geckoFieldExpr(pos, "", geckoTypeExpr(pos, result))}
				}
			}
			return ft
		}
	}
	if strings.HasPrefix(name, "[") {
		if end := geckoMatchClose(name, '[', ']'); end >= 0 {
			t := new(ArrayType)
			t.pos = pos
			t.Len = geckoIntLit(name[1:end], pos)
			t.Elem = geckoTypeExpr(pos, strings.TrimSpace(name[end+1:]))
			return t
		}
	}
	if at := strings.Index(name, "["); at > 0 && strings.HasSuffix(name, "]") {
		args := geckoSplitTypeList(name[at+1 : len(name)-1])
		var index Expr
		if len(args) == 1 {
			index = geckoTypeExpr(pos, args[0])
		} else {
			list := new(ListExpr)
			list.pos = pos
			list.expr.node.pos = pos
			for _, arg := range args {
				list.ElemList = append(list.ElemList, geckoTypeExpr(pos, arg))
			}
			index = list
		}
		t := new(IndexExpr)
		t.pos = pos
		t.expr.node.pos = pos
		t.X = geckoTypeExpr(pos, name[:at])
		t.Index = index
		return t
	}
	if at := strings.LastIndex(name, "."); at > 0 {
		return geckoSelectNode(pos, NewName(pos, name[:at]), name[at+1:])
	}
	return NewName(pos, name)
}

func geckoIntLit(value string, pos Pos) *BasicLit {
	b := &BasicLit{Value: value, Kind: IntLit}
	b.pos = pos
	return b
}

func geckoFieldExpr(pos Pos, name string, typ Expr) *Field {
	f := new(Field)
	f.pos = pos
	if name != "" {
		f.Name = NewName(pos, name)
	}
	f.Type = typ
	return f
}

func geckoFieldNode(pos Pos, name, typ string) *Field {
	return geckoFieldExpr(pos, name, geckoTypeExpr(pos, typ))
}

func geckoBlockNode(pos Pos, list []Stmt) *BlockStmt {
	b := new(BlockStmt)
	b.pos = pos
	b.stmt.node.pos = pos
	b.List = list
	b.Rbrace = pos
	return b
}

func geckoAssignNode(pos Pos, lhs, rhs Expr) *AssignStmt {
	s := new(AssignStmt)
	s.pos = pos
	s.simpleStmt.stmt.node.pos = pos
	s.Lhs = lhs
	s.Rhs = rhs
	return s
}

func geckoDefineNode(pos Pos, name string, rhs Expr) *AssignStmt {
	s := geckoAssignNode(pos, NewName(pos, name), rhs)
	s.Op = Def
	return s
}

func geckoSelectNode(pos Pos, x Expr, sel string) *SelectorExpr {
	return &SelectorExpr{expr: expr{node: node{pos: pos}}, X: x, Sel: NewName(pos, sel)}
}

func geckoCallNode(pos Pos, fun Expr, args []Expr) *CallExpr {
	return &CallExpr{expr: expr{node: node{pos: pos}}, Fun: fun, ArgList: args}
}

func geckoUnaryNode(pos Pos, op Operator, x Expr) *Operation {
	return &Operation{Op: op, X: x, expr: expr{node: node{pos: pos}}}
}

func geckoCompositeNode(pos Pos, typ string, elts []Expr) *CompositeLit {
	c := new(CompositeLit)
	c.pos = pos
	c.Type = NewName(pos, typ)
	c.ElemList = elts
	c.Rbrace = pos
	return c
}

func geckoReturnNode(pos Pos, x Expr) *ReturnStmt {
	s := new(ReturnStmt)
	s.pos = pos
	s.stmt.node.pos = pos
	s.Results = x
	return s
}

func geckoFuncDeclNode(pos Pos, name string, ft *FuncType, body *BlockStmt, recv *Field) *FuncDecl {
	if ft == nil {
		ft = new(FuncType)
		ft.pos = pos
	}
	ft.expr.node.pos = pos
	f := new(FuncDecl)
	f.pos = pos
	f.Name = NewName(pos, name)
	f.Type = ft
	f.Body = body
	f.Recv = recv
	return f
}

type geckoFieldAssign struct {
	field string
	param string
	rhs   Expr
	pos   Pos
}

type geckoAssignCollector struct {
	receiver string
	out      []geckoFieldAssign
}

func (v *geckoAssignCollector) Visit(n Node) Visitor {
	if _, ok := n.(*FuncLit); ok {
		return nil
	}
	if as, ok := n.(*AssignStmt); ok {
		if sel, ok := as.Lhs.(*SelectorExpr); ok {
			if id, ok := sel.X.(*Name); ok && id.Value == v.receiver {
				param := ""
				if rhs, ok := as.Rhs.(*Name); ok {
					param = rhs.Value
				}
				v.out = append(v.out, geckoFieldAssign{field: sel.Sel.Value, param: param, rhs: as.Rhs, pos: as.Pos()})
			}
		}
	}
	return v
}

// geckoParentCtor is the constructor spelling of a parent class:
// NewAnimal in this package, lib.NewAnimal across packages.
func geckoParentCtor(qualifier, embed string) string {
	if qualifier == "" {
		return geckoCtorName(embed)
	}
	return qualifier + "." + geckoCtorName(embed)
}

func geckoRewriteSuper(body *BlockStmt, receiver, embed, qualifier string) bool {
	if body == nil || embed == "" {
		return false
	}
	found := false
	for i, stmt := range body.List {
		exprStmt, ok := stmt.(*ExprStmt)
		if !ok {
			continue
		}
		call, ok := exprStmt.X.(*CallExpr)
		if !ok {
			continue
		}
		id, ok := call.Fun.(*Name)
		if !ok || id.Value != "super" {
			continue
		}
		found = true
		lhs := geckoSelectNode(call.Pos(), NewName(call.Pos(), receiver), embed)
		ctor := geckoTypeExpr(call.Pos(), geckoParentCtor(qualifier, embed))
		rhs := geckoUnaryNode(call.Pos(), Mul, geckoCallNode(call.Pos(), ctor, call.ArgList))
		body.List[i] = geckoAssignNode(call.Pos(), lhs, rhs)
	}
	return found
}

type geckoReturnCollector struct {
	params  map[string]string
	fields  map[string]string
	results map[string]string
	classes *geckoClassTypes
	types   []string
	multi   [][]string
}

func geckoExprResultType(x Expr, params, fields, results map[string]string, classes *geckoClassTypes) string {
	switch x := x.(type) {
	case *BasicLit:
		switch x.Kind {
		case StringLit:
			return "string"
		case IntLit:
			return "int"
		case FloatLit:
			return "float64"
		case RuneLit:
			return "rune"
		}
	case *Name:
		if t, ok := params[x.Value]; ok {
			return t
		}
		if t, ok := fields[x.Value]; ok {
			return t
		}
		if x.Value == "true" || x.Value == "false" {
			return "bool"
		}
	case *SelectorExpr:
		if classes != nil {
			if t, ok := classes.enums[geckoTypeString(x)]; ok {
				return t
			}
		}
		if t, ok := fields[x.Sel.Value]; ok {
			return t
		}
	case *CallExpr:
		switch fun := x.Fun.(type) {
		case *Name:
			if classes != nil {
				if t, ok := classes.ctors[fun.Value]; ok {
					return "*" + t
				}
				if strings.HasPrefix(fun.Value, "_geckoNew") {
					return "*" + geckoLowerFirst(strings.TrimPrefix(fun.Value, "_geckoNew"))
				}
			}
			if t, ok := results[fun.Value]; ok {
				return t
			}
		case *SelectorExpr:
			if t, ok := results[fun.Sel.Value]; ok {
				return t
			}
		}
	case *Operation:
		if x.Op == And && x.Y == nil {
			return "*" + geckoExprResultType(x.X, params, fields, results, classes)
		}
		if x.Y != nil {
			switch x.Op {
			case Eql, Neq, Lss, Leq, Gtr, Geq, OrOr, AndAnd:
				return "bool"
			}
			if typ := geckoExprResultType(x.X, params, fields, results, classes); typ != "any" {
				return typ
			}
			return geckoExprResultType(x.Y, params, fields, results, classes)
		}
	}
	return "any"
}

func (v *geckoReturnCollector) Visit(n Node) Visitor {
	if _, ok := n.(*FuncLit); ok {
		return nil
	}
	if ret, ok := n.(*ReturnStmt); ok && ret.Results != nil {
		v.types = append(v.types, geckoExprResultType(ret.Results, v.params, v.fields, v.results, v.classes))
		if list, ok := ret.Results.(*ListExpr); ok {
			types := make([]string, 0, len(list.ElemList))
			for _, elem := range list.ElemList {
				types = append(types, geckoExprResultType(elem, v.params, v.fields, v.results, v.classes))
			}
			v.multi = append(v.multi, types)
		} else {
			v.multi = append(v.multi, []string{geckoExprResultType(ret.Results, v.params, v.fields, v.results, v.classes)})
		}
	}
	return v
}

func geckoInferResult(body *BlockStmt, params, fields, results map[string]string, classes *geckoClassTypes) string {
	if body == nil {
		return ""
	}
	v := &geckoReturnCollector{params: params, fields: fields, results: results, classes: classes}
	Walk(body, v)
	if len(v.types) == 0 {
		return ""
	}
	result := v.types[0]
	for _, typ := range v.types[1:] {
		if typ == result {
			continue
		}
		if joined := classes.join(result, typ); joined != "" {
			result = joined
			continue
		}
		return "any"
	}
	return result
}

/**
 * geckoInferResults infers every result position of a body whose
 * result list was omitted, the way an arrow infers its result: each
 * return contributes one type per position, positions that disagree
 * widen to any (or to the common class base), and a body with no
 * value return infers nothing. Returns of differing arity keep the
 * first arity; the type checker reports the mismatch.
 */
func geckoInferResults(body *BlockStmt, params, fields, results map[string]string, classes *geckoClassTypes) []string {
	if body == nil {
		return nil
	}
	v := &geckoReturnCollector{params: params, fields: fields, results: results, classes: classes}
	Walk(body, v)
	if len(v.multi) == 0 {
		return nil
	}
	out := make([]string, len(v.multi[0]))
	copy(out, v.multi[0])
	for _, types := range v.multi[1:] {
		if len(types) != len(out) {
			continue
		}
		for i, typ := range types {
			if typ == out[i] {
				continue
			}
			if joined := classes.join(out[i], typ); joined != "" {
				out[i] = joined
				continue
			}
			out[i] = "any"
		}
	}
	return out
}

func geckoFieldNames(list []*Field) map[string]string {
	out := make(map[string]string)
	for _, f := range list {
		if f != nil && f.Name != nil {
			out[f.Name.Value] = geckoExprTypeName(f.Type)
		}
	}
	return out
}

func geckoHasField(list []*Field, name string) bool {
	for _, f := range list {
		if f != nil && f.Name != nil && f.Name.Value == name {
			return true
		}
	}
	return false
}

// geckoClassParams parses constructor parameters, recording TypeScript-style
// parameter properties and defaulting untyped common-mode parameters to any.
func (p *parser) geckoClassParams() ([]*Field, []string, map[string]string) {
	params := []*Field{}
	promoted := []string{}
	types := make(map[string]string)
	p.want(_Lparen)
	for p.tok != _EOF && p.tok != _Rparen {
		isProperty := false
		for p.tok == _Name && geckoIsClassModifier(p.lit) {
			if p.lit == "override" {
				p.syntaxError("override is only valid on a method that overrides a parent method, not on a constructor parameter")
			} else {
				isProperty = true
			}
			p.next()
		}
		if p.tok != _Name {
			p.syntaxError("expected constructor parameter name")
			p.advance(_Comma, _Rparen)
			continue
		}
		name := p.name()
		typ := Expr(NewName(name.Pos(), "any"))
		if p.got(_Colon) {
			typ = p.type_()
		}
		params = append(params, geckoFieldExpr(name.Pos(), name.Value, typ))
		types[name.Value] = geckoExprTypeName(typ)
		if isProperty && name.Value != "_" {
			promoted = append(promoted, name.Value)
		}
		if p.tok != _Rparen && !p.got(_Comma) {
			p.syntaxError("expected , in constructor parameters")
			p.advance(_Comma, _Rparen)
		}
	}
	p.want(_Rparen)
	return params, promoted, types
}

/**
 * geckoNewExpr lowers `new Class(...)` to the generated constructor. A
 * class declared later in the file, or in another file of the package,
 * is not known yet at this point, so an unknown name becomes the
 * _geckoNewClass placeholder the inheritance pass resolves to the
 * constructor once every declaration is visible. `new(T)` with
 * parentheses is the builtin and keeps its meaning.
 */
func (p *parser) geckoNewExpr(pos Pos) Expr {
	if p.tok != _Name {
		// `new(T)` is Go's builtin, used for zero values of type parameters.
		return NewName(pos, "new")
	}
	name := p.name()
	if p.tok == _Dot {
		// new lib.Class(...) constructs an imported class through
		// its package constructor.
		p.next()
		if p.tok != _Name {
			p.syntaxError("expected a class name after '.' in new expression: use 'new lib.Class(...)'")
			return NewName(pos, "_geckoNew"+name.Value)
		}
		member := p.name()
		return geckoSelectNode(pos, name, geckoCtorName(geckoLowerFirst(member.Value)))
	}
	if backing, ok := p.geckoNamedImports[name.Value]; ok {
		parts := strings.Split(backing, ".")
		if len(parts) == 2 {
			original := name.Value
			if orig, ok := p.geckoNamedImportOrig[name.Value]; ok {
				original = orig
			}
			return geckoSelectNode(pos, NewName(pos, parts[0]),
				geckoCtorName(geckoLowerFirst(original)))
		}
	}
	if _, ok := p.geckoClasses[name.Value]; ok {
		return NewName(pos, geckoCtorName(geckoLowerFirst(name.Value)))
	}
	return NewName(pos, "_geckoNew"+name.Value)
}

// geckoClassDecl parses one Gecko class and emits the struct, constructor and
// method declarations the compiler would see for the frontend's Go output.
func (p *parser) geckoClassDecl() []Decl {
	pos := p.pos()
	p.next() // class
	if p.tok != _Name {
		p.syntaxError("expected class name")
		p.advance(_Semi, _Rbrace)
		return nil
	}
	name := p.name()
	typeName := geckoLowerFirst(name.Value)
	ctorName := geckoCtorName(typeName)
	parent := ""
	parentSource := ""
	parentQual := ""
	parentEmbed := ""
	if p.tok == _Name && p.lit == "extends" {
		p.next()
		if p.tok == _Name {
			parentName := p.name()
			parentSource = parentName.Value
			parent = geckoLowerFirst(parentName.Value)
			parentEmbed = parent
			if p.tok == _Dot {
				/**
				 * extends lib.Animal: an exported class of an
				 * imported package. The inheritance pass follows
				 * the package graph to prove it exists, is a class
				 * and is exported.
				 */
				p.next()
				member := ""
				if p.tok == _Name {
					member = p.name().Value
				} else {
					p.syntaxErrorAt(parentName.Pos(), "expected a class name after '.' in extends: use 'class "+name.Value+" extends "+parentSource+".Animal'")
				}
				parentQual = parentSource
				parentSource = parentSource + "." + member
				parent = parentQual + "." + member
				parentEmbed = member
			} else if backing, ok := p.geckoNamedImports[parentSource]; ok {
				/**
				 * extends Animal with Animal a named import: the
				 * parent is that package's class, embedded under
				 * its generated package alias.
				 */
				parts := strings.Split(backing, ".")
				if len(parts) == 2 {
					parentQual = parts[0]
					parent = backing
					parentEmbed = parts[1]
				}
			}
		}
	}

	if p.geckoClasses == nil {
		p.geckoClasses = make(map[string]string)
	}
	if p.geckoClassInfo == nil {
		p.geckoClassInfo = make(map[string]*geckoClassInfo)
	}
	if p.geckoMethodResults == nil {
		p.geckoMethodResults = make(map[string]string)
	}
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	info := &geckoClassInfo{
		id: typeName, sourceName: name.Value, typeName: typeName, ctorName: ctorName,
		embedName: typeName, parent: parent, parentSource: parentSource,
		parentType: parent, parentEmbed: parentEmbed, parentQual: parentQual,
		pos: pos, methodSources: make(map[*FuncDecl]string),
		fieldSources: make(map[string]string),
	}
	p.geckoClasses[name.Value] = typeName
	p.geckoClassInfo[name.Value] = info
	p.geckoClassInfo[typeName] = info
	p.geckoNameMap[name.Value] = typeName
	if parent != "" && parentQual == "" {
		/**
		 * The parent may be declared later in this file or in another
		 * file of the package; its source spelling still lowers to the
		 * struct type name wherever it is written as a type.
		 */
		p.geckoNameMap[geckoTitle(parent)] = parent
	}

	p.want(_Lbrace)
	fields := []*Field{}
	fieldTypes := make(map[string]string)
	methods := []*FuncDecl{}
	var ctorParams []*Field
	var promoted []string
	ctorParamTypes := make(map[string]string)
	var ctorBody *BlockStmt

	oldReceiver, oldParent, oldInCtor := p.geckoReceiver, p.geckoParent, p.geckoInCtor
	oldCurrentClass := p.geckoCurrentClass
	p.geckoCurrentClass = name.Value
	if parent != "" {
		var parentType Expr
		if parentQual != "" {
			parentType = geckoTypeExpr(pos, parentQual+"."+parentEmbed)
		} else {
			parentType = NewName(pos, geckoTitle(parent))
		}
		p.geckoShapeFields[name.Value] = append(p.geckoShapeFields[name.Value],
			&geckoShapeField{typ: parentType, embedded: true})
	}
	for p.tok != _EOF && p.tok != _Rbrace {
		if p.got(_Semi) {
			continue
		}
		isOverride := false
		for p.tok == _Name && geckoIsClassModifier(p.lit) {
			if p.lit == "override" {
				isOverride = true
			}
			p.next()
		}
		if p.tok != _Name {
			if p.tok == _Map || p.tok == _Type {
				/**
				 * map and type name types, so they stay hard in
				 * member position even though they may name a
				 * variable or function.
				 */
				p.syntaxError(p.lit + " is a keyword and cannot be a field or method name: rename the member, as in '" + p.lit + "Value'")
			} else {
				p.syntaxError("expected class member")
			}
			p.advance(_Semi, _Rbrace)
			continue
		}
		member := p.name()
		memberPos := member.Pos()

		if isOverride && member.Value == "constructor" {
			p.syntaxErrorAt(memberPos, "override is only valid on a method that overrides a parent method, not on the constructor")
		}
		if member.Value == "constructor" {
			ctorParams, promoted, ctorParamTypes = p.geckoClassParams()
			info.ctorParams = len(ctorParams)
			p.geckoReceiver = "_geckoThis"
			p.geckoParent = parent
			p.geckoInCtor = true
			if p.tok == _Lbrace {
				p.geckoPushTryFrame(nil, true)
				for _, field := range ctorParams {
					if field != nil && field.Name != nil {
						p.geckoDeclareVar(field.Name.Value, field.Type)
					}
				}
				ctorBody = p.funcBody()
				p.geckoPopTryFrame()
			}
			p.geckoInCtor = false
			continue
		}

		if p.got(_Colon) {
			if isOverride {
				p.syntaxErrorAt(memberPos, "override is only valid on a method that overrides a parent method, not on a field")
			}
			typ := p.type_()
			lower := geckoMemberName(member.Value)
			p.geckoNoteShapeField(name.Value, member.Value, typ)
			if lower != member.Value {
				p.geckoNoteShapeField(name.Value, lower, typ)
			}
			fields = append(fields, geckoFieldExpr(memberPos, lower, typ))
			info.fieldSources[lower] = member.Value
			fieldTypes[member.Value] = geckoExprTypeName(typ)
			if lower != member.Value {
				p.geckoNameMap[member.Value] = lower
			}
			continue
		}

		_, ft := p.funcType("")
		methodName := geckoMemberName(member.Value)
		if methodName != member.Value {
			p.geckoNameMap[member.Value] = methodName
		}
		paramTypes := geckoFieldNames(ft.ParamList)
		for field, typ := range paramTypes {
			fieldTypes[field] = typ
		}
		p.geckoReceiver = "_geckoThis"
		p.geckoParent = parent
		p.geckoInCtor = false
		var body *BlockStmt
		var frame *geckoTryFrame
		if p.tok == _Lbrace {
			frame = p.geckoPushTryFrame(ft, false)
			body = p.funcBody()
			p.geckoPopTryFrame()
		}
		result := geckoInferResult(body, paramTypes, fieldTypes, p.geckoMethodResults, p.geckoClassTypes())
		if frame != nil {
			p.geckoFinishTryFrame(frame, body, result)
			if result == "" && len(ft.ResultList) == 1 {
				result = geckoTypeString(ft.ResultList[0].Type)
			}
		}
		if result != "" && len(ft.ResultList) == 0 {
			ft.ResultList = []*Field{geckoFieldNode(memberPos, "", result)}
		}
		if result != "" {
			p.geckoMethodResults[methodName] = result
		}
		recvType := geckoUnaryNode(memberPos, Mul, NewName(memberPos, typeName))
		recv := geckoFieldExpr(memberPos, "_geckoThis", recvType)
		methodDecl := geckoFuncDeclNode(memberPos, methodName, ft, body, recv)
		info.methodSources[methodDecl] = member.Value
		if isOverride {
			if info.overrideMethods == nil {
				info.overrideMethods = make(map[string]bool)
			}
			info.overrideMethods[member.Value] = true
		}
		methods = append(methods, methodDecl)
	}
	p.want(_Rbrace)
	p.geckoReceiver, p.geckoParent, p.geckoInCtor = oldReceiver, oldParent, oldInCtor
	p.geckoCurrentClass = oldCurrentClass

	assignments := []geckoFieldAssign{}
	if ctorBody != nil {
		collector := &geckoAssignCollector{receiver: "_geckoThis"}
		Walk(ctorBody, collector)
		assignments = collector.out
	}
	assignedParams := make(map[string]bool)
	for _, assignment := range assignments {
		lower := geckoMemberName(assignment.field)
		if lower != assignment.field {
			p.geckoNameMap[assignment.field] = lower
		}
		assignedParams[assignment.param] = true
		if !geckoHasField(fields, lower) {
			typ := ctorParamTypes[assignment.param]
			if typ == "" || typ == geckoUntypedParam {
				/**
				 * A field created by assignment takes the type of
				 * what the constructor assigns: this.n = 0 is an
				 * int field, not any, so this.n++ type-checks.
				 */
				typ = geckoExprResultType(assignment.rhs, ctorParamTypes, fieldTypes, p.geckoMethodResults, p.geckoClassTypes())
			}
			if typ == "" || typ == geckoUntypedParam {
				typ = "any"
			}
			fields = append(fields, geckoFieldNode(assignment.pos, lower, typ))
			info.fieldSources[lower] = assignment.field
			fieldTypes[assignment.field] = typ
			p.geckoNoteShapeField(name.Value, assignment.field, geckoTypeExpr(assignment.pos, typ))
		}
	}
	for _, param := range promoted {
		if assignedParams[param] || param == "_" {
			continue
		}
		lower := geckoMemberName(param)
		if !geckoHasField(fields, lower) {
			typ := ctorParamTypes[param]
			if typ == "" {
				typ = "any"
			}
			fields = append(fields, geckoFieldNode(pos, lower, typ))
			info.fieldSources[lower] = param
			fieldTypes[param] = typ
			p.geckoNoteShapeField(name.Value, param, geckoTypeExpr(pos, typ))
		}
		if lower != param {
			p.geckoNameMap[param] = lower
		}
	}

	structType := new(StructType)
	structType.pos = pos
	structType.expr.node.pos = pos
	if parent != "" {
		structType.FieldList = append(structType.FieldList, geckoFieldNode(pos, "", parent))
	}
	structType.FieldList = append(structType.FieldList, fields...)
	typeDecl := new(TypeDecl)
	typeDecl.pos = pos
	typeDecl.Name = NewName(pos, typeName)
	typeDecl.Type = structType

	ctorType := new(FuncType)
	ctorType.pos = pos
	ctorType.expr.node.pos = pos
	ctorType.ParamList = ctorParams
	ctorType.ResultList = []*Field{geckoFieldNode(pos, "", "*"+typeName)}
	ctorBodyList := []Stmt{}
	ctorBodyList = append(ctorBodyList, geckoDefineNode(pos, "_geckoThis", geckoUnaryNode(pos, And, geckoCompositeNode(pos, typeName, nil))))
	hasSuper := false
	if ctorBody != nil {
		hasSuper = geckoRewriteSuper(ctorBody, "_geckoThis", parentEmbed, parentQual)
	}
	if parent != "" && !hasSuper {
		if info, ok := p.geckoClassInfo[parent]; ok && info.ctorParams == 0 {
			lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), parentEmbed)
			rhs := geckoUnaryNode(pos, Mul, geckoCallNode(pos, geckoTypeExpr(pos, geckoParentCtor(parentQual, parentEmbed)), nil))
			ctorBodyList = append(ctorBodyList, geckoAssignNode(pos, lhs, rhs))
		}
	}
	for _, param := range promoted {
		if assignedParams[param] || param == "_" {
			continue
		}
		lower := geckoMemberName(param)
		lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), lower)
		ctorBodyList = append(ctorBodyList, geckoAssignNode(pos, lhs, NewName(pos, lower)))
	}
	if ctorBody != nil {
		ctorBodyList = append(ctorBodyList, ctorBody.List...)
	}
	ctorBodyList = append(ctorBodyList, geckoReturnNode(pos, NewName(pos, "_geckoThis")))
	ctorDecl := geckoFuncDeclNode(pos, ctorName, ctorType, geckoBlockNode(pos, ctorBodyList), nil)

	info.structDecl = typeDecl
	info.ctorDecl = ctorDecl
	info.methods = methods
	decls := []Decl{typeDecl, ctorDecl}
	for _, method := range methods {
		decls = append(decls, method)
	}
	return decls
}

// geckoDerefExpected strips one leading pointer from an expected composite
// literal type. The frontend emits &T{...} for pointer expectations.
func geckoDerefExpected(typ Expr) (Expr, bool) {
	if typ == nil {
		return nil, false
	}
	if op, ok := typ.(*Operation); ok && op.Op == Mul && op.Y == nil {
		return op.X, true
	}
	return typ, false
}

func geckoArrayElement(typ Expr) Expr {
	base, _ := geckoDerefExpected(typ)
	switch t := base.(type) {
	case *ArrayType:
		return t.Elem
	case *SliceType:
		return t.Elem
	}
	return nil
}

func geckoMapParts(typ Expr) (Expr, Expr, bool) {
	base, _ := geckoDerefExpected(typ)
	if m, ok := base.(*MapType); ok {
		return m.Key, m.Value, true
	}
	return nil, nil, false
}

func geckoIsNamedType(typ Expr) bool {
	if typ == nil {
		return false
	}
	switch t := typ.(type) {
	case *Name, *SelectorExpr:
		return true
	case *Operation:
		if t.Op == Mul && t.Y == nil {
			return geckoIsNamedType(t.X)
		}
	}
	return false
}

/**
 * geckoInferredElem marks the element or value type of a shorthand
 * literal whose entries are class constructions: [new Dog(), new Cat()]
 * has no written element type, and only the inheritance pass, which
 * knows the whole class graph, can join the entries to their common
 * base. It never survives that pass.
 */
const geckoInferredElem = "__geckoInferredElem"

// geckoCtorLike reports whether x constructs a class of this file, in
// either the resolved NewDog form or the _geckoNewDog placeholder form.
func (p *parser) geckoCtorLike(x Expr) bool {
	call, ok := x.(*CallExpr)
	if !ok {
		return false
	}
	name, ok := call.Fun.(*Name)
	if !ok {
		return false
	}
	if strings.HasPrefix(name.Value, "_geckoNew") {
		return true
	}
	if p != nil {
		for _, info := range p.geckoClassInfo {
			if info != nil && info.ctorName == name.Value {
				return true
			}
		}
	}
	return false
}

func (p *parser) geckoInferTypeExpr(x Expr, pos Pos) Expr {
	switch x := x.(type) {
	case *BasicLit:
		switch x.Kind {
		case StringLit:
			return NewName(pos, "string")
		case IntLit:
			return NewName(pos, "int")
		case FloatLit:
			return NewName(pos, "float64")
		case RuneLit:
			return NewName(pos, "rune")
		case ImagLit:
			return NewName(pos, "complex128")
		}
	case *Name:
		if x.Value == "true" || x.Value == "false" {
			return NewName(pos, "bool")
		}
	case *Operation:
		if x.Op == And && x.Y == nil {
			return geckoUnaryNode(pos, Mul, p.geckoInferTypeExpr(x.X, pos))
		}
	case *CompositeLit:
		if x.Type != nil {
			return x.Type
		}
	case *SelectorExpr:
		if p != nil {
			if typ, ok := p.geckoEnumVariantTypes()[geckoTypeString(x)]; ok {
				return geckoTypeExpr(pos, typ)
			}
		}
	case *CallExpr:
		if p.geckoCtorLike(x) {
			name := x.Fun.(*Name).Value
			if strings.HasPrefix(name, "_geckoNew") {
				return geckoUnaryNode(pos, Mul, NewName(pos, geckoLowerFirst(strings.TrimPrefix(name, "_geckoNew"))))
			}
			for _, info := range p.geckoClassInfo {
				if info != nil && info.ctorName == name {
					return geckoUnaryNode(pos, Mul, NewName(pos, info.typeName))
				}
			}
		}
	}
	return NewName(pos, "any")
}

func geckoCompositeLit(pos Pos, typ Expr, elts []Expr, nkeys int, rbrace Pos) *CompositeLit {
	c := new(CompositeLit)
	c.pos = pos
	c.Type = typ
	c.ElemList = elts
	c.NKeys = nkeys
	c.Rbrace = rbrace
	return c
}

func geckoKeyValueNode(pos Pos, key, value Expr) *KeyValueExpr {
	kv := new(KeyValueExpr)
	kv.pos = pos
	kv.Key = key
	kv.Value = value
	return kv
}

func geckoStructTypeNode(pos Pos, fields []*Field) *StructType {
	st := new(StructType)
	st.pos = pos
	st.expr.node.pos = pos
	st.FieldList = fields
	return st
}

// geckoSingleArrayLiteral handles the unambiguous `[value]` form whose closing
// bracket has already been consumed.
func geckoSingleArrayLiteral(pos, rbrack Pos, first Expr, expected Expr) Expr {
	if !geckoExpectedArray(expected) {
		expected = nil
	}
	typ, pointer := geckoDerefExpected(expected)
	if typ == nil {
		elem := (*parser)(nil).geckoInferTypeExpr(first, pos)
		slice := new(SliceType)
		slice.pos = pos
		slice.expr.node.pos = pos
		slice.Elem = elem
		typ = slice
	}
	lit := geckoCompositeLit(pos, typ, []Expr{first}, 0, rbrack)
	if pointer {
		return geckoUnaryNode(pos, And, lit)
	}
	return lit
}

/**
 * geckoExpectedArray reports whether an expected type can type an
 * array shorthand literal. An expected type that is not an array or
 * slice (a call result type the literal merely feeds, say) must not
 * become the literal's type.
 */
func geckoExpectedArray(expected Expr) bool {
	typ, _ := geckoDerefExpected(expected)
	switch typ.(type) {
	case *SliceType, *ArrayType:
		return true
	}
	return false
}

/**
 * geckoExpectedBrace reports whether an expected type can type a
 * brace shorthand literal: a map, an array or slice with keyed
 * elements, a shape or a named type, never a primitive the literal
 * merely feeds.
 */
func geckoExpectedBrace(expected Expr) bool {
	typ, _ := geckoDerefExpected(expected)
	switch typ := typ.(type) {
	case *MapType, *ArrayType, *SliceType, *StructType, *InterfaceType, *SelectorExpr, *IndexExpr:
		return true
	case *Name:
		return !geckoBuiltinTypeName(typ.Value)
	}
	return false
}

// geckoEmptyArrayLiteral handles "[]" in a value position: the empty slice
// literal, typed by the expected type when the declaration supplies one.
func geckoEmptyArrayLiteral(pos, rbrack Pos, expected Expr) Expr {
	if !geckoExpectedArray(expected) {
		expected = nil
	}
	typ, pointer := geckoDerefExpected(expected)
	if typ == nil {
		slice := new(SliceType)
		slice.pos = pos
		slice.expr.node.pos = pos
		slice.Elem = NewName(pos, "any")
		typ = slice
	}
	lit := geckoCompositeLit(pos, typ, []Expr{}, 0, rbrack)
	if pointer {
		return geckoUnaryNode(pos, And, lit)
	}
	return lit
}

// geckoArrayLiteral parses [a, b, ...] in a value position and emits the
// backing slice or array composite literal.
func (p *parser) geckoArrayLiteral(pos Pos, first Expr) Expr {
	expected := p.geckoExpected
	if !geckoExpectedArray(expected) {
		expected = nil
	}
	elemExpected := geckoArrayElement(expected)
	elems := []Expr{}
	if first != nil {
		elems = append(elems, first)
	}
	for p.tok != _EOF && p.tok != _Rbrack {
		if p.got(_Comma) || p.got(_Semi) {
			continue
		}
		saved := p.geckoExpected
		p.geckoExpected = elemExpected
		elem := p.expr()
		p.geckoExpected = saved
		elems = append(elems, elem)
		if p.tok != _Rbrack && !p.got(_Comma) {
			p.syntaxError("expected , in shortcut array literal")
			p.advance(_Comma, _Rbrack)
		}
	}
	rbrack := p.pos()
	p.want(_Rbrack)

	typ, pointer := geckoDerefExpected(expected)
	if typ == nil {
		var elem Expr
		ctorElem := false
		for _, e := range elems {
			if p.geckoCtorLike(e) {
				ctorElem = true
			}
		}
		if ctorElem {
			elem = NewName(pos, geckoInferredElem)
		} else if len(elems) > 0 {
			elem = p.geckoInferTypeExpr(elems[0], pos)
		} else {
			elem = NewName(pos, "any")
		}
		slice := new(SliceType)
		slice.pos = pos
		slice.expr.node.pos = pos
		slice.Elem = elem
		typ = slice
	}
	lit := geckoCompositeLit(pos, typ, elems, 0, rbrack)
	if pointer {
		return geckoUnaryNode(pos, And, lit)
	}
	return lit
}

/**
 * geckoBraceLiteral parses {key: value, ...} in a value position. Literal
 * and expression keys (parenthesized, selector, index, call, binary, unary)
 * produce a map; identifier keys produce an anonymous struct unless the
 * declaration supplies a named type. Every iteration consumes at least one
 * token, including on error paths, so malformed input cannot loop forever:
 * advance() alone is not enough for that, because it stops at follow tokens
 * and statement keywords without consuming them.
 */
func (p *parser) geckoBraceLiteral(pos Pos) Expr {
	expected := p.geckoExpected
	if !geckoExpectedBrace(expected) {
		expected = nil
	}
	base, pointer := geckoDerefExpected(expected)
	keyExpected, valueExpected, expectedMap := geckoMapParts(base)
	expectedArray := geckoExpectedArray(base)
	if expectedArray {
		valueExpected = geckoArrayElement(base)
	}
	isMap := expectedMap
	elems := []Expr{}
	fields := []*Field{}
	var keyType, valueType Expr
	first := true

	for p.tok != _EOF && p.tok != _Rbrace {
		if p.got(_Comma) || p.got(_Semi) {
			continue
		}
		keyPos := p.pos()
		var key Expr
		var ident *Name
		keyName := ""
		wasName := false
		switch p.tok {
		case _Literal:
			key = p.oliteral()
			if p.tok != _Colon {
				// Expression key starting with a literal: {"a" + suffix: v}.
				saved := p.geckoExpected
				p.geckoExpected = nil
				key = p.binaryExpr(key, 0)
				p.geckoExpected = saved
				isMap = true
			}
		case _Name:
			wasName = true
			ident = p.name()
			keyName = ident.Value
			key = ident
			if p.tok != _Colon {
				/**
				 * Expression key starting with a name: {obj.Field: v},
				 * {keys[i]: v}, {name(): v}, {prefix + suffix: v}. A bare
				 * name followed by ':' stays an identifier key above.
				 */
				saved := p.geckoExpected
				p.geckoExpected = nil
				key = p.binaryExpr(p.pexpr(ident, true), 0)
				p.geckoExpected = saved
				wasName = false
				ident = nil
				keyName = ""
				isMap = true
			}
		case _Lparen, _Lbrack, _Lbrace, _Operator, _Star, _Arrow:
			/**
			 * Expression key: {(key): v}, {-1: v}, {[2]int{...}: v}.
			 * The colon after a parenthesized key is the key colon,
			 * not an arrow result annotation.
			 */
			saved := p.geckoExpected
			p.geckoExpected = nil
			p.geckoNoArrowResult++
			key = p.expr()
			p.geckoNoArrowResult--
			p.geckoExpected = saved
			isMap = true
		default:
			p.syntaxError("expected key in shortcut literal")
			/**
			 * Consume the offending token before recovering: advance()
			 * stops at ':'/','/'}' and at statement keywords without
			 * consuming them, so recovering with advance() alone would
			 * revisit the same token forever.
			 */
			p.next()
			p.advance(_Comma, _Rbrace)
			continue
		}
		if first && !expectedMap && !expectedArray && !wasName {
			isMap = true
		}
		if isMap && wasName && ident != nil {
			key = geckoStringLit(ident.Value, ident.Pos())
		}
		if !p.got(_Colon) {
			// Entries are keyed, never positional: {1, 2} binds
			// nothing, and a bare {name} has no value to bind.
			if bare, isName := key.(*Name); isName {
				p.syntaxError("shorthand literal entries are keyed: use '" +
					bare.Value + ": " + bare.Value + "', a bare name has no value")
			} else {
				p.syntaxError("shorthand literal entries are keyed: use 'name: value', positional values are not a shorthand literal")
			}
			p.advance(_Comma, _Rbrace)
			continue
		}

		saved := p.geckoExpected
		if isMap || expectedArray {
			p.geckoExpected = valueExpected
		} else {
			p.geckoExpected = nil
		}
		value := p.expr()
		p.geckoExpected = saved

		if isMap {
			if keyExpected != nil {
				keyType = keyExpected
			} else if keyType == nil {
				keyType = p.geckoInferTypeExpr(key, keyPos)
			}
			if valueExpected != nil {
				valueType = valueExpected
			} else if valueType == nil {
				valueType = p.geckoInferTypeExpr(value, value.Pos())
			}
		} else if base == nil && keyName != "" {
			fields = append(fields, geckoFieldExpr(keyPos, keyName, p.geckoInferTypeExpr(value, value.Pos())))
		}
		elems = append(elems, geckoKeyValueNode(keyPos, key, value))
		first = false
		if p.tok != _Rbrace && !p.got(_Comma) && !p.got(_Semi) {
			p.syntaxError("expected , in shortcut literal")
			p.advance(_Comma, _Rbrace)
		}
	}
	rbrace := p.pos()
	p.want(_Rbrace)

	typ := base
	if typ == nil {
		if isMap {
			if keyType == nil {
				keyType = NewName(pos, "string")
			}
			if valueType == nil {
				valueType = NewName(pos, "any")
			}
			if valueExpected == nil {
				for _, e := range elems {
					if kv, ok := e.(*KeyValueExpr); ok && p.geckoCtorLike(kv.Value) {
						valueType = NewName(pos, geckoInferredElem)
					}
				}
			}
			mapType := new(MapType)
			mapType.pos = pos
			mapType.expr.node.pos = pos
			mapType.Key = keyType
			mapType.Value = valueType
			typ = mapType
		} else {
			typ = geckoStructTypeNode(pos, fields)
		}
	}
	lit := geckoCompositeLit(pos, typ, elems, len(elems), rbrace)
	if pointer {
		return geckoUnaryNode(pos, And, lit)
	}
	return lit
}

/**
 * Expected types in assignment and return.
 *
 * A shorthand literal takes the type its site expects: a declaration
 * annotation has always supplied it (var u: *User = { name: "ana" }),
 * and an assignment target or a declared result supplies it the same
 * way (u = { name: "bia" }, return { name: "cid" }). The parser is
 * the one place that knows a literal is shorthand, so it reads the
 * expected type syntactically while parsing: a scope stack of
 * declared types (parameters, results, annotated and inferred
 * variables, range bindings), the fields of every shape and class
 * declared so far, and the package graph for the rest of the package.
 * A site whose type cannot be read keeps the anonymous literal and
 * the type checker reports it, exactly as before. The positional
 * form stays an error: entries are keyed, { name: value }.
 */

/**
 * geckoShapeField is one field of a shape or class as written, kept
 * so an assignment target (holder.user = { ... }) can name the type
 * a shorthand literal must take. An embedded field carries the
 * embedded type and no name.
 */
type geckoShapeField struct {
	name     string
	typ      Expr
	embedded bool
}

/**
 * geckoPushVarScope opens a declaration scope. The map is created on
 * first declaration, so a block that declares nothing allocates
 * nothing.
 */
func (p *parser) geckoPushVarScope() {
	if !p.gecko {
		return
	}
	p.geckoVarTypes = append(p.geckoVarTypes, nil)
}

func (p *parser) geckoPopVarScope() {
	if !p.gecko || len(p.geckoVarTypes) <= 1 {
		return
	}
	p.geckoVarTypes = p.geckoVarTypes[:len(p.geckoVarTypes)-1]
}

/**
 * geckoDeclareVar records a declared name and its type in the
 * innermost scope. A nil type still shadows an outer declaration:
 * the name is declared here, its type just cannot be read.
 */
func (p *parser) geckoDeclareVar(name string, typ Expr) {
	if !p.gecko || name == "" || name == "_" || len(p.geckoVarTypes) == 0 {
		return
	}
	top := len(p.geckoVarTypes) - 1
	if p.geckoVarTypes[top] == nil {
		p.geckoVarTypes[top] = make(map[string]Expr)
	}
	p.geckoVarTypes[top][name] = typ
}

// geckoLookupVar reads the declared type of a name, or nil when it
// is undeclared or its type cannot be read.
func (p *parser) geckoLookupVar(name string) Expr {
	for i := len(p.geckoVarTypes) - 1; i >= 0; i-- {
		if p.geckoVarTypes[i] == nil {
			continue
		}
		if typ, ok := p.geckoVarTypes[i][name]; ok {
			return typ
		}
	}
	return nil
}

// geckoDeclareFields declares the named parameters and results of a
// signature in the current scope.
func (p *parser) geckoDeclareFields(ft *FuncType) {
	if ft == nil {
		return
	}
	for _, field := range ft.ParamList {
		if field != nil && field.Name != nil {
			p.geckoDeclareVar(field.Name.Value, field.Type)
		}
	}
	for _, field := range ft.ResultList {
		if field != nil && field.Name != nil {
			p.geckoDeclareVar(field.Name.Value, field.Type)
		}
	}
}

// geckoDeclareNames declares a var/const name list: the annotated
// type when written, otherwise the syntactic type of each value.
func (p *parser) geckoDeclareNames(names []*Name, typ Expr, values Expr) {
	if !p.gecko {
		return
	}
	if typ != nil {
		for _, name := range names {
			if name != nil {
				p.geckoDeclareVar(name.Value, typ)
			}
		}
		return
	}
	if list, ok := values.(*ListExpr); ok {
		for i, name := range names {
			if name != nil && i < len(list.ElemList) {
				p.geckoDeclareVar(name.Value, p.geckoValueType(list.ElemList[i]))
			}
		}
		return
	}
	if len(names) == 1 && names[0] != nil {
		var declared Expr
		if call, ok := values.(*CallExpr); ok {
			if results := p.geckoCallResults(call); len(results) == 1 {
				declared = results[0]
			}
		}
		if declared == nil {
			declared = p.geckoValueType(values)
		}
		p.geckoDeclareVar(names[0].Value, declared)
		return
	}
	if call, ok := values.(*CallExpr); ok {
		results := p.geckoCallResults(call)
		for i, name := range names {
			if name != nil && i < len(results) {
				p.geckoDeclareVar(name.Value, results[i])
			} else if name != nil {
				p.geckoDeclareVar(name.Value, nil)
			}
		}
		return
	}
	for _, name := range names {
		if name != nil {
			p.geckoDeclareVar(name.Value, nil)
		}
	}
}

// geckoNoteShapeFields records the fields of a shape or class under
// its written name, replacing any earlier note of the same name.
func (p *parser) geckoNoteShapeFields(name string, fields []*geckoShapeField) {
	if !p.gecko || name == "" {
		return
	}
	p.geckoShapeFields[name] = fields
}

// geckoNoteStructFields records a struct type's fields under a name.
func (p *parser) geckoNoteStructFields(name string, st *StructType) {
	if st == nil {
		return
	}
	var fields []*geckoShapeField
	for _, field := range st.FieldList {
		if field == nil {
			continue
		}
		if field.Name != nil {
			fields = append(fields, &geckoShapeField{name: field.Name.Value, typ: field.Type})
		} else {
			fields = append(fields, &geckoShapeField{typ: field.Type, embedded: true})
		}
	}
	p.geckoNoteShapeFields(name, fields)
}

/**
 * geckoNoteShapeField records one more field of a shape or class
 * being declared, so a method parsed after the field can already
 * assign through it.
 */
func (p *parser) geckoNoteShapeField(shape, name string, typ Expr) {
	if !p.gecko || shape == "" || name == "" {
		return
	}
	for _, field := range p.geckoShapeFields[shape] {
		if !field.embedded && field.name == name {
			field.typ = typ
			return
		}
	}
	p.geckoShapeFields[shape] = append(p.geckoShapeFields[shape],
		&geckoShapeField{name: name, typ: typ})
}

/**
 * geckoSeedExpectedTypes seeds the registries from the package
 * graph: globals, function results and shape/class fields of the
 * whole package, so a declaration in another file types an
 * assignment here exactly like one in this file. Imports are not
 * parsed yet, so only this package is seeded; an imported package
 * is read through its graph at the assignment site instead.
 */
func (p *parser) geckoSeedExpectedTypes() {
	graph := p.geckoGraph
	if graph == nil {
		return
	}
	pos := MakePos(p.file, 1, 1)
	for i := range graph.Globals {
		global := &graph.Globals[i]
		if len(global.Params) > 0 || len(global.Results) > 0 {
			continue
		}
		if global.Type != "" && global.Type != "func" {
			typ := p.geckoGraphType(global.Type)
			if typ != "" && typ != "any" {
				p.geckoDeclareVar(global.Name, geckoTypeExpr(pos, typ))
			}
		}
	}
	for i := range graph.Funcs {
		fn := &graph.Funcs[i]
		if len(fn.Results) == 0 {
			continue
		}
		var results []Expr
		for _, result := range fn.Results {
			typ := p.geckoGraphType(result)
			if typ == "" || typ == "any" {
				results = append(results, nil)
			} else {
				results = append(results, geckoTypeExpr(pos, typ))
			}
		}
		p.geckoFuncResults[fn.Name] = results
	}
	for i := range graph.Shapes {
		shape := &graph.Shapes[i]
		var fields []*geckoShapeField
		for _, field := range shape.Fields {
			typ := p.geckoGraphType(field.Type)
			if typ == "" || typ == "any" {
				continue
			}
			fields = append(fields, &geckoShapeField{
				name: field.Name, typ: geckoTypeExpr(pos, typ),
				embedded: field.Embedded,
			})
		}
		if len(fields) > 0 {
			p.geckoShapeFields[shape.Name] = fields
		}
	}
	for i := range graph.Classes {
		class := &graph.Classes[i]
		var fields []*geckoShapeField
		for _, field := range class.Fields {
			typ := p.geckoGraphType(field.Type)
			if typ == "" || typ == "any" {
				continue
			}
			fields = append(fields, &geckoShapeField{
				name: field.Name, typ: geckoTypeExpr(pos, typ),
			})
		}
		if class.Parent != "" {
			fields = append(fields, &geckoShapeField{
				typ:      geckoTypeExpr(pos, p.geckoGraphType(class.Parent)),
				embedded: true,
			})
		}
		if len(fields) > 0 {
			p.geckoShapeFields[class.Name] = fields
		}
	}
	for i := range graph.Aliases {
		alias := &graph.Aliases[i]
		typ := p.geckoGraphType(alias.Target)
		if typ != "" && typ != "any" {
			p.geckoTypeAliases[alias.Name] = geckoTypeExpr(pos, typ)
		}
	}
}

/**
 * geckoCallResults reads the annotated result types of a call whose
 * callee signature is known: a function of this package, or a method
 * whose result was recorded. Anything else is unreadable.
 */
func (p *parser) geckoCallResults(call *CallExpr) []Expr {
	if call == nil {
		return nil
	}
	if name, ok := call.Fun.(*Name); ok {
		if results, known := p.geckoFuncResults[name.Value]; known {
			var out []Expr
			for _, result := range results {
				out = append(out, cloneType(result))
			}
			return out
		}
		if ft, isFunc := p.geckoLookupVar(name.Value).(*FuncType); isFunc {
			var out []Expr
			for _, field := range ft.ResultList {
				if field != nil {
					out = append(out, cloneType(field.Type))
				}
			}
			return out
		}
		return nil
	}
	if sel, ok := call.Fun.(*SelectorExpr); ok {
		if base, isName := sel.X.(*Name); isName {
			if path, isPackage := p.geckoImportPaths[base.Value]; isPackage {
				if graph := p.geckoGraphs[path]; graph != nil {
					for i := range graph.Funcs {
						fn := &graph.Funcs[i]
						if fn.Name == sel.Sel.Value && len(fn.Results) > 0 {
							var out []Expr
							for _, result := range fn.Results {
								typ := p.geckoGraphTypeIn(graph, result)
								if typ == "" || typ == "any" {
									out = append(out, nil)
								} else {
									out = append(out, geckoTypeExpr(call.Pos(), typ))
								}
							}
							return out
						}
					}
				}
				return nil
			}
		}
		if p.geckoMethodResults != nil {
			if result, known := p.geckoMethodResults[sel.Sel.Value]; known && result != "" {
				return []Expr{geckoTypeExpr(call.Pos(), result)}
			}
		}
	}
	return nil
}

/**
 * geckoValueType reads the syntactic type of a value expression, or
 * nil when it cannot be read: a composite literal's type, a class
 * construction, a declared name, a field, an element, a call with a
 * known signature. It never guesses.
 */
func (p *parser) geckoValueType(x Expr) Expr {
	if x == nil {
		return nil
	}
	switch x := x.(type) {
	case *CompositeLit:
		return cloneType(x.Type)
	case *ParenExpr:
		return p.geckoValueType(x.X)
	case *Name:
		if x.Value == "true" || x.Value == "false" {
			return NewName(x.Pos(), "bool")
		}
		return cloneType(p.geckoLookupVar(x.Value))
	case *BasicLit:
		switch x.Kind {
		case StringLit:
			return NewName(x.Pos(), "string")
		case IntLit:
			return NewName(x.Pos(), "int")
		case FloatLit:
			return NewName(x.Pos(), "float64")
		case RuneLit:
			return NewName(x.Pos(), "rune")
		}
		return nil
	case *Operation:
		if x.Y == nil {
			if x.Op == And {
				inner := p.geckoValueType(x.X)
				if inner == nil {
					inner = p.geckoTargetType(x.X)
				}
				if inner != nil {
					return geckoUnaryNode(x.Pos(), Mul, inner)
				}
				return nil
			}
			if x.Op == Mul {
				return p.geckoTargetType(x)
			}
			if x.Op == Not {
				return NewName(x.Pos(), "bool")
			}
		}
		return nil
	case *CallExpr:
		if p.geckoCtorLike(x) {
			return p.geckoInferTypeExpr(x, x.Pos())
		}
		if results := p.geckoCallResults(x); len(results) == 1 {
			return results[0]
		}
		return nil
	case *FuncLit:
		return cloneType(x.Type)
	case *AssertExpr:
		return cloneType(x.Type)
	}
	return p.geckoTargetType(x)
}

// geckoDerefType strips one pointer level from a type, or returns
// nil when the type is not a pointer.
func geckoDerefType(typ Expr) Expr {
	if op, ok := typ.(*Operation); ok && op.Op == Mul && op.Y == nil {
		return cloneType(op.X)
	}
	if paren, ok := typ.(*ParenExpr); ok {
		return geckoDerefType(paren.X)
	}
	return nil
}

// geckoElemTypeOf reads the element or value type of a slice, array
// or map type, through one pointer level.
func geckoElemTypeOf(typ Expr) Expr {
	if typ == nil {
		return nil
	}
	switch typ := typ.(type) {
	case *SliceType:
		return cloneType(typ.Elem)
	case *ArrayType:
		return cloneType(typ.Elem)
	case *MapType:
		return cloneType(typ.Value)
	case *ParenExpr:
		return geckoElemTypeOf(typ.X)
	}
	if inner := geckoDerefType(typ); inner != nil {
		return geckoElemTypeOf(inner)
	}
	return nil
}

/**
 * geckoTargetType reads the declared type of an assignment target:
 * a name, a field (holder.user, this.user, an imported global), an
 * element (users[0], byName["ana"]) or a dereference (*p). Anything
 * unreadable is nil and the literal keeps its anonymous type.
 */
func (p *parser) geckoTargetType(x Expr) Expr {
	if x == nil {
		return nil
	}
	switch x := x.(type) {
	case *Name:
		if x.Value == "_" {
			return nil
		}
		return cloneType(p.geckoLookupVar(x.Value))
	case *ParenExpr:
		return p.geckoTargetType(x.X)
	case *Operation:
		if x.Op == Mul && x.Y == nil {
			base := p.geckoValueType(x.X)
			if base == nil {
				base = p.geckoTargetType(x.X)
			}
			return geckoDerefType(base)
		}
	case *SelectorExpr:
		if base, isName := x.X.(*Name); isName {
			if (base.Value == "this" || base.Value == "_geckoThis") && p.geckoCurrentClass != "" {
				return p.geckoFieldType(NewName(x.Pos(), p.geckoCurrentClass), x.Sel.Value, 0)
			}
			if path, isPackage := p.geckoImportPaths[base.Value]; isPackage {
				if graph := p.geckoGraphs[path]; graph != nil {
					for i := range graph.Globals {
						global := &graph.Globals[i]
						if global.Name == x.Sel.Value && global.Type != "" &&
							global.Type != "func" && len(global.Params) == 0 {
							typ := p.geckoGraphTypeIn(graph, global.Type)
							if typ != "" && typ != "any" {
								return geckoTypeExpr(x.Pos(), typ)
							}
						}
					}
				}
				return nil
			}
		}
		baseType := p.geckoValueType(x.X)
		if baseType == nil {
			baseType = p.geckoTargetType(x.X)
		}
		return p.geckoFieldType(baseType, x.Sel.Value, 0)
	case *IndexExpr:
		baseType := p.geckoValueType(x.X)
		if baseType == nil {
			baseType = p.geckoTargetType(x.X)
		}
		return geckoElemTypeOf(baseType)
	}
	return nil
}

/**
 * geckoFieldType reads one field's type from a base type: a shape
 * or class of this package (embedded fields promote), a generic
 * instantiation (the field type with the type arguments
 * substituted), an alias, or a shape or class of an imported
 * package through its graph.
 */
func (p *parser) geckoFieldType(base Expr, field string, depth int) Expr {
	if base == nil || depth > 8 {
		return nil
	}
	if inner := geckoDerefType(base); inner != nil {
		return p.geckoFieldType(inner, field, depth+1)
	}
	switch base := base.(type) {
	case *ParenExpr:
		return p.geckoFieldType(base.X, field, depth+1)
	case *StructType:
		for _, f := range base.FieldList {
			if f != nil && f.Name != nil && f.Name.Value == field {
				return cloneType(f.Type)
			}
		}
		for _, f := range base.FieldList {
			if f != nil && f.Name == nil {
				if typ := p.geckoFieldType(f.Type, field, depth+1); typ != nil {
					return typ
				}
			}
		}
		return nil
	case *IndexExpr:
		var params []string
		if name, isName := base.X.(*Name); isName {
			params = p.geckoShapeParams[name.Value]
		}
		typ := p.geckoFieldType(base.X, field, depth+1)
		if typ == nil || len(params) == 0 {
			return typ
		}
		var args []Expr
		if list, isList := base.Index.(*ListExpr); isList {
			args = list.ElemList
		} else if base.Index != nil {
			args = []Expr{base.Index}
		}
		return geckoSubstituteType(typ, params, args)
	case *SelectorExpr:
		if pkg, isName := base.X.(*Name); isName {
			if path, isPackage := p.geckoImportPaths[pkg.Value]; isPackage {
				if graph := p.geckoGraphs[path]; graph != nil {
					return p.geckoGraphFieldType(graph, base.Sel.Value, field, base.Pos())
				}
			}
		}
		return nil
	case *Name:
		if fields, known := p.geckoShapeFields[base.Value]; known {
			for _, f := range fields {
				if !f.embedded && f.name == field {
					return cloneType(f.typ)
				}
			}
			for _, f := range fields {
				if f.embedded {
					if typ := p.geckoFieldType(f.typ, field, depth+1); typ != nil {
						return typ
					}
				}
			}
			return nil
		}
		if alias, known := p.geckoTypeAliases[base.Value]; known {
			return p.geckoFieldType(alias, field, depth+1)
		}
		if path, isNamed := p.geckoNamedImportPaths[base.Value]; isNamed {
			if graph := p.geckoGraphs[path]; graph != nil {
				original := base.Value
				if orig, renamed := p.geckoNamedImportOrig[base.Value]; renamed {
					original = orig
				}
				return p.geckoGraphFieldType(graph, original, field, base.Pos())
			}
		}
		if p.geckoGraph != nil {
			return p.geckoGraphFieldType(p.geckoGraph, base.Value, field, base.Pos())
		}
	}
	return nil
}

// geckoGraphFieldType reads a field type from a package graph's
// shape or class, following a class parent for promoted fields.
func (p *parser) geckoGraphFieldType(graph *geckoPackageGraph, shape, field string, pos Pos) Expr {
	for i := range graph.Shapes {
		candidate := &graph.Shapes[i]
		if candidate.Name != shape {
			continue
		}
		for _, f := range candidate.Fields {
			if !f.Embedded && f.Name == field {
				typ := p.geckoGraphTypeIn(graph, f.Type)
				if typ != "" && typ != "any" {
					return geckoTypeExpr(pos, typ)
				}
				return nil
			}
		}
		for _, f := range candidate.Fields {
			if f.Embedded {
				if typ := p.geckoGraphFieldType(graph, f.Name, field, pos); typ != nil {
					return typ
				}
			}
		}
		return nil
	}
	for i := range graph.Classes {
		candidate := &graph.Classes[i]
		if candidate.Name != shape {
			continue
		}
		for _, f := range candidate.Fields {
			if f.Name == field {
				typ := p.geckoGraphTypeIn(graph, f.Type)
				if typ != "" && typ != "any" {
					return geckoTypeExpr(pos, typ)
				}
				return nil
			}
		}
		if candidate.Parent != "" {
			parent := candidate.Parent
			if at := strings.LastIndex(parent, "."); at > 0 {
				parent = parent[at+1:]
			}
			return p.geckoGraphFieldType(graph, parent, field, pos)
		}
		return nil
	}
	return nil
}

// geckoSubstituteType replaces type parameter names in a field type
// with the instantiation's type arguments.
func geckoSubstituteType(typ Expr, params []string, args []Expr) Expr {
	if typ == nil {
		return nil
	}
	if name, ok := typ.(*Name); ok {
		for i, param := range params {
			if param == name.Value && i < len(args) {
				return cloneType(args[i])
			}
		}
		return cloneType(typ)
	}
	out := cloneType(typ)
	switch t := out.(type) {
	case *SliceType:
		t.Elem = geckoSubstituteType(t.Elem, params, args)
	case *ArrayType:
		t.Elem = geckoSubstituteType(t.Elem, params, args)
	case *MapType:
		t.Key = geckoSubstituteType(t.Key, params, args)
		t.Value = geckoSubstituteType(t.Value, params, args)
	case *Operation:
		t.X = geckoSubstituteType(t.X, params, args)
		if t.Y != nil {
			t.Y = geckoSubstituteType(t.Y, params, args)
		}
	case *SelectorExpr:
		t.X = geckoSubstituteType(t.X, params, args)
	case *IndexExpr:
		t.X = geckoSubstituteType(t.X, params, args)
		t.Index = geckoSubstituteType(t.Index, params, args)
	case *ListExpr:
		for i, elem := range t.ElemList {
			t.ElemList[i] = geckoSubstituteType(elem, params, args)
		}
	}
	return out
}

/**
 * geckoExprListExpected parses an expression list with one expected
 * type per element, for an assignment or a return: each shorthand
 * literal in the list takes its target's or result's type.
 */
func (p *parser) geckoExprListExpected(expected []Expr) Expr {
	saved := p.geckoExpected
	if len(expected) > 0 {
		p.geckoExpected = expected[0]
	} else {
		p.geckoExpected = nil
	}
	first := p.expr()
	p.geckoExpected = saved
	if !p.got(_Comma) {
		return first
	}
	list := []Expr{first}
	for {
		index := len(list)
		if index < len(expected) {
			p.geckoExpected = expected[index]
		} else {
			p.geckoExpected = nil
		}
		list = append(list, p.expr())
		p.geckoExpected = saved
		if !p.got(_Comma) {
			break
		}
	}
	t := new(ListExpr)
	t.pos = first.Pos()
	t.expr.node.pos = first.Pos()
	t.ElemList = list
	return t
}

/**
 * geckoRangeTypes reads the key and value types of a range
 * iterable when its declared type is syntactic: a map, slice, array,
 * string or channel, through a pointer or a type alias.
 */
func (p *parser) geckoRangeTypes(x Expr) (key, value Expr) {
	typ := p.geckoValueType(x)
	if typ == nil {
		typ = p.geckoTargetType(x)
	}
	for depth := 0; typ != nil && depth < 8; depth++ {
		switch t := typ.(type) {
		case *Name:
			if t.Value == "string" {
				return NewName(x.Pos(), "int"), NewName(x.Pos(), "rune")
			}
			if alias, known := p.geckoTypeAliases[t.Value]; known {
				typ = cloneType(alias)
				continue
			}
			return nil, nil
		case *ParenExpr:
			typ = t.X
			continue
		case *MapType:
			return cloneType(t.Key), cloneType(t.Value)
		case *SliceType:
			return NewName(x.Pos(), "int"), cloneType(t.Elem)
		case *ArrayType:
			return NewName(x.Pos(), "int"), cloneType(t.Elem)
		case *ChanType:
			return nil, cloneType(t.Elem)
		}
		if inner := geckoDerefType(typ); inner != nil {
			typ = inner
			continue
		}
		return nil, nil
	}
	return nil, nil
}

/**
 * geckoDeclareRangeTargets records range bindings in the header
 * scope. A single target is the key, except over a channel, where
 * it is the value; two targets are key and value.
 */
func (p *parser) geckoDeclareRangeTargets(targets []Expr, x Expr) {
	if !p.gecko || len(targets) == 0 {
		return
	}
	key, value := p.geckoRangeTypes(x)
	var types []Expr
	if len(targets) == 1 {
		if key == nil && value != nil {
			types = []Expr{value}
		} else {
			types = []Expr{key}
		}
	} else {
		types = []Expr{key, value}
	}
	for i, target := range targets {
		if i >= len(types) {
			break
		}
		if name, ok := target.(*Name); ok {
			p.geckoDeclareVar(name.Value, types[i])
		}
	}
}

/**
 * geckoSameFoldExpr compares two call-free expressions structurally. Source
 * positions are ignored: a map index and the same index on the right-hand
 * side of an assignment are equivalent for the compound fold.
 */
func geckoSameFoldExpr(x, y Expr) bool {
	switch x := x.(type) {
	case *Name:
		y, ok := y.(*Name)
		return ok && x.Value == y.Value
	case *BasicLit:
		y, ok := y.(*BasicLit)
		return ok && x.Value == y.Value && x.Kind == y.Kind
	case *ParenExpr:
		y, ok := y.(*ParenExpr)
		return ok && geckoSameFoldExpr(x.X, y.X)
	case *SelectorExpr:
		y, ok := y.(*SelectorExpr)
		return ok && x.Sel.Value == y.Sel.Value && geckoSameFoldExpr(x.X, y.X)
	case *IndexExpr:
		y, ok := y.(*IndexExpr)
		return ok && geckoSameFoldExpr(x.X, y.X) && geckoSameFoldExpr(x.Index, y.Index)
	}
	return false
}

/**
 * geckoCallFreeFoldExpr accepts only shapes whose evaluation has no observable
 * side effects, so folding cannot change how many times a call runs.
 */
func geckoCallFreeFoldExpr(x Expr) bool {
	switch x := x.(type) {
	case *Name, *BasicLit:
		return true
	case *ParenExpr:
		return geckoCallFreeFoldExpr(x.X)
	case *SelectorExpr:
		return geckoCallFreeFoldExpr(x.X)
	case *IndexExpr:
		return geckoCallFreeFoldExpr(x.X) && geckoCallFreeFoldExpr(x.Index)
	}
	return false
}

/**
 * geckoFoldCompoundAssign rewrites `x = x + y` into `x += y` on the syntax
 * tree. For map indexes the compiler then evaluates the key and performs the
 * lookup once instead of twice, matching the bridge's generated Go.
 */
func geckoFoldCompoundAssign(f *File) {
	Inspect(f, func(n Node) bool {
		as, ok := n.(*AssignStmt)
		if !ok || as.Op != 0 || as.Rhs == nil {
			return true
		}
		if _, ok := as.Lhs.(*ListExpr); ok {
			return true
		}
		op, ok := as.Rhs.(*Operation)
		if !ok || op.Op != Add || op.Y == nil {
			return true
		}
		if !geckoCallFreeFoldExpr(as.Lhs) || !geckoSameFoldExpr(as.Lhs, op.X) {
			return true
		}
		as.Op = Add
		as.Rhs = op.Y
		return true
	})
}
