package syntax

import (
	"strconv"
	"strings"
)

/**
 * Inheritance lowering: virtual dispatch and subtyping for classes.
 *
 * A class still lowers to a struct embedding its parent struct, so field
 * promotion and field access through a base reference are plain struct
 * access with no indirection. What embedding alone cannot do is dispatch
 * to an override or accept a subclass where the base is expected, and
 * that is what this pass adds, only where a hierarchy exists in the
 * package:
 *
 *   - The root of a hierarchy gains one field, _geckoSelf, holding the
 *     concrete object itself as any, so a sliced copy of the base
 *     subobject still dispatches to a live object instead of casting a
 *     base-sized allocation to the subclass. A class with no parent and
 *     no children gains nothing, and neither does a leaf subclass beyond
 *     the root subobject it already embeds. Constructors bind self
 *     before the constructor body runs and rebind after super(...),
 *     whose assignment copies the parent subobject, so this.method()
 *     inside a constructor already dispatches to the override.
 *   - Dispatch is a generated helper per method, owned by the file
 *     that defines the method and emitted whether or not that file
 *     calls it: a type switch over _geckoSelf calling the concrete
 *     class's override, falling back to the receiver's own method for
 *     a nil receiver or a zero value, preserving nil-receiver methods.
 *     Owning helpers by defining file is what lets a hierarchy split
 *     across files dispatch with no central registry: the package
 *     graph tells every file the whole hierarchy, and each helper
 *     exists exactly once, where its signature is real.
 *   - Where a subclass value flows into a base-typed site whose expected
 *     type is known (typed var, assignment, parameter, return, slice,
 *     map or struct literal element, append, channel send), it is
 *     wrapped in a generated upcast helper returning the address of
 *     the base subobject, nil-safely. Upcast helpers are owned by the
 *     subclass's file, one per ancestor. The object is shared, never
 *     copied, so mutation through either reference is visible in both.
 *
 * The pass runs after name rewriting, so every type spelling it reads is
 * already lowered (Animal is animal), and before print lowering, so a
 * dispatch result is an ordinary call there. It is syntactic: it knows
 * declared types from this file and the package graph, not the type
 * checker's results. Sites whose expected type cannot be read keep the
 * underlying struct semantics and the type checker reports them; the
 * known limits are a hierarchy split across packages (extends stays
 * inside a package), a common-mode variable first bound to one
 * subclass and later assigned another, and slice covariance, which
 * would be unsound for a mutable slice.
 */

type geckoFieldInfo struct {
	name string
	typ  string
}

type geckoInherit struct {
	p           *parser
	classes     map[string]*geckoClassInfo
	order       []*geckoClassInfo
	funcs       map[string]*FuncDecl
	structField map[string][]geckoFieldInfo
	fieldTypes  map[string]string
	declared    map[string]bool
	scopes      []map[string]string
	results     [][]string
	classStack  []*geckoClassInfo
	binds       map[string]bool
	lhsDepth    int // inside an assignment target: no method-value binding
}

// geckoResolveNewPlaceholders rewrites _geckoNewClass names left by
// geckoNewExpr when no inheritance pass is needed for the file: the
// constructor naming convention is the whole resolution.
type geckoNewRewriter struct{}

func (v *geckoNewRewriter) Visit(n Node) Visitor {
	if name, ok := n.(*Name); ok && strings.HasPrefix(name.Value, "_geckoNew") {
		name.Value = geckoCtorName(geckoLowerFirst(strings.TrimPrefix(name.Value, "_geckoNew")))
	}
	return v
}

/**
 * geckoLowerInheritance runs the pass for one file. Local classes come
 * from the declarations; the rest of the package's classes come from
 * the package graph as synthetic infos, so parent chains, overrides
 * and contracts read the same in every file.
 */
func (p *parser) geckoLowerInheritance(f *File) {
	h := &geckoInherit{
		p:           p,
		classes:     make(map[string]*geckoClassInfo),
		funcs:       make(map[string]*FuncDecl),
		structField: make(map[string][]geckoFieldInfo),
		fieldTypes:  make(map[string]string),
		declared:    make(map[string]bool),
		binds:       make(map[string]bool),
	}
	local := make(map[string]bool)
	for _, decl := range f.DeclList {
		td, ok := decl.(*TypeDecl)
		if !ok || td.Name == nil {
			continue
		}
		if info, ok := p.geckoClassInfo[td.Name.Value]; ok && info.structDecl == td {
			if _, dup := h.classes[info.typeName]; !dup {
				h.classes[info.typeName] = info
				h.order = append(h.order, info)
				local[info.sourceName] = true
			}
		}
	}
	if p.geckoGraph != nil {
		for _, class := range p.geckoGraph.sortedClasses() {
			if local[class.Name] {
				continue
			}
			info := p.geckoGraphClassInfo(f.PkgName.Pos(), class)
			if _, dup := h.classes[info.typeName]; dup {
				continue
			}
			h.classes[info.typeName] = info
			h.order = append(h.order, info)
		}
	}
	if len(h.order) == 0 {
		Walk(f, &geckoNewRewriter{})
		return
	}
	for _, info := range h.order {
		if parent := h.classes[info.parent]; parent != nil {
			parent.children = append(parent.children, info)
		}
	}
	h.breakCycles()
	for _, info := range h.order {
		info.root = h.rootOf(info)
		info.hierarchy = info.root != nil && len(info.root.children) > 0
	}
	h.collect(f)
	h.validate()
	for _, info := range h.order {
		if !info.synthetic && info.root == info && info.hierarchy {
			h.addSelfField(info)
		}
	}
	h.scopes = []map[string]string{h.globals(f)}
	for _, decl := range f.DeclList {
		h.transformDecl(decl)
	}
	for _, info := range h.order {
		if !info.synthetic && info.hierarchy {
			h.bindConstructor(info)
		}
	}
	f.DeclList = append(f.DeclList, h.generatedDecls()...)
}

// breakCycles reports an extends cycle in source names and cuts it, so
// the rest of the pass and the type checker terminate with one clear
// diagnostic instead of an embedded-struct cycle in lowered names.
func (h *geckoInherit) breakCycles() {
	for _, info := range h.order {
		seen := map[string]*geckoClassInfo{}
		for cur := info; cur != nil; cur = h.classes[cur.parent] {
			if prev, ok := seen[cur.typeName]; ok {
				if !prev.synthetic {
					h.p.errorAt(prev.pos, "class "+prev.sourceName+" extends "+
						prev.parentSource+" forms an inheritance cycle: a class cannot extend itself, directly or through another class")
				}
				prev.parent = ""
				if prev.structDecl != nil {
					if st, ok := prev.structDecl.Type.(*StructType); ok && len(st.FieldList) > 0 {
						if st.FieldList[0].Name == nil {
							st.FieldList = st.FieldList[1:]
						}
					}
				}
				break
			}
			seen[cur.typeName] = cur
		}
	}
	// Children were linked before cycles were cut; rebuild them.
	for _, info := range h.order {
		info.children = nil
	}
	for _, info := range h.order {
		if parent := h.classes[info.parent]; parent != nil {
			parent.children = append(parent.children, info)
		}
	}
}

func (h *geckoInherit) rootOf(info *geckoClassInfo) *geckoClassInfo {
	seen := make(map[string]bool)
	cur := info
	for cur != nil && !seen[cur.typeName] {
		seen[cur.typeName] = true
		parent := h.classes[cur.parent]
		if parent == nil {
			return cur
		}
		cur = parent
	}
	return cur
}

// chain returns info and its known ancestors, nearest first. The last
// entry may still name an unknown parent in its parent field.
func (h *geckoInherit) chain(info *geckoClassInfo) []*geckoClassInfo {
	var out []*geckoClassInfo
	seen := make(map[string]bool)
	for cur := info; cur != nil && !seen[cur.typeName]; cur = h.classes[cur.parent] {
		seen[cur.typeName] = true
		out = append(out, cur)
	}
	return out
}

// isSubclass reports whether sub is a strict subclass of the type named
// base, which may be a parent declared in another file.
func (h *geckoInherit) isSubclass(sub *geckoClassInfo, base string) bool {
	if sub == nil || sub.typeName == base {
		return false
	}
	seen := make(map[string]bool)
	for cur := sub; cur != nil && !seen[cur.typeName]; {
		seen[cur.typeName] = true
		if cur.parent == base {
			return true
		}
		cur = h.classes[cur.parent]
	}
	return false
}

// commonAncestor returns the nearest type name both classes descend
// from, including themselves, or "" when they share none in this file.
func (h *geckoInherit) commonAncestor(a, b *geckoClassInfo) string {
	ancestors := make(map[string]bool)
	seen := make(map[string]bool)
	for cur := a; cur != nil && !seen[cur.typeName]; {
		seen[cur.typeName] = true
		ancestors[cur.typeName] = true
		if cur.parent != "" && h.classes[cur.parent] == nil {
			ancestors[cur.parent] = true
		}
		cur = h.classes[cur.parent]
	}
	seen = make(map[string]bool)
	for cur := b; cur != nil && !seen[cur.typeName]; {
		seen[cur.typeName] = true
		if ancestors[cur.typeName] {
			return cur.typeName
		}
		if cur.parent != "" && h.classes[cur.parent] == nil && ancestors[cur.parent] {
			return cur.parent
		}
		cur = h.classes[cur.parent]
	}
	return ""
}

func (h *geckoInherit) visibleMethod(info *geckoClassInfo, name string) (*geckoClassInfo, *FuncDecl) {
	for _, cur := range h.chain(info) {
		for _, method := range cur.methods {
			if method.Name != nil && method.Name.Value == name {
				return cur, method
			}
		}
	}
	return nil, nil
}

func (h *geckoInherit) visibleField(info *geckoClassInfo, name string) (string, bool) {
	for _, cur := range h.chain(info) {
		for _, field := range h.structField[cur.typeName] {
			if field.name == name {
				return field.typ, true
			}
		}
	}
	return "", false
}

// descendantMethod finds a subclass of info defining name, for the
// diagnostic when the method is used through the base reference.
func (h *geckoInherit) descendantMethod(info *geckoClassInfo, name string) *geckoClassInfo {
	for _, other := range h.order {
		if !h.isSubclass(other, info.typeName) {
			continue
		}
		for _, method := range other.methods {
			if method.Name != nil && method.Name.Value == name {
				return other
			}
		}
	}
	return nil
}

// collect records package-level functions, struct fields and declared
// names the syntactic type reader needs.
func (h *geckoInherit) collect(f *File) {
	for _, decl := range f.DeclList {
		switch decl := decl.(type) {
		case *FuncDecl:
			if decl.Name != nil {
				h.declared[decl.Name.Value] = true
				if decl.Recv == nil {
					if _, dup := h.funcs[decl.Name.Value]; !dup {
						h.funcs[decl.Name.Value] = decl
					}
				}
			}
		case *TypeDecl:
			if decl.Name == nil {
				continue
			}
			h.declared[decl.Name.Value] = true
			st, ok := decl.Type.(*StructType)
			if !ok {
				continue
			}
			var fields []geckoFieldInfo
			for _, field := range st.FieldList {
				if field == nil {
					continue
				}
				name := ""
				if field.Name != nil {
					name = field.Name.Value
				} else {
					name = embeddedFieldName(field.Type)
				}
				if name == "" {
					continue
				}
				typ := geckoTypeString(field.Type)
				fields = append(fields, geckoFieldInfo{name: name, typ: typ})
				if prev, dup := h.fieldTypes[name]; dup && prev != typ {
					h.fieldTypes[name] = ""
				} else if !dup {
					h.fieldTypes[name] = typ
				}
			}
			h.structField[decl.Name.Value] = fields
		case *VarDecl:
			for _, name := range decl.NameList {
				if name != nil {
					h.declared[name.Value] = true
				}
			}
		case *ConstDecl:
			for _, name := range decl.NameList {
				if name != nil {
					h.declared[name.Value] = true
				}
			}
		case *ImportDecl:
			if decl.LocalPkgName != nil {
				h.declared[decl.LocalPkgName.Value] = true
			}
		}
	}
	h.collectGraph(f.PkgName.Pos())
}

/**
 * collectGraph records the rest of the package from the graph:
 * synthetic class fields, function and arrow-binding contracts,
 * receiver methods on shapes, and every declared name, so a type
 * read in this file resolves the same as in the declaring file.
 * Local declarations win; the graph only fills what this file does
 * not declare.
 */
func (h *geckoInherit) collectGraph(pos Pos) {
	graph := h.p.geckoGraph
	if graph == nil {
		return
	}
	for _, info := range h.order {
		h.declared[info.typeName] = true
		if info.synthetic {
			h.structField[info.typeName] = info.graphFields
			for _, field := range info.graphFields {
				if prev, dup := h.fieldTypes[field.name]; dup && prev != field.typ {
					h.fieldTypes[field.name] = ""
				} else if !dup {
					h.fieldTypes[field.name] = field.typ
				}
			}
		}
	}
	for i := range graph.Funcs {
		fn := &graph.Funcs[i]
		name := h.p.geckoMemberSpelling(fn.Name, fn.Exported)
		h.declared[name] = true
		if _, dup := h.funcs[name]; !dup {
			decl, _ := h.p.geckoGraphFuncDecl(pos, name, *fn)
			h.funcs[name] = decl
		}
	}
	for i := range graph.Globals {
		global := &graph.Globals[i]
		name := h.p.geckoMemberSpelling(global.Name, global.Exported)
		h.declared[name] = true
		if len(global.Params) > 0 || len(global.Results) > 0 {
			if _, dup := h.funcs[name]; !dup {
				decl, _ := h.p.geckoGraphFuncDecl(pos, name, geckoGraphMethod{
					Name: global.Name, Params: global.Params, Results: global.Results,
				})
				h.funcs[name] = decl
			}
		}
	}
	for i := range graph.Shapes {
		shape := &graph.Shapes[i]
		h.declared[shape.Name] = true
		if _, dup := h.structField[shape.Name]; dup {
			continue
		}
		var fields []geckoFieldInfo
		for _, field := range shape.Fields {
			if field.Embedded {
				continue
			}
			name := h.p.geckoMemberSpelling(field.Name, field.Exported)
			typ := h.p.geckoGraphType(field.Type)
			fields = append(fields, geckoFieldInfo{name: name, typ: typ})
			if prev, dup := h.fieldTypes[name]; dup && prev != typ {
				h.fieldTypes[name] = ""
			} else if !dup {
				h.fieldTypes[name] = typ
			}
		}
		h.structField[shape.Name] = fields
	}
	for i := range graph.Aliases {
		h.declared[graph.Aliases[i].Name] = true
	}
}

func embeddedFieldName(typ Expr) string {
	switch typ := typ.(type) {
	case *Name:
		return typ.Value
	case *SelectorExpr:
		return typ.Sel.Value
	case *Operation:
		if typ.Op == Mul && typ.Y == nil {
			return embeddedFieldName(typ.X)
		}
	}
	return ""
}

// globals builds the package-level scope: typed declarations as written,
// untyped ones from their initializer's syntactic type.
func (h *geckoInherit) globals(f *File) map[string]string {
	scope := make(map[string]string)
	h.scopes = []map[string]string{scope}
	if graph := h.p.geckoGraph; graph != nil {
		for i := range graph.Globals {
			global := &graph.Globals[i]
			name := h.p.geckoMemberSpelling(global.Name, global.Exported)
			if len(global.Params) > 0 || len(global.Results) > 0 {
				var params, results []string
				for _, param := range global.Params {
					params = append(params, h.p.geckoGraphType(param))
				}
				for _, result := range global.Results {
					results = append(results, h.p.geckoGraphType(result))
				}
				typ := "func(" + strings.Join(params, ", ") + ")"
				if len(results) == 1 {
					typ += " " + results[0]
				} else if len(results) > 1 {
					typ += " (" + strings.Join(results, ", ") + ")"
				}
				scope[name] = typ
			} else if global.Type != "" && global.Type != "func" {
				scope[name] = h.p.geckoGraphType(global.Type)
			}
		}
	}
	for _, decl := range f.DeclList {
		switch decl := decl.(type) {
		case *ImportDecl:
			if decl.LocalPkgName != nil {
				scope[decl.LocalPkgName.Value] = "package"
			}
		case *VarDecl:
			h.declareValues(scope, decl.NameList, decl.Type, decl.Values)
		case *ConstDecl:
			h.declareValues(scope, decl.NameList, decl.Type, decl.Values)
		}
	}
	return scope
}

func (h *geckoInherit) declareValues(scope map[string]string, names []*Name, typ Expr, values Expr) {
	if typ != nil {
		typStr := geckoTypeString(typ)
		for _, name := range names {
			if name != nil {
				scope[name.Value] = typStr
			}
		}
		return
	}
	if values == nil {
		return
	}
	if list, ok := values.(*ListExpr); ok {
		for i, name := range names {
			if name != nil && i < len(list.ElemList) {
				scope[name.Value] = h.exprType(list.ElemList[i])
			}
		}
		return
	}
	if len(names) == 1 && names[0] != nil {
		scope[names[0].Value] = h.exprType(values)
	}
}

/**
 * validate rejects the hierarchy shapes whose lowered struct semantics
 * would lie: extends naming no class of this package or a shape, an
 * override with an incompatible signature (a covariant class-pointer
 * result is compatible and is upcast by the dispatch helper), a field
 * redeclared over an inherited field (embedding would shadow it
 * instead of sharing it), and the reserved self field name. Only
 * classes declared in this file are diagnosed here; a synthetic class
 * is validated where it is declared.
 */
func (h *geckoInherit) validate() {
	for _, info := range h.order {
		if info.synthetic {
			continue
		}
		if info.hierarchy && info.root == info {
			for _, field := range h.structField[info.typeName] {
				if field.name == "_geckoSelf" {
					h.p.errorAt(info.pos, "field name "+field.name+
						" is reserved in class "+info.sourceName)
				}
			}
		}
		if info.parentSource == "" {
			continue
		}
		parent := h.classes[info.parent]
		if parent == nil {
			if h.p.geckoGraph != nil && h.graphShape(info.parentSource) {
				h.p.errorAt(info.pos, "class "+info.sourceName+" extends "+
					info.parentSource+": "+info.parentSource+
					" is a shape, and extends requires a class: declare class "+
					info.parentSource+" or compose the shape as a field")
			} else {
				h.p.errorAt(info.pos, "class "+info.sourceName+" extends "+
					info.parentSource+": "+info.parentSource+
					" is not declared in this package: declare class "+
					info.parentSource+" here or check the spelling (a class from another package cannot be extended; compose it as a field instead)")
				h.cutEmbedding(info)
			}
			continue
		}
		for _, field := range h.structField[info.typeName] {
			if field.name == info.parent {
				continue // the embedded parent itself
			}
			if _, ok := h.visibleField(parent, field.name); ok {
				h.p.errorAt(info.pos, "class "+info.sourceName+" redeclares field "+
					field.name+" inherited from "+parent.sourceName)
			}
		}
		for _, method := range info.methods {
			if method.Name == nil {
				continue
			}
			defining, base := h.visibleMethod(parent, method.Name.Value)
			if base == nil {
				continue
			}
			if !h.signatureCompatible(defining, base, method) {
				h.p.errorAt(method.Pos(), info.sourceName+"."+method.Name.Value+
					" overrides "+defining.sourceName+"."+method.Name.Value+
					" with an incompatible signature: "+signatureString(method)+
					" does not match "+signatureString(base))
			}
		}
	}
}

// graphShape reports whether the graph declares name as a shape or
// alias rather than a class.
func (h *geckoInherit) graphShape(name string) bool {
	graph := h.p.geckoGraph
	if graph == nil {
		return false
	}
	for i := range graph.Shapes {
		if graph.Shapes[i].Name == name {
			return true
		}
	}
	for i := range graph.Aliases {
		if graph.Aliases[i].Name == name {
			return true
		}
	}
	return false
}

// cutEmbedding removes the embedded parent field of a class whose
// parent does not exist, so the type checker does not restate the
// extends diagnostic in lowered names.
func (h *geckoInherit) cutEmbedding(info *geckoClassInfo) {
	if info.structDecl == nil {
		return
	}
	if st, ok := info.structDecl.Type.(*StructType); ok && len(st.FieldList) > 0 {
		if st.FieldList[0].Name == nil {
			st.FieldList = st.FieldList[1:]
		}
	}
	info.parent = ""
}

func signatureString(decl *FuncDecl) string {
	if decl == nil || decl.Type == nil {
		return "func()"
	}
	return geckoTypeString(decl.Type)
}

/**
 * signatureCompatible compares parameter types exactly and result
 * types exactly or covariantly (a subclass pointer where the base
 * returns the base pointer). A base result the graph could not read
 * is not checked: the defining file checks the real signature.
 */
func (h *geckoInherit) signatureCompatible(defining *geckoClassInfo, base, override *FuncDecl) bool {
	if base.Type == nil || override.Type == nil {
		return false
	}
	if len(base.Type.ParamList) != len(override.Type.ParamList) {
		return false
	}
	for i := range base.Type.ParamList {
		if geckoTypeString(base.Type.ParamList[i].Type) !=
			geckoTypeString(override.Type.ParamList[i].Type) {
			return false
		}
	}
	if defining != nil && base.Name != nil && defining.resultsUnknown[base.Name.Value] {
		return true
	}
	if len(base.Type.ResultList) != len(override.Type.ResultList) {
		return false
	}
	for i := range base.Type.ResultList {
		baseType := geckoTypeString(base.Type.ResultList[i].Type)
		overType := geckoTypeString(override.Type.ResultList[i].Type)
		if baseType == overType {
			continue
		}
		sub := h.ptrClass(overType)
		if sub == nil || !h.isSubclass(sub, strings.TrimPrefix(baseType, "*")) ||
			!strings.HasPrefix(baseType, "*") {
			return false
		}
	}
	return true
}

// addSelfField gives a hierarchy root its concrete-object field.
func (h *geckoInherit) addSelfField(root *geckoClassInfo) {
	if root.structDecl == nil {
		return
	}
	st, ok := root.structDecl.Type.(*StructType)
	if !ok {
		return
	}
	st.FieldList = append(st.FieldList,
		geckoFieldNode(root.pos, "_geckoSelf", "any"))
}

// rootSelector is the expression reaching the root subobject of a value
// whose declared type is info: self for the root, self.<root> through
// the embedded chain otherwise.
func rootSelector(pos Pos, self Expr, info *geckoClassInfo) Expr {
	if info == nil || info.root == nil || info.root == info {
		return self
	}
	return geckoSelectNode(pos, self, info.root.typeName)
}

// cloneType deep-copies a type expression for a generated signature, so
// no syntax node is shared between the user's declaration and generated
// helpers.
func cloneType(x Expr) Expr {
	if x == nil {
		return nil
	}
	switch x := x.(type) {
	case *Name:
		return NewName(x.Pos(), x.Value)
	case *BasicLit:
		b := &BasicLit{Value: x.Value, Kind: x.Kind, Bad: x.Bad}
		b.pos = x.Pos()
		b.expr.node.pos = x.Pos()
		return b
	case *SelectorExpr:
		return geckoSelectNode(x.Pos(), cloneType(x.X), x.Sel.Value)
	case *Operation:
		op := geckoUnaryNode(x.Pos(), x.Op, cloneType(x.X))
		if x.Y != nil {
			op.Y = cloneType(x.Y)
		}
		return op
	case *ParenExpr:
		p := new(ParenExpr)
		p.pos = x.Pos()
		p.expr.node.pos = x.Pos()
		p.X = cloneType(x.X)
		return p
	case *SliceType:
		t := new(SliceType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		t.Elem = cloneType(x.Elem)
		return t
	case *ArrayType:
		t := new(ArrayType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		t.Len = cloneType(x.Len)
		t.Elem = cloneType(x.Elem)
		return t
	case *DotsType:
		t := new(DotsType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		t.Elem = cloneType(x.Elem)
		return t
	case *MapType:
		t := new(MapType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		t.Key = cloneType(x.Key)
		t.Value = cloneType(x.Value)
		return t
	case *ChanType:
		t := new(ChanType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		t.Dir = x.Dir
		t.Elem = cloneType(x.Elem)
		return t
	case *FuncType:
		return cloneFuncType(x)
	case *StructType:
		t := new(StructType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		for _, field := range x.FieldList {
			t.FieldList = append(t.FieldList, cloneField(field))
		}
		t.TagList = x.TagList
		return t
	case *InterfaceType:
		t := new(InterfaceType)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		for _, field := range x.MethodList {
			t.MethodList = append(t.MethodList, cloneField(field))
		}
		return t
	case *IndexExpr:
		t := new(IndexExpr)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		t.X = cloneType(x.X)
		t.Index = cloneType(x.Index)
		return t
	case *ListExpr:
		t := new(ListExpr)
		t.pos = x.Pos()
		t.expr.node.pos = x.Pos()
		for _, elem := range x.ElemList {
			t.ElemList = append(t.ElemList, cloneType(elem))
		}
		return t
	}
	return x
}

func cloneField(field *Field) *Field {
	if field == nil {
		return nil
	}
	name := ""
	if field.Name != nil {
		name = field.Name.Value
	}
	return geckoFieldExpr(field.Pos(), name, cloneType(field.Type))
}

func cloneFuncType(ft *FuncType) *FuncType {
	if ft == nil {
		return nil
	}
	out := new(FuncType)
	out.pos = ft.Pos()
	out.expr.node.pos = ft.Pos()
	for _, field := range ft.ParamList {
		out.ParamList = append(out.ParamList, cloneField(field))
	}
	for _, field := range ft.ResultList {
		out.ResultList = append(out.ResultList, cloneField(field))
	}
	return out
}

// generatedParams renames a method's parameters to fresh names for a
// generated wrapper, returning the fields and the argument expressions
// forwarding them.
func generatedParams(pos Pos, decl *FuncDecl) ([]*Field, []Expr, bool) {
	var fields []*Field
	var args []Expr
	variadic := false
	if decl == nil || decl.Type == nil {
		return fields, args, false
	}
	for i, field := range decl.Type.ParamList {
		name := "_geckoA" + strconv.Itoa(i)
		typ := cloneType(field.Type)
		if dots, ok := typ.(*DotsType); ok {
			variadic = true
			_ = dots
		}
		fields = append(fields, geckoFieldExpr(pos, name, typ))
		args = append(args, NewName(pos, name))
	}
	return fields, args, variadic
}

func resultTypes(decl *FuncDecl) []string {
	if decl == nil || decl.Type == nil {
		return nil
	}
	var out []string
	for _, field := range decl.Type.ResultList {
		out = append(out, geckoTypeString(field.Type))
	}
	return out
}

func paramTypes(decl *FuncDecl) []string {
	if decl == nil || decl.Type == nil {
		return nil
	}
	var out []string
	for _, field := range decl.Type.ParamList {
		out = append(out, geckoTypeString(field.Type))
	}
	return out
}

func (h *geckoInherit) lookup(name string) string {
	for i := len(h.scopes) - 1; i >= 0; i-- {
		if typ, ok := h.scopes[i][name]; ok {
			return typ
		}
	}
	return ""
}

func (h *geckoInherit) declare(name, typ string) {
	if name == "" || name == "_" || len(h.scopes) == 0 {
		return
	}
	h.scopes[len(h.scopes)-1][name] = typ
}

func (h *geckoInherit) pushScope() {
	h.scopes = append(h.scopes, make(map[string]string))
}

func (h *geckoInherit) popScope() {
	h.scopes = h.scopes[:len(h.scopes)-1]
}

func (h *geckoInherit) currentClass() *geckoClassInfo {
	if len(h.classStack) == 0 {
		return nil
	}
	return h.classStack[len(h.classStack)-1]
}

// ptrClass reads "*dog" as the class it points to, or nil.
func (h *geckoInherit) ptrClass(typ string) *geckoClassInfo {
	if !strings.HasPrefix(typ, "*") {
		return nil
	}
	return h.classes[strings.TrimSpace(strings.TrimPrefix(typ, "*"))]
}

// valueClass reads "*dog" or "dog" as the class, or nil.
func (h *geckoInherit) valueClass(typ string) *geckoClassInfo {
	return h.classes[strings.TrimSpace(strings.TrimPrefix(typ, "*"))]
}

// ctorClass reads a constructor name as the class it constructs.
func (h *geckoInherit) ctorClass(name string) *geckoClassInfo {
	if strings.HasPrefix(name, "_geckoNew") {
		return h.classes[geckoLowerFirst(strings.TrimPrefix(name, "_geckoNew"))]
	}
	for _, info := range h.order {
		if info.ctorName == name {
			return info
		}
	}
	return nil
}

// funcTypeParts splits a "func(a, b) r" spelling into parameter and
// result type spellings, for calls through a function-typed value.
func funcTypeParts(typ string) ([]string, []string, bool) {
	if !strings.HasPrefix(typ, "func(") {
		return nil, nil, false
	}
	end := geckoMatchClose(typ[4:], '(', ')')
	if end < 0 {
		return nil, nil, false
	}
	params := geckoSplitTypeList(typ[5 : 4+end])
	rest := strings.TrimSpace(typ[4+end+1:])
	if rest == "" {
		return params, nil, true
	}
	if strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")") {
		return params, geckoSplitTypeList(rest[1 : len(rest)-1]), true
	}
	return params, []string{rest}, true
}

// callResultTypes reads the result types of a call before it is
// transformed, for multi-value assignment and declaration.
func (h *geckoInherit) callResultTypes(call *CallExpr) []string {
	switch fun := call.Fun.(type) {
	case *Name:
		if info := h.ctorClass(fun.Value); info != nil {
			return []string{"*" + info.typeName}
		}
		if decl := h.funcs[fun.Value]; decl != nil {
			return resultTypes(decl)
		}
		if _, results, ok := funcTypeParts(h.lookup(fun.Value)); ok {
			return results
		}
	case *SelectorExpr:
		recvType := h.exprType(fun.X)
		if info := h.valueClass(recvType); info != nil {
			if _, method := h.visibleMethod(info, fun.Sel.Value); method != nil {
				return resultTypes(method)
			}
			if typ, ok := h.visibleField(info, fun.Sel.Value); ok {
				if _, results, ok := funcTypeParts(typ); ok {
					return results
				}
			}
		}
		if typ := h.fieldTypes[fun.Sel.Value]; typ != "" {
			if _, results, ok := funcTypeParts(typ); ok {
				return results
			}
		}
	}
	return nil
}

/**
 * exprType reads the declared type of an expression from this file
 * alone: declared names, constructor and function results, class fields
 * and literal types. Anything else is "", and callers must not guess.
 * It does not transform the expression.
 */
func (h *geckoInherit) exprType(x Expr) string {
	switch x := x.(type) {
	case nil:
		return ""
	case *BasicLit:
		return geckoLiteralType(x)
	case *Name:
		switch x.Value {
		case "true", "false":
			return "bool"
		case "nil", "null":
			return "null"
		case "this":
			if info := h.currentClass(); info != nil {
				return "*" + info.typeName
			}
		}
		if typ := h.lookup(x.Value); typ != "" {
			return typ
		}
		if decl := h.funcs[x.Value]; decl != nil {
			return geckoTypeString(decl.Type)
		}
		if h.classes[x.Value] != nil || h.declared[x.Value] {
			return "type"
		}
		return ""
	case *ParenExpr:
		return h.exprType(x.X)
	case *SelectorExpr:
		if name, ok := x.X.(*Name); ok && name.Value == "super" {
			if info := h.currentClass(); info != nil {
				if parent := h.classes[info.parent]; parent != nil {
					if typ, ok := h.visibleField(parent, x.Sel.Value); ok {
						return typ
					}
					if _, method := h.visibleMethod(parent, x.Sel.Value); method != nil {
						return geckoTypeString(method.Type)
					}
				}
			}
			return ""
		}
		recvType := h.exprType(x.X)
		if info := h.valueClass(recvType); info != nil {
			if typ, ok := h.visibleField(info, x.Sel.Value); ok {
				return typ
			}
			if _, method := h.visibleMethod(info, x.Sel.Value); method != nil {
				return geckoTypeString(method.Type)
			}
			return ""
		}
		if fields := h.structField[strings.TrimPrefix(recvType, "*")]; fields != nil {
			for _, field := range fields {
				if field.name == x.Sel.Value {
					return field.typ
				}
			}
		}
		return h.fieldTypes[x.Sel.Value]
	case *IndexExpr:
		typ := h.exprType(x.X)
		if elem := geckoElemType(typ); elem != "" {
			return elem
		}
		if typ == "string" {
			return "byte"
		}
		return ""
	case *SliceExpr:
		return h.exprType(x.X)
	case *CallExpr:
		if results := h.callResultTypes(x); len(results) == 1 {
			return results[0]
		}
		if name, ok := x.Fun.(*Name); ok {
			switch name.Value {
			case "len", "cap":
				return "int"
			case "append":
				if len(x.ArgList) > 0 {
					return h.exprType(x.ArgList[0])
				}
			case "make", "new":
				if len(x.ArgList) > 0 {
					typ := geckoTypeString(x.ArgList[0])
					if name.Value == "new" && typ != "" {
						return "*" + typ
					}
					return typ
				}
			case "error":
				return "error"
			case "print", "println", "quote", "input":
				return "string"
			}
			if h.declared[name.Value] && h.funcs[name.Value] == nil {
				return name.Value // a conversion to a declared type
			}
		}
		if op, ok := x.Fun.(*Operation); ok && op.Op == Mul && op.Y == nil {
			return "*" + geckoTypeString(op.X)
		}
		if typ := h.exprType(x.Fun); typ != "" {
			if _, results, ok := funcTypeParts(typ); ok && len(results) == 1 {
				return results[0]
			}
		}
		return ""
	case *CompositeLit:
		if x.Type != nil {
			return geckoTypeString(x.Type)
		}
		return ""
	case *FuncLit:
		return geckoTypeString(x.Type)
	case *AssertExpr:
		return geckoTypeString(x.Type)
	case *Operation:
		switch x.Op {
		case Eql, Neq, Lss, Leq, Gtr, Geq, AndAnd, OrOr, Not:
			return "bool"
		case And:
			if x.Y == nil {
				if typ := h.exprType(x.X); typ != "" && typ != "type" {
					return "*" + typ
				}
				if lit, ok := x.X.(*CompositeLit); ok && lit.Type != nil {
					return "*" + geckoTypeString(lit.Type)
				}
				return ""
			}
		case Mul:
			if x.Y == nil {
				return strings.TrimPrefix(h.exprType(x.X), "*")
			}
		case Recv:
			if x.Y == nil {
				return geckoElemType(h.exprType(x.X))
			}
		}
		if x.Y != nil {
			if typ := h.exprType(x.X); typ != "" {
				return typ
			}
			return h.exprType(x.Y)
		}
		return h.exprType(x.X)
	}
	return ""
}

func (h *geckoInherit) transformDecl(decl Decl) {
	switch decl := decl.(type) {
	case *FuncDecl:
		h.transformFuncDecl(decl)
	case *VarDecl:
		h.transformVarDecl(decl, false)
	case *ConstDecl:
		if decl.Values != nil {
			decl.Values, _ = h.transformExpr(decl.Values, "")
		}
	}
}

// classOfDecl returns the class a method or constructor belongs to.
func (h *geckoInherit) classOfDecl(decl *FuncDecl) *geckoClassInfo {
	for _, info := range h.order {
		if info.ctorDecl == decl {
			return info
		}
		for _, method := range info.methods {
			if method == decl {
				return info
			}
		}
	}
	return nil
}

func (h *geckoInherit) transformFuncDecl(decl *FuncDecl) {
	if decl.Body == nil || decl.Type == nil {
		return
	}
	h.pushScope()
	defer h.popScope()
	if decl.Recv != nil && decl.Recv.Name != nil {
		h.declare(decl.Recv.Name.Value, geckoTypeString(decl.Recv.Type))
	}
	for _, field := range decl.Type.ParamList {
		if field != nil && field.Name != nil {
			h.declare(field.Name.Value, geckoTypeString(field.Type))
		}
	}
	for _, field := range decl.Type.ResultList {
		if field != nil && field.Name != nil {
			h.declare(field.Name.Value, geckoTypeString(field.Type))
		}
	}
	h.results = append(h.results, resultTypes(decl))
	h.classStack = append(h.classStack, h.classOfDecl(decl))
	h.transformBlock(decl.Body)
	h.classStack = h.classStack[:len(h.classStack)-1]
	h.results = h.results[:len(h.results)-1]
}

func (h *geckoInherit) transformVarDecl(decl *VarDecl, declare bool) {
	expected := ""
	if decl.Type != nil {
		expected = geckoTypeString(decl.Type)
	}
	if decl.Values != nil {
		if list, ok := decl.Values.(*ListExpr); ok {
			for i, elem := range list.ElemList {
				list.ElemList[i], _ = h.transformExpr(elem, expected)
			}
		} else if len(decl.NameList) > 1 {
			// A multi-value call: each result was already typed by the
			// callee's own return sites.
			decl.Values, _ = h.transformExpr(decl.Values, "")
		} else {
			decl.Values, _ = h.transformExpr(decl.Values, expected)
		}
	}
	if declare {
		h.declareValues(h.scopes[len(h.scopes)-1], decl.NameList, decl.Type, decl.Values)
	}
}

func (h *geckoInherit) transformBlock(block *BlockStmt) {
	if block == nil {
		return
	}
	h.pushScope()
	for i, stmt := range block.List {
		block.List[i] = h.transformStmt(stmt)
	}
	h.popScope()
}

func (h *geckoInherit) transformStmtList(list []Stmt) {
	for i, stmt := range list {
		list[i] = h.transformStmt(stmt)
	}
}

func (h *geckoInherit) transformStmt(stmt Stmt) Stmt {
	switch stmt := stmt.(type) {
	case *BlockStmt:
		h.transformBlock(stmt)
	case *ExprStmt:
		stmt.X, _ = h.transformExpr(stmt.X, "")
	case *DeclStmt:
		for _, decl := range stmt.DeclList {
			switch decl := decl.(type) {
			case *VarDecl:
				h.transformVarDecl(decl, true)
			case *ConstDecl:
				if decl.Values != nil {
					decl.Values, _ = h.transformExpr(decl.Values, "")
				}
				h.declareValues(h.scopes[len(h.scopes)-1], decl.NameList, decl.Type, decl.Values)
			}
		}
	case *AssignStmt:
		h.transformAssign(stmt)
	case *ReturnStmt:
		h.transformReturn(stmt)
	case *IfStmt:
		h.pushScope()
		if stmt.Init != nil {
			stmt.Init = h.transformStmt(stmt.Init).(SimpleStmt)
		}
		stmt.Cond, _ = h.transformExpr(stmt.Cond, "")
		h.transformBlock(stmt.Then)
		if stmt.Else != nil {
			stmt.Else = h.transformStmt(stmt.Else)
		}
		h.popScope()
	case *ForStmt:
		h.pushScope()
		if stmt.Init != nil {
			stmt.Init = h.transformStmt(stmt.Init).(SimpleStmt)
		}
		if stmt.Cond != nil {
			stmt.Cond, _ = h.transformExpr(stmt.Cond, "")
		}
		if stmt.Post != nil {
			stmt.Post = h.transformStmt(stmt.Post).(SimpleStmt)
		}
		h.transformBlock(stmt.Body)
		h.popScope()
	case *RangeClause:
		stmt.X, _ = h.transformExpr(stmt.X, "")
		h.transformRangeLhs(stmt)
	case *SwitchStmt:
		h.pushScope()
		if stmt.Init != nil {
			stmt.Init = h.transformStmt(stmt.Init).(SimpleStmt)
		}
		tagType := ""
		if stmt.Tag != nil {
			if guard, ok := stmt.Tag.(*TypeSwitchGuard); ok {
				guard.X, _ = h.transformExpr(guard.X, "")
				if guard.Lhs != nil {
					h.declare(guard.Lhs.Value, "any")
				}
			} else {
				stmt.Tag, tagType = h.transformExpr(stmt.Tag, "")
			}
		}
		for _, clause := range stmt.Body {
			h.pushScope()
			if clause.Cases != nil {
				if list, ok := clause.Cases.(*ListExpr); ok {
					for i, elem := range list.ElemList {
						list.ElemList[i], _ = h.transformExpr(elem, tagType)
					}
				} else {
					clause.Cases, _ = h.transformExpr(clause.Cases, tagType)
				}
			}
			h.transformStmtList(clause.Body)
			h.popScope()
		}
		h.popScope()
	case *SelectStmt:
		for _, clause := range stmt.Body {
			h.pushScope()
			if clause.Comm != nil {
				clause.Comm = h.transformStmt(clause.Comm).(SimpleStmt)
			}
			h.transformStmtList(clause.Body)
			h.popScope()
		}
	case *SendStmt:
		chanExpr, chanType := h.transformExpr(stmt.Chan, "")
		stmt.Chan = chanExpr
		stmt.Value, _ = h.transformExpr(stmt.Value, geckoElemType(chanType))
	case *CallStmt:
		stmt.Call, _ = h.transformExpr(stmt.Call, "")
	case *LabeledStmt:
		stmt.Stmt = h.transformStmt(stmt.Stmt)
	}
	return stmt
}

// transformRangeLhs declares range variables with the element type.
func (h *geckoInherit) transformRangeLhs(stmt *RangeClause) {
	xType := h.exprType(stmt.X)
	elem := geckoElemType(xType)
	if xType == "string" {
		elem = "rune"
	}
	declare := func(x Expr, typ string) {
		if name, ok := x.(*Name); ok {
			if stmt.Def {
				h.declare(name.Value, typ)
			}
			return
		}
		if x != nil {
			h.lhsDepth++
			h.transformExpr(x, "")
			h.lhsDepth--
		}
	}
	if list, ok := stmt.Lhs.(*ListExpr); ok {
		for i, elemExpr := range list.ElemList {
			if i == 0 {
				declare(elemExpr, "int")
			} else {
				declare(elemExpr, elem)
			}
		}
		return
	}
	declare(stmt.Lhs, "int")
}

func (h *geckoInherit) transformReturn(stmt *ReturnStmt) {
	if stmt.Results == nil || len(h.results) == 0 {
		if stmt.Results != nil {
			stmt.Results, _ = h.transformExpr(stmt.Results, "")
		}
		return
	}
	expected := h.results[len(h.results)-1]
	if list, ok := stmt.Results.(*ListExpr); ok {
		for i, elem := range list.ElemList {
			want := ""
			if i < len(expected) {
				want = expected[i]
			}
			list.ElemList[i], _ = h.transformExpr(elem, want)
		}
		return
	}
	if len(expected) == 1 {
		stmt.Results, _ = h.transformExpr(stmt.Results, expected[0])
		return
	}
	stmt.Results, _ = h.transformExpr(stmt.Results, "")
}

func (h *geckoInherit) transformAssign(stmt *AssignStmt) {
	if stmt.Rhs == nil {
		h.lhsDepth++
		stmt.Lhs, _ = h.transformExpr(stmt.Lhs, "")
		h.lhsDepth--
		return
	}
	if stmt.Op == Def {
		var types []string
		if list, ok := stmt.Rhs.(*ListExpr); ok {
			for i, elem := range list.ElemList {
				var typ string
				list.ElemList[i], typ = h.transformExpr(elem, "")
				types = append(types, typ)
			}
		} else if call, ok := stmt.Rhs.(*CallExpr); ok {
			types = h.callResultTypes(call)
			var typ string
			stmt.Rhs, typ = h.transformExpr(stmt.Rhs, "")
			if len(types) == 0 && typ != "" {
				types = []string{typ}
			}
		} else {
			var typ string
			stmt.Rhs, typ = h.transformExpr(stmt.Rhs, "")
			types = []string{typ}
		}
		names := UnpackListExpr(stmt.Lhs)
		for i, nameExpr := range names {
			if name, ok := nameExpr.(*Name); ok && i < len(types) {
				h.declare(name.Value, types[i])
			}
		}
		return
	}
	if stmt.Op != 0 {
		// Compound assignment never carries a subtype conversion.
		h.lhsDepth++
		stmt.Lhs, _ = h.transformExpr(stmt.Lhs, "")
		h.lhsDepth--
		stmt.Rhs, _ = h.transformExpr(stmt.Rhs, "")
		return
	}
	lhsList := UnpackListExpr(stmt.Lhs)
	lhsTypes := make([]string, len(lhsList))
	for i, lhs := range lhsList {
		lhsTypes[i] = h.exprType(lhs)
	}
	for i, lhs := range lhsList {
		h.lhsDepth++
		transformed, _ := h.transformExpr(lhs, "")
		h.lhsDepth--
		if list, ok := stmt.Lhs.(*ListExpr); ok {
			list.ElemList[i] = transformed
		} else {
			stmt.Lhs = transformed
		}
	}
	if list, ok := stmt.Rhs.(*ListExpr); ok {
		for i, elem := range list.ElemList {
			want := ""
			if i < len(lhsTypes) {
				want = lhsTypes[i]
			}
			list.ElemList[i], _ = h.transformExpr(elem, want)
		}
		return
	}
	if len(lhsList) == 1 {
		stmt.Rhs, _ = h.transformExpr(stmt.Rhs, lhsTypes[0])
		return
	}
	stmt.Rhs, _ = h.transformExpr(stmt.Rhs, "")
}

/**
 * transformExpr rewrites one expression and returns it with its declared
 * type. When expected names a base class pointer and the expression is
 * a subclass pointer, the result is wrapped in the upcast helper: this
 * one rule covers every site that supplies an expected type.
 */
func (h *geckoInherit) transformExpr(x Expr, expected string) (Expr, string) {
	expr, typ := h.transformExprInner(x, expected)
	if expected != "" && typ != "" && typ != expected {
		if sub := h.ptrClass(typ); sub != nil && strings.HasPrefix(expected, "*") {
			base := strings.TrimSpace(strings.TrimPrefix(expected, "*"))
			if h.isSubclass(sub, base) {
				call := geckoCallNode(expr.Pos(),
					NewName(expr.Pos(), upcastName(sub.typeName, base)), []Expr{expr})
				return call, expected
			}
		}
	}
	return expr, typ
}

func upcastName(sub, base string) string {
	return "_geckoUpcast" + geckoTitle(sub) + geckoTitle(base)
}

func dispatchName(info *geckoClassInfo, method string) string {
	return "_geckoDispatch" + geckoTitle(info.typeName) + geckoTitle(method)
}

func bindName(info *geckoClassInfo, method string) string {
	return "_geckoBind" + geckoTitle(info.typeName) + geckoTitle(method)
}

// upcastReceiver wraps a receiver in the upcast helper to the
// defining class of the method being dispatched or bound.
func (h *geckoInherit) upcastReceiver(recv Expr, info, defining *geckoClassInfo) Expr {
	if info == defining {
		return recv
	}
	return geckoCallNode(recv.Pos(),
		NewName(recv.Pos(), upcastName(info.typeName, defining.typeName)),
		[]Expr{recv})
}

func (h *geckoInherit) transformExprInner(x Expr, expected string) (Expr, string) {
	switch x := x.(type) {
	case nil:
		return nil, ""
	case *Name:
		if strings.HasPrefix(x.Value, "_geckoNew") {
			x.Value = geckoCtorName(geckoLowerFirst(strings.TrimPrefix(x.Value, "_geckoNew")))
		}
		if x.Value == "super" {
			h.p.errorAt(x.Pos(), "super is only valid as super(...) in a constructor or super.method(...) in a method")
			return x, ""
		}
		return x, h.exprType(x)
	case *BasicLit:
		return x, h.exprType(x)
	case *ParenExpr:
		inner, typ := h.transformExpr(x.X, expected)
		x.X = inner
		return x, typ
	case *CallExpr:
		return h.transformCall(x)
	case *SelectorExpr:
		return h.transformSelector(x)
	case *IndexExpr:
		x.X, _ = h.transformExpr(x.X, "")
		if list, ok := x.Index.(*ListExpr); ok {
			for i, elem := range list.ElemList {
				list.ElemList[i], _ = h.transformExpr(elem, "")
			}
		} else if x.Index != nil {
			x.Index, _ = h.transformExpr(x.Index, "")
		}
		return x, h.exprType(x)
	case *SliceExpr:
		x.X, _ = h.transformExpr(x.X, "")
		for i := range x.Index {
			if x.Index[i] != nil {
				x.Index[i], _ = h.transformExpr(x.Index[i], "")
			}
		}
		return x, h.exprType(x)
	case *CompositeLit:
		return h.transformComposite(x, expected)
	case *KeyValueExpr:
		x.Value, _ = h.transformExpr(x.Value, expected)
		return x, h.exprType(x.Value)
	case *FuncLit:
		h.transformFuncLit(x)
		return x, geckoTypeString(x.Type)
	case *AssertExpr:
		x.X, _ = h.transformExpr(x.X, "")
		return x, geckoTypeString(x.Type)
	case *TypeSwitchGuard:
		x.X, _ = h.transformExpr(x.X, "")
		return x, ""
	case *Operation:
		return h.transformOperation(x)
	case *ListExpr:
		for i, elem := range x.ElemList {
			x.ElemList[i], _ = h.transformExpr(elem, "")
		}
		return x, ""
	}
	return x, h.exprType(x)
}

func (h *geckoInherit) transformFuncLit(lit *FuncLit) {
	if lit.Type == nil || lit.Body == nil {
		return
	}
	h.pushScope()
	defer h.popScope()
	for _, field := range lit.Type.ParamList {
		if field != nil && field.Name != nil {
			h.declare(field.Name.Value, geckoTypeString(field.Type))
		}
	}
	for _, field := range lit.Type.ResultList {
		if field != nil && field.Name != nil {
			h.declare(field.Name.Value, geckoTypeString(field.Type))
		}
	}
	h.results = append(h.results, resultTypes(&FuncDecl{Type: lit.Type}))
	h.transformBlock(lit.Body)
	h.results = h.results[:len(h.results)-1]
}

func (h *geckoInherit) transformOperation(x *Operation) (Expr, string) {
	if x.Y == nil {
		inner, typ := h.transformExpr(x.X, "")
		x.X = inner
		if x.Op == And {
			if lit, ok := inner.(*CompositeLit); ok && lit.Type != nil {
				if info := h.classes[geckoTypeString(lit.Type)]; info != nil && info.hierarchy {
					call := geckoCallNode(x.Pos(),
						NewName(x.Pos(), "_geckoInit"+geckoTitle(info.typeName)), []Expr{x})
					return call, "*" + info.typeName
				}
			}
			if typ != "" && typ != "type" {
				return x, "*" + typ
			}
			return x, h.exprType(x)
		}
		if x.Op == Mul {
			return x, strings.TrimPrefix(typ, "*")
		}
		if x.Op == Recv {
			return x, geckoElemType(typ)
		}
		return x, h.exprType(x)
	}
	leftType := h.exprType(x.X)
	rightType := h.exprType(x.Y)
	left, _ := h.transformExpr(x.X, "")
	right, _ := h.transformExpr(x.Y, "")
	// Equality between a base and a subclass reference compares the
	// shared base subobject, so the subclass side upcasts first.
	if x.Op == Eql || x.Op == Neq {
		if sub := h.ptrClass(leftType); sub != nil && strings.HasPrefix(rightType, "*") &&
			h.isSubclass(sub, strings.TrimPrefix(rightType, "*")) {
			left, _ = h.transformExpr(left, rightType)
		} else if sub := h.ptrClass(rightType); sub != nil && strings.HasPrefix(leftType, "*") &&
			h.isSubclass(sub, strings.TrimPrefix(leftType, "*")) {
			right, _ = h.transformExpr(right, leftType)
		}
	}
	x.X, x.Y = left, right
	return x, h.exprType(x)
}

// transformArgs rewrites call arguments against parameter type
// spellings; a trailing ...T parameter accepts T for each extra argument.
func (h *geckoInherit) transformArgs(call *CallExpr, params []string) {
	for i, arg := range call.ArgList {
		want := ""
		if len(params) > 0 {
			switch {
			case i < len(params)-1:
				want = params[i]
			case i == len(params)-1 && !call.HasDots:
				want = params[i]
				if strings.HasPrefix(want, "...") {
					want = strings.TrimPrefix(want, "...")
				}
			case i >= len(params)-1 && !call.HasDots:
				want = strings.TrimPrefix(params[len(params)-1], "...")
			}
		}
		call.ArgList[i], _ = h.transformExpr(arg, want)
	}
}

func (h *geckoInherit) transformCall(call *CallExpr) (Expr, string) {
	if sel, ok := call.Fun.(*SelectorExpr); ok {
		return h.transformSelectorCall(call, sel)
	}
	if name, ok := call.Fun.(*Name); ok {
		return h.transformNameCall(call, name)
	}
	funExpr := call.Fun
	if paren, ok := funExpr.(*ParenExpr); ok {
		funExpr = paren.X
	}
	if op, ok := funExpr.(*Operation); ok && op.Op == Mul && op.Y == nil {
		// A conversion to a base pointer from a subclass value is the
		// upcast itself; anything else keeps the conversion.
		target := "*" + geckoTypeString(op.X)
		if len(call.ArgList) == 1 {
			arg, typ := h.transformExpr(call.ArgList[0], target)
			if typ == target && h.ptrClass(h.exprType(call.ArgList[0])) != nil {
				return arg, target
			}
			call.ArgList[0] = arg
			return call, target
		}
	}
	fun, funType := h.transformExpr(call.Fun, "")
	call.Fun = fun
	if params, results, ok := funcTypeParts(funType); ok {
		h.transformArgs(call, params)
		if len(results) == 1 {
			return call, results[0]
		}
		return call, ""
	}
	h.transformArgs(call, nil)
	return call, ""
}

func (h *geckoInherit) transformNameCall(call *CallExpr, name *Name) (Expr, string) {
	if strings.HasPrefix(name.Value, "_geckoNew") {
		name.Value = geckoCtorName(geckoLowerFirst(strings.TrimPrefix(name.Value, "_geckoNew")))
	}
	if info := h.classes[name.Value]; info != nil {
		// Dog(...) constructs like new Dog(), including when the class
		// was declared after the call.
		name.Value = info.ctorName
	}
	if name.Value == "super" {
		h.p.errorAt(name.Pos(), "super(...) is only valid in a constructor of a class with extends")
		h.transformArgs(call, nil)
		return call, ""
	}
	if info := h.ctorClass(name.Value); info != nil {
		if info.ctorDecl != nil {
			h.transformArgs(call, paramTypes(info.ctorDecl))
		} else {
			h.transformArgs(call, info.ctorParamTypes)
		}
		return call, "*" + info.typeName
	}
	if decl := h.funcs[name.Value]; decl != nil {
		h.transformArgs(call, paramTypes(decl))
		if results := resultTypes(decl); len(results) == 1 {
			return call, results[0]
		}
		return call, ""
	}
	switch name.Value {
	case "append":
		if len(call.ArgList) > 0 {
			var sliceType string
			call.ArgList[0], sliceType = h.transformExpr(call.ArgList[0], "")
			elem := geckoElemType(sliceType)
			for i := 1; i < len(call.ArgList); i++ {
				want := elem
				if call.HasDots {
					want = ""
				}
				call.ArgList[i], _ = h.transformExpr(call.ArgList[i], want)
			}
			return call, sliceType
		}
	case "make", "new":
		// The first argument is a type, not a value.
		for i := 1; i < len(call.ArgList); i++ {
			call.ArgList[i], _ = h.transformExpr(call.ArgList[i], "")
		}
		return call, h.exprType(call)
	}
	if params, results, ok := funcTypeParts(h.lookup(name.Value)); ok {
		h.transformArgs(call, params)
		if len(results) == 1 {
			return call, results[0]
		}
		return call, ""
	}
	h.transformArgs(call, nil)
	return call, h.exprType(call)
}

func isSuperExpr(x Expr) bool {
	name, ok := x.(*Name)
	return ok && name.Value == "super"
}

// superReceiver is the parent subobject of this, for super.method()
// and super.field inside a method of info.
func (h *geckoInherit) superReceiver(pos Pos, info *geckoClassInfo) Expr {
	return geckoSelectNode(pos, NewName(pos, "_geckoThis"), info.parent)
}

func (h *geckoInherit) transformSelectorCall(call *CallExpr, sel *SelectorExpr) (Expr, string) {
	if isSuperExpr(sel.X) {
		info := h.currentClass()
		if info == nil || info.parent == "" {
			h.p.errorAt(sel.Pos(), "super."+sel.Sel.Value+
				" requires a method of a class with extends")
			h.transformArgs(call, nil)
			return call, ""
		}
		parent := h.classes[info.parent]
		if parent != nil {
			if _, method := h.visibleMethod(parent, sel.Sel.Value); method != nil {
				h.transformArgs(call, paramTypes(method))
				// The parent method runs statically; this.method()
				// inside it still dispatches virtually.
				call.Fun = geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), sel.Sel.Value)
				if results := resultTypes(method); len(results) == 1 {
					return call, results[0]
				}
				return call, ""
			}
		}
		h.transformArgs(call, nil)
		call.Fun = geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), sel.Sel.Value)
		return call, ""
	}

	recv, recvType := h.transformExpr(sel.X, "")
	info := h.valueClass(recvType)
	if info != nil {
		if defining, method := h.visibleMethod(info, sel.Sel.Value); method != nil {
			h.transformArgs(call, paramTypes(method))
			results := resultTypes(method)
			result := ""
			if len(results) == 1 {
				result = results[0]
			}
			if !info.hierarchy {
				call.Fun = geckoSelectNode(sel.Pos(), recv, sel.Sel.Value)
				return call, result
			}
			// The dispatch helper belongs to the defining class, so
			// the receiver upcasts to it first. A value receiver
			// dispatches on its address, like the pointer method
			// call it stands for.
			if !strings.HasPrefix(recvType, "*") {
				recv = geckoUnaryNode(recv.Pos(), And, recv)
			}
			recv = h.upcastReceiver(recv, info, defining)
			args := append([]Expr{recv}, call.ArgList...)
			dispatch := geckoCallNode(call.Pos(),
				NewName(call.Pos(), dispatchName(defining, sel.Sel.Value)), args)
			dispatch.HasDots = call.HasDots
			return dispatch, result
		}
		if typ, ok := h.visibleField(info, sel.Sel.Value); ok {
			if params, results, isFunc := funcTypeParts(typ); isFunc {
				h.transformArgs(call, params)
				call.Fun = geckoSelectNode(sel.Pos(), recv, sel.Sel.Value)
				if len(results) == 1 {
					return call, results[0]
				}
				return call, ""
			}
		}
		if child := h.descendantMethod(info, sel.Sel.Value); child != nil {
			h.p.errorAt(sel.Pos(), "method "+sel.Sel.Value+" is defined on "+
				child.sourceName+", not on "+info.sourceName+
				": it cannot be called through a *"+info.sourceName+" reference")
		}
	}
	if typ := h.fieldTypes[sel.Sel.Value]; typ != "" {
		if params, results, isFunc := funcTypeParts(typ); isFunc {
			h.transformArgs(call, params)
			call.Fun = geckoSelectNode(sel.Pos(), recv, sel.Sel.Value)
			if len(results) == 1 {
				return call, results[0]
			}
			return call, ""
		}
	}
	h.transformArgs(call, nil)
	call.Fun = geckoSelectNode(sel.Pos(), recv, sel.Sel.Value)
	return call, h.exprType(call)
}

// transformSelector handles a selector that is not a call: a field, or
// a method value, which binds the receiver and dispatches virtually
// when the bound function is called.
func (h *geckoInherit) transformSelector(sel *SelectorExpr) (Expr, string) {
	if isSuperExpr(sel.X) {
		info := h.currentClass()
		if info == nil || info.parent == "" {
			h.p.errorAt(sel.Pos(), "super."+sel.Sel.Value+
				" requires a method of a class with extends")
			return sel, ""
		}
		parent := h.classes[info.parent]
		if parent != nil {
			if typ, ok := h.visibleField(parent, sel.Sel.Value); ok {
				return geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), sel.Sel.Value), typ
			}
			if _, method := h.visibleMethod(parent, sel.Sel.Value); method != nil {
				h.binds["super:"+info.typeName+">"+sel.Sel.Value] = true
				call := geckoCallNode(sel.Pos(),
					NewName(sel.Pos(), "_geckoBindSuper"+geckoTitle(info.typeName)+geckoTitle(sel.Sel.Value)),
					[]Expr{NewName(sel.Pos(), "_geckoThis")})
				return call, geckoTypeString(method.Type)
			}
		}
		return geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), sel.Sel.Value), ""
	}

	recv, recvType := h.transformExpr(sel.X, "")
	sel.X = recv
	info := h.valueClass(recvType)
	if info == nil {
		return sel, h.exprType(sel)
	}
	if typ, ok := h.visibleField(info, sel.Sel.Value); ok {
		return sel, typ
	}
	if defining, method := h.visibleMethod(info, sel.Sel.Value); method != nil {
		if !info.hierarchy || h.lhsDepth > 0 {
			return sel, geckoTypeString(method.Type)
		}
		if !strings.HasPrefix(recvType, "*") {
			recv = geckoUnaryNode(recv.Pos(), And, recv)
		}
		recv = h.upcastReceiver(recv, info, defining)
		call := geckoCallNode(sel.Pos(),
			NewName(sel.Pos(), bindName(defining, sel.Sel.Value)), []Expr{recv})
		return call, geckoTypeString(method.Type)
	}
	if child := h.descendantMethod(info, sel.Sel.Value); child != nil && h.lhsDepth == 0 {
		h.p.errorAt(sel.Pos(), "method "+sel.Sel.Value+" is defined on "+
			child.sourceName+", not on "+info.sourceName+
			": it cannot be used through a *"+info.sourceName+" reference")
	}
	return sel, h.exprType(sel)
}

/**
 * transformComposite rewrites literal elements against the element,
 * value or field type the literal declares. A shorthand literal marked
 * with geckoInferredElem joins its class entries to their common base,
 * so [new Dog(), new Cat()] is a []*animal without a written type.
 */
func (h *geckoInherit) transformComposite(lit *CompositeLit, expected string) (Expr, string) {
	typ := expected
	if lit.Type != nil {
		typ = geckoTypeString(lit.Type)
	}
	inferred := strings.Contains(typ, geckoInferredElem)

	elemType, keyType, valueType := "", "", ""
	var fields []geckoFieldInfo
	switch {
	case strings.HasPrefix(typ, "[]") || (strings.HasPrefix(typ, "[") && strings.Contains(typ, "]")):
		elemType = geckoElemType(typ)
	case strings.HasPrefix(typ, "map["):
		if end := geckoMatchClose(typ[3:], '[', ']'); end >= 0 {
			keyType = strings.TrimSpace(typ[4 : 3+end])
			valueType = strings.TrimSpace(typ[3+end+1:])
		}
	default:
		fields = h.structField[typ]
	}

	var entryTypes []string
	for i, elem := range lit.ElemList {
		if kv, ok := elem.(*KeyValueExpr); ok {
			want := valueType
			if fields != nil {
				if key, ok := kv.Key.(*Name); ok {
					for _, field := range fields {
						if field.name == key.Value {
							want = field.typ
						}
					}
				} else {
					kv.Key, _ = h.transformExpr(kv.Key, "")
				}
			} else {
				kv.Key, _ = h.transformExpr(kv.Key, keyType)
			}
			var entryType string
			kv.Value, entryType = h.transformExpr(kv.Value, want)
			entryTypes = append(entryTypes, entryType)
			continue
		}
		want := elemType
		if fields != nil && i < len(fields) {
			want = fields[i].typ
		}
		var entryType string
		lit.ElemList[i], entryType = h.transformExpr(elem, want)
		entryTypes = append(entryTypes, entryType)
	}

	if inferred {
		joined := h.joinEntryTypes(entryTypes)
		if joined == "" {
			joined = "any"
		}
		h.setInferredElemType(lit, joined)
		if joined != "any" {
			for i, elem := range lit.ElemList {
				if kv, ok := elem.(*KeyValueExpr); ok {
					kv.Value, _ = h.transformExpr(kv.Value, joined)
				} else {
					lit.ElemList[i], _ = h.transformExpr(elem, joined)
				}
			}
		}
		typ = strings.Replace(typ, geckoInferredElem, joined, 1)
	}
	if lit.Type == nil && expected != "" {
		return lit, expected
	}
	return lit, typ
}

// joinEntryTypes joins class pointer entry types to their common base
// pointer type, ignoring null entries.
func (h *geckoInherit) joinEntryTypes(types []string) string {
	joined := ""
	for _, typ := range types {
		if typ == "" || typ == "null" {
			continue
		}
		info := h.ptrClass(typ)
		if info == nil {
			return ""
		}
		if joined == "" {
			joined = typ
			continue
		}
		common := h.commonAncestor(h.ptrClass(joined), info)
		if common == "" {
			return ""
		}
		joined = "*" + common
	}
	return joined
}

func (h *geckoInherit) setInferredElemType(lit *CompositeLit, joined string) {
	pos := lit.Pos()
	elem := geckoTypeExpr(pos, joined)
	switch typ := lit.Type.(type) {
	case *SliceType:
		typ.Elem = elem
	case *ArrayType:
		typ.Elem = elem
	case *MapType:
		typ.Value = elem
	}
}

/**
 * bindConstructor makes a constructor establish the concrete object
 * before any user code runs and re-establish it after super(...),
 * whose assignment copies the parent subobject (self included) from
 * the temporary parent object. A parent constructor declared in
 * another file is called implicitly here when it takes no arguments
 * and super(...) was not written.
 */
func (h *geckoInherit) bindConstructor(info *geckoClassInfo) {
	ctor := info.ctorDecl
	if ctor == nil || ctor.Body == nil {
		return
	}
	pos := info.pos
	bind := func() []Stmt {
		root := rootSelector(pos, NewName(pos, "_geckoThis"), info)
		return []Stmt{
			geckoAssignNode(pos, geckoSelectNode(pos, root, "_geckoSelf"),
				NewName(pos, "_geckoThis")),
		}
	}
	isSuperAssign := func(stmt Stmt) bool {
		assign, ok := stmt.(*AssignStmt)
		if !ok || info.parent == "" {
			return false
		}
		sel, ok := assign.Lhs.(*SelectorExpr)
		if !ok || sel.Sel.Value != info.parent {
			return false
		}
		name, ok := sel.X.(*Name)
		return ok && name.Value == "_geckoThis"
	}
	hasSuper := false
	for _, stmt := range ctor.Body.List {
		if isSuperAssign(stmt) {
			hasSuper = true
		}
	}
	var out []Stmt
	for i, stmt := range ctor.Body.List {
		out = append(out, stmt)
		if i == 0 {
			// After _geckoThis is allocated, before promoted fields
			// and the user body: this.method() in the body dispatches
			// to the override, as in TypeScript.
			if !hasSuper {
				if parent := h.classes[info.parent]; parent != nil && parent.ctorParams == 0 {
					lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), info.parent)
					rhs := geckoUnaryNode(pos, Mul,
						geckoCallNode(pos, NewName(pos, parent.ctorName), nil))
					out = append(out, geckoAssignNode(pos, lhs, rhs))
				}
			}
			out = append(out, bind()...)
		}
		if isSuperAssign(stmt) {
			out = append(out, bind()...)
		}
	}
	ctor.Body.List = out
}

/**
 * generatedDecls emits the helpers this file owns: for every local
 * hierarchy class, a dispatch and a bind helper per method it
 * defines, an upcast helper per ancestor, and the composite-literal
 * init helper. Ownership by declaring file, emitted unconditionally,
 * is what makes each helper exist exactly once in the package
 * however the hierarchy is split across files. Super binds are the
 * exception: only the subclass's own file can use one, so they are
 * emitted on demand.
 */
func (h *geckoInherit) generatedDecls() []Decl {
	var decls []Decl
	for _, info := range h.order {
		if info.synthetic || !info.hierarchy {
			continue
		}
		for _, method := range info.methods {
			if method.Name == nil {
				continue
			}
			decls = append(decls, h.dispatchDecl(info, method))
			decls = append(decls, h.bindDecl(info, method))
		}
		for _, ancestor := range h.chain(info)[1:] {
			decls = append(decls, h.upcastDecl(info.typeName, ancestor.typeName))
		}
		decls = append(decls, h.initDecl(info))
	}
	for key := range h.binds {
		parts := strings.SplitN(strings.TrimPrefix(key, "super:"), ">", 2)
		if len(parts) == 2 {
			if info := h.classes[parts[0]]; info != nil && !info.synthetic {
				decls = append(decls, h.bindSuperDecl(info, parts[1]))
			}
		}
	}
	return decls
}

func (h *geckoInherit) upcastDecl(sub, base string) Decl {
	pos := h.classes[sub].pos
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = []*Field{geckoFieldNode(pos, "_geckoSelf", "*"+sub)}
	ft.ResultList = []*Field{geckoFieldNode(pos, "", "*"+base)}
	cond := geckoBinaryNode(pos, Eql, NewName(pos, "_geckoSelf"), NewName(pos, "nil"))
	ifStmt := geckoIfThen(pos, cond, geckoReturnNode(pos, NewName(pos, "nil")))
	addr := geckoUnaryNode(pos, And,
		geckoSelectNode(pos, NewName(pos, "_geckoSelf"), base))
	body := []Stmt{ifStmt, geckoReturnNode(pos, addr)}
	return geckoFuncDeclNode(pos, upcastName(sub, base), ft, geckoBlockNode(pos, body), nil)
}

/**
 * dispatchDecl is the virtual dispatch helper for one method,
 * generated where the method is defined: a type switch over the
 * concrete object calling the most-derived override, with a static
 * fallback for a nil receiver or a zero value, so a method that
 * guards against nil still runs. An override already diagnosed as
 * incompatible gets a panicking case instead of a second type error
 * in this file. A covariant override result upcasts to the defining
 * result.
 */
func (h *geckoInherit) dispatchDecl(info *geckoClassInfo, decl *FuncDecl) Decl {
	pos := info.pos
	method := decl.Name.Value
	params, args, variadic := generatedParams(pos, decl)
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = append([]*Field{geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName)}, params...)
	if decl.Type != nil {
		for _, field := range decl.Type.ResultList {
			ft.ResultList = append(ft.ResultList,
				geckoFieldExpr(pos, "", cloneType(field.Type)))
		}
	}
	resultCount := len(ft.ResultList)
	callStmt := func(call Expr) Stmt {
		if resultCount == 0 {
			return &ExprStmt{X: call, simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}}
		}
		return geckoReturnNode(pos, call)
	}
	var cases []*CaseClause
	for _, concrete := range h.order {
		if concrete != info && !h.isSubclass(concrete, info.typeName) {
			continue
		}
		_, resolved := h.visibleMethod(concrete, method)
		if resolved == nil {
			continue
		}
		clause := new(CaseClause)
		clause.pos = pos
		clause.Colon = pos
		clause.Cases = geckoUnaryNode(pos, Mul, NewName(pos, concrete.typeName))
		if !h.signatureCompatible(info, decl, resolved) {
			panicCall := geckoCallNode(pos, NewName(pos, "panic"),
				[]Expr{geckoStringLit("gecko: unreachable dispatch case "+method, pos)})
			clause.Body = []Stmt{&ExprStmt{X: panicCall, simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}}}
			cases = append(cases, clause)
			continue
		}
		call := geckoCallNode(pos,
			geckoSelectNode(pos, NewName(pos, "_geckoConcrete"), method), args)
		call.HasDots = variadic
		var result Expr = call
		if resultCount == 1 && resolved.Type != nil && len(resolved.Type.ResultList) == 1 &&
			decl.Type != nil && len(decl.Type.ResultList) == 1 {
			baseResult := geckoTypeString(decl.Type.ResultList[0].Type)
			overResult := geckoTypeString(resolved.Type.ResultList[0].Type)
			if overResult != baseResult {
				if sub := h.ptrClass(overResult); sub != nil {
					base := strings.TrimPrefix(baseResult, "*")
					result = geckoCallNode(pos,
						NewName(pos, upcastName(sub.typeName, base)), []Expr{call})
				}
			}
		}
		clause.Body = []Stmt{callStmt(result)}
		if resultCount == 0 {
			clause.Body = append(clause.Body, geckoReturnNode(pos, nil))
		}
		cases = append(cases, clause)
	}
	var body []Stmt
	if len(cases) > 0 {
		guard := new(TypeSwitchGuard)
		guard.pos = pos
		guard.expr.node.pos = pos
		guard.Lhs = NewName(pos, "_geckoConcrete")
		root := rootSelector(pos, NewName(pos, "_geckoSelf"), info)
		guard.X = geckoSelectNode(pos, root, "_geckoSelf")
		sw := new(SwitchStmt)
		sw.pos = pos
		sw.stmt.node.pos = pos
		sw.Rbrace = pos
		sw.Tag = guard
		sw.Body = cases
		cond := geckoBinaryNode(pos, AndAnd,
			geckoBinaryNode(pos, Neq, NewName(pos, "_geckoSelf"), NewName(pos, "nil")),
			geckoBinaryNode(pos, Neq,
				geckoSelectNode(pos, rootSelector(pos, NewName(pos, "_geckoSelf"), info), "_geckoSelf"),
				NewName(pos, "nil")))
		body = append(body, geckoIfThen(pos, cond, sw))
	}
	// Nil receiver or zero value: the receiver's own method
	// statically, so a method that guards against nil still runs.
	fallback := geckoCallNode(pos,
		geckoSelectNode(pos, NewName(pos, "_geckoSelf"), method), args)
	fallback.HasDots = variadic
	body = append(body, callStmt(fallback))
	return geckoFuncDeclNode(pos, dispatchName(info, method), ft, geckoBlockNode(pos, body), nil)
}

func (h *geckoInherit) bindDecl(info *geckoClassInfo, decl *FuncDecl) Decl {
	pos := info.pos
	method := decl.Name.Value
	return h.bindFuncDecl(pos, bindName(info, method), info,
		func(args []Expr, variadic bool) Expr {
			call := geckoCallNode(pos, NewName(pos, dispatchName(info, method)),
				append([]Expr{NewName(pos, "_geckoSelf")}, args...))
			call.HasDots = variadic
			return call
		}, decl)
}

func (h *geckoInherit) bindSuperDecl(info *geckoClassInfo, method string) Decl {
	pos := info.pos
	parent := h.classes[info.parent]
	var decl *FuncDecl
	if parent != nil {
		_, decl = h.visibleMethod(parent, method)
	}
	name := "_geckoBindSuper" + geckoTitle(info.typeName) + geckoTitle(method)
	return h.bindFuncDecl(pos, name, info,
		func(args []Expr, variadic bool) Expr {
			recv := geckoSelectNode(pos, NewName(pos, "_geckoSelf"), info.parent)
			call := geckoCallNode(pos, geckoSelectNode(pos, recv, method), args)
			call.HasDots = variadic
			return call
		}, decl)
}

// bindFuncDecl generates func(self *Class) func(args...) results whose
// returned closure captures the receiver, matching method-value binding.
func (h *geckoInherit) bindFuncDecl(pos Pos, name string, info *geckoClassInfo, makeCall func([]Expr, bool) Expr, decl *FuncDecl) Decl {
	params, args, variadic := generatedParams(pos, decl)
	inner := new(FuncType)
	inner.pos = pos
	inner.expr.node.pos = pos
	inner.ParamList = params
	if decl != nil && decl.Type != nil {
		for _, field := range decl.Type.ResultList {
			inner.ResultList = append(inner.ResultList,
				geckoFieldExpr(pos, "", cloneType(field.Type)))
		}
	}
	call := makeCall(args, variadic)
	var innerBody []Stmt
	if len(inner.ResultList) == 0 {
		innerBody = append(innerBody, &ExprStmt{X: call, simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}})
	} else {
		innerBody = append(innerBody, geckoReturnNode(pos, call))
	}
	lit := &FuncLit{Type: cloneFuncType(inner), Body: geckoBlockNode(pos, innerBody),
		expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = []*Field{geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName)}
	ft.ResultList = []*Field{geckoFieldExpr(pos, "", inner)}
	return geckoFuncDeclNode(pos, name, ft, geckoBlockNode(pos, []Stmt{geckoReturnNode(pos, lit)}), nil)
}

// initDecl binds the concrete object of a composite-literal class
// value, which never ran a constructor.
func (h *geckoInherit) initDecl(info *geckoClassInfo) Decl {
	pos := info.pos
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = []*Field{geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName)}
	ft.ResultList = []*Field{geckoFieldNode(pos, "", "*"+info.typeName)}
	root := rootSelector(pos, NewName(pos, "_geckoSelf"), info)
	body := []Stmt{
		geckoAssignNode(pos, geckoSelectNode(pos, root, "_geckoSelf"),
			NewName(pos, "_geckoSelf")),
		geckoReturnNode(pos, NewName(pos, "_geckoSelf")),
	}
	return geckoFuncDeclNode(pos, "_geckoInit"+geckoTitle(info.typeName), ft,
		geckoBlockNode(pos, body), nil)
}
