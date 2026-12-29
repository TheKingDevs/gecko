// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syntax

import (
	"strconv"
	"strings"
)

/**
 * Nominal enums: a closed set of variants, in the Rust/Kotlin/Swift
 * sense. An enum is its own type, never an int or a string in
 * disguise, so there is no conversion to or from a number, no
 * arithmetic and no ordering; equality, switch, slices, maps and
 * channels work as they do for any comparable value. Variants are
 * written qualified (Color.Red), print by name through String, and
 * marshal as their name through MarshalText/UnmarshalText. A switch
 * over an enum must cover every variant or carry a default.
 * Variants carry no associated values yet: that waits for pattern
 * binding in switch, and an integral value list is not an enum.
 *
 * Lowering: the enum type is a struct with one private variant
 * index, so the type checker itself refuses an int, a string or a
 * composite literal where the enum belongs, and refuses arithmetic
 * on it. The variants live in one generated holder variable whose
 * fields are the variants (Color.Red rewrites to the holder's Red
 * field), which keeps the rewrite a rename of the selector base
 * instead of a tree rebuild. The zero value is the first variant.
 * Exporting the enum promotes the type and the holder together, so
 * another package reaches lib.Color and lib.Color.Red through the
 * same holder; the package graph carries the variant list that
 * makes the qualified spelling and switch exhaustiveness work
 * across files and packages.
 */

type geckoEnumInfo struct {
	sourceName string   // name as written: Color
	typeName   string   // spelling usable in this file: color, Color or lib.Color
	holder     string   // holder spelling in this file: _geckoEnumColor or GeckoEnumColor
	qualifier  string   // package binding for an imported enum, "" in this package
	key        string   // identity across spellings: package path + name, or local name
	variants   []string // variant names in declaration order
	exported   bool
	local      bool // declared in this file
	pos        Pos
}

// geckoEnumHolderName is the generated holder variable of an enum:
// private until the enum is exported, then promoted with the type.
func geckoEnumHolderName(sourceName string, exported bool) string {
	if exported {
		return "GeckoEnum" + sourceName
	}
	return "_geckoEnum" + sourceName
}

// geckoIsPascalCase reports the PascalCase spelling enum, class and
// interface names share.
func geckoIsPascalCase(name string) bool {
	return name != "" && name[0] >= 'A' && name[0] <= 'Z'
}

/**
 * geckoEnumDecl parses one enum declaration and emits its type, the
 * variant holder and the String/MarshalText/UnmarshalText methods.
 * A method the user declares on the enum in this file or a sibling
 * file replaces the generated one of the same name.
 */
func (p *parser) geckoEnumDecl() []Decl {
	pos := p.pos()
	p.next() // enum
	if p.tok != _Name {
		p.syntaxError("expected enum name: use 'enum Color { Red, Green, Blue }'")
		p.advance(_Semi, _Rbrace)
		return nil
	}
	name := p.name()
	if !geckoIsPascalCase(name.Value) {
		p.errorAt(name.Pos(), "enum name must be PascalCase: use 'enum Color'")
	}
	if p.tok == _Lbrack {
		p.errorAt(p.pos(), "generic enums are not supported: an enum is a closed set of variants, use 'enum "+name.Value+" { ... }'")
		p.advance(_Lbrace, _Semi)
	}
	typeName := geckoLowerFirst(name.Value)
	if p.geckoEnums == nil {
		p.geckoEnums = make(map[string]*geckoEnumInfo)
	}
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	info := &geckoEnumInfo{
		key:        "local:" + name.Value,
		sourceName: name.Value,
		typeName:   typeName,
		holder:     geckoEnumHolderName(name.Value, false),
		local:      true,
		pos:        pos,
	}
	if _, dup := p.geckoEnums[name.Value]; dup {
		p.errorAt(name.Pos(), "duplicate enum "+name.Value+": an enum is declared once per package")
	} else {
		p.geckoEnums[name.Value] = info
	}
	p.geckoNameMap[name.Value] = typeName

	p.want(_Lbrace)
	seen := make(map[string]bool)
	for p.tok != _EOF && p.tok != _Rbrace {
		if p.got(_Semi) || p.got(_Comma) {
			continue
		}
		if p.tok != _Name {
			p.syntaxError("expected a variant name in enum " + name.Value + ": use 'enum " + name.Value + " { Red, Green, Blue }'")
			p.advance(_Semi, _Comma, _Rbrace)
			continue
		}
		variant := p.name()
		if !geckoIsPascalCase(variant.Value) {
			p.errorAt(variant.Pos(), "enum variant must be PascalCase: use '"+name.Value+"."+geckoTitle(variant.Value)+"'")
		}
		if seen[variant.Value] {
			p.errorAt(variant.Pos(), "duplicate variant "+variant.Value+" in enum "+name.Value)
		}
		seen[variant.Value] = true
		info.variants = append(info.variants, variant.Value)
		if p.tok == _Assign {
			p.errorAt(p.pos(), "enum variants cannot carry an integral value: "+name.Value+" is a nominal type, not a bag of constants; write the variant alone, as in 'enum "+name.Value+" { "+variant.Value+" }'")
			p.advance(_Semi, _Comma, _Rbrace)
		} else if p.tok == _Lparen {
			p.errorAt(p.pos(), "enum variants cannot carry associated values yet: write the variant alone, as in 'enum "+name.Value+" { "+variant.Value+" }'")
			p.advance(_Semi, _Comma, _Rbrace)
		} else if p.tok == _Colon {
			p.errorAt(p.pos(), "enum variants cannot carry a value: write the variant alone, as in 'enum "+name.Value+" { "+variant.Value+" }'")
			p.advance(_Semi, _Comma, _Rbrace)
		}
		if p.tok != _Rbrace && !p.got(_Semi) && !p.got(_Comma) {
			p.syntaxError("expected , or newline after enum variant " + variant.Value)
			p.advance(_Semi, _Comma, _Rbrace)
		}
	}
	p.want(_Rbrace)
	if len(info.variants) == 0 {
		p.errorAt(pos, "enum "+name.Value+" requires at least one variant: use 'enum "+name.Value+" { Red }'")
		info.variants = append(info.variants, "Value")
	}
	p.geckoUseRuntime = true
	return geckoEnumDecls(pos, info)
}

// geckoEnumStructType builds struct{ _geckoVariant int }.
func geckoEnumStructType(pos Pos) *StructType {
	styp := new(StructType)
	styp.pos = pos
	styp.expr.node.pos = pos
	styp.FieldList = []*Field{geckoFieldNode(pos, "_geckoVariant", "int")}
	return styp
}

// geckoEnumHolderType builds the holder struct type: one field per
// variant, each of the enum type.
func geckoEnumHolderType(pos Pos, info *geckoEnumInfo) *StructType {
	styp := new(StructType)
	styp.pos = pos
	styp.expr.node.pos = pos
	for _, variant := range info.variants {
		styp.FieldList = append(styp.FieldList, geckoFieldNode(pos, variant, info.typeName))
	}
	return styp
}

// geckoEnumDecls emits the type, holder and methods of one enum.
func geckoEnumDecls(pos Pos, info *geckoEnumInfo) []Decl {
	typeDecl := new(TypeDecl)
	typeDecl.pos = pos
	typeDecl.Name = NewName(pos, info.typeName)
	typeDecl.Type = geckoEnumStructType(pos)

	holderValue := new(CompositeLit)
	holderValue.pos = pos
	holderValue.Type = geckoEnumHolderType(pos, info)
	holderValue.Rbrace = pos
	for i, variant := range info.variants {
		value := geckoCompositeNode(pos, info.typeName, []Expr{
			geckoKeyValueNode(pos, NewName(pos, "_geckoVariant"), geckoIntLit(strconv.Itoa(i), pos)),
		})
		value.NKeys = 1
		holderValue.ElemList = append(holderValue.ElemList,
			geckoKeyValueNode(pos, NewName(pos, variant), value))
	}
	holderValue.NKeys = len(info.variants)
	holderDecl := new(VarDecl)
	holderDecl.pos = pos
	holderDecl.NameList = []*Name{NewName(pos, info.holder)}
	holderDecl.Type = geckoEnumHolderType(pos, info)
	holderDecl.Values = holderValue

	decls := []Decl{typeDecl, holderDecl}
	decls = append(decls, geckoEnumStringDecl(pos, info))
	decls = append(decls, geckoEnumMarshalDecl(pos, info))
	decls = append(decls, geckoEnumUnmarshalDecl(pos, info))
	return decls
}

// geckoEnumMethod builds one generated method on the enum type.
func geckoEnumMethod(pos Pos, info *geckoEnumInfo, name string, pointer bool, params, results []*Field, body []Stmt) *FuncDecl {
	recvType := Expr(NewName(pos, info.typeName))
	if pointer {
		recvType = geckoUnaryNode(pos, Mul, recvType)
	}
	recv := geckoFieldExpr(pos, "_geckoThis", recvType)
	ft := new(FuncType)
	ft.pos = pos
	ft.ParamList = params
	ft.ResultList = results
	return geckoFuncDeclNode(pos, name, ft, geckoBlockNode(pos, body), recv)
}

// geckoEnumVariantSwitch builds switch _geckoThis._geckoVariant
// with one case per variant running makeBody(i, variant).
func geckoEnumVariantSwitch(pos Pos, info *geckoEnumInfo, makeBody func(i int, variant string) []Stmt) *SwitchStmt {
	sw := new(SwitchStmt)
	sw.pos = pos
	sw.stmt.node.pos = pos
	sw.Tag = geckoSelectNode(pos, NewName(pos, "_geckoThis"), "_geckoVariant")
	for i, variant := range info.variants {
		clause := new(CaseClause)
		clause.pos = pos
		clause.Cases = geckoIntLit(strconv.Itoa(i), pos)
		clause.Body = makeBody(i, variant)
		sw.Body = append(sw.Body, clause)
	}
	return sw
}

// geckoEnumStringDecl builds String(): the variant name.
func geckoEnumStringDecl(pos Pos, info *geckoEnumInfo) *FuncDecl {
	sw := geckoEnumVariantSwitch(pos, info, func(i int, variant string) []Stmt {
		return []Stmt{geckoReturnNode(pos, geckoStringLit(variant, pos))}
	})
	clause := new(CaseClause)
	clause.pos = pos
	clause.Body = []Stmt{geckoReturnNode(pos, geckoStringLit(info.sourceName+"(?)", pos))}
	sw.Body = append(sw.Body, clause)
	return geckoEnumMethod(pos, info, "String", false, nil,
		[]*Field{geckoFieldNode(pos, "", "string")}, []Stmt{sw})
}

/**
 * geckoEnumMarshalDecl builds MarshalText(): the variant name as
 * text, so JSON and other text encodings carry the name, never a
 * number the enum does not have.
 */
func geckoEnumMarshalDecl(pos Pos, info *geckoEnumInfo) *FuncDecl {
	converted := &CallExpr{
		expr:    expr{node: node{pos: pos}},
		Fun:     geckoTypeExpr(pos, "[]byte"),
		ArgList: []Expr{geckoCallNode(pos, geckoSelectNode(pos, NewName(pos, "_geckoThis"), "String"), nil)},
	}
	ret := new(ReturnStmt)
	ret.pos = pos
	ret.stmt.node.pos = pos
	ret.Results = &ListExpr{
		expr:     expr{node: node{pos: pos}},
		ElemList: []Expr{converted, NewName(pos, "nil")},
	}
	return geckoEnumMethod(pos, info, "MarshalText", false, nil,
		[]*Field{geckoFieldNode(pos, "", "[]byte"), geckoFieldNode(pos, "", "error")},
		[]Stmt{ret})
}

// geckoEnumUnmarshalDecl builds UnmarshalText(): the inverse of
// MarshalText, refusing a name that is not a variant.
func geckoEnumUnmarshalDecl(pos Pos, info *geckoEnumInfo) *FuncDecl {
	sw := new(SwitchStmt)
	sw.pos = pos
	sw.stmt.node.pos = pos
	sw.Tag = &CallExpr{
		expr:    expr{node: node{pos: pos}},
		Fun:     NewName(pos, "string"),
		ArgList: []Expr{NewName(pos, "_geckoData")},
	}
	for i, variant := range info.variants {
		clause := new(CaseClause)
		clause.pos = pos
		clause.Cases = geckoStringLit(variant, pos)
		lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), "_geckoVariant")
		clause.Body = []Stmt{
			geckoAssignNode(pos, lhs, geckoIntLit(strconv.Itoa(i), pos)),
			geckoReturnNode(pos, NewName(pos, "nil")),
		}
		sw.Body = append(sw.Body, clause)
	}
	message := &Operation{
		Op:   Add,
		X:    geckoStringLit("unknown "+info.sourceName+" variant: ", pos),
		Y:    sw.Tag,
		expr: expr{node: node{pos: pos}},
	}
	fail := geckoReturnNode(pos, geckoCallNode(pos, NewName(pos, "_geckoError"), []Expr{message}))
	return geckoEnumMethod(pos, info, "UnmarshalText", true,
		[]*Field{geckoFieldNode(pos, "_geckoData", "[]byte")},
		[]*Field{geckoFieldNode(pos, "", "error")},
		[]Stmt{sw, fail})
}

/**
 * geckoApplyEnumExports promotes an exported enum to its source
 * spelling, holder included, exactly as class exports promote the
 * struct: the declaration lowered to private names, and the name
 * map renames the type, the holder, the generated receivers and
 * every use the enum pass rewrote to the holder.
 */
func (p *parser) geckoApplyEnumExports() {
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	for _, info := range p.geckoEnums {
		if info == nil || !info.local {
			continue
		}
		exported := p.geckoExports[info.sourceName] || p.geckoExportedFields[info.sourceName]
		if !exported && p.geckoGraph != nil {
			if graphEnum := p.geckoGraph.byEnum[info.sourceName]; graphEnum != nil {
				exported = graphEnum.Exported
			}
		}
		if !exported {
			continue
		}
		info.exported = true
		p.geckoNameMap[info.sourceName] = info.sourceName
		p.geckoNameMap[geckoLowerFirst(info.sourceName)] = info.sourceName
		p.geckoNameMap[info.holder] = geckoEnumHolderName(info.sourceName, true)
		info.typeName = info.sourceName
		info.holder = geckoEnumHolderName(info.sourceName, true)
	}
}

/**
 * geckoEnumRegistry is every enum this file can name: declared
 * here, declared in a sibling file of the package (through the
 * graph), keyed by source name. Imported enums resolve on demand
 * through their package graph.
 */
func (p *parser) geckoEnumRegistry() map[string]*geckoEnumInfo {
	registry := make(map[string]*geckoEnumInfo)
	if p.geckoGraph != nil {
		for i := range p.geckoGraph.Enums {
			graphEnum := &p.geckoGraph.Enums[i]
			info := &geckoEnumInfo{
				key:        "local:" + graphEnum.Name,
				sourceName: graphEnum.Name,
				typeName:   geckoLowerFirst(graphEnum.Name),
				holder:     geckoEnumHolderName(graphEnum.Name, graphEnum.Exported),
				variants:   graphEnum.Variants,
				exported:   graphEnum.Exported,
			}
			if graphEnum.Exported {
				info.typeName = graphEnum.Name
			}
			registry[graphEnum.Name] = info
		}
	}
	for name, info := range p.geckoEnums {
		registry[name] = info
	}
	return registry
}

/**
 * geckoImportedEnum resolves qualifier.Name through the imported
 * package's graph. The second result reports that the graph knows
 * the name is an enum at all; an unexported one is an error the
 * caller reports, never a silent selector.
 */
func (p *parser) geckoImportedEnum(qualifier, name string) (*geckoEnumInfo, bool) {
	path := p.geckoImportPaths[qualifier]
	if path == "" || p.geckoGraphs == nil {
		return nil, false
	}
	graph := p.geckoGraphs[path]
	if graph == nil || graph == p.geckoGraph {
		return nil, false
	}
	graphEnum := graph.byEnum[name]
	if graphEnum == nil {
		return nil, false
	}
	return &geckoEnumInfo{
		key:        path + ":" + graphEnum.Name,
		sourceName: graphEnum.Name,
		typeName:   qualifier + "." + graphEnum.Name,
		holder:     geckoEnumHolderName(graphEnum.Name, true),
		qualifier:  qualifier,
		variants:   graphEnum.Variants,
		exported:   graphEnum.Exported,
	}, true
}

/**
 * geckoEnumVariantOf reads an expression as an enum variant access
 * (Color.Red, lib.Color.Red) before rewriting. It returns the enum,
 * the variant name and whether the shape is a variant access at
 * all; a selector the graph does not know as an enum is left alone.
 */
func (p *parser) geckoEnumVariantOf(x Expr, registry map[string]*geckoEnumInfo) (*geckoEnumInfo, string, bool) {
	sel, ok := x.(*SelectorExpr)
	if !ok {
		return nil, "", false
	}
	if name, ok := sel.X.(*Name); ok {
		if info := registry[name.Value]; info != nil {
			return info, sel.Sel.Value, true
		}
		if info := registry[geckoTitle(name.Value)]; info != nil && info.typeName == name.Value {
			return info, sel.Sel.Value, true
		}
		return nil, "", false
	}
	if inner, ok := sel.X.(*SelectorExpr); ok {
		if qualifier, ok := inner.X.(*Name); ok {
			if info, known := p.geckoImportedEnum(qualifier.Value, inner.Sel.Value); known {
				return info, sel.Sel.Value, true
			}
		}
	}
	return nil, "", false
}

// geckoEnumHasVariant reports whether variant belongs to info.
func geckoEnumHasVariant(info *geckoEnumInfo, variant string) bool {
	for _, candidate := range info.variants {
		if candidate == variant {
			return true
		}
	}
	return false
}

// geckoEnumDisplay is the spelling diagnostics use for an enum:
// Color in this package, lib.Color across packages.
func geckoEnumDisplay(info *geckoEnumInfo) string {
	if info.qualifier != "" && !strings.HasPrefix(info.qualifier, "_geckoImport") {
		return info.qualifier + "." + info.sourceName
	}
	return info.sourceName
}

/**
 * geckoLowerEnums rewrites variant accesses to the holder, refuses
 * the spellings that would lie about the type (conversion,
 * composite literal, assigning to a variant, taking its address)
 * and proves switch exhaustiveness. It runs before name rewriting,
 * so every spelling it reads is the one the user wrote, and the
 * holder names it writes are promoted by the name map when the
 * enum is exported.
 */
func (p *parser) geckoLowerEnums(f *File) {
	registry := p.geckoEnumRegistry()
	if len(registry) == 0 && len(p.geckoGraphs) == 0 {
		return
	}
	p.geckoDropUserEnumMethods(f, registry)
	v := &geckoEnumVisitor{p: p, registry: registry, types: p.geckoDeclaredTypes(f)}
	Walk(f, v)
}

/**
 * geckoDropUserEnumMethods removes a generated String, MarshalText
 * or UnmarshalText the user declared themselves on the enum, in
 * this file or a sibling file, so their method is the one that
 * runs instead of a duplicate declaration error.
 */
func (p *parser) geckoDropUserEnumMethods(f *File, registry map[string]*geckoEnumInfo) {
	user := make(map[string]bool)
	for _, decl := range f.DeclList {
		fn, ok := decl.(*FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil {
			continue
		}
		if fn.Recv.Name != nil && fn.Recv.Name.Value == "_geckoThis" {
			continue // the generated methods themselves
		}
		recv := strings.TrimPrefix(geckoTypeString(fn.Recv.Type), "*")
		if info := registry[recv]; info != nil && info.local {
			user[info.sourceName+"."+fn.Name.Value] = true
		}
		if info := registry[geckoTitle(recv)]; info != nil && info.local {
			user[info.sourceName+"."+fn.Name.Value] = true
		}
	}
	if p.geckoGraph != nil {
		for i := range p.geckoGraph.Methods {
			method := &p.geckoGraph.Methods[i]
			recv := strings.TrimPrefix(method.Receiver, "*")
			if info := registry[recv]; info != nil && info.local {
				user[info.sourceName+"."+method.Name] = true
			}
		}
	}
	if len(user) == 0 {
		return
	}
	kept := f.DeclList[:0]
	for _, decl := range f.DeclList {
		if fn, ok := decl.(*FuncDecl); ok && fn.Recv != nil && fn.Name != nil &&
			fn.Recv.Name != nil && fn.Recv.Name.Value == "_geckoThis" {
			recv := strings.TrimPrefix(geckoTypeString(fn.Recv.Type), "*")
			if info := registry[geckoTitle(recv)]; info != nil && info.local &&
				user[info.sourceName+"."+fn.Name.Value] &&
				(fn.Name.Value == "String" || fn.Name.Value == "MarshalText" || fn.Name.Value == "UnmarshalText") {
				/**
				 * A user method of the same name in this file is a
				 * different declaration; only the generated one
				 * carries the _geckoThis receiver with no user
				 * body position of its own, so drop the first
				 * generated match and keep the rest.
				 */
				delete(user, info.sourceName+"."+fn.Name.Value)
				continue
			}
		}
		kept = append(kept, decl)
	}
	f.DeclList = kept
}

/**
 * geckoDeclaredTypes maps names to their declared type spelling as
 * written, for switch tag resolution: variables, parameters,
 * fields, function and method results, and the package graph's
 * globals and contracts. A name declared with two types is
 * undecidable and reads as unknown.
 */
func (p *parser) geckoDeclaredTypes(f *File) map[string]string {
	types := make(map[string]string)
	add := func(name, typ string) {
		if name == "" || typ == "" || name == "_" {
			return
		}
		if prev, dup := types[name]; dup && prev != typ {
			types[name] = ""
			return
		}
		types[name] = typ
	}
	addFields := func(fields []*Field) {
		for _, field := range fields {
			if field != nil && field.Name != nil {
				add(field.Name.Value, geckoTypeString(field.Type))
			}
		}
	}
	for _, decl := range f.DeclList {
		if d, ok := decl.(*VarDecl); ok && d.Type != nil {
			for _, name := range d.NameList {
				add(name.Value, geckoTypeString(d.Type))
			}
		}
		if d, ok := decl.(*TypeDecl); ok {
			if styp, ok := d.Type.(*StructType); ok {
				addFields(styp.FieldList)
			}
		}
		if d, ok := decl.(*FuncDecl); ok && d.Type != nil {
			addFields(d.Type.ParamList)
			if d.Name != nil && len(d.Type.ResultList) == 1 {
				add("\x00result:"+d.Name.Value, geckoTypeString(d.Type.ResultList[0].Type))
			}
		}
	}
	if p.geckoGraph != nil {
		for i := range p.geckoGraph.Globals {
			global := &p.geckoGraph.Globals[i]
			add(global.Name, global.Type)
			if len(global.Results) == 1 {
				add("\x00result:"+global.Name, global.Results[0])
			}
		}
		for i := range p.geckoGraph.Funcs {
			fn := &p.geckoGraph.Funcs[i]
			if len(fn.Results) == 1 {
				add("\x00result:"+fn.Name, fn.Results[0])
			}
		}
		for i := range p.geckoGraph.Methods {
			method := &p.geckoGraph.Methods[i]
			if len(method.Results) == 1 {
				add("\x00result:"+method.Name, method.Results[0])
			}
		}
		for i := range p.geckoGraph.Classes {
			class := &p.geckoGraph.Classes[i]
			for _, field := range class.Fields {
				add(field.Name, field.Type)
			}
			for _, method := range class.Methods {
				if len(method.Results) == 1 {
					add("\x00result:"+method.Name, method.Results[0])
				}
			}
		}
		for i := range p.geckoGraph.Shapes {
			for _, field := range p.geckoGraph.Shapes[i].Fields {
				add(field.Name, field.Type)
			}
		}
	}
	return types
}

type geckoEnumVisitor struct {
	p        *parser
	registry map[string]*geckoEnumInfo
	types    map[string]string
}

func (v *geckoEnumVisitor) Visit(n Node) Visitor {
	if node, ok := n.(*SelectorExpr); ok {
		v.rewriteVariant(node)
	}
	if node, ok := n.(*CallExpr); ok {
		v.checkConversion(node)
	}
	if node, ok := n.(*CompositeLit); ok {
		v.checkComposite(node)
	}
	if node, ok := n.(*AssignStmt); ok {
		v.checkAssignTarget(node.Lhs)
	}
	if node, ok := n.(*Operation); ok && node.Op == And && node.Y == nil {
		if info, variant, ok := v.p.geckoEnumVariantOf(node.X, v.registry); ok {
			v.p.errorAt(node.Pos(), "cannot take the address of enum variant "+geckoEnumDisplay(info)+"."+variant+": a variant is a value, copy it into a variable first")
		}
	}
	if node, ok := n.(*SwitchStmt); ok {
		v.checkSwitch(node)
	}
	return v
}

/**
 * rewriteVariant validates one variant access and renames its base
 * to the holder: Color.Red becomes _geckoEnumColor.Red here, and
 * lib.Color.Red becomes lib.GeckoEnumColor.Red across packages.
 */
func (v *geckoEnumVisitor) rewriteVariant(sel *SelectorExpr) {
	info, variant, ok := v.p.geckoEnumVariantOf(sel, v.registry)
	if !ok {
		return
	}
	display := geckoEnumDisplay(info)
	if info.qualifier != "" && !info.exported {
		v.p.errorAt(sel.Pos(), info.sourceName+" is not exported by its package: export the enum to use "+display+"."+variant)
	} else if !geckoEnumHasVariant(info, variant) {
		v.p.errorAt(sel.Sel.Pos(), display+" has no variant "+variant+": variants are "+strings.Join(info.variants, ", "))
		// Point at a real variant so the type checker does not
		// repeat the same mistake in lowered names.
		if len(info.variants) > 0 {
			sel.Sel.Value = info.variants[0]
		}
	}
	if name, ok := sel.X.(*Name); ok {
		name.Value = info.holder
		return
	}
	if inner, ok := sel.X.(*SelectorExpr); ok {
		inner.Sel.Value = info.holder
	}
}

// checkConversion refuses Color(1) and Color("Red"): there is no
// conversion into a closed set.
func (v *geckoEnumVisitor) checkConversion(call *CallExpr) {
	info := v.enumTypeOf(call.Fun)
	if info == nil {
		return
	}
	display := geckoEnumDisplay(info)
	first := ""
	if len(info.variants) > 0 {
		first = display + "." + info.variants[0]
	}
	v.p.errorAt(call.Pos(), "cannot convert to enum "+display+": use a variant such as "+first)
}

// checkComposite refuses Color{...}: variants are the only values.
func (v *geckoEnumVisitor) checkComposite(lit *CompositeLit) {
	if lit.Type == nil {
		return
	}
	info := v.enumTypeOf(lit.Type)
	if info == nil || (info.local && lit.Pos() == info.pos) {
		/**
		 * The generated holder values are composite literals at
		 * the declaration position; they are the lowering, not
		 * user code building a variant by hand.
		 */
		return
	}
	display := geckoEnumDisplay(info)
	first := ""
	if len(info.variants) > 0 {
		first = display + "." + info.variants[0]
	}
	v.p.errorAt(lit.Pos(), "cannot build enum "+display+" with a composite literal: use a variant such as "+first)
}

// checkAssignTarget refuses Color.Red = ... and Color.Red++.
func (v *geckoEnumVisitor) checkAssignTarget(lhs Expr) {
	if list, ok := lhs.(*ListExpr); ok {
		for _, elem := range list.ElemList {
			v.checkAssignTarget(elem)
		}
		return
	}
	if info, variant, ok := v.p.geckoEnumVariantOf(lhs, v.registry); ok {
		v.p.errorAt(lhs.Pos(), "cannot assign to enum variant "+geckoEnumDisplay(info)+"."+variant+": variants are values of "+geckoEnumDisplay(info)+", assign to a variable of that type instead")
	}
}

// enumTypeOf reads an expression in type position as an enum type:
// Color, color, lib.Color.
func (v *geckoEnumVisitor) enumTypeOf(x Expr) *geckoEnumInfo {
	if name, ok := x.(*Name); ok {
		if info := v.registry[name.Value]; info != nil {
			return info
		}
		if info := v.registry[geckoTitle(name.Value)]; info != nil && info.typeName == name.Value {
			return info
		}
	}
	if sel, ok := x.(*SelectorExpr); ok {
		if qualifier, ok := sel.X.(*Name); ok {
			if info, known := v.p.geckoImportedEnum(qualifier.Value, sel.Sel.Value); known {
				return info
			}
		}
	}
	return nil
}

// enumOfTypeSpelling resolves a declared type spelling (Color,
// *Color, lib.Color) to its enum, or nil.
func (v *geckoEnumVisitor) enumOfTypeSpelling(typ string) *geckoEnumInfo {
	typ = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(typ), "*"))
	typ = strings.TrimSuffix(typ, "?")
	if info := v.registry[typ]; info != nil {
		return info
	}
	if info := v.registry[geckoTitle(typ)]; info != nil && info.typeName == typ {
		return info
	}
	if at := strings.LastIndex(typ, "."); at > 0 {
		if info, known := v.p.geckoImportedEnum(typ[:at], typ[at+1:]); known {
			return info
		}
	}
	return nil
}

/**
 * enumOfTag resolves the enum a switch tag carries, when it can be
 * read syntactically: a variant, a declared name, a field, or a
 * call whose result type is declared.
 */
func (v *geckoEnumVisitor) enumOfTag(tag Expr) *geckoEnumInfo {
	if paren, ok := tag.(*ParenExpr); ok {
		return v.enumOfTag(paren.X)
	}
	if sel, ok := tag.(*SelectorExpr); ok {
		if info, _, ok := v.p.geckoEnumVariantOf(sel, v.registry); ok {
			return info
		}
		return v.enumOfTypeSpelling(v.types[sel.Sel.Value])
	}
	if name, ok := tag.(*Name); ok {
		return v.enumOfTypeSpelling(v.types[name.Value])
	}
	if call, ok := tag.(*CallExpr); ok {
		if fun, ok := call.Fun.(*Name); ok {
			return v.enumOfTypeSpelling(v.types["\x00result:"+fun.Value])
		}
		if fun, ok := call.Fun.(*SelectorExpr); ok {
			if qualifier, ok := fun.X.(*Name); ok {
				if path := v.p.geckoImportPaths[qualifier.Value]; path != "" && v.p.geckoGraphs != nil {
					if graph := v.p.geckoGraphs[path]; graph != nil {
						for i := range graph.Funcs {
							fn := &graph.Funcs[i]
							if fn.Name == fun.Sel.Value && len(fn.Results) == 1 {
								return v.enumOfTypeSpelling(qualifier.Value + "." + fn.Results[0])
							}
						}
						for i := range graph.Globals {
							global := &graph.Globals[i]
							if global.Name == fun.Sel.Value && len(global.Results) == 1 {
								return v.enumOfTypeSpelling(qualifier.Value + "." + global.Results[0])
							}
						}
					}
				}
			}
			return v.enumOfTypeSpelling(v.types["\x00result:"+fun.Sel.Value])
		}
	}
	return nil
}

/**
 * checkSwitch proves a switch over an enum exhaustive: every
 * variant named once, or a default clause. A case that is not a
 * variant of the enum, a duplicated variant and a missing variant
 * are each named, because a switch that silently falls through a
 * new variant is the bug the closed set exists to prevent.
 */
func (v *geckoEnumVisitor) checkSwitch(sw *SwitchStmt) {
	if sw.Tag == nil {
		return
	}
	if _, ok := sw.Tag.(*TypeSwitchGuard); ok {
		return
	}
	info := v.enumOfTag(sw.Tag)
	covered := make(map[string]bool)
	hasDefault := false
	for _, clause := range sw.Body {
		if clause.Cases == nil {
			hasDefault = true
			continue
		}
		cases := []Expr{clause.Cases}
		if list, ok := clause.Cases.(*ListExpr); ok {
			cases = list.ElemList
		}
		for _, expr := range cases {
			caseInfo, variant, isVariant := v.p.geckoEnumVariantOf(expr, v.registry)
			if !isVariant {
				continue
			}
			if info == nil {
				info = caseInfo
			}
			if caseInfo.key != info.key {
				v.p.errorAt(expr.Pos(), "case "+geckoEnumDisplay(caseInfo)+"."+variant+" does not belong to switch over "+geckoEnumDisplay(info)+": cases must be variants of "+geckoEnumDisplay(info))
				continue
			}
			if covered[variant] {
				v.p.errorAt(expr.Pos(), "duplicate case "+geckoEnumDisplay(info)+"."+variant+" in switch over "+geckoEnumDisplay(info))
			}
			covered[variant] = true
		}
	}
	if info == nil || hasDefault {
		return
	}
	var missing []string
	for _, variant := range info.variants {
		if !covered[variant] {
			missing = append(missing, geckoEnumDisplay(info)+"."+variant)
		}
	}
	if len(missing) > 0 {
		v.p.errorAt(sw.Pos(), "switch over "+geckoEnumDisplay(info)+" is not exhaustive: missing "+strings.Join(missing, ", ")+" (cover every variant or add a default clause)")
	}
	if len(missing) == 0 && !hasDefault {
		/**
		 * The closed set is covered, so the switch terminates like
		 * one with a default; the generated clause proves that to
		 * the checker and guards a value no variant produced.
		 */
		clause := new(CaseClause)
		clause.pos = sw.Pos()
		panicStmt := new(ExprStmt)
		panicStmt.pos = sw.Pos()
		panicStmt.X = geckoCallNode(sw.Pos(), NewName(sw.Pos(), "panic"), []Expr{geckoStringLit("unreachable: switch over "+geckoEnumDisplay(info)+" covered every variant", sw.Pos())})
		clause.Body = []Stmt{panicStmt}
		sw.Body = append(sw.Body, clause)
	}
}

/**
 * geckoEnumVariantTypes maps every variant spelling this file can
 * write to its enum type spelling, for common-mode inference: a
 * parameter, result or local fed Color.Red is a Color, exactly as
 * one fed new Dog() is a *Dog.
 */
func (p *parser) geckoEnumVariantTypes() map[string]string {
	types := make(map[string]string)
	for _, info := range p.geckoEnumRegistry() {
		for _, variant := range info.variants {
			types[info.sourceName+"."+variant] = info.typeName
			types[info.typeName+"."+variant] = info.typeName
		}
	}
	for qualifier, path := range p.geckoImportPaths {
		if p.geckoGraphs == nil {
			continue
		}
		graph := p.geckoGraphs[path]
		if graph == nil || graph == p.geckoGraph {
			continue
		}
		for i := range graph.Enums {
			graphEnum := &graph.Enums[i]
			if !graphEnum.Exported {
				continue
			}
			for _, variant := range graphEnum.Variants {
				types[qualifier+"."+graphEnum.Name+"."+variant] = qualifier + "." + graphEnum.Name
			}
		}
	}
	return types
}
