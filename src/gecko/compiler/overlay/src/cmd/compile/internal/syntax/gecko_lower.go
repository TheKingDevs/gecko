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
		tag := p.oliteral()
		p.addField(styp, name.Pos(), name, typ, tag)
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
				/**
				 * More arguments than parameters: the last untyped
				 * parameter is variadic (join("g", "e", ...) for
				 * func join(parts) { for (_, part = range parts) }).
				 */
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

/**
 * geckoLowerPrints lowers print/println/quote/input calls. It reports
 * whether any call was lowered (runtime helpers are needed) and whether
 * the lowered code references _geckoFmt directly (quote only; print and
 * println go through the helpers, which import fmt themselves).
 */
func geckoLowerPrints(f *File) (lowered, needsFmt bool) {
	v := new(geckoPrintVisitor)
	Walk(f, v)
	if len(v.calls) == 0 {
		return false, false
	}

	name := NewName(f.PkgName.Pos(), "_geckoFmt")
	for _, call := range v.calls {
		id := call.Fun.(*Name)
		if id.Value == "input" {
			// input(prompt?) reads one line from stdin; see _geckoInput.
			call.Fun = NewName(id.Pos(), "_geckoInput")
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
			if id.Value == "println" {
				helper = "_geckoPrintln"
			}
			call.Fun = NewName(id.Pos(), helper)
			geckoWrapEvalArgs(call)
			continue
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
	return true, needsFmt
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

/**
 * geckoTryStmt lowers try/catch/finally to the same deferred-recover closure
 * produced by the frontend's Go emitter. The catch defer is registered after
 * the finally defer so recover runs before cleanup on LIFO defer order.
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
		"_geckoTernary", "_geckoIsNil", "_geckoUnwrap", "_geckoStdin",
		"_geckoInput", "_geckoSprint", "_geckoEvalArg", "_geckoPrintArg",
		"_geckoWriteTarget", "_geckoSplitWriter", "_geckoNormalizePrintArgs",
		"_geckoPrint", "_geckoPrintln",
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
`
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
	Walk(hf, &geckoNameRewriter{names: rewrites})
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

/**
 * geckoSplitSpec separates a format spec after a top-level colon. A ternary
 * colon is not a format spec; nested colons (slices, maps, templates) are
 * skipped by tracking bracket depth.
 */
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
	/**
	 * The interpolation is part of the enclosing file and scope: class
	 * constructors, named imports and the method receiver must resolve
	 * the same way they do outside the template.
	 */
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

// geckoEmptyArrayLiteral handles "[]" in a value position: the empty slice
// literal, typed by the expected type when the declaration supplies one.
func geckoEmptyArrayLiteral(pos, rbrack Pos, expected Expr) Expr {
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
			// Expression key: {(key): v}, {-1: v}, {[2]int{...}: v}.
			saved := p.geckoExpected
			p.geckoExpected = nil
			key = p.expr()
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

