#!/usr/bin/env python3
"""Apply the Gecko frontend patches to an installed Go toolchain source tree.

The fork compiles Gecko source files directly.  Rather than bootstrapping the
checked-in Go 1.28-dev ``src/`` tree (which does not build with the available
toolchains), we patch only ``cmd/compile/internal/syntax`` in the installed
Go 1.26 source.  Every transformation is an exact-text replacement with an
assertion, so a toolchain upgrade fails loudly instead of silently producing
a half-patched compiler.

The new file ``gecko_lower.go`` performs AST-level lowering for the native
Gecko ``print``/``println`` calls.  No Go source text is generated for the
user program; only the Go AST built by the patched parser is compiled.
"""

import hashlib
import pathlib
import sys


def replace_once(text: str, old: str, new: str, label: str) -> str:
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"patch {label!r}: expected one match, found {count}")
    return text.replace(old, new, 1)


def gecko_alias_helper(pkg: str) -> str:
    return f'''package {pkg}

// This file applies the manifest import map and source-root short imports
// without generating Go source text for the user program. The map is read once
// from GECKO_IMPORT_ALIASES by the processes that need to agree: cmd/compile's
// parser, go/parser and cmd/go's import scanner. Non-Gecko files and unmapped
// paths are left untouched.

import (
\t"encoding/json"
\t"os"
\t"path/filepath"
\t"strconv"
\t"strings"
\t"sync"
)

var (
\tgeckoImportAliasOnce sync.Once
\tgeckoImportAliases   map[string]string
)

func geckoImportAliasMap() map[string]string {{
\tgeckoImportAliasOnce.Do(func() {{
\t\traw := os.Getenv("GECKO_IMPORT_ALIASES")
\t\tif raw == "" {{
\t\t\treturn
\t\t}}
\t\tvar aliases map[string]string
\t\tif err := json.Unmarshal([]byte(raw), &aliases); err == nil {{
\t\t\tgeckoImportAliases = aliases
\t\t}}
\t}})
\treturn geckoImportAliases
}}

func geckoResolveImport(filename, lit string) string {{
\tif !strings.HasSuffix(filename, ".gk") {{
\t\treturn lit
\t}}
\traw, quoted := lit, false
\tif unquoted, err := strconv.Unquote(lit); err == nil {{
\t\traw, quoted = unquoted, true
\t}}
\tresolved := raw
\tkey, suffix := raw, ""
\tif slash := strings.IndexByte(raw, '/'); slash >= 0 {{
\t\tkey, suffix = raw[:slash], raw[slash+1:]
\t}}
\tif mapped, ok := geckoImportAliasMap()[key]; ok {{
\t\tresolved = mapped
\t\tif suffix != "" {{
\t\t\tresolved = strings.TrimSuffix(mapped, "/") + "/" + suffix
\t\t}}
\t}} else if os.Getenv("GECKO_SHORT_LOCAL") == "1" {{
\t\tmodulePath := os.Getenv("GECKO_MODULE_PATH")
\t\tbase := os.Getenv("GECKO_IMPORT_BASE")
\t\tif modulePath != "" && base != "" && raw != modulePath && !strings.HasPrefix(raw, modulePath+"/") {{
\t\t\tif info, err := os.Stat(filepath.Join(base, filepath.FromSlash(raw))); err == nil && info.IsDir() {{
\t\t\t\tresolved = modulePath + "/" + raw
\t\t\t}}
\t\t}}
\t}}
\tif resolved == raw {{
\t\treturn lit
\t}}
\tif quoted {{
\t\treturn strconv.Quote(resolved)
\t}}
\treturn resolved
}}
'''


def patch_scanner_gecko_flag(text: str) -> str:
    old = '''	nlsemi bool // if set '\\n' and EOF translate to ';'
'''
    new = '''	nlsemi bool // if set '\\n' and EOF translate to ';'
	gecko  bool // parse Gecko source; Go files keep the stock grammar
'''
    return replace_once(text, old, new, "scanner Gecko grammar flag")


def patch_parser_gecko_flag(text: str) -> str:
    old = '''	p.top = true
	p.file = file
	p.errh = errh
'''
    new = '''	p.top = true
	p.file = file
	p.gecko = strings.HasSuffix(file.Filename(), ".gk")
	p.scanner.gecko = p.gecko
	p.geckoExportedFields = geckoParseExportedFields(os.Getenv("GECKO_EXPORTED_FIELDS"))
	p.errh = errh
'''
    return replace_once(text, old, new, "parser Gecko grammar flag")


def patch_parser_os_import(text: str) -> str:
    # Go 1.27 added "path/filepath" to this import block; accept both.
    variants = [
        ('''import (
	"fmt"
	"go/build/constraint"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)''', '''import (
	"fmt"
	"go/build/constraint"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)'''),
        ('''import (
	"fmt"
	"go/build/constraint"
	"io"
	"strconv"
	"strings"
)''', '''import (
	"fmt"
	"go/build/constraint"
	"io"
	"os"
	"strconv"
	"strings"
)'''),
    ]
    for old, new in variants:
        if text.count(old) == 1:
            return text.replace(old, new, 1)
    raise SystemExit("patch 'parser os import': expected one match, found 0")


def patch_scanner(text: str) -> str:
    old = '''	// possibly a keyword
	lit := s.segment()
	if len(lit) >= 2 {
		if tok := keywordMap[hash(lit)]; tok != 0 && tokStrFast(tok) == string(lit) {
			s.nlsemi = contains(1<<_Break|1<<_Continue|1<<_Fallthrough|1<<_Return, tok)
			s.tok = tok
			return
		}
	}
'''
    new = '''	// possibly a keyword
	lit := s.segment()
	if len(lit) >= 2 {
		if tok := keywordMap[hash(lit)]; tok != 0 && tokStrFast(tok) == string(lit) {
			s.nlsemi = contains(1<<_Break|1<<_Continue|1<<_Fallthrough|1<<_Return, tok)
			s.tok = tok
			return
		}
	}
	if s.gecko {
		if string(lit) == "while" {
			// Gecko: while (cond) is an alias of for cond.
			s.nlsemi = false
			s.lit = "for"
			s.tok = _For
			return
		}
		if string(lit) == "null" {
			// Gecko: null is the nil literal.
			s.nlsemi = true
			s.lit = "nil"
			s.tok = _Name
			return
		}
		if string(lit) == "number" {
			// Gecko's number type maps to float64 in the Go bridge.
			s.nlsemi = true
			s.lit = "float64"
			s.tok = _Name
			return
		}
		if string(lit) == "boolean" {
			// Gecko's boolean type maps to bool in the Go bridge.
			s.nlsemi = true
			s.lit = "bool"
			s.tok = _Name
			return
		}
	}
'''
    return replace_once(text, old, new, "scanner keywords")


def patch_scanner_arrow(text: str) -> str:
    old = '''	case '=':
		s.nextch()
		if s.ch == '=' {
			s.nextch()
			s.op, s.prec = Eql, precCmp
			s.tok = _Operator
			break
		}
		s.tok = _Assign'''
    new = '''	case '=':
		s.nextch()
		if s.ch == '=' {
			s.nextch()
			s.op, s.prec = Eql, precCmp
			s.tok = _Operator
			break
		}
		if s.gecko && s.ch == '>' {
			s.nextch()
			s.op, s.prec = GeckoArrow, 0
			s.tok = _Operator
			break
		}
		s.tok = _Assign'''
    return replace_once(text, old, new, "arrow operator")


def patch_scanner_question(text: str) -> str:
    old = '''	case '!':
		s.nextch()
		if s.ch == '=' {'''
    new = '''	case '?':
		if !s.gecko {
			s.errorf("invalid character %#U", '?')
			s.nextch()
			goto redo
		}
		s.nextch()
		if s.ch == '?' {
			s.nextch()
			s.op, s.prec = GeckoCoalesce, precGecko
			s.tok = _Operator
			break
		}
		if s.ch == '.' {
			s.nextch()
			s.op, s.prec = GeckoOptChain, 0
			s.tok = _Operator
			break
		}
		s.op, s.prec = GeckoQuestion, precGecko
		s.tok = _Operator

	case '!':
		s.nextch()
		if s.ch == '=' {'''
    return replace_once(text, old, new, "scanner question operators")


def patch_tokens(text: str) -> str:
    old = '''	Shl    // <<
	Shr    // >>
)'''
    new = '''	Shl    // <<
	Shr    // >>

	// Gecko-specific operators. They are appended so the generated Operator
	// String() table stays valid.
	GeckoQuestion // ?
	GeckoCoalesce // ??
	GeckoOptChain // ?.
	GeckoUnwrap   // postfix !
	GeckoArrow    // =>
)'''
    text = replace_once(text, old, new, "operator tokens")
    old = '''const (
	_ = iota
	precOrOr'''
    new = '''const (
	_ = iota
	precGecko // Gecko ?: and ?? bind less tightly than any Go operator
	precOrOr'''
    return replace_once(text, old, new, "gecko precedence")


def patch_param_decl(text: str) -> str:
    old = '''		f.Name = name
	}

	if p.tok == _DotDotDot {'''
    new = '''		f.Name = name
		if p.gecko && p.got(_Colon) { // Gecko: "name: Type"
			if p.tok == _DotDotDot { // Gecko: "name: ...Type"
				t := new(DotsType)
				t.pos = p.pos()
				p.next()
				t.Elem = p.type_()
				f.Type = t
				return f
			}
			f.Type = p.typeOrNil()
			if f.Type == nil {
				f.Type = p.badExpr()
			}
			return f
		}
	}

	if p.tok == _DotDotDot {'''
    return replace_once(text, old, new, "typed parameters")


def patch_func_result(text: str) -> str:
    old = '''	if p.got(_Lparen) {
		return p.paramList(nil, nil, _Rparen, false, false)
	}

	pos := p.pos()
	if typ := p.typeOrNil(); typ != nil {
		f := new(Field)
		f.pos = pos
		f.Type = typ
		return []*Field{f}
	}
'''
    new = '''	if p.gecko {
		oldResult := p.geckoFuncResult
		p.geckoFuncResult = true
		defer func() { p.geckoFuncResult = oldResult }()
		p.got(_Colon) // Gecko: "func f(): T" or "func f(): (name: T)"
		if p.tok == _Name && (p.lit == "void" || p.lit == "Void") {
			p.next() // Gecko: "func f(): void" is no result at all
			return nil
		}
	}
	if p.got(_Lparen) {
		return p.paramList(nil, nil, _Rparen, false, false)
	}

	pos := p.pos()
	if typ := p.typeOrNil(); typ != nil {
		f := new(Field)
		f.pos = pos
		f.Type = typ
		return []*Field{f}
	}
'''
    return replace_once(text, old, new, "typed result")


def patch_var_decl(text: str) -> str:
    old = '''	d.NameList = p.nameList(p.name())
	if p.gotAssign() {
		d.Values = p.exprList()
	} else {
		d.Type = p.type_()
		if p.gotAssign() {
			d.Values = p.exprList()
		}
	}

	return d
}

// FunctionDecl'''
    new = '''	d.NameList = p.nameList(p.name())
	if p.gecko && p.got(_Colon) { // Gecko: "var x: T = v"
		d.Type = p.type_()
		if p.gotAssign() {
			oldExpected := p.geckoExpected
			p.geckoExpected = d.Type
			d.Values = p.exprList()
			p.geckoExpected = oldExpected
		}
		return d
	}
	if p.gotAssign() {
		oldExpected := p.geckoExpected
		p.geckoExpected = nil
		d.Values = p.exprList()
		p.geckoExpected = oldExpected
	} else {
		d.Type = p.type_()
		if p.gotAssign() {
			oldExpected := p.geckoExpected
			p.geckoExpected = d.Type
			d.Values = p.exprList()
			p.geckoExpected = oldExpected
		}
	}

	return d
}

// FunctionDecl'''
    return replace_once(text, old, new, "typed var")


def patch_const_decl(text: str) -> str:
    old = '''	d.NameList = p.nameList(p.name())
	if p.tok != _EOF && p.tok != _Semi && p.tok != _Rparen {
		d.Type = p.typeOrNil()'''
    new = '''	d.NameList = p.nameList(p.name())
	if p.gecko && p.got(_Colon) { // Gecko: "const x: T = v"
		d.Type = p.type_()
		if p.gotAssign() {
			d.Values = p.exprList()
		}
		return d
	}
	if p.tok != _EOF && p.tok != _Semi && p.tok != _Rparen {
		d.Type = p.typeOrNil()'''
    return replace_once(text, old, new, "typed const")


def patch_field_decl(text: str) -> str:
    old = '''	case _Name:
		name := p.name()
		if p.tok == _Dot || p.tok == _Literal || p.tok == _Semi || p.tok == _Rbrace {'''
    new = '''	case _Name:
		name := p.name()
		if p.gecko && p.got(_Colon) { // Gecko: interface field "X: T"
			typ := p.type_()
			tag := p.oliteral()
			p.addField(styp, name.Pos(), name, typ, tag)
			break
		}
		if p.tok == _Dot || p.tok == _Literal || p.tok == _Semi || p.tok == _Rbrace {'''
    return replace_once(text, old, new, "typed interface field")


def patch_import_decl(text: str) -> str:
    old = '''	d.Path = p.oliteral()
	if d.Path == nil {
		p.syntaxError("missing import path")'''
    new = '''	if p.gecko && d.LocalPkgName != nil && p.tok == _Name && p.lit == "from" {
		p.next() // Gecko: "import name from \\"path\\""
	}
	d.Path = p.oliteral()
	if d.Path == nil {
		p.syntaxError("missing import path")'''
    return replace_once(text, old, new, "ES default import")


def patch_import_decls(text: str) -> str:
    old = '''		case _Import:
			p.next()
			f.DeclList = p.appendGroup(f.DeclList, p.importDecl)
'''
    new = '''		case _Import:
			p.next()
			if p.gecko {
				f.DeclList = p.geckoImportDecls(f.DeclList)
			} else {
				f.DeclList = p.appendGroup(f.DeclList, p.importDecl)
			}
'''
    return replace_once(text, old, new, "import declaration dispatch")


def patch_header(text: str) -> str:
    start = text.index("func (p *parser) header(keyword token) (init SimpleStmt, cond Expr, post SimpleStmt) {")
    end = text.index("\n}\n", start) + 3
    body = text[start:end]

    # Gecko headers end at ')' instead of '{'. Replace the delimiter first,
    # then introduce the variable that selects it.
    body = body.replace("_Lbrace", "end")
    # An empty parenthesized header (switch () / for ()) reaches the early
    # return with tok == end == _Rparen; consume it instead of leaving it
    # for the block parser, which then reports a missing '{'.
    body = replace_once(
        body,
        "\tif p.tok == end {\n\t\tif keyword == _If {\n",
        "\tif p.tok == end {\n"
        "\t\tif end == _Rparen {\n"
        "\t\t\tp.next()\n"
        "\t\t}\n"
        "\t\tif keyword == _If {\n",
        "header empty parens",
    )
    body = replace_once(
        body,
        "\tp.want(keyword)\n",
        "\tp.want(keyword)\n\n"
        "\tend := _Lbrace\n"
        "\tif p.gecko && p.got(_Lparen) { // Gecko: parenthesized header\n"
        "\t\tend = _Rparen\n"
        "\t}\n",
        "header delimiter",
    )
    body = replace_once(
        body,
        "\t\tif _, ok := init.(*RangeClause); ok {\n"
        "\t\t\tp.xnest = outer\n"
        "\t\t\treturn\n"
        "\t\t}\n",
        "\t\tif _, ok := init.(*RangeClause); ok {\n"
        "\t\t\tif end == _Rparen {\n"
        "\t\t\t\tp.want(_Rparen)\n"
        "\t\t\t}\n"
        "\t\t\tp.xnest = outer\n"
        "\t\t\treturn\n"
        "\t\t}\n",
        "header range delimiter",
    )
    body = replace_once(
        body,
        "done:\n\t// unpack condStmt\n",
        "done:\n"
        "\tif end == _Rparen {\n"
        "\t\tp.want(_Rparen)\n"
        "\t}\n"
        "\t// unpack condStmt\n",
        "header close",
    )
    return text[:start] + body + text[end:]


def patch_parser_fmt_flag(text: str) -> str:
    old = '''	xnest  int    // expression nesting level (for complit ambiguity resolution)
	indent []byte // tracing support
}'''
    new = '''	xnest  int    // expression nesting level (for complit ambiguity resolution)
	indent []byte // tracing support

	geckoUseFmt      bool              // gecko templates/print calls need fmt
	geckoUseRuntime     bool              // gecko null-safety helpers are needed
	geckoNamedImports map[string]string // source name -> backing selector
	geckoClasses      map[string]string // source class -> lowered type name
	geckoClassInfo    map[string]*geckoClassInfo
	geckoMethodResults map[string]string
	geckoNameMap      map[string]string // source identifier -> lowered identifier
	geckoExportedFields map[string]bool // fields exposed by exported declarations
	geckoFuncResult   bool              // parsing a function result list
	geckoExpected     Expr              // expected type for shorthand literals
	geckoReceiver     string            // current class method receiver
	geckoParent       string            // current class parent type
	geckoInCtor       bool              // parsing a constructor body
	gecko             bool              // source file uses the Gecko grammar
}'''
    return replace_once(text, old, new, "parser state")



def patch_binary_expr(text: str) -> str:
    old = '''func (p *parser) binaryExpr(x Expr, prec int) Expr {
	// don't trace binaryExpr - only leads to overly nested trace output

	if x == nil {
		x = p.unaryExpr()
	}
	for (p.tok == _Operator || p.tok == _Star) && p.prec > prec {
		t := new(Operation)
		t.pos = p.pos()
		t.Op = p.op
		tprec := p.prec
		p.next()
		t.X = x
		t.Y = p.binaryExpr(nil, tprec)
		x = t
	}
	return x
}'''
    new = '''func (p *parser) binaryExpr(x Expr, prec int) Expr {
	// don't trace binaryExpr - only leads to overly nested trace output

	if x == nil {
		x = p.unaryExpr()
	}
	for (p.tok == _Operator || p.tok == _Star) && p.prec > prec {
		if p.gecko && (p.op == GeckoCoalesce || p.op == GeckoQuestion) {
			// Gecko ?: and ?? bind less tightly than every Go operator.
			// Accept them only where a low-precedence expression is allowed,
			// and parse their operands with the same low precedence so that
			// ordinary Go operators remain part of the operand.
			if prec > precGecko {
				break
			}
			p.geckoUseRuntime = true
			lhs := x
			op := p.op
			pos := p.pos()
			p.next()
			if op == GeckoCoalesce {
				x = geckoCoalesce(pos, lhs, p.binaryExpr(nil, precGecko))
				continue
			}
			thenExpr := p.binaryExpr(nil, 0)
			if !p.got(_Colon) {
				p.syntaxError("expected : in ternary expression")
				p.advance(_Semi, _Rparen, _Rbrace)
			}
			x = geckoTernary(pos, lhs, thenExpr, p.binaryExpr(nil, 0))
			continue
		}
		t := new(Operation)
		t.pos = p.pos()
		t.Op = p.op
		tprec := p.prec
		p.next()
		t.X = x
		t.Y = p.binaryExpr(nil, tprec)
		x = t
	}
	return x
}'''
    return replace_once(text, old, new, "binary expression gecko operators")


def patch_pexpr_null(text: str) -> str:
    old = '''loop:
	for {
		pos := p.pos()
		switch p.tok {
		case _Dot:'''
    new = '''loop:
	for {
		pos := p.pos()
		switch p.tok {
		case _Operator:
			if !p.gecko {
				break loop
			}
			switch p.op {
			case GeckoQuestion, GeckoCoalesce:
				// Leave these for binaryExpr, which owns their lowering.
				break loop
			case GeckoOptChain:
				p.geckoUseRuntime = true
				p.next()
				if p.tok != _Name {
					p.syntaxError("expected name after ?.")
					x = p.badExpr()
					continue
				}
				recv := NewName(pos, "_geckoV")
				member := Expr(&SelectorExpr{expr: expr{node: node{pos: pos}}, X: recv, Sel: p.name()})
				x = geckoOptChain(pos, x, p.pexpr(member, false))
			case Not:
				p.geckoUseRuntime = true
				p.next()
				x = geckoUnwrap(pos, x)
			default:
				break loop
			}

		case _Dot:'''
    return replace_once(text, old, new, "postfix null operators")

def patch_operand(text: str) -> str:
    old = '''	case _Literal:
		return p.oliteral()
'''
    new = '''	case _Literal:
		if lit := p.oliteral(); p.gecko && lit != nil && lit.Kind == StringLit && len(lit.Value) > 1 && lit.Value[0] == '`' && strings.Contains(lit.Value, "${") {
			return p.geckoTemplateLit(lit)
		} else {
			return lit
		}
'''
    return replace_once(text, old, new, "template literal hook")


def patch_operand_named_import(text: str) -> str:
    old = '''func (p *parser) operand(keep_parens bool) Expr {
	if trace {
		defer p.trace("operand " + p.tok.String())()
	}

	switch p.tok {
	case _Name:
		return p.name()
'''
    new = '''func (p *parser) operand(keep_parens bool) Expr {
	if trace {
		defer p.trace("operand " + p.tok.String())()
	}

	switch p.tok {
	case _Name:
		if p.gecko {
			if p.lit == "this" && p.geckoReceiver != "" {
				pos := p.pos()
				p.next()
				return NewName(pos, p.geckoReceiver)
			}
			if p.lit == "new" {
				pos := p.pos()
				p.next()
				return p.geckoNewExpr(pos)
			}
			if p.lit == "super" {
				pos := p.pos()
				p.next()
				return NewName(pos, "super")
			}
			if backing, ok := p.geckoNamedImports[p.lit]; ok {
				pos := p.pos()
				parts := strings.Split(backing, ".")
				p.next()
				return &SelectorExpr{
					X:   NewName(pos, parts[0]),
					Sel: NewName(pos, parts[1]),
				}
			}
		}
		return p.name()
'''
    return replace_once(text, old, new, "named import references")


def patch_qualified_named_import(text: str) -> str:
    old = '''	var x Expr
	switch {
	case name != nil:
		x = name
	case p.tok == _Name:
		x = p.name()
	default:
'''
    new = '''	var x Expr
	switch {
	case name != nil:
		x = name
	case p.tok == _Name:
		if p.gecko {
			if backing, ok := p.geckoNamedImports[p.lit]; ok {
				pos := p.pos()
				parts := strings.Split(backing, ".")
				p.next()
				x = &SelectorExpr{
					X:   NewName(pos, parts[0]),
					Sel: NewName(pos, parts[1]),
				}
				for p.tok == _Dot {
					s := new(SelectorExpr)
					s.pos = p.pos()
					p.next()
					s.X = x
					s.Sel = p.name()
					x = s
				}
				if p.tok == _Lbrack {
					x = p.typeInstance(x)
				}
				return x
			}
		}
		x = p.name()
	default:
'''
    return replace_once(text, old, new, "named import types")


def patch_try_stmt(text: str) -> str:
    old = '''	// Most statements (assignments) start with an identifier;
	// look for it first before doing anything more expensive.
	if p.tok == _Name {
		p.clearPragma()
		lhs := p.exprList()
'''
    new = '''	// Gecko throw is a prefix expression mapped to panic(...).
	if p.gecko && p.tok == _Name && p.lit == "throw" {
		p.clearPragma()
		return p.geckoThrowStmt()
	}

	// Gecko try/catch/finally is lowered to a deferred-recover closure.
	if p.gecko && p.tok == _Name && p.lit == "try" {
		p.clearPragma()
		return p.geckoTryStmt()
	}

	// Most statements (assignments) start with an identifier;
	// look for it first before doing anything more expensive.
	if p.tok == _Name {
		p.clearPragma()
		lhs := p.exprList()
'''
    return replace_once(text, old, new, "try statement dispatch")


def patch_interface_decl(text: str) -> str:
    old = '''		case _Type:
			p.next()
			f.DeclList = p.appendGroup(f.DeclList, p.typeDecl)

		case _Var:'''
    new = '''		case _Type:
			p.next()
			f.DeclList = p.appendGroup(f.DeclList, p.typeDecl)

		case _Interface:
			p.next()
			if p.gecko {
				f.DeclList = append(f.DeclList, p.geckoInterfaceDecl())
			} else {
				f.DeclList = p.appendGroup(f.DeclList, p.typeDecl)
			}

		case _Var:'''
    return replace_once(text, old, new, "interface declaration")


def patch_untyped_param(text: str) -> str:
    old = """	if f.Name != nil || f.Type != nil {
		return f
	}

	p.syntaxError("expected " + tokstring(follow))"""
    new = """	if p.gecko && !p.geckoFuncResult && f.Name != nil && f.Type == nil {
		// Gecko common mode allows untyped parameters. Result lists contain
		// unnamed types ("func f(): (int, int)"), so they must keep the stock
		// Go interpretation instead of receiving the inference sentinel.
		f.Type = NewName(pos, geckoUntypedParam)
	}
	if f.Name != nil || f.Type != nil {
		return f
	}

	p.syntaxError("expected " + tokstring(follow))"""
    return replace_once(text, old, new, "untyped Gecko parameters")


def patch_class_dispatch(text: str) -> str:
    old = """		default:
			if p.tok == _Lbrace && len(f.DeclList) > 0 && isEmptyFuncDecl(f.DeclList[len(f.DeclList)-1]) {"""
    new = """		default:
			if p.gecko && p.tok == _Name && p.lit == "export" {
				p.geckoExportNames()
				break
			}
			if p.gecko && p.tok == _Name && p.lit == "class" {
				f.DeclList = append(f.DeclList, p.geckoClassDecl()...)
				break
			}
			if p.tok == _Lbrace && len(f.DeclList) > 0 && isEmptyFuncDecl(f.DeclList[len(f.DeclList)-1]) {"""
    return replace_once(text, old, new, "class declaration dispatch")


def patch_call_expr(text: str) -> str:
    old = """		case _Lparen:
			t := new(CallExpr)
			t.pos = pos
			p.next()
			t.Fun = x
			t.ArgList, t.HasDots = p.argList()"""
    new = """		case _Lparen:
			t := new(CallExpr)
			t.pos = pos
			p.next()
			t.Fun = x
			if id, ok := t.Fun.(*Name); ok {
				if _, isClass := p.geckoClasses[id.Value]; isClass {
					t.Fun = NewName(id.Pos(), geckoCtorName(geckoLowerFirst(id.Value)))
				}
			}
			t.ArgList, t.HasDots = p.argList()"""
    return replace_once(text, old, new, "class constructor calls")


def patch_shorthand_operand(text: str) -> str:
    old = """	case _Lbrack, _Chan, _Map, _Struct, _Interface:
		return p.type_() // othertype
"""
    new = """	case _Lbrace:
		if !p.gecko {
			x := p.badExpr()
			p.syntaxError("expected expression")
			p.advance(_Rparen, _Rbrack, _Rbrace)
			return x
		}
		pos := p.pos()
		p.next()
		return p.geckoBraceLiteral(pos)

	case _Lbrack:
		pos := p.pos()
		p.next()
		if !p.gecko {
			if p.got(_Rbrack) {
				return p.sliceType(pos)
			}
			return p.arrayType(pos, nil)
		}
		if p.tok == _Rbrack {
			p.next()
			return p.sliceType(pos)
		}
		if p.tok == _Literal && p.kind == IntLit {
			length := p.oliteral()
			if p.tok == _Rbrack {
				rbrack := p.pos()
				p.next()
				switch p.tok {
				case _Name, _Lbrack, _Map, _Struct, _Interface, _Chan, _Operator:
					// "[N]T{...}" is an array composite literal type. The
					// closing bracket is already consumed, so arrayType
					// (which expects it) cannot be reused here.
					t := new(ArrayType)
					t.pos = pos
					t.Len = length
					t.Elem = p.type_()
					return t
				}
				return geckoSingleArrayLiteral(pos, rbrack, length, p.geckoExpected)
			}
			return p.geckoArrayLiteral(pos, length)
		}
		if p.tok == _DotDotDot {
			p.next()
			p.want(_Rbrack)
			t := new(ArrayType)
			t.pos = pos
			t.Elem = p.type_()
			return t
		}
		return p.geckoArrayLiteral(pos, nil)

	case _Map:
		if !p.gecko {
			return p.type_()
		}
		// Gecko lets "map" be an ordinary identifier (func map(xs) {...}).
		// It is a map type only when a key type bracket follows.
		pos := p.pos()
		p.next()
		if p.tok != _Lbrack {
			return NewName(pos, "map")
		}
		p.next()
		t := new(MapType)
		t.pos = pos
		t.Key = p.type_()
		p.want(_Rbrack)
		t.Value = p.type_()
		return t

	case _Type:
		if !p.gecko {
			x := p.badExpr()
			p.syntaxError("expected expression")
			p.advance(_Rparen, _Rbrack, _Rbrace)
			return x
		}
		// Gecko lets "type" be an ordinary identifier (var type = ...).
		pos := p.pos()
		p.next()
		return NewName(pos, "type")

	case _Chan, _Struct, _Interface:
		return p.type_() // othertype
"""
    return replace_once(text, old, new, "shorthand literal operand")


def patch_operand_parens(text: str) -> str:
    old = '''	case _Lparen:
		pos := p.pos()
		p.next()
		p.xnest++
		x := p.expr()
		p.xnest--
		p.want(_Rparen)
'''
    new = '''	case _Lparen:
		pos := p.pos()
		p.next()
		p.xnest++
		if !p.gecko {
			x := p.expr()
			p.xnest--
			p.want(_Rparen)
			return x
		}
		var parts []Expr
		var fields []*Field
		if p.tok != _Rparen {
			for {
				part := p.expr()
				parts = append(parts, part)
				// A name followed by ':' starts a typed arrow parameter
				// list: (n: int, s: string): int => { ... }. A plain
				// parenthesized expression never has this shape (ternary
				// and slice colons are consumed inside expr()).
				if name, ok := part.(*Name); ok && p.tok == _Colon && fields == nil && len(parts) == 1 {
					fields = []*Field{}
					for {
						p.want(_Colon)
						var typ Expr
						if p.tok == _DotDotDot {
							dots := new(DotsType)
							dots.pos = p.pos()
							p.next()
							dots.Elem = p.type_()
							typ = dots
						} else {
							typ = p.type_()
						}
						fields = append(fields, geckoFieldExpr(name.Pos(), name.Value, typ))
						if !p.got(_Comma) {
							break
						}
						if p.tok != _Name {
							p.syntaxError("expected arrow parameter name")
							break
						}
						name = p.name()
						if p.tok != _Colon {
							fields = append(fields, geckoFieldExpr(name.Pos(), name.Value, NewName(name.Pos(), "any")))
							if !p.got(_Comma) {
								break
							}
							if p.tok != _Name {
								p.syntaxError("expected arrow parameter name")
								break
							}
							name = p.name()
						}
					}
					break
				}
				if p.tok != _Comma {
					break
				}
				p.next()
			}
		}
		p.xnest--
		p.want(_Rparen)
		var results []*Field
		if fields != nil && p.tok == _Colon {
			// Typed arrow result: (n: int): int => ... / ): void => ...
			p.next()
			if p.tok == _Name && (p.lit == "void" || p.lit == "Void") {
				p.next()
				results = []*Field{}
			} else if p.tok == _Lparen {
				p.next()
				for p.tok != _EOF && p.tok != _Rparen {
					if p.got(_Comma) {
						continue
					}
					if p.tok == _Name {
						// Named result "(label: string, ok: bool)": the
						// name is only a name when ':' follows; a bare
						// name is an unnamed result type. Parse the name
						// first, then decide.
						name := p.name()
						if p.got(_Colon) {
							results = append(results, geckoFieldExpr(name.Pos(), name.Value, p.type_()))
						} else {
							results = append(results, geckoFieldExpr(name.Pos(), "", p.qualifiedName(name)))
						}
					} else {
						results = append(results, geckoFieldExpr(p.pos(), "", p.type_()))
					}
					if p.tok != _Rparen && !p.got(_Comma) {
						p.syntaxError("expected , in arrow result list")
						p.advance(_Comma, _Rparen)
					}
				}
				p.want(_Rparen)
			} else {
				results = []*Field{geckoFieldExpr(p.pos(), "", p.type_())}
			}
		}
		if p.tok == _Operator && p.op == GeckoArrow {
			p.next()
			return p.geckoArrowLit(pos, parts, fields, results)
		}
		if fields != nil {
			p.syntaxError("expected => after typed arrow parameters")
		}
		var x Expr
		if len(parts) == 1 {
			x = parts[0]
		} else {
			x = p.badExpr()
		}
'''
    return replace_once(text, old, new, "parenthesized expression/arrow params")


def patch_file_lower_hook(text: str) -> str:
    old = """	p.clearPragma()
	f.EOF = p.pos()

	return f
}

func isEmptyFuncDecl"""
    new = """	p.clearPragma()
	f.EOF = p.pos()

	if strings.HasSuffix(p.file.Filename(), ".gk") {
		geckoInferCommonTypes(f)
		if p.geckoNameMap != nil {
			geckoRewriteNames(f, p.geckoNameMap)
		}
		geckoRewriteExportedFields(f, p.geckoNameMap, p.geckoExportedFields)
		geckoFoldCompoundAssign(f)
		if geckoLowerPrints(f) {
			p.geckoUseRuntime = true
			geckoEnsureFmt(f)
		} else if p.geckoUseFmt {
			geckoEnsureFmt(f)
		}
		if p.geckoUseRuntime {
			geckoEnsureRuntimeHelpers(p, f)
		}
	}

	return f
}

func isEmptyFuncDecl"""
    return replace_once(text, old, new, "print lowering hook")



def patch_keyword_names(text: str) -> str:
    # Gecko does not reserve "map" and "type" as identifiers: a program may
    # declare func map(xs) or var type = "tipo". The scanner still emits the
    # keyword tokens (map[K]V and type declarations need them), so the
    # parser accepts them where a plain name is expected.
    old = """func (p *parser) name() *Name {
\t// no tracing to avoid overly verbose output

\tif p.tok == _Name {
"""
    new = """func (p *parser) name() *Name {
\t// no tracing to avoid overly verbose output

\tif p.gecko && (p.tok == _Map || p.tok == _Type) {
\t\tn := NewName(p.pos(), p.tok.String())
\t\tp.next()
\t\treturn n
\t}
\tif p.tok == _Name {
"""
    text = replace_once(text, old, new, "keyword names in name()")
    old = """\tif p.tok == _Name {
\t\tf.Name = p.name()
\t\tf.TParamList, f.Type = p.funcType("")
"""
    new = """\tif p.tok == _Name || (p.gecko && (p.tok == _Map || p.tok == _Type)) {
\t\tf.Name = p.name()
\t\tf.TParamList, f.Type = p.funcType("")
"""
    text = replace_once(text, old, new, "keyword function names")
    old = """\tif p.tok == _Name || name != nil {
\t\t// name
\t\tif name == nil {
\t\t\tname = p.name()
\t\t}
"""
    new = """\tif p.tok == _Name || name != nil || (p.gecko && (p.tok == _Map || p.tok == _Type)) {
\t\t// name
\t\tif name == nil {
\t\t\tname = p.name()
\t\t}
"""
    return replace_once(text, old, new, "keyword parameter names")


def patch_optional_type(text: str) -> str:
    # Gecko "T?" is an optional (nullable) type and lowers to *T. Wrap
    # typeOrNil so every type position (results, vars, params, fields)
    # accepts the postfix without touching each caller.
    old = "func (p *parser) typeOrNil() Expr {\n"
    new = """func (p *parser) typeOrNil() Expr {
\ttyp := p.typeOrNilBase()
\tif typ != nil && p.gecko && p.tok == _Operator && p.op == GeckoQuestion {
\t\tpos := p.pos()
\t\tp.next() // Gecko: "User?" is *User
\t\treturn newIndirect(pos, typ)
\t}
\treturn typ
}

func (p *parser) typeOrNilBase() Expr {
"""
    return replace_once(text, old, new, "optional type postfix")


def patch_switch_scope(text: str) -> str:
    # Gecko allows statements before the first case clause; they run once,
    # before the tag is matched, and their scope is the whole switch:
    #   switch (n) { var label = makeLabel("one"); case 1: { ... } }
    # Lower to a block wrapping the switch so the declarations keep that
    # scope and evaluation order.
    old = """\tcase _Switch:
\t\treturn p.switchStmt()
"""
    new = """\tcase _Switch:
\t\tif p.gecko {
\t\t\treturn p.geckoSwitchStmt()
\t\t}
\t\treturn p.switchStmt()
"""
    return replace_once(text, old, new, "switch scope dispatch")


def patch_scanner_template(text: str) -> str:
    # A Gecko template literal may nest another template inside an
    # interpolation. The stock raw-string scan stops at the inner
    # backtick. In Gecko mode, scan with a small stack: template text,
    # interpolation braces, and quoted strings inside them.
    old = """func (s *scanner) rawString() {
\tok := true
\ts.nextch()
"""
    new = """func (s *scanner) rawString() {
\tif s.gecko {
\t\ts.geckoTemplateString()
\t\treturn
\t}
\tok := true
\ts.nextch()
"""
    text = replace_once(text, old, new, "template scanner dispatch")
    helper = r"""// geckoTemplateString scans a backtick literal in Gecko mode. Inside a
// ${...} interpolation, braces nest and quoted strings (including nested
// templates) may contain braces or backticks without ending the literal.
func (s *scanner) geckoTemplateString() {
	ok := true
	s.nextch() // opening backtick
	type frame struct {
		kind  rune // '`' template text, '{' interpolation, '"' or '\'' quoted
		depth int  // brace depth for interpolations
	}
	stack := []frame{{kind: '`'}}
	for len(stack) > 0 {
		if s.ch < 0 {
			s.errorAtf(0, "string not terminated")
			ok = false
			break
		}
		top := &stack[len(stack)-1]
		switch top.kind {
		case '`':
			switch s.ch {
			case '`':
				stack = stack[:len(stack)-1]
				s.nextch()
			case '$':
				s.nextch()
				if s.ch == '{' {
					stack = append(stack, frame{kind: '{', depth: 1})
					s.nextch()
				}
			default:
				s.nextch()
			}
		case '{':
			switch s.ch {
			case '"', '\'', '`':
				stack = append(stack, frame{kind: s.ch})
				s.nextch()
			case '{':
				top.depth++
				s.nextch()
			case '}':
				top.depth--
				s.nextch()
				if top.depth == 0 {
					stack = stack[:len(stack)-1]
				}
			default:
				s.nextch()
			}
		default: // quoted string or rune inside an interpolation
			switch {
			case s.ch == '\\':
				s.nextch()
				if s.ch >= 0 {
					s.nextch()
				}
			case s.ch == top.kind:
				stack = stack[:len(stack)-1]
				s.nextch()
			case s.ch == '\n':
				stack = stack[:len(stack)-1]
			default:
				s.nextch()
			}
		}
	}
	s.setLit(StringLit, ok)
}
"""
    marker = "func (s *scanner) comment(text string) {"
    assert text.count(marker) == 1
    return text.replace(marker, helper + "\n" + marker, 1)


GECKO_LOWER = r'''// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of the source code is governed by a BSD-style license
// that can be found in the LICENSE file.

// This file is injected into cmd/compile/internal/syntax by the direct
// Gecko-to-binary fork. It lowers Gecko's native print/println calls to
// calls into the backing fmt package, directly on the compiler AST. No Go
// source text is generated for the user program.

package syntax

import (
	"strconv"
	"strings"
)

type geckoPrintVisitor struct {
	calls []*CallExpr
}

func (v *geckoPrintVisitor) Visit(n Node) Visitor {
	if n != nil {
		if call, ok := n.(*CallExpr); ok {
			if id, ok := call.Fun.(*Name); ok {
				switch id.Value {
				case "print", "println", "quote", "input":
					v.calls = append(v.calls, call)
				}
			}
		}
		return v
	}
	return nil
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
			if p.geckoNamedImports == nil {
				p.geckoNamedImports = make(map[string]string)
			}
			p.geckoNamedImports[name.Value] = alias + "." + geckoTitle(name.Value)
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
		path.Value = geckoResolveImport(p.file.Filename(), path.Value)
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
	return list
}

// geckoInterfaceDecl parses a Gecko interface declaration. Gecko interfaces
// describe named field shapes, so the compiler AST receives a struct type.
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
		if p.tok != _Name {
			p.syntaxError("expected interface field name")
			p.advance(_Semi, _Rbrace)
			continue
		}
		name := p.name()
		if !p.got(_Colon) {
			p.syntaxError("expected : after interface field name")
			p.advance(_Semi, _Rbrace)
			continue
		}
		typ := p.type_()
		p.addField(styp, name.Pos(), name, typ, nil)
		if p.tok != _Rbrace && !p.got(_Semi) && !p.got(_Comma) {
			p.syntaxError("expected , or newline after interface field")
			p.advance(_Semi, _Rbrace)
		}
	}
	p.want(_Rbrace)
	d.Type = styp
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
	infos   []*geckoCommonFunc
	byName  map[string]*geckoCommonFunc
	funcs   map[string]string
	globals map[string]string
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
			if typ == "" {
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
	return typ != "" && typ != "any" && typ != "null" && typ != geckoUntypedParam && !strings.Contains(typ, geckoUntypedParam)
}

func geckoFuncResult(typ string) string {
	if !strings.HasPrefix(typ, "func(") {
		return ""
	}
	end := strings.Index(typ, ")")
	if end < 0 || end+1 >= len(typ) {
		return ""
	}
	rest := strings.TrimSpace(typ[end+1:])
	if strings.HasPrefix(rest, "(") {
		return "any"
	}
	return rest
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
		return ""
	case *CallExpr:
		if id, ok := x.Fun.(*Name); ok {
			switch id.Value {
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
			if typ, ok := env[id.Value]; ok {
				if result := geckoFuncResult(typ); result != "" {
					return result
				}
			}
			if ctx != nil {
				if callee, ok := ctx.byName[id.Value]; ok && geckoKnownType(callee.result) {
					return callee.result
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
		// for (_, part = range parts): when the value variable has a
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
				// More arguments than parameters: the last untyped
				// parameter is variadic (join("g", "e", ...) for
				// func join(parts) { for (_, part = range parts) }).
				name := callee.order[len(callee.order)-1]
				if typ := geckoExprType(arg, v.env, v.ctx); geckoKnownType(typ) {
					callee.variadic = true
					if current := callee.params[name]; !geckoKnownType(current) {
						callee.params[name] = "[]" + typ
					}
				}
				continue
			}
			name := callee.order[i]
			if current, exists := callee.params[name]; exists && geckoKnownType(current) && !callee.variadic {
				continue
			}
			if typ := geckoExprType(arg, v.env, v.ctx); geckoKnownType(typ) {
				if callee.variadic && i == len(callee.order)-1 {
					callee.params[name] = "[]" + typ
				} else if !geckoKnownType(callee.params[name]) {
					callee.params[name] = typ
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

// geckoExportNames consumes a Gecko export declaration. Exported identifiers
// keep their source spelling; the declaration itself has no compiler AST node.
func (p *parser) geckoExportNames() {
	p.next() // export
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	mark := func(name *Name) {
		if name != nil {
			p.geckoNameMap[name.Value] = name.Value
		}
	}
	if p.tok == _Lbrace {
		p.next()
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
			mark(p.name())
			if p.tok != _Rbrace && !p.got(_Semi) && !p.got(_Comma) {
				p.syntaxError("expected , or newline in export list")
				p.advance(_Semi, _Rbrace)
			}
		}
		p.want(_Rbrace)
		return
	}
	if p.tok == _Name {
		mark(p.name())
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
			typ = geckoUntypedParam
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
	if result == "" {
		result = geckoUntypedParam
	}
	return out + " " + result
}

func geckoRebuildFuncTypes(ctx *geckoCommonCtx) {
	for _, info := range ctx.infos {
		ctx.funcs[info.name] = geckoFuncTypeString(info)
	}
}

func geckoInferCommonTypes(f *File) {
	ctx := &geckoCommonCtx{
		byName:  make(map[string]*geckoCommonFunc),
		funcs:   make(map[string]string),
		globals: make(map[string]string),
	}
	hasUntyped := false
	for _, decl := range f.DeclList {
		if vd, ok := decl.(*VarDecl); ok && len(vd.NameList) == 1 {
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
			// A missing result list is inferred from return statements in
			// common mode, even when every parameter is explicitly typed
			// (func find(id: int) { return new User(...); return null }).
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

func geckoLowerPrints(f *File) bool {
	v := new(geckoPrintVisitor)
	Walk(f, v)
	if len(v.calls) == 0 {
		return false
	}

	name := NewName(f.PkgName.Pos(), "_geckoFmt")
	for _, call := range v.calls {
		id := call.Fun.(*Name)
		if id.Value == "input" {
			// input(prompt?) reads one line from stdin; see _geckoInput.
			call.Fun = NewName(id.Pos(), "_geckoInput")
			continue
		}
		sel := new(SelectorExpr)
		sel.pos = id.Pos()
		sel.X = name
		// println(os.Stderr, ...) writes to that stream, like the bridge.
		writer := false
		if (id.Value == "print" || id.Value == "println") && len(call.ArgList) > 1 {
			if arg, ok := call.ArgList[0].(*SelectorExpr); ok &&
				(arg.Sel.Value == "Stderr" || arg.Sel.Value == "Stdout") {
				writer = true
			}
		}
		switch id.Value {
		case "print":
			sel.Sel = NewName(id.Pos(), "Print")
			if writer {
				sel.Sel = NewName(id.Pos(), "Fprint")
			}
		case "println":
			sel.Sel = NewName(id.Pos(), "Println")
			if writer {
				sel.Sel = NewName(id.Pos(), "Fprintln")
			}
		case "quote":
			sel.Sel = NewName(id.Pos(), "Sprintf")
			spec := geckoBasicLit(`"%q"`, id.Pos())
			call.ArgList = append([]Expr{spec}, call.ArgList...)
		}
		call.Fun = sel
		start := 0
		if id.Value == "quote" || writer {
			start = 1
		}
		for i := start; i < len(call.ArgList); i++ {
			arg := call.ArgList[i]
			pos := arg.Pos()
			wrapper := NewName(pos, "_geckoPrintArg")
			call.ArgList[i] = &CallExpr{Fun: wrapper, ArgList: []Expr{arg}, expr: expr{node: node{pos: pos}}}
		}
	}
	return true
}


// geckoSwitchStmt parses a Gecko switch. Statements before the first case
// clause run once before matching and are scoped to the whole switch, so
// they lower to a block wrapping the switch statement.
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

	if len(pre) == 0 {
		return s
	}
	block := geckoBlockNode(s.Pos(), append(pre, s))
	// Scope positions must be monotonic: the block ends where the
	// switch ends, not where it starts.
	block.Rbrace = s.Rbrace
	return block
}

// geckoSplitTopCommas splits s on commas that are not nested in brackets
// or quotes. Template format specs use it for dynamic width/precision:
// ${price:*.*f, width, 3}.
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

// geckoClosure wraps statements in an immediately invoked func() any, the
// same shape produced by the frontend's textual null-safety lowering.
func geckoClosure(pos Pos, body []Stmt) Expr {
	ft := new(FuncType)
	ft.pos = pos
	ft.ResultList = []*Field{{Type: NewName(pos, "any"), node: node{pos: pos}}}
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
			params = append(params, geckoFieldExpr(name.Pos(), name.Value, NewName(name.Pos(), "any")))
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
		body = p.funcBody()
		if results != nil {
			ft.ResultList = results
		} else if result := geckoInferResult(body, paramTypes, nil, nil); result != "" {
			ft.ResultList = []*Field{geckoFieldNode(pos, "", result)}
		}
	} else {
		x := p.expr()
		body = geckoBlockNode(pos, []Stmt{geckoReturnNode(x.Pos(), x)})
		if results != nil {
			ft.ResultList = results
		} else {
			ft.ResultList = []*Field{geckoFieldNode(pos, "", geckoExprResultType(x, paramTypes, nil, nil))}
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

// geckoThrowStmt lowers Gecko's prefix `throw expr` to a panic(expr) call.
func (p *parser) geckoThrowStmt() Stmt {
	pos := p.pos()
	p.next() // throw
	arg := p.expr()
	s := new(ExprStmt)
	s.pos = pos
	s.simpleStmt.stmt.node.pos = pos
	s.X = geckoCallNode(pos, NewName(pos, "panic"), []Expr{arg})
	return s
}

// geckoTryStmt lowers try/catch/finally to the same deferred-recover closure
// produced by the frontend's Go emitter. The catch defer is registered after
// the finally defer so recover runs before cleanup on LIFO defer order.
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

	s := new(ExprStmt)
	s.pos = pos
	s.simpleStmt.stmt.node.pos = pos
	s.X = geckoVoidClosure(pos, list)
	return s
}

func geckoDefineV(pos Pos, x Expr) *AssignStmt {
	s := new(AssignStmt)
	s.pos = pos
	s.simpleStmt.stmt.node.pos = pos
	s.Op = Def
	s.Lhs = NewName(pos, "_geckoV")
	s.Rhs = x
	return s
}

func geckoReturn(pos Pos, x Expr) *ReturnStmt {
	s := new(ReturnStmt)
	s.pos = pos
	s.stmt.node.pos = pos
	s.Results = x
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
		expr: expr{node: node{pos: pos}},
		Fun:     NewName(pos, "_geckoIsNil"),
		ArgList: []Expr{NewName(pos, "_geckoV")},
	}
}

// geckoCoalesce lowers `lhs ?? rhs` to a nil-checking closure.
func geckoCoalesce(pos Pos, lhs, rhs Expr) Expr {
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), geckoReturn(pos, rhs)),
		geckoReturn(pos, NewName(pos, "_geckoV")),
	}
	return geckoClosure(pos, body)
}

// geckoOptChain lowers `lhs?.member...` to a nil-short-circuiting closure.
// The member expression already refers to the closure-local `_geckoV`.
func geckoOptChain(pos Pos, lhs, member Expr) Expr {
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), geckoReturn(pos, NewName(pos, "nil"))),
		geckoReturn(pos, member),
	}
	return geckoClosure(pos, body)
}

// geckoUnwrap lowers a postfix `lhs!` to a nil-panicking closure.
func geckoUnwrap(pos Pos, lhs Expr) Expr {
	panicArg := geckoBasicLit(strconv.Quote("attempt to unwrap null"), pos)
	panicCall := &ExprStmt{simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}, X: &CallExpr{
		expr: expr{node: node{pos: pos}},
		Fun:     NewName(pos, "panic"),
		ArgList: []Expr{panicArg},
	}}
	body := []Stmt{
		geckoDefineV(pos, lhs),
		geckoIfThen(pos, geckoIsNilCall(pos), panicCall),
		geckoReturn(pos, &CallExpr{
			expr: expr{node: node{pos: pos}},
			Fun:     NewName(pos, "_geckoUnwrap"),
			ArgList: []Expr{NewName(pos, "_geckoV")},
		}),
	}
	return geckoClosure(pos, body)
}

// geckoTernary lowers `cond ? then : else` to a closure. The format-spec
// splitter in geckoSplitSpec keeps template colons out of the parser path.
func geckoTernary(pos Pos, cond, thenExpr, elseExpr Expr) Expr {
	return &CallExpr{
		expr: expr{node: node{pos: pos}},
		Fun:     NewName(pos, "_geckoTernary"),
		ArgList: []Expr{cond, thenExpr, elseExpr},
	}
}

// geckoEnsureRuntimeHelpers injects the reflection helpers used by lowered
// null-safety expressions. They come from a small auxiliary parser so the
// compiler never needs a generated Go file on disk.
func geckoEnsureRuntimeHelpers(p *parser, f *File) {
	for _, decl := range f.DeclList {
		if fd, ok := decl.(*FuncDecl); ok && fd.Name != nil && fd.Name.Value == "_geckoIsNil" {
			return
		}
	}
	// The helpers are parsed as part of the user file so their positions have
	// a real file base. //go:noinline keeps them out of unified export data,
	// which otherwise loses the synthetic position base during inlining.
	const helpers = `package geckohelpers

import _geckoBufio "bufio"
import _geckoHelperFmt "fmt"
import _geckoOS "os"
import _geckoReflect "reflect"
import _geckoStrings "strings"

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

var _geckoStdin = _geckoBufio.NewReader(_geckoOS.Stdin)

//go:noinline
func _geckoInput(prompt ...any) string {
	for _, part := range prompt {
		_geckoOS.Stdout.WriteString(_geckoSprint(part))
	}
	line, _ := _geckoStdin.ReadString('\n')
	return _geckoStrings.TrimSpace(line)
}

func _geckoSprint(v any) string {
	return _geckoHelperFmt.Sprint(v)
}

//go:noinline
func _geckoPrintArg(v any) any {
	if _geckoIsNil(v) {
		return "null"
	}
	return v
}
`
	var q parser
	helperSrc := strings.Repeat("\n", int(f.EOF.Line())+2) + helpers
	q.init(f.PkgName.Pos().Base(), strings.NewReader(helperSrc), func(error) {}, p.pragh, 0)
	q.next()
	hf := q.fileOrNil()
	if hf == nil {
		return
	}
	// The helpers are parsed as part of the user file, so their imports
	// went through the project's alias map: a project aliasing "strings"
	// to a local package would silently rebind _geckoStrings. Pin the
	// helper imports back to the standard library paths they name.
	for _, decl := range hf.DeclList {
		imp, ok := decl.(*ImportDecl)
		if !ok || imp.LocalPkgName == nil || imp.Path == nil {
			continue
		}
		switch imp.LocalPkgName.Value {
		case "_geckoBufio":
			imp.Path.Value = `"bufio"`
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
	f.DeclList = append(f.DeclList, hf.DeclList...)
}

// geckoTemplateLit lowers a raw backtick string containing ${...} to string
// concatenation and fmt calls, directly on the compiler AST.
func (p *parser) geckoTemplateLit(lit *BasicLit) Expr {
	p.geckoUseFmt = true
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
			p.errorAt(lit.Pos(), "unterminated template interpolation")
			return lit
		}
		inner := body[open+2 : close]
		exprSrc, spec := geckoSplitSpec(inner)
		x := p.geckoTemplateExpr(exprSrc, lit.Pos())
		fmtName := NewName(lit.Pos(), "_geckoFmt")
		method := "Sprint"
		args := []Expr{x}
		if spec != "" {
			method = "Sprintf"
			// Dynamic width/precision follow the spec, comma-separated:
			// ${price:*.*f, width, 3} is Sprintf("%*.*f", width, 3, price).
			fields := geckoSplitTopCommas(spec)
			format := geckoBasicLit(strconv.Quote("%"+fields[0]), lit.Pos())
			args = []Expr{format}
			for _, field := range fields[1:] {
				args = append(args, p.geckoTemplateExpr(field, lit.Pos()))
			}
			args = append(args, x)
		}
		sel := &SelectorExpr{expr: expr{node: node{pos: lit.Pos()}}, X: fmtName, Sel: NewName(lit.Pos(), method)}
		parts = append(parts, &CallExpr{expr: expr{node: node{pos: lit.Pos()}}, Fun: sel, ArgList: args})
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

// geckoSplitSpec separates a format spec after a top-level colon. A ternary
// colon is not a format spec; nested colons (slices, maps, templates) are
// skipped by tracking bracket depth.
func geckoSplitSpec(s string) (string, string) {
	depth := 0
	var quote byte
	ternary := false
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
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
			}
		}
	}
	return strings.TrimSpace(s), ""
}

func (p *parser) geckoTemplateExpr(src string, pos Pos) Expr {
	var q parser
	q.init(p.file, strings.NewReader(src), func(err error) {}, nil, 0)
	// The interpolation is part of the enclosing file and scope: class
	// constructors, named imports and the method receiver must resolve
	// the same way they do outside the template.
	q.geckoClasses = p.geckoClasses
	q.geckoClassInfo = p.geckoClassInfo
	q.geckoNamedImports = p.geckoNamedImports
	q.geckoReceiver = p.geckoReceiver
	q.geckoParent = p.geckoParent
	q.geckoExpected = p.geckoExpected
	q.next()
	x := q.expr()
	if q.geckoUseRuntime {
		p.geckoUseRuntime = true
	}
	if q.geckoUseFmt {
		p.geckoUseFmt = true
	}
	if q.tok != _EOF {
		q.syntaxError("invalid template expression")
	}
	if x == nil {
		b := p.badExpr()
		b.pos = pos
		return b
	}
	return x
}

type geckoClassInfo struct {
	typeName   string
	ctorName   string
	parent     string
	ctorParams int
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

// geckoRewriteExportedFields mirrors the bridge's NameMap: fields exported by
// another package keep their source spelling in Gecko but need Go's exported
// spelling in the compiler AST. Identifiers with an explicit local mapping are
// left alone.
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

func geckoCtorName(typeName string) string {
	if typeName == "" {
		return ""
	}
	return "New" + strings.ToUpper(typeName[:1]) + typeName[1:]
}

func geckoIsClassModifier(text string) bool {
	switch text {
	case "public", "private", "protected", "readonly":
		return true
	}
	return false
}

func geckoExprTypeName(x Expr) string {
	switch x := x.(type) {
	case *Name:
		return x.Value
	case *SelectorExpr:
		return geckoExprTypeName(x.Sel)
	case *Operation:
		if x.Op == Mul && x.Y == nil {
			return "*" + geckoExprTypeName(x.X)
		}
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
	if strings.HasPrefix(name, "*") {
		return geckoUnaryNode(pos, Mul, geckoTypeExpr(pos, strings.TrimSpace(strings.TrimPrefix(name, "*"))))
	}
	if strings.HasPrefix(name, "[]") {
		t := new(SliceType)
		t.pos = pos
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
				v.out = append(v.out, geckoFieldAssign{field: sel.Sel.Value, param: param, pos: as.Pos()})
			}
		}
	}
	return v
}

func geckoRewriteSuper(body *BlockStmt, receiver, parent string) bool {
	if body == nil || parent == "" {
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
		lhs := geckoSelectNode(call.Pos(), NewName(call.Pos(), receiver), parent)
		ctor := NewName(call.Pos(), geckoCtorName(parent))
		rhs := geckoUnaryNode(call.Pos(), Mul, geckoCallNode(call.Pos(), ctor, call.ArgList))
		body.List[i] = geckoAssignNode(call.Pos(), lhs, rhs)
	}
	return found
}

type geckoReturnCollector struct {
	params  map[string]string
	fields  map[string]string
	results map[string]string
	types   []string
}

func geckoExprResultType(x Expr, params, fields, results map[string]string) string {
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
		if t, ok := fields[x.Sel.Value]; ok {
			return t
		}
	case *CallExpr:
		switch fun := x.Fun.(type) {
		case *Name:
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
			return "*" + geckoExprResultType(x.X, params, fields, results)
		}
		if x.Y != nil {
			switch x.Op {
			case Eql, Neq, Lss, Leq, Gtr, Geq, OrOr, AndAnd:
				return "bool"
			}
			if typ := geckoExprResultType(x.X, params, fields, results); typ != "any" {
				return typ
			}
			return geckoExprResultType(x.Y, params, fields, results)
		}
	}
	return "any"
}

func (v *geckoReturnCollector) Visit(n Node) Visitor {
	if _, ok := n.(*FuncLit); ok {
		return nil
	}
	if ret, ok := n.(*ReturnStmt); ok && ret.Results != nil {
		v.types = append(v.types, geckoExprResultType(ret.Results, v.params, v.fields, v.results))
	}
	return v
}

func geckoInferResult(body *BlockStmt, params, fields, results map[string]string) string {
	if body == nil {
		return ""
	}
	v := &geckoReturnCollector{params: params, fields: fields, results: results}
	Walk(body, v)
	if len(v.types) == 0 {
		return ""
	}
	for _, typ := range v.types[1:] {
		if typ != v.types[0] {
			return "any"
		}
	}
	return v.types[0]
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
			isProperty = true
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
		lower := geckoLowerFirst(name.Value)
		params = append(params, geckoFieldExpr(name.Pos(), lower, typ))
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

// geckoNewExpr lowers `new Class(...)` to the generated constructor helper.
func (p *parser) geckoNewExpr(pos Pos) Expr {
	if p.tok != _Name {
		// `new(T)` is Go's builtin, used for zero values of type parameters.
		return NewName(pos, "new")
	}
	name := p.name()
	if _, ok := p.geckoClasses[name.Value]; ok {
		return NewName(pos, geckoCtorName(geckoLowerFirst(name.Value)))
	}
	return NewName(pos, "new")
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
	if p.tok == _Name && p.lit == "extends" {
		p.next()
		if p.tok == _Name {
			parent = geckoLowerFirst(p.name().Value)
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
	info := &geckoClassInfo{typeName: typeName, ctorName: ctorName, parent: parent}
	p.geckoClasses[name.Value] = typeName
	p.geckoClassInfo[name.Value] = info
	p.geckoClassInfo[typeName] = info
	p.geckoNameMap[name.Value] = typeName

	p.want(_Lbrace)
	fields := []*Field{}
	fieldTypes := make(map[string]string)
	methods := []*FuncDecl{}
	var ctorParams []*Field
	var promoted []string
	ctorParamTypes := make(map[string]string)
	var ctorBody *BlockStmt

	oldReceiver, oldParent, oldInCtor := p.geckoReceiver, p.geckoParent, p.geckoInCtor
	for p.tok != _EOF && p.tok != _Rbrace {
		if p.got(_Semi) {
			continue
		}
		for p.tok == _Name && geckoIsClassModifier(p.lit) {
			p.next()
		}
		if p.tok != _Name {
			p.syntaxError("expected class member")
			p.advance(_Semi, _Rbrace)
			continue
		}
		member := p.name()
		memberPos := member.Pos()

		if member.Value == "constructor" {
			ctorParams, promoted, ctorParamTypes = p.geckoClassParams()
			info.ctorParams = len(ctorParams)
			for _, f := range ctorParams {
				if f.Name != nil {
					p.geckoNameMap[f.Name.Value] = geckoLowerFirst(f.Name.Value)
				}
			}
			p.geckoReceiver = "_geckoThis"
			p.geckoParent = parent
			p.geckoInCtor = true
			if p.tok == _Lbrace {
				ctorBody = p.funcBody()
			}
			p.geckoInCtor = false
			continue
		}

		if p.got(_Colon) {
			typ := p.type_()
			lower := geckoLowerFirst(member.Value)
			fields = append(fields, geckoFieldExpr(memberPos, lower, typ))
			fieldTypes[member.Value] = geckoExprTypeName(typ)
			p.geckoNameMap[member.Value] = lower
			continue
		}

		_, ft := p.funcType("")
		methodName := geckoLowerFirst(member.Value)
		p.geckoNameMap[member.Value] = methodName
		paramTypes := geckoFieldNames(ft.ParamList)
		for field, typ := range paramTypes {
			fieldTypes[field] = typ
		}
		for _, f := range ft.ParamList {
			if f.Name != nil {
				p.geckoNameMap[f.Name.Value] = geckoLowerFirst(f.Name.Value)
			}
		}
		p.geckoReceiver = "_geckoThis"
		p.geckoParent = parent
		p.geckoInCtor = false
		var body *BlockStmt
		if p.tok == _Lbrace {
			body = p.funcBody()
		}
		result := geckoInferResult(body, paramTypes, fieldTypes, p.geckoMethodResults)
		if result != "" && len(ft.ResultList) == 0 {
			ft.ResultList = []*Field{geckoFieldNode(memberPos, "", result)}
		}
		if result != "" {
			p.geckoMethodResults[methodName] = result
		}
		recvType := geckoUnaryNode(memberPos, Mul, NewName(memberPos, typeName))
		recv := geckoFieldExpr(memberPos, "_geckoThis", recvType)
		methods = append(methods, geckoFuncDeclNode(memberPos, methodName, ft, body, recv))
	}
	p.want(_Rbrace)
	p.geckoReceiver, p.geckoParent, p.geckoInCtor = oldReceiver, oldParent, oldInCtor

	assignments := []geckoFieldAssign{}
	if ctorBody != nil {
		collector := &geckoAssignCollector{receiver: "_geckoThis"}
		Walk(ctorBody, collector)
		assignments = collector.out
	}
	assignedParams := make(map[string]bool)
	for _, assignment := range assignments {
		lower := geckoLowerFirst(assignment.field)
		p.geckoNameMap[assignment.field] = lower
		assignedParams[assignment.param] = true
		if !geckoHasField(fields, lower) {
			typ := ctorParamTypes[assignment.param]
			if typ == "" {
				typ = "any"
			}
			fields = append(fields, geckoFieldNode(assignment.pos, lower, typ))
			fieldTypes[assignment.field] = typ
		}
	}
	for _, param := range promoted {
		if assignedParams[param] || param == "_" {
			continue
		}
		lower := geckoLowerFirst(param)
		if !geckoHasField(fields, lower) {
			typ := ctorParamTypes[param]
			if typ == "" {
				typ = "any"
			}
			fields = append(fields, geckoFieldNode(pos, lower, typ))
			fieldTypes[param] = typ
		}
		p.geckoNameMap[param] = lower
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
		hasSuper = geckoRewriteSuper(ctorBody, "_geckoThis", parent)
	}
	if parent != "" && !hasSuper {
		if info, ok := p.geckoClassInfo[parent]; ok && info.ctorParams == 0 {
			lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), parent)
			rhs := geckoUnaryNode(pos, Mul, geckoCallNode(pos, NewName(pos, geckoCtorName(parent)), nil))
			ctorBodyList = append(ctorBodyList, geckoAssignNode(pos, lhs, rhs))
		}
	}
	for _, param := range promoted {
		if assignedParams[param] || param == "_" {
			continue
		}
		lower := geckoLowerFirst(param)
		lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), lower)
		ctorBodyList = append(ctorBodyList, geckoAssignNode(pos, lhs, NewName(pos, lower)))
	}
	if ctorBody != nil {
		ctorBodyList = append(ctorBodyList, ctorBody.List...)
	}
	ctorBodyList = append(ctorBodyList, geckoReturnNode(pos, NewName(pos, "_geckoThis")))
	ctorDecl := geckoFuncDeclNode(pos, ctorName, ctorType, geckoBlockNode(pos, ctorBodyList), nil)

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

func geckoInferTypeExpr(x Expr, pos Pos) Expr {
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
			return geckoUnaryNode(pos, Mul, geckoInferTypeExpr(x.X, pos))
		}
	case *CompositeLit:
		if x.Type != nil {
			return x.Type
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
	typ, pointer := geckoDerefExpected(expected)
	if typ == nil {
		elem := geckoInferTypeExpr(first, pos)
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

// geckoArrayLiteral parses [a, b, ...] in a value position and emits the
// backing slice or array composite literal.
func (p *parser) geckoArrayLiteral(pos Pos, first Expr) Expr {
	expected := p.geckoExpected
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
		if len(elems) > 0 {
			elem = geckoInferTypeExpr(elems[0], pos)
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

// geckoBraceLiteral parses {key: value, ...} in a value position. Literal
// keys produce a map; identifier keys produce an anonymous struct unless the
// declaration supplies a named type.
func (p *parser) geckoBraceLiteral(pos Pos) Expr {
	expected := p.geckoExpected
	base, pointer := geckoDerefExpected(expected)
	keyExpected, valueExpected, expectedMap := geckoMapParts(base)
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
		case _Name:
			wasName = true
			ident = p.name()
			keyName = ident.Value
			key = ident
		default:
			p.syntaxError("expected key in shortcut literal")
			p.advance(_Colon, _Comma, _Rbrace)
			continue
		}
		if first && !expectedMap && !wasName {
			isMap = true
		}
		if isMap && wasName && ident != nil {
			key = geckoStringLit(ident.Value, ident.Pos())
		}
		if !p.got(_Colon) {
			p.syntaxError("expected : after shortcut literal key")
			p.advance(_Comma, _Rbrace)
			continue
		}

		saved := p.geckoExpected
		if isMap {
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
				keyType = geckoInferTypeExpr(key, keyPos)
			}
			if valueExpected != nil {
				valueType = valueExpected
			} else if valueType == nil {
				valueType = geckoInferTypeExpr(value, value.Pos())
			}
		} else if base == nil && keyName != "" {
			fields = append(fields, geckoFieldExpr(keyPos, keyName, geckoInferTypeExpr(value, value.Pos())))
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

/* geckoSameFoldExpr compares two call-free expressions structurally. Source
 * positions are ignored: a map index and the same index on the right-hand
 * side of an assignment are equivalent for the compound fold. */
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

/* geckoCallFreeFoldExpr accepts only shapes whose evaluation has no observable
 * side effects, so folding cannot change how many times a call runs. */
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

/* geckoFoldCompoundAssign rewrites `x = x + y` into `x += y` on the syntax
 * tree. For map indexes the compiler then evaluates the key and performs the
 * lookup once instead of twice, matching the bridge's generated Go. */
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

'''


def patch_go_build_gecko_sources(text: str) -> str:
    """Teach go/build that .gk is a Go source extension.

    cmd/go uses go/build.ImportDir to load local packages. Without these
    patches a directory containing only .gk files has no GoFiles, so the
    package is invisible even though the patched compiler can parse it.
    """
    text = replace_once(
        text,
        '''		if err != nil && strings.HasSuffix(name, ".go") {''',
        '''		if err != nil && (strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".gk")) {''',
        "go/build bad Gecko file",
    )
    text = replace_once(
        text,
        '''			} else if ext == ".go" {
				p.IgnoredGoFiles = append(p.IgnoredGoFiles, name)''',
        '''			} else if ext == ".go" || ext == ".gk" {
				p.IgnoredGoFiles = append(p.IgnoredGoFiles, name)''',
        "go/build ignored Gecko file",
    )
    text = replace_once(
        text,
        '''		switch ext {
		case ".go":
			// keep going''',
        '''		switch ext {
		case ".go", ".gk":
			// keep going''',
        "go/build Gecko source switch",
    )
    text = replace_once(
        text,
        '''	case ".syso":
		return &p.SysoFiles
	}
	return nil''',
        '''	case ".syso":
		return &p.SysoFiles
	case ".gk":
		return &p.GoFiles
	}
	return nil''',
        "go/build Gecko file list",
    )
    text = replace_once(
        text,
        '''		if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".go") {
			return true''',
        '''		if !ent.IsDir() && (strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), ".gk")) {
			return true''',
        "go/build has Gecko files",
    )
    text = replace_once(
        text,
        '''	if strings.HasSuffix(name, ".go") {
		err = readGoInfo(f, info)
		if strings.HasSuffix(name, "_test.go") {''',
        '''	if strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".gk") {
		err = readGoInfo(f, info)
		if strings.HasSuffix(name, "_test.go") {''',
        "go/build read Gecko info",
    )
    return text


def patch_go_imports_scan_gecko_sources(text: str) -> str:
    text = replace_once(
        text,
        '''strings.HasSuffix(name, ".go") && MatchFile(name, tags)''',
        '''(strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".gk")) && MatchFile(name, tags)''',
        "cmd/go imports scan Gecko sources",
    )
    return replace_once(
        text,
        '''			m[q] = true''',
        '''			q = geckoResolveImport(name, q)
			m[q] = true''',
        "cmd/go imports resolve Gecko aliases",
    )


def patch_go_load_gecko_sources(text: str) -> str:
    text = replace_once(
        text,
        '''		if !f.IsDir() && strings.HasSuffix(f.Name(), ".go") {''',
        '''		if !f.IsDir() && (strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), ".gk")) {''',
        "cmd/go load has Gecko files",
    )
    text = replace_once(
        text,
        '''	_, elem := filepath.Split(src)
	return elem[:len(elem)-len(".go")]''',
        '''	_, elem := filepath.Split(src)
	if strings.HasSuffix(elem, ".go") {
		return elem[:len(elem)-len(".go")]
	}
	return elem[:len(elem)-len(".gk")]''',
        "cmd/go load Gecko executable name",
    )
    text = replace_once(
        text,
        '''		if !strings.HasSuffix(f, ".go") {''',
        '''		if !strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, ".gk") {''',
        "cmd/go load named Gecko file",
    )
    text = replace_once(
        text,
        '''		if strings.HasSuffix(p, ".go") {''',
        '''		if strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".gk") {''',
        "cmd/go load Gecko pattern",
    )
    text = replace_once(
        text,
        '''			if modroot != "" {
				if rp, err := modindex.GetPackage(modroot, r.dir); err == nil {
					data.p, data.err = rp.Import(cfg.BuildContext, buildMode)
					goto Happy
				} else if !errors.Is(err, modindex.ErrNotIndexed) {
					base.Fatal(err)
				}
			}''',
        '''			useModindex := modroot != ""
			if useModindex {
				// The module index only knows about .go files. A directory with
				// real Gecko sources must go through build.ImportDir, which the
				// patched go/build handles natively.
				if entries, readErr := os.ReadDir(r.dir); readErr == nil {
					for _, entry := range entries {
						if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".gk") {
							useModindex = false
							break
						}
					}
				}
			}
			if useModindex {
				if rp, err := modindex.GetPackage(modroot, r.dir); err == nil {
					data.p, data.err = rp.Import(cfg.BuildContext, buildMode)
					goto Happy
				} else if !errors.Is(err, modindex.ErrNotIndexed) {
					base.Fatal(err)
				}
			}''',
        "cmd/go load bypass module index for Gecko",
    )
    return text


def patch_go_modload_load_scan_dir(text: str) -> str:
    return replace_once(
        text,
        '''func scanDir(modroot string, dir string, tags map[string]bool) (imports_, testImports []string, err error) {
	if ip, mierr := modindex.GetPackage(modroot, dir); mierr == nil {
		imports_, testImports, err = ip.ScanDir(tags)
		goto Happy
	} else if !errors.Is(mierr, modindex.ErrNotIndexed) {
		return nil, nil, mierr
	}

	imports_, testImports, err = imports.ScanDir(dir, tags)''',
        '''func scanDir(modroot string, dir string, tags map[string]bool) (imports_, testImports []string, err error) {
	// The module index ignores .gk files. Directories with real Gecko sources
	// must be scanned by the patched cmd/go importer instead.
	useModindex := modroot != ""
	if useModindex {
		if entries, readErr := os.ReadDir(dir); readErr == nil {
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".gk") {
					useModindex = false
					break
				}
			}
		}
	}
	if useModindex {
		if ip, mierr := modindex.GetPackage(modroot, dir); mierr == nil {
			imports_, testImports, err = ip.ScanDir(tags)
			goto Happy
		} else if !errors.Is(mierr, modindex.ErrNotIndexed) {
			return nil, nil, mierr
		}
	}

	imports_, testImports, err = imports.ScanDir(dir, tags)''',
        "cmd/go scanDir bypass module index for Gecko",
    )


def patch_go_modload_gecko_sources(text: str) -> str:
    return replace_once(
        text,
        '''		// modindex.GetPackage will return ErrNotIndexed for any directories which
		// are reached through a symlink, so that they will be handled by
		// fsys.IsGoDir below.
		if ip, err := modindex.GetPackage(mdir, dir); err == nil {
			return ip.IsGoDir()
		} else if !errors.Is(err, modindex.ErrNotIndexed) {
			return false, err
		}
		return fsys.IsGoDir(dir)''',
        '''		// The modindex only tracks .go files. For local module trees, where
		// Gecko sources live, ask the patched filesystem scanner instead.
		if isLocal {
			return fsys.IsGoDir(dir)
		}
		if ip, err := modindex.GetPackage(mdir, dir); err == nil {
			return ip.IsGoDir()
		} else if !errors.Is(err, modindex.ErrNotIndexed) {
			return false, err
		}
		return fsys.IsGoDir(dir)''',
        "cmd/go modload local Gecko package",
    )


def patch_go_work_gecko_sources(text: str) -> str:
    text = replace_once(
        text,
        '''		} else if !strings.HasSuffix(name, ".go") {
			continue''',
        '''		} else if !strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".gk") {
			continue''',
        "cmd/go work cached Gecko files",
    )
    text = replace_once(
        text,
        '''	// Classify files based on .go extension.
	// srcfiles does not include raw cgo files.
	var gofiles, nongofiles []string
	for _, name := range srcfiles {
		if strings.HasSuffix(name, ".go") {''',
        '''	// Classify files based on .go and .gk extensions.
	// srcfiles does not include raw cgo files.
	var gofiles, nongofiles []string
	for _, name := range srcfiles {
		if strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".gk") {''',
        "cmd/go work vet Gecko files",
    )
    return text


def patch_go_work_gc_gecko_sources(text: str) -> str:
    return replace_once(
        text,
        '''			isGo := strings.HasSuffix(filename, ".go") || strings.HasSuffix(filename, ".s")''',
        '''			isGo := strings.HasSuffix(filename, ".go") || strings.HasSuffix(filename, ".gk") || strings.HasSuffix(filename, ".s")''',
        "cmd/go work gc Gecko overlay",
    )


def patch_go_fsys_gecko_sources(text: str) -> str:
    return replace_once(
        text,
        '''		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {''',
        '''		if d.IsDir() || !(strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), ".gk")) {''',
        "cmd/go fsys Gecko directory",
    )


def patch_go_parser_import(text: str) -> str:
    old = '''	pos := p.pos
	end := p.pos
	var path string
	if p.tok == token.STRING {
		path = p.lit'''
    new = '''	// Gecko named imports and combined imports put tokens between the local
	// name and the module path. cmd/go only needs the path, so skip them.
	for p.tok != token.STRING && p.tok != token.SEMICOLON && p.tok != token.EOF && p.tok != token.RPAREN {
		p.next()
	}

	pos := p.pos
	end := p.pos
	var path string
	if p.tok == token.STRING {
		path = geckoResolveImport(p.file.Name(), p.lit)'''
    return replace_once(text, old, new, "go/parser ES import")


def patch_go_build_read_import(text: str) -> str:
    old = '''func (r *importReader) readImport() {
	c := r.peekByte(true)
	if c == '.' {
		r.peek = 0
	} else if isIdent(c) {
		r.readIdent()
	}
	r.readString()
}'''
    new = '''func (r *importReader) readImport() {
	c := r.peekByte(true)
	if c == '.' {
		r.peek = 0
	} else if isIdent(c) {
		r.readIdent()
	}
	// Gecko named/combined imports put braces, commas and "from" between
	// the local name and the module path. cmd/go only needs the path.
	for r.err == nil && !r.eof {
		c = r.peekByte(true)
		if c == '"' || c == '`' || c == ')' || c == 0 {
			break
		}
		r.peek = 0
	}
	if r.err == nil && !r.eof && r.peek != ')' {
		r.readString()
	}
}'''
    return replace_once(text, old, new, "go/build Gecko import scan")


def patch_go_imports_read_import(text: str) -> str:
    old = '''func (r *importReader) readImport(imports *[]string) {
\tc := r.peekByte(true)
\tif c == '.' {
\t\tr.peek = 0
\t} else if isIdent(c) {
\t\tr.readIdent()
\t}
\tr.readString(imports)
}'''
    new = '''func (r *importReader) readImport(imports *[]string) {
\tc := r.peekByte(true)
\tif c == '.' {
\t\tr.peek = 0
\t} else if isIdent(c) {
\t\tr.readIdent()
\t}
\t// Gecko named/combined imports put braces, commas and "from" between
\t// the local name and the module path. cmd/go only needs the path.
\tfor r.err == nil && !r.eof {
\t\tc = r.peekByte(true)
\t\tif c == '"' || c == '`' || c == ')' || c == 0 {
\t\t\tbreak
\t\t}
\t\tr.peek = 0
\t}
\tif r.err == nil && !r.eof && r.peek != ')' {
\t\tr.readString(imports)
\t}
}'''
    return replace_once(text, old, new, "cmd/go imports Gecko import scan")


def patch_go_parser_injected_imports(text: str) -> str:
    old = '''	// parse source
	p.init(file, text, mode)
	f = p.parseFile()

	return
}'''
    new = '''	// parse source
	p.init(file, text, mode)
	f = p.parseFile()

	if (strings.HasSuffix(filename, ".gk.go") || strings.HasSuffix(filename, ".gk")) && f != nil {
		// The patched compiler injects fmt for native print/println/template
		// lowering and bufio/os/reflect/strings for the runtime helpers
		// (input, null safety). Tell cmd/go about them so importcfg
		// contains the packages. This applies only to Gecko files.
		for _, path := range []string{`"bufio"`, `"fmt"`, `"os"`, `"reflect"`, `"strings"`} {
			spec := &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: path}}
			f.Imports = append(f.Imports, spec)
			f.Decls = append(f.Decls, &ast.GenDecl{Tok: token.IMPORT, Specs: []ast.Spec{spec}})
		}
	}

	return
}'''
    return replace_once(text, old, new, "go/parser injected imports")


def apply(goroot: pathlib.Path) -> str:
    syntax_dir = goroot / "src/cmd/compile/internal/syntax"
    parser = syntax_dir / "parser.go"
    scanner = syntax_dir / "scanner.go"
    tokens = syntax_dir / "tokens.go"

    tokens_text = patch_tokens(tokens.read_text())
    tokens.write_text(tokens_text)

    parser_text = parser.read_text()
    parser_text = patch_parser_os_import(parser_text)
    parser_text = patch_parser_gecko_flag(parser_text)
    parser_text = patch_param_decl(parser_text)
    parser_text = patch_func_result(parser_text)
    parser_text = patch_var_decl(parser_text)
    parser_text = patch_const_decl(parser_text)
    parser_text = patch_field_decl(parser_text)
    parser_text = patch_import_decl(parser_text)
    parser_text = patch_import_decls(parser_text)
    parser_text = patch_untyped_param(parser_text)
    parser_text = patch_try_stmt(parser_text)
    parser_text = patch_class_dispatch(parser_text)
    parser_text = patch_call_expr(parser_text)
    parser_text = patch_shorthand_operand(parser_text)
    parser_text = patch_operand(parser_text)
    parser_text = patch_operand_named_import(parser_text)
    parser_text = patch_qualified_named_import(parser_text)
    parser_text = patch_operand_parens(parser_text)
    parser_text = patch_binary_expr(parser_text)
    parser_text = patch_pexpr_null(parser_text)
    parser_text = patch_parser_fmt_flag(parser_text)
    parser_text = patch_header(parser_text)
    parser_text = patch_keyword_names(parser_text)
    parser_text = patch_optional_type(parser_text)
    parser_text = patch_switch_scope(parser_text)
    parser_text = patch_interface_decl(parser_text)
    parser_text = patch_file_lower_hook(parser_text)
    parser.write_text(parser_text)

    scanner_text = scanner.read_text()
    scanner_text = patch_scanner_gecko_flag(scanner_text)
    scanner_text = patch_scanner(scanner_text)
    scanner_text = patch_scanner_arrow(scanner_text)
    scanner_text = patch_scanner_question(scanner_text)
    scanner_text = patch_scanner_template(scanner_text)
    scanner.write_text(scanner_text)

    # go/build must list .gk files in Package.GoFiles, otherwise cmd/go sees a
    # directory containing only Gecko sources as an ordinary empty directory.
    go_build_src = goroot / "src/go/build/build.go"
    go_build_src_text = patch_go_build_gecko_sources(go_build_src.read_text())
    go_build_src.write_text(go_build_src_text)

    go_build_read = goroot / "src/go/build/read.go"
    go_build_read_text = patch_go_build_read_import(go_build_read.read_text())
    go_build_read.write_text(go_build_read_text)

    # cmd/go has its own import scanner for module loading. Without these
    # patches it cannot see Gecko ES-style imports or .gk source files, so
    # locally replaced packages are never loaded into the package graph.
    go_imports_read = goroot / "src/cmd/go/internal/imports/read.go"
    go_imports_read_text = patch_go_imports_read_import(go_imports_read.read_text())
    go_imports_read.write_text(go_imports_read_text)

    go_imports_scan = goroot / "src/cmd/go/internal/imports/scan.go"
    go_imports_scan_text = patch_go_imports_scan_gecko_sources(go_imports_scan.read_text())
    go_imports_scan.write_text(go_imports_scan_text)

    go_load = goroot / "src/cmd/go/internal/load/pkg.go"
    go_load_text = patch_go_load_gecko_sources(go_load.read_text())
    go_load.write_text(go_load_text)

    go_modload = goroot / "src/cmd/go/internal/modload/import.go"
    go_modload_text = patch_go_modload_gecko_sources(go_modload.read_text())
    go_modload.write_text(go_modload_text)

    go_modload_load = goroot / "src/cmd/go/internal/modload/load.go"
    go_modload_load_text = patch_go_modload_load_scan_dir(go_modload_load.read_text())
    go_modload_load.write_text(go_modload_load_text)

    go_work = goroot / "src/cmd/go/internal/work/exec.go"
    go_work_text = patch_go_work_gecko_sources(go_work.read_text())
    go_work.write_text(go_work_text)

    go_work_gc = goroot / "src/cmd/go/internal/work/gc.go"
    go_work_gc_text = patch_go_work_gc_gecko_sources(go_work_gc.read_text())
    go_work_gc.write_text(go_work_gc_text)

    go_fsys = goroot / "src/cmd/go/internal/fsys/fsys.go"
    go_fsys_text = patch_go_fsys_gecko_sources(go_fsys.read_text())
    go_fsys.write_text(go_fsys_text)

    go_parser = goroot / "src/go/parser/parser.go"
    go_parser_text = patch_go_parser_import(go_parser.read_text())
    go_parser.write_text(go_parser_text)

    go_interface = goroot / "src/go/parser/interface.go"
    go_interface_text = patch_go_parser_injected_imports(go_interface.read_text())
    go_interface.write_text(go_interface_text)

    (syntax_dir / "gecko_lower.go").write_text(GECKO_LOWER)

    alias_syntax = gecko_alias_helper("syntax")
    alias_parser = gecko_alias_helper("parser")
    alias_imports = gecko_alias_helper("imports")
    (syntax_dir / "gecko_alias.go").write_text(alias_syntax)
    (goroot / "src/go/parser/gecko_alias.go").write_text(alias_parser)
    (goroot / "src/cmd/go/internal/imports/gecko_alias.go").write_text(alias_imports)

    digest = hashlib.sha256(
        (
            parser_text + scanner_text + tokens_text + GECKO_LOWER + alias_syntax
            + go_build_src_text + go_build_read_text + go_imports_read_text
            + go_imports_scan_text + alias_imports + go_load_text + go_modload_text
            + go_modload_load_text + go_work_text + go_work_gc_text + go_fsys_text
            + go_parser_text + alias_parser + go_interface_text
        ).encode()
    ).hexdigest()[:16]
    return digest


def main() -> None:
    if len(sys.argv) != 2:
        raise SystemExit("usage: apply.py GOROOT")
    digest = apply(pathlib.Path(sys.argv[1]))
    print(digest)


if __name__ == "__main__":
    main()
