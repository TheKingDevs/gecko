// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syntax

import (
	"sort"
	"strconv"
	"strings"
)

/**
 * Inheritance lowering: virtual dispatch and subtyping for classes,
 * within a package and across packages.
 *
 * A class lowers to a struct embedding its parent struct, so field
 * promotion and field access through a base reference are plain
 * struct access with no indirection. What embedding alone cannot do
 * is dispatch to an override or accept a subclass where the base is
 * expected, and that is what this pass adds, only where a hierarchy
 * exists or can exist:
 *
 *   - A class that can be subclassed (it has children in its
 *     package, or it is exported, so another package may extend it)
 *     is open. Each method an open class defines gains a dispatch
 *     slot in its struct: a function field holding the most-derived
 *     implementation. The method name the user wrote becomes a
 *     wrapper that calls the slot when bound and the class's own
 *     implementation otherwise, so a nil receiver or a zero value
 *     still runs the implementation, preserving nil-receiver
 *     methods. Constructors bind the slots of the whole chain
 *     before the constructor body runs and rebind after super(...),
 *     whose assignment copies the parent subobject, so
 *     this.method() in a constructor already dispatches to the
 *     override. A composite literal binds through a generated init
 *     helper for the same reason.
 *   - Binding crosses packages through one generated function per
 *     open class, GeckoBind<Class> when exported: the subclass
 *     constructor passes a closure per overridden method and nil
 *     for the rest, and nil means the visible implementation of
 *     the class whose bind is called. The base package therefore
 *     never enumerates subclasses it cannot see, and there is no
 *     second dispatch mechanism for the cross-package case: a slot
 *     is a slot, whoever bound it. A covariant override result is
 *     adapted by the closure, which upcasts it to the base result.
 *   - Where a subclass value flows into a base-typed site whose
 *     expected type is known (typed var, assignment, parameter,
 *     return, slice, map or struct literal element, append, channel
 *     send), it is wrapped in a generated upcast helper returning
 *     the address of the base subobject, nil-safely. The object is
 *     shared, never copied, so mutation through either reference is
 *     visible in both. An exported subclass also gets exported
 *     upcast, super and bind-super helpers, so a conversion, a
 *     super call or a super method value in another package names
 *     a helper instead of reaching into unexported layout.
 *   - super.method() calls the parent implementation statically
 *     while this. inside it stays virtual, through the parent
 *     subobject in this package or the parent's exported super
 *     helper across packages.
 *
 * The pass runs after name rewriting, so every type spelling it
 * reads is already lowered (Animal is animal, an exported member is
 * title-cased), and before print lowering, so a dispatch result is
 * an ordinary call there. It is syntactic: it knows declared types
 * from this file and the package graphs, not the type checker's
 * results. Sites whose expected type cannot be read keep the
 * underlying struct semantics and the type checker reports them;
 * the known limits are a common-mode variable first bound to one
 * subclass and later assigned another, slice covariance, which
 * would be unsound for a mutable slice, and a value copy of an
 * object, whose slots still capture the original.
 */

type geckoFieldInfo struct {
	name     string // lowered spelling
	source   string // name as written
	typ      string
	exported bool
}

type geckoVisibleMethod struct {
	defining *geckoClassInfo
	decl     *FuncDecl
	source   string // name as written in the defining class
	lowered  string // compiled spelling of the wrapper
	exported bool
}

type geckoInherit struct {
	p           *parser
	file        *File
	classes     map[string]*geckoClassInfo // by canonical identity
	bySpelling  map[string]*geckoClassInfo // type spelling in this file -> class
	order       []*geckoClassInfo
	funcs       map[string]*FuncDecl // package functions of this package, by lowered name
	pkgFuncs    map[string]*FuncDecl // qualifier.Name -> imported package function
	pkgGlobals  map[string]string    // qualifier.Name -> imported global type
	structField map[string][]geckoFieldInfo
	fieldTypes  map[string]string
	declared    map[string]bool
	scopes      []map[string]string
	results     [][]string
	classStack  []*geckoClassInfo
	lhsDepth    int    // inside an assignment target: no method-value binding
	ownPath     string // canonical import path of this package, "" when unknown
}

/**
 * geckoResolveNewPlaceholders rewrites _geckoNewClass names left by
 * geckoNewExpr when no inheritance pass is needed for the file: the
 * constructor naming convention is the whole resolution.
 */
type geckoNewRewriter struct{}

func (v *geckoNewRewriter) Visit(n Node) Visitor {
	if name, ok := n.(*Name); ok && strings.HasPrefix(name.Value, "_geckoNew") {
		name.Value = geckoCtorName(geckoLowerFirst(strings.TrimPrefix(name.Value, "_geckoNew")))
	}
	return v
}

/**
 * geckoLowerInheritance runs the pass for one file. Local classes
 * come from the declarations; the rest of the package and the
 * exported classes of imported packages come from the package
 * graphs as synthetic infos, so parent chains, overrides and
 * contracts read the same in every file and across packages.
 */
func (p *parser) geckoLowerInheritance(f *File) {
	h := &geckoInherit{
		p:           p,
		file:        f,
		classes:     make(map[string]*geckoClassInfo),
		bySpelling:  make(map[string]*geckoClassInfo),
		funcs:       make(map[string]*FuncDecl),
		pkgFuncs:    make(map[string]*FuncDecl),
		pkgGlobals:  make(map[string]string),
		structField: make(map[string][]geckoFieldInfo),
		fieldTypes:  make(map[string]string),
		declared:    make(map[string]bool),
	}
	if p.geckoGraph != nil {
		h.ownPath = p.geckoGraph.Path
	}
	h.buildInfos(f)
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
		info.open = info.exported || len(info.children) > 0
		info.hierarchy = info.parent != "" || info.open
	}
	h.collect(f)
	h.validate()
	h.normalizeParents()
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

// addInfo registers a class info under its identity and every
// spelling this file may use for it.
func (h *geckoInherit) addInfo(info *geckoClassInfo) *geckoClassInfo {
	if existing := h.classes[info.id]; existing != nil {
		return existing
	}
	h.classes[info.id] = info
	h.order = append(h.order, info)
	h.bySpelling[info.typeName] = info
	if info.qualifier == "" {
		h.bySpelling[info.sourceName] = info
		h.bySpelling[geckoLowerFirst(info.sourceName)] = info
	} else {
		h.bySpelling[info.qualifier+"."+info.sourceName] = info
	}
	return info
}

// buildInfos collects local, same-package and imported class infos.
func (h *geckoInherit) buildInfos(f *File) {
	p := h.p
	local := make(map[string]bool)
	seen := make(map[*geckoClassInfo]bool)
	for _, decl := range f.DeclList {
		td, ok := decl.(*TypeDecl)
		if !ok || td.Name == nil {
			continue
		}
		if info, ok := p.geckoClassInfo[td.Name.Value]; ok && info.structDecl == td && !seen[info] {
			seen[info] = true
			local[info.sourceName] = true
			h.addInfo(info)
		}
	}
	if p.geckoGraph != nil {
		for _, class := range p.geckoGraph.sortedClasses() {
			if local[class.Name] {
				continue
			}
			h.addInfo(p.geckoGraphClassInfoIn(p.geckoGraph, f.PkgName.Pos(), class))
		}
	}
	/**
	 * Imported packages this file binds: their exported classes,
	 * plus every ancestor of those classes, exported or not, so a
	 * chain through an unexported root still reads whole.
	 */
	paths := make([]string, 0, len(p.geckoImportPaths))
	seenPath := make(map[string]bool)
	for _, path := range p.geckoImportPaths {
		if !seenPath[path] {
			seenPath[path] = true
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		graph := p.geckoGraphs[path]
		if graph == nil || graph == p.geckoGraph {
			continue
		}
		for i := range graph.Classes {
			if graph.Classes[i].Exported {
				h.addGraphClass(graph, &graph.Classes[i], f.PkgName.Pos())
			}
		}
	}
	// Resolve the parent identity of every local class now that
	// imported classes are known.
	for _, info := range h.order {
		if !info.synthetic {
			h.resolveLocalParent(info)
		}
	}
	// A local parent may be an imported class whose package this
	// file binds only through the extends qualifier; add its chain.
	for _, info := range append([]*geckoClassInfo{}, h.order...) {
		if info.synthetic || info.parent == "" || h.classes[info.parent] != nil {
			continue
		}
		if at := strings.LastIndex(info.parent, "#"); at > 0 {
			if graph := p.geckoGraphs[info.parent[:at]]; graph != nil {
				if class := graph.byClass[info.parent[at+1:]]; class != nil {
					h.addGraphClass(graph, class, f.PkgName.Pos())
				}
			}
		}
	}
}

/**
 * addGraphClass adds one graph class and, recursively, its parent
 * chain across graphs. A parent whose graph the driver did not
 * supply stops the chain; validation names that limit where a
 * local class extends into it.
 */
func (h *geckoInherit) addGraphClass(graph *geckoPackageGraph, class *geckoGraphClass, pos Pos) *geckoClassInfo {
	identity := class.Name
	if graph != h.p.geckoGraph {
		identity = graph.Path + "#" + class.Name
	} else {
		identity = graph.classTypeName(class)
	}
	if existing := h.classes[identity]; existing != nil {
		return existing
	}
	info := h.addInfo(h.p.geckoGraphClassInfoIn(graph, pos, class))
	if class.Parent != "" && info.parent != "" && h.classes[info.parent] == nil {
		if at := strings.LastIndex(info.parent, "#"); at > 0 {
			if parentGraph := h.p.geckoGraphs[info.parent[:at]]; parentGraph != nil {
				if parentClass := parentGraph.byClass[info.parent[at+1:]]; parentClass != nil {
					h.addGraphClass(parentGraph, parentClass, pos)
				}
			}
		} else if graph == h.p.geckoGraph {
			if parentClass := graph.byClass[class.Parent]; parentClass != nil {
				h.addGraphClass(graph, parentClass, pos)
			}
		}
	}
	return info
}

/**
 * resolveLocalParent turns a local class's parent spelling into a
 * canonical identity: a class of this package, or path#Class for an
 * imported parent named qualified (extends lib.Animal) or through a
 * named import (extends Animal). A bare name that is both a local
 * class and a named import is the local class, matching how the
 * name reads everywhere else in the file.
 */
func (h *geckoInherit) resolveLocalParent(info *geckoClassInfo) {
	if info.parentSource == "" {
		info.parent = ""
		return
	}
	p := h.p
	if info.parentQual != "" {
		if path := p.geckoImportPaths[info.parentQual]; path != "" {
			info.parent = path + "#" + info.parentEmbed
			info.parentType = info.parentQual + "." + info.parentEmbed
			return
		}
		// The qualifier may be a generated named-import alias whose
		// path was recorded under the alias itself.
		info.parent = "?" + info.parentSource
		return
	}
	if parent := h.bySpelling[info.parentSource]; parent != nil && parent.qualifier == "" {
		info.parent = parent.id
		info.parentType = parent.typeName
		info.parentEmbed = parent.embedName
		return
	}
	if path := p.geckoNamedImportPaths[info.parentSource]; path != "" {
		qualifier := ""
		if backing, ok := p.geckoNamedImports[info.parentSource]; ok {
			qualifier = strings.Split(backing, ".")[0]
		}
		original := info.parentSource
		if orig, ok := p.geckoNamedImportOrig[info.parentSource]; ok {
			original = orig
		}
		info.parentQual = qualifier
		info.parent = path + "#" + original
		info.parentType = qualifier + "." + original
		info.parentEmbed = original
		return
	}
	// Unknown parent: keep the lowered spelling as the identity so
	// validation can name it and cut the embedding.
	info.parent = geckoLowerFirst(info.parentSource)
	info.parentType = info.parent
	info.parentEmbed = info.parent
}

/**
 * breakCycles reports an extends cycle in source names and cuts it,
 * so the rest of the pass and the type checker terminate with one
 * clear diagnostic instead of an embedded-struct cycle in lowered
 * names. A cycle can only close inside one package: an imported
 * parent chain cannot lead back into this package.
 */
func (h *geckoInherit) breakCycles() {
	for _, info := range h.order {
		seen := map[string]*geckoClassInfo{}
		for cur := info; cur != nil; cur = h.classes[cur.parent] {
			if prev, ok := seen[cur.id]; ok {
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
			seen[cur.id] = cur
		}
	}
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
	for cur != nil && !seen[cur.id] {
		seen[cur.id] = true
		parent := h.classes[cur.parent]
		if parent == nil {
			return cur
		}
		cur = parent
	}
	return cur
}

// chain returns info and its known ancestors, nearest first.
func (h *geckoInherit) chain(info *geckoClassInfo) []*geckoClassInfo {
	var out []*geckoClassInfo
	seen := make(map[string]bool)
	for cur := info; cur != nil && !seen[cur.id]; cur = h.classes[cur.parent] {
		seen[cur.id] = true
		out = append(out, cur)
	}
	return out
}

// isSubclass reports whether sub is a strict subclass of the class
// identity base.
func (h *geckoInherit) isSubclass(sub *geckoClassInfo, base string) bool {
	if sub == nil || sub.id == base {
		return false
	}
	seen := make(map[string]bool)
	for cur := sub; cur != nil && !seen[cur.id]; {
		seen[cur.id] = true
		if cur.parent == base {
			return true
		}
		cur = h.classes[cur.parent]
	}
	return false
}

// commonAncestor returns the nearest class identity both classes
// descend from, including themselves, or "" when they share none.
func (h *geckoInherit) commonAncestor(a, b *geckoClassInfo) string {
	ancestors := make(map[string]bool)
	for _, cur := range h.chain(a) {
		ancestors[cur.id] = true
		if cur.parent != "" && h.classes[cur.parent] == nil {
			ancestors[cur.parent] = true
		}
	}
	for _, cur := range h.chain(b) {
		if ancestors[cur.id] {
			return cur.id
		}
		if cur.parent != "" && h.classes[cur.parent] == nil && ancestors[cur.parent] {
			return cur.parent
		}
	}
	return ""
}

// methodSource is the name a method was written with.
func methodSource(info *geckoClassInfo, decl *FuncDecl) string {
	if info != nil && info.methodSources != nil {
		if source, ok := info.methodSources[decl]; ok {
			return source
		}
	}
	if decl != nil && decl.Name != nil {
		return decl.Name.Value
	}
	return ""
}

// ownMethod finds a method defined directly on info by source name.
func (h *geckoInherit) ownMethod(info *geckoClassInfo, source string) *FuncDecl {
	if info == nil {
		return nil
	}
	for _, method := range info.methods {
		if methodSource(info, method) == source {
			return method
		}
	}
	return nil
}

/**
 * visibleMethods lists the methods visible on info, root first in
 * declaration order, an override keeping the position of the method
 * it overrides. This is the order bind helpers take their slots in,
 * so every package agrees on it from the graphs alone.
 */
func (h *geckoInherit) visibleMethods(info *geckoClassInfo) []geckoVisibleMethod {
	chain := h.chain(info)
	var out []geckoVisibleMethod
	index := make(map[string]int)
	for i := len(chain) - 1; i >= 0; i-- {
		cur := chain[i]
		for _, method := range cur.methods {
			source := methodSource(cur, method)
			lowered := ""
			if method.Name != nil {
				lowered = method.Name.Value
			}
			entry := geckoVisibleMethod{
				defining: cur,
				decl:     method,
				source:   source,
				lowered:  lowered,
				exported: geckoTitle(lowered) == lowered && lowered != "",
			}
			if at, dup := index[source]; dup {
				out[at] = entry
			} else {
				index[source] = len(out)
				out = append(out, entry)
			}
		}
	}
	return out
}

/**
 * virtualMethods are the visible methods that dispatch through a
 * slot: those defined by an open class. A method a leaf class adds
 * for itself is plain, because nothing can override it.
 */
func (h *geckoInherit) virtualMethods(info *geckoClassInfo) []geckoVisibleMethod {
	var out []geckoVisibleMethod
	for _, method := range h.visibleMethods(info) {
		if method.defining.open {
			out = append(out, method)
		}
	}
	return out
}

// visibleMethod finds a visible method by lowered or source name.
func (h *geckoInherit) visibleMethod(info *geckoClassInfo, name string) (geckoVisibleMethod, bool) {
	for _, method := range h.visibleMethods(info) {
		if method.lowered == name || method.source == name {
			return method, true
		}
	}
	return geckoVisibleMethod{}, false
}

func (h *geckoInherit) visibleField(info *geckoClassInfo, name string) (geckoFieldInfo, *geckoClassInfo, bool) {
	for _, cur := range h.chain(info) {
		for _, field := range h.structField[cur.id] {
			if field.name == name || field.source == name {
				return field, cur, true
			}
		}
	}
	return geckoFieldInfo{}, nil, false
}

// descendantMethod finds a subclass of info defining name, for the
// diagnostic when the method is used through the base reference.
func (h *geckoInherit) descendantMethod(info *geckoClassInfo, name string) *geckoClassInfo {
	for _, other := range h.order {
		if !h.isSubclass(other, info.id) {
			continue
		}
		for _, method := range other.methods {
			if methodSource(other, method) == name ||
				(method.Name != nil && method.Name.Value == name) {
				return other
			}
		}
	}
	return nil
}

/**
 * collect records package-level functions, struct fields and
 * declared names the syntactic type reader needs, from this file,
 * the rest of the package and imported packages.
 */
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
			info := h.bySpelling[decl.Name.Value]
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
				source := name
				if info != nil && info.fieldSources != nil {
					if written, ok := info.fieldSources[name]; ok {
						source = written
					}
				}
				fields = append(fields, geckoFieldInfo{
					name:     name,
					source:   source,
					typ:      typ,
					exported: geckoTitle(name) == name,
				})
				h.noteFieldType(name, typ)
			}
			if info != nil && info.structDecl == decl {
				h.structField[info.id] = fields
			} else {
				h.structField[decl.Name.Value] = fields
			}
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

func (h *geckoInherit) noteFieldType(name, typ string) {
	if prev, dup := h.fieldTypes[name]; dup && prev != typ {
		h.fieldTypes[name] = ""
	} else if !dup {
		h.fieldTypes[name] = typ
	}
}

/**
 * collectGraph records the rest of the package and imported
 * packages from the graphs: synthetic class fields, function and
 * arrow-binding contracts, receiver methods on shapes, imported
 * package functions and globals, and every declared name, so a type
 * read in this file resolves the same as in the declaring file.
 * Local declarations win; the graph only fills what this file does
 * not declare.
 */
func (h *geckoInherit) collectGraph(pos Pos) {
	p := h.p
	for _, info := range h.order {
		h.declared[info.typeName] = true
		if info.synthetic {
			h.structField[info.id] = info.graphFields
			for _, field := range info.graphFields {
				h.noteFieldType(field.name, field.typ)
			}
		}
	}
	if graph := p.geckoGraph; graph != nil {
		h.collectGraphFuncs(graph, pos, "")
		for i := range graph.Shapes {
			h.collectShape(graph, &graph.Shapes[i], "")
		}
		for i := range graph.Aliases {
			h.declared[graph.Aliases[i].Name] = true
		}
	}
	paths := make([]string, 0, len(p.geckoImportPaths))
	seenPath := make(map[string]bool)
	for _, path := range p.geckoImportPaths {
		if !seenPath[path] {
			seenPath[path] = true
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		graph := p.geckoGraphs[path]
		if graph == nil || graph == p.geckoGraph {
			continue
		}
		qualifier := p.geckoQualifierForPath(path)
		if qualifier == "" {
			continue
		}
		h.collectGraphFuncs(graph, pos, qualifier)
		for i := range graph.Shapes {
			if graph.Shapes[i].Exported {
				h.collectShape(graph, &graph.Shapes[i], qualifier)
			}
		}
	}
}

/**
 * collectGraphFuncs records one graph's functions, arrow bindings
 * and globals, under plain names for this package and qualified
 * names for an imported one.
 */
func (h *geckoInherit) collectGraphFuncs(graph *geckoPackageGraph, pos Pos, qualifier string) {
	p := h.p
	key := func(name string) string {
		if qualifier == "" {
			return name
		}
		return qualifier + "." + name
	}
	for i := range graph.Funcs {
		fn := &graph.Funcs[i]
		name := p.geckoMemberSpelling(fn.Name, fn.Exported)
		if qualifier == "" {
			h.declared[name] = true
			if _, dup := h.funcs[name]; !dup {
				decl, _ := p.geckoGraphFuncDeclIn(graph, pos, name, *fn)
				h.funcs[name] = decl
			}
		} else if fn.Exported {
			if _, dup := h.pkgFuncs[key(name)]; !dup {
				decl, _ := p.geckoGraphFuncDeclIn(graph, pos, name, *fn)
				h.pkgFuncs[key(name)] = decl
			}
		}
	}
	for i := range graph.Globals {
		global := &graph.Globals[i]
		name := p.geckoMemberSpelling(global.Name, global.Exported)
		if qualifier == "" {
			h.declared[name] = true
		}
		if len(global.Params) > 0 || len(global.Results) > 0 {
			decl, _ := p.geckoGraphFuncDeclIn(graph, pos, name, geckoGraphMethod{
				Name: global.Name, Params: global.Params, Results: global.Results,
			})
			if qualifier == "" {
				if _, dup := h.funcs[name]; !dup {
					h.funcs[name] = decl
				}
			} else if global.Exported {
				if _, dup := h.pkgFuncs[key(name)]; !dup {
					h.pkgFuncs[key(name)] = decl
				}
			}
		} else if qualifier != "" && global.Exported &&
			global.Type != "" && global.Type != "func" {
			h.pkgGlobals[key(name)] = p.geckoGraphTypeIn(graph, global.Type)
		}
	}
}

// collectShape records a shape's fields under its type spelling.
func (h *geckoInherit) collectShape(graph *geckoPackageGraph, shape *geckoGraphShape, qualifier string) {
	name := shape.Name
	if qualifier != "" {
		name = qualifier + "." + shape.Name
	}
	h.declared[name] = true
	if _, dup := h.structField[name]; dup {
		return
	}
	var fields []geckoFieldInfo
	for _, field := range shape.Fields {
		if field.Embedded {
			continue
		}
		fieldName := h.p.geckoMemberSpelling(field.Name, field.Exported)
		typ := h.p.geckoGraphTypeIn(graph, field.Type)
		fields = append(fields, geckoFieldInfo{
			name:     fieldName,
			source:   field.Name,
			typ:      typ,
			exported: field.Exported || geckoTitle(field.Name) == field.Name,
		})
		h.noteFieldType(fieldName, typ)
	}
	h.structField[name] = fields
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

// globals builds the package-level scope: typed declarations as
// written, untyped ones from their initializer's syntactic type.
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
 * validate rejects the hierarchy shapes whose lowered struct
 * semantics would lie: extends naming no class, a shape, an
 * unexported or non-Gecko class of another package, an override of
 * an unexported method across packages or with an incompatible
 * signature (a covariant class-pointer result is compatible and is
 * upcast by the bind closure), a field redeclared over an inherited
 * field the subclass can see, a parent constructor that takes
 * arguments without a super(...) call, and the reserved generated
 * names. Only classes declared in this file are diagnosed here; a
 * synthetic class is validated where it is declared.
 */
func (h *geckoInherit) validate() {
	for _, info := range h.order {
		if info.synthetic {
			continue
		}
		h.validateReserved(info)
		if info.parentSource == "" {
			// override without a parent overrides nothing: the
			// marker is a checked claim, not decoration.
			for _, method := range info.methods {
				source := methodSource(info, method)
				if info.overrideMethods[source] {
					h.p.errorAt(method.Pos(), info.sourceName+"."+source+
						" is marked override but "+info.sourceName+
						" has no parent class: remove override, or add extends")
				}
			}
			continue
		}
		parent := h.classes[info.parent]
		if parent == nil {
			h.validateUnknownParent(info)
			continue
		}
		if parent.qualifier != "" && !parent.exported {
			h.p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
				": "+parent.sourceName+" is not exported by its package: export class "+
				parent.sourceName+" there, or compose the value as a field instead")
			h.cutEmbedding(info)
			continue
		}
		for _, field := range h.structField[info.id] {
			if field.name == info.parentEmbed {
				continue // the embedded parent itself
			}
			if inherited, defining, ok := h.visibleField(parent, field.source); ok {
				if defining.qualifier != "" && !inherited.exported {
					continue // a private field of another package is a distinct field
				}
				h.p.errorAt(info.pos, "class "+info.sourceName+" redeclares field "+
					field.source+" inherited from "+defining.sourceName)
			}
		}
		for _, method := range info.methods {
			source := methodSource(info, method)
			base, ok := h.visibleMethod(parent, source)
			if !ok {
				if info.overrideMethods[source] {
					h.p.errorAt(method.Pos(), info.sourceName+"."+source+
						" is marked override but "+parent.sourceName+
						" has no method "+source+
						": check the spelling against the parent method, or remove override")
				} else if near := h.nearMissMethod(parent, source); near != "" {
					/**
					 * A near-miss of a parent method is a typo
					 * until proven otherwise: silently adding a
					 * new method leaves the parent behavior in
					 * place and the author none the wiser.
					 */
					h.p.errorAt(method.Pos(), info.sourceName+"."+source+
						" does not override any method of "+parent.sourceName+
						": did you mean "+near+"? Write override "+near+
						"(...) to override it, or rename "+source+
						" so it does not look like a misspelling of it")
				}
				continue
			}
			if base.defining.qualifier != "" && !base.exported {
				h.p.errorAt(method.Pos(), info.sourceName+"."+source+
					" cannot override "+base.defining.sourceName+"."+source+
					": "+source+" is not exported by its package, so it is private to that package: export "+
					source+" there to make it overridable, or rename this method")
				continue
			}
			if !h.signatureCompatible(base, method) {
				h.p.errorAt(method.Pos(), info.sourceName+"."+source+
					" overrides "+base.defining.sourceName+"."+source+
					" with an incompatible signature: "+signatureString(method)+
					" does not match "+signatureString(base.decl))
			}
		}
		if parent.ctorParams > 0 && !h.hasSuperCall(info) {
			h.p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
				": the "+parent.sourceName+" constructor takes "+
				strconv.Itoa(parent.ctorParams)+" argument(s), so the "+info.sourceName+
				" constructor must call super(...) with them")
		}
	}
}

/**
 * nearMissMethod returns the visible parent method whose name is a
 * likely misspelling of source (edit distance at most two, same
 * first letter, at least four letters), or "".
 */
func (h *geckoInherit) nearMissMethod(parent *geckoClassInfo, source string) string {
	if len(source) < 4 {
		return ""
	}
	best := ""
	bestDist := 3
	for _, method := range h.visibleMethods(parent) {
		name := method.source
		if len(name) < 4 || name[0] != source[0] {
			continue
		}
		if dist := geckoEditDistance(source, name); dist < bestDist {
			best, bestDist = name, dist
		}
	}
	if bestDist <= 2 {
		return best
	}
	return ""
}

// geckoEditDistance is the Levenshtein distance of two method names.
func geckoEditDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// validateUnknownParent diagnoses an extends whose parent no graph
// knows, in the terms of what the user wrote.
func (h *geckoInherit) validateUnknownParent(info *geckoClassInfo) {
	p := h.p
	if strings.HasPrefix(info.parent, "?") {
		p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
			": "+info.parentQual+" is not imported in this file: add an import for it before extending its class")
		h.cutEmbedding(info)
		return
	}
	if info.parentQual != "" || strings.Contains(info.parent, "#") {
		path := p.geckoImportPaths[info.parentQual]
		if path == "" && strings.Contains(info.parent, "#") {
			path = info.parent[:strings.LastIndex(info.parent, "#")]
		}
		if graph := p.geckoGraphs[path]; graph != nil {
			if h.graphShape(graph, info.parentEmbed) {
				p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
					": "+info.parentEmbed+" is a shape, and extends requires a class: declare class "+
					info.parentEmbed+" in that package or compose the shape as a field")
			} else {
				p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
					": that package does not export a class "+info.parentEmbed+
					": check the spelling, or compose the value as a field instead")
			}
		} else {
			p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
				": "+info.parentEmbed+" is not an exported Gecko class the build can see"+
				" (a standard-library or Go type cannot be extended): compose the value as a field instead")
		}
		h.cutEmbedding(info)
		return
	}
	if p.geckoGraph != nil && h.graphShape(p.geckoGraph, info.parentSource) {
		p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
			": "+info.parentSource+" is a shape, and extends requires a class: declare class "+
			info.parentSource+" or compose the shape as a field")
	} else {
		p.errorAt(info.pos, "class "+info.sourceName+" extends "+info.parentSource+
			": "+info.parentSource+" is not declared in this package: declare class "+
			info.parentSource+" here, import the package that declares it and extend "+
			"its qualified name, or check the spelling")
		h.cutEmbedding(info)
	}
}

// validateReserved rejects user names that collide with the
// generated slot, implementation and helper names of an open class.
func (h *geckoInherit) validateReserved(info *geckoClassInfo) {
	for _, field := range h.structField[info.id] {
		if strings.HasPrefix(field.name, "_geckoSlot") {
			h.p.errorAt(info.pos, "field name "+field.source+
				" is reserved in class "+info.sourceName+": rename the field")
		}
	}
	for _, method := range info.methods {
		source := methodSource(info, method)
		if strings.HasPrefix(source, "_geckoImpl") || strings.HasPrefix(source, "_geckoSlot") {
			h.p.errorAt(method.Pos(), "method name "+source+
				" is reserved in class "+info.sourceName+": rename the method")
		}
	}
	if !info.open {
		return
	}
	for _, helper := range h.helperNames(info) {
		if h.declared[helper] {
			h.p.errorAt(info.pos, "name "+helper+" is reserved for the generated "+
				"inheritance helpers of class "+info.sourceName+": rename the declaration")
		}
	}
}

// helperNames lists the package-level helper names an open local
// class generates, for the reserved-name check.
func (h *geckoInherit) helperNames(info *geckoClassInfo) []string {
	var names []string
	if len(h.virtualMethods(info)) > 0 {
		names = append(names, bindName(info))
	}
	for _, method := range h.virtualMethods(info) {
		if info.exported {
			names = append(names, superName(info, method.source, method.exported), bindSuperName(info, method.source, method.exported))
		} else {
			names = append(names, bindSuperName(info, method.source, method.exported))
		}
	}
	for _, ancestor := range h.chain(info)[1:] {
		names = append(names, upcastName(info, ancestor))
		if info.exported {
			names = append(names, h.exportedUpcastName(info, ancestor))
		}
	}
	if info.hierarchy {
		names = append(names, initName(info))
	}
	for _, method := range info.methods {
		names = append(names, methodBindName(info, methodSource(info, method), method.Name != nil && geckoTitle(method.Name.Value) == method.Name.Value))
	}
	return names
}

// graphShape reports whether a graph declares name as a shape or
// alias rather than a class.
func (h *geckoInherit) graphShape(graph *geckoPackageGraph, name string) bool {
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

/**
 * cutEmbedding removes the embedded parent field of a class whose
 * parent does not exist, so the type checker does not restate the
 * extends diagnostic in lowered names.
 */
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

// hasSuperCall reports whether the constructor calls super(...),
// which the class parser already rewrote to the parent assignment.
func (h *geckoInherit) hasSuperCall(info *geckoClassInfo) bool {
	if info.ctorDecl == nil || info.ctorDecl.Body == nil {
		return false
	}
	for _, stmt := range info.ctorDecl.Body.List {
		if h.isSuperAssign(info, stmt) {
			return true
		}
	}
	return false
}

// isSuperAssign recognizes the parent assignment super(...) and the
// implicit parent construction lower to.
func (h *geckoInherit) isSuperAssign(info *geckoClassInfo, stmt Stmt) bool {
	assign, ok := stmt.(*AssignStmt)
	if !ok || info.parent == "" {
		return false
	}
	sel, ok := assign.Lhs.(*SelectorExpr)
	if !ok {
		return false
	}
	name, ok := sel.X.(*Name)
	if !ok || name.Value != "_geckoThis" {
		return false
	}
	return sel.Sel.Value == info.parentEmbed ||
		sel.Sel.Value == geckoLowerFirst(info.parentEmbed) ||
		sel.Sel.Value == info.parentType
}

/**
 * normalizeParents fixes the embedding type and the super
 * assignment of every local class to the resolved parent spelling:
 * the parent may have been named through a named import or declared
 * exported in another file after this class was parsed.
 */
func (h *geckoInherit) normalizeParents() {
	for _, info := range h.order {
		if info.synthetic || info.parent == "" {
			continue
		}
		parent := h.classes[info.parent]
		if parent == nil {
			continue
		}
		/**
		 * A cross-package parent named through a named import
		 * keeps that binding: rewriting the embedding to another
		 * binding for the same package would leave the generated
		 * named-import alias unused. Any binding of the parent
		 * package naming the exported class is the same type.
		 */
		if parent.qualifier != "" && info.parentQual != "" &&
			h.p.geckoImportPaths[info.parentQual] == parent.pkgPath {
			continue
		}
		info.parentType = parent.typeName
		info.parentEmbed = parent.embedName
		info.parentQual = parent.qualifier
		if info.structDecl != nil {
			if st, ok := info.structDecl.Type.(*StructType); ok && len(st.FieldList) > 0 &&
				st.FieldList[0].Name == nil {
				st.FieldList[0].Type = geckoTypeExpr(info.pos, parent.typeName)
			}
		}
		if info.ctorDecl != nil && info.ctorDecl.Body != nil {
			for _, stmt := range info.ctorDecl.Body.List {
				if !h.isSuperAssign(info, stmt) {
					continue
				}
				assign := stmt.(*AssignStmt)
				if sel, ok := assign.Lhs.(*SelectorExpr); ok {
					sel.Sel.Value = parent.embedName
				}
				if op, ok := assign.Rhs.(*Operation); ok && op.Op == Mul {
					if call, ok := op.X.(*CallExpr); ok {
						call.Fun = geckoTypeExpr(call.Pos(),
							geckoParentCtor(parent.qualifier, parent.embedName))
					}
				}
			}
		}
	}
}

func signatureString(decl *FuncDecl) string {
	if decl == nil || decl.Type == nil {
		return "func()"
	}
	return geckoTypeString(decl.Type)
}

/**
 * canonType rewrites the class spellings in a type string to class
 * identities, so signatures written with different bindings for the
 * same package compare equal: *lib.Animal, *alias.Animal and a
 * named-import *Animal are one type.
 */
func (h *geckoInherit) canonType(typ string) string {
	type variant struct {
		spelling string
		identity string
	}
	var variants []variant
	for _, info := range h.order {
		variants = append(variants, variant{info.typeName, info.id})
		if info.qualifier != "" {
			variants = append(variants, variant{info.qualifier + "." + info.sourceName, info.id})
		} else {
			variants = append(variants, variant{info.sourceName, info.id})
		}
	}
	sort.Slice(variants, func(i, j int) bool {
		return len(variants[i].spelling) > len(variants[j].spelling)
	})
	for _, v := range variants {
		if v.spelling == "" || v.spelling == v.identity {
			continue
		}
		var out strings.Builder
		rest := typ
		for {
			at := strings.Index(rest, v.spelling)
			if at < 0 {
				out.WriteString(rest)
				break
			}
			before := byte(' ')
			if at > 0 {
				before = rest[at-1]
			}
			after := byte(' ')
			if at+len(v.spelling) < len(rest) {
				after = rest[at+len(v.spelling)]
			}
			out.WriteString(rest[:at])
			if isIdentByte(before) || before == '.' || isIdentByte(after) {
				out.WriteString(v.spelling)
			} else {
				out.WriteString("\x00" + v.identity + "\x00")
			}
			rest = rest[at+len(v.spelling):]
		}
		typ = out.String()
	}
	return typ
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

/**
 * signatureCompatible compares parameter types exactly and result
 * types exactly or covariantly (a subclass pointer where the base
 * returns the base pointer). A base result the graph could not read
 * is not checked: the defining file checks the real signature, and
 * the bind closure is the override's own method value, which the
 * type checker verifies against the slot.
 */
func (h *geckoInherit) signatureCompatible(base geckoVisibleMethod, override *FuncDecl) bool {
	if base.decl.Type == nil || override.Type == nil {
		return false
	}
	if len(base.decl.Type.ParamList) != len(override.Type.ParamList) {
		return false
	}
	for i := range base.decl.Type.ParamList {
		if h.canonType(geckoTypeString(base.decl.Type.ParamList[i].Type)) !=
			h.canonType(geckoTypeString(override.Type.ParamList[i].Type)) {
			return false
		}
	}
	if base.defining.resultsUnknown[base.lowered] {
		return true
	}
	if len(base.decl.Type.ResultList) != len(override.Type.ResultList) {
		return false
	}
	for i := range base.decl.Type.ResultList {
		baseType := geckoTypeString(base.decl.Type.ResultList[i].Type)
		overType := geckoTypeString(override.Type.ResultList[i].Type)
		if h.canonType(baseType) == h.canonType(overType) {
			continue
		}
		sub := h.ptrClass(overType)
		baseClass := h.ptrClass(baseType)
		if sub == nil || baseClass == nil || !h.isSubclass(sub, baseClass.id) {
			return false
		}
	}
	return true
}

/**
 * cloneType deep-copies a type expression for a generated
 * signature, so no syntax node is shared between the user's
 * declaration and generated helpers.
 */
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

/**
 * generatedParams renames a method's parameters to fresh names for
 * a generated wrapper, returning the fields and the argument
 * expressions forwarding them.
 */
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
		if _, ok := typ.(*DotsType); ok {
			variadic = true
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

// classBySpelling reads a type spelling in this file as the class
// it names: dog, Dog, lib.Animal or a named-import alias spelling.
func (h *geckoInherit) classBySpelling(spelling string) *geckoClassInfo {
	spelling = strings.TrimSpace(spelling)
	if info := h.bySpelling[spelling]; info != nil {
		return info
	}
	if at := strings.LastIndex(spelling, "."); at > 0 {
		if path := h.p.geckoImportPaths[spelling[:at]]; path != "" {
			return h.classes[path+"#"+spelling[at+1:]]
		}
	}
	if path := h.p.geckoNamedImportPaths[spelling]; path != "" {
		original := spelling
		if orig, ok := h.p.geckoNamedImportOrig[spelling]; ok {
			original = orig
		}
		return h.classes[path+"#"+original]
	}
	return nil
}

// ptrClass reads "*dog" or "*lib.Animal" as the class it points to.
func (h *geckoInherit) ptrClass(typ string) *geckoClassInfo {
	if !strings.HasPrefix(typ, "*") {
		return nil
	}
	return h.classBySpelling(strings.TrimSpace(strings.TrimPrefix(typ, "*")))
}

// valueClass reads "*dog", "dog" or "lib.Animal" as the class.
func (h *geckoInherit) valueClass(typ string) *geckoClassInfo {
	return h.classBySpelling(strings.TrimSpace(strings.TrimPrefix(typ, "*")))
}

// ctorClass reads a constructor name as the class it constructs.
func (h *geckoInherit) ctorClass(name string) *geckoClassInfo {
	if strings.HasPrefix(name, "_geckoNew") {
		source := strings.TrimPrefix(name, "_geckoNew")
		if info := h.classBySpelling(source); info != nil {
			return info
		}
		if path := h.p.geckoNamedImportPaths[source]; path != "" {
			original := source
			if orig, ok := h.p.geckoNamedImportOrig[source]; ok {
				original = orig
			}
			return h.classes[path+"#"+original]
		}
		return nil
	}
	for _, info := range h.order {
		if info.qualifier == "" && info.ctorName == name {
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

// packageMember reads lib.Name as an imported package member when
// lib is a package binding of this file.
func (h *geckoInherit) packageMember(sel *SelectorExpr) (string, bool) {
	name, ok := sel.X.(*Name)
	if !ok {
		return "", false
	}
	if h.lookup(name.Value) == "package" {
		return name.Value + "." + sel.Sel.Value, true
	}
	if _, isImport := h.p.geckoImportPaths[name.Value]; isImport {
		return name.Value + "." + sel.Sel.Value, true
	}
	return "", false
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
		if member, isPackage := h.packageMember(fun); isPackage {
			if decl := h.pkgFuncs[member]; decl != nil {
				return resultTypes(decl)
			}
			// lib.NewAnimal constructs the imported class.
			if strings.HasPrefix(fun.Sel.Value, "New") {
				if name, ok := fun.X.(*Name); ok {
					if path := h.p.geckoImportPaths[name.Value]; path != "" {
						if info := h.classes[path+"#"+strings.TrimPrefix(fun.Sel.Value, "New")]; info != nil {
							return []string{"*" + info.typeName}
						}
					}
				}
			}
			return nil
		}
		recvType := h.exprType(fun.X)
		if info := h.valueClass(recvType); info != nil {
			if method, ok := h.visibleMethod(info, fun.Sel.Value); ok {
				return resultTypes(method.decl)
			}
			if field, _, ok := h.visibleField(info, fun.Sel.Value); ok {
				if _, results, ok := funcTypeParts(field.typ); ok {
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
 * and the package graphs: declared names, constructor, function
 * and package-call results, class fields and literal types.
 * Anything else is "", and callers must not guess. It does not
 * transform the expression.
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
		if h.classBySpelling(x.Value) != nil || h.declared[x.Value] {
			return "type"
		}
		return ""
	case *ParenExpr:
		return h.exprType(x.X)
	case *SelectorExpr:
		if name, ok := x.X.(*Name); ok && name.Value == "super" {
			if info := h.currentClass(); info != nil {
				if parent := h.classes[info.parent]; parent != nil {
					if field, _, ok := h.visibleField(parent, x.Sel.Value); ok {
						return field.typ
					}
					if method, ok := h.visibleMethod(parent, x.Sel.Value); ok {
						return geckoTypeString(method.decl.Type)
					}
				}
			}
			return ""
		}
		if member, isPackage := h.packageMember(x); isPackage {
			if decl := h.pkgFuncs[member]; decl != nil {
				return geckoTypeString(decl.Type)
			}
			if typ := h.pkgGlobals[member]; typ != "" {
				return typ
			}
			if h.classBySpelling(member) != nil {
				return "type"
			}
			return ""
		}
		recvType := h.exprType(x.X)
		if info := h.valueClass(recvType); info != nil {
			if field, _, ok := h.visibleField(info, x.Sel.Value); ok {
				return field.typ
			}
			if method, ok := h.visibleMethod(info, x.Sel.Value); ok {
				return geckoTypeString(method.decl.Type)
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
			case "inputInt":
				return "int"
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
		if info.synthetic {
			continue
		}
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
			decl.Values, _ = h.transformExpr(decl.Values, "")
		} else {
			decl.Values, _ = h.transformExpr(decl.Values, expected)
		}
	}
	if declare && len(h.scopes) > 0 {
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
				if len(h.scopes) > 0 {
					h.declareValues(h.scopes[len(h.scopes)-1], decl.NameList, decl.Type, decl.Values)
				}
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
 * transformExpr rewrites one expression and returns it with its
 * declared type. When expected names a base class pointer and the
 * expression is a subclass pointer, the result is wrapped in the
 * upcast helper: this one rule covers every site that supplies an
 * expected type, including a base in another package.
 */
func (h *geckoInherit) transformExpr(x Expr, expected string) (Expr, string) {
	expr, typ := h.transformExprInner(x, expected)
	if expected != "" && typ != "" && typ != expected {
		if sub := h.ptrClass(typ); sub != nil && strings.HasPrefix(expected, "*") {
			base := h.classBySpelling(strings.TrimSpace(strings.TrimPrefix(expected, "*")))
			if base != nil && h.isSubclass(sub, base.id) {
				if call := h.upcastCall(expr.Pos(), sub, base, expr); call != nil {
					return call, expected
				}
			}
		}
	}
	return expr, typ
}

func (h *geckoInherit) transformExprInner(x Expr, expected string) (Expr, string) {
	switch x := x.(type) {
	case nil:
		return nil, ""
	case *Name:
		if strings.HasPrefix(x.Value, "_geckoNew") {
			if info := h.ctorClass(x.Value); info != nil {
				if info.qualifier != "" {
					x.Value = info.ctorName
				} else {
					x.Value = geckoCtorName(geckoLowerFirst(strings.TrimPrefix(x.Value, "_geckoNew")))
				}
			}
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
				if info := h.classBySpelling(geckoTypeString(lit.Type)); info != nil {
					if call := h.initCall(x.Pos(), info, x); call != nil {
						return call, "*" + info.typeName
					}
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
	// Equality between a base and a subclass reference compares
	// the shared base subobject, so the subclass side upcasts.
	if x.Op == Eql || x.Op == Neq {
		if sub := h.ptrClass(leftType); sub != nil && strings.HasPrefix(rightType, "*") {
			if base := h.classBySpelling(strings.TrimPrefix(rightType, "*")); base != nil && h.isSubclass(sub, base.id) {
				left, _ = h.transformExpr(left, rightType)
			}
		} else if sub := h.ptrClass(rightType); sub != nil && strings.HasPrefix(leftType, "*") {
			if base := h.classBySpelling(strings.TrimPrefix(leftType, "*")); base != nil && h.isSubclass(sub, base.id) {
				right, _ = h.transformExpr(right, leftType)
			}
		}
	}
	x.X, x.Y = left, right
	return x, h.exprType(x)
}

// transformArgs rewrites call arguments against parameter type
// spellings; a trailing ...T parameter accepts T per extra argument.
func (h *geckoInherit) transformArgs(call *CallExpr, params []string) {
	for i, arg := range call.ArgList {
		want := ""
		if len(params) > 0 {
			switch {
			case i < len(params)-1:
				want = params[i]
			case i == len(params)-1 && !call.HasDots:
				want = strings.TrimPrefix(params[i], "...")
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
		// A conversion to a base pointer from a subclass value is
		// the upcast itself; anything else keeps the conversion.
		target := "*" + geckoTypeString(op.X)
		if len(call.ArgList) == 1 {
			argType := h.exprType(call.ArgList[0])
			arg, typ := h.transformExpr(call.ArgList[0], target)
			if typ == target && h.ptrClass(argType) != nil {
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
		if info := h.ctorClass(name.Value); info != nil && info.qualifier == "" {
			name.Value = geckoCtorName(geckoLowerFirst(strings.TrimPrefix(name.Value, "_geckoNew")))
		}
	}
	if info := h.classBySpelling(name.Value); info != nil && info.qualifier == "" {
		// Dog(...) constructs like new Dog(), including when the
		// class was declared after the call.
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

// superReceiver is the parent subobject of this, for super.field
// inside a method of info.
func (h *geckoInherit) superReceiver(pos Pos, info *geckoClassInfo) Expr {
	return geckoSelectNode(pos, NewName(pos, "_geckoThis"), info.parentEmbed)
}

// checkMemberAccess diagnoses using a private member of a class
// defined in another package, where the lowered name would leak.
func (h *geckoInherit) checkMemberAccess(pos Pos, defining *geckoClassInfo, source string, exported bool) bool {
	if defining == nil || exported {
		return true
	}
	if defining.pkgPath == "" || defining.pkgPath == h.ownPath {
		return true
	}
	if h.currentClass() != nil && h.currentClass().pkgPath == defining.pkgPath {
		return true
	}
	h.p.errorAt(pos, source+" is private to package "+defining.pkgPath+
		": export it there or use a public member of "+defining.sourceName)
	return false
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
			if method, ok := h.visibleMethod(parent, sel.Sel.Value); ok {
				h.checkMemberAccess(sel.Pos(), method.defining, sel.Sel.Value, method.exported)
				h.transformArgs(call, paramTypes(method.decl))
				/**
				 * The parent implementation runs statically;
				 * this.method() inside it still dispatches. The
				 * super helper lives with the parent, so it can
				 * reach a private implementation too.
				 */
				call.Fun = h.superCallTarget(sel.Pos(), parent, method.source, method.exported)
				call.ArgList = append([]Expr{h.upcastSelf(sel.Pos(), info, parent)}, call.ArgList...)
				if results := resultTypes(method.decl); len(results) == 1 {
					return call, results[0]
				}
				return call, ""
			}
			if field, defining, ok := h.visibleField(parent, sel.Sel.Value); ok {
				if params, results, isFunc := funcTypeParts(field.typ); isFunc {
					h.checkMemberAccess(sel.Pos(), defining, sel.Sel.Value, field.exported)
					h.transformArgs(call, params)
					call.Fun = geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), field.name)
					if len(results) == 1 {
						return call, results[0]
					}
					return call, ""
				}
			}
		}
		h.transformArgs(call, nil)
		call.Fun = geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), sel.Sel.Value)
		return call, ""
	}

	/**
	 * A package member call: lib.make(...), lib.NewAnimal(...).
	 * Arguments convert against the imported contract, so a
	 * subclass argument reaches a base parameter of another
	 * package already upcast.
	 */
	if member, isPackage := h.packageMember(sel); isPackage {
		if decl := h.pkgFuncs[member]; decl != nil {
			h.transformArgs(call, paramTypes(decl))
			if results := resultTypes(decl); len(results) == 1 {
				return call, results[0]
			}
			return call, ""
		}
		if strings.HasPrefix(sel.Sel.Value, "New") {
			if name, ok := sel.X.(*Name); ok {
				if path := h.p.geckoImportPaths[name.Value]; path != "" {
					if info := h.classes[path+"#"+strings.TrimPrefix(sel.Sel.Value, "New")]; info != nil {
						h.transformArgs(call, info.ctorParamTypes)
						return call, "*" + info.typeName
					}
				}
			}
		}
		h.transformArgs(call, nil)
		return call, h.exprType(call)
	}

	recv, recvType := h.transformExpr(sel.X, "")
	info := h.valueClass(recvType)
	if info != nil {
		if method, ok := h.visibleMethod(info, sel.Sel.Value); ok {
			h.checkMemberAccess(sel.Pos(), method.defining, sel.Sel.Value, method.exported)
			h.transformArgs(call, paramTypes(method.decl))
			results := resultTypes(method.decl)
			result := ""
			if len(results) == 1 {
				result = results[0]
			}
			/**
			 * The wrapper on the defining class dispatches through
			 * the slot; promotion reaches it from any subclass
			 * receiver, in this package or another.
			 */
			call.Fun = geckoSelectNode(sel.Pos(), recv, method.lowered)
			return call, result
		}
		if field, defining, ok := h.visibleField(info, sel.Sel.Value); ok {
			if params, results, isFunc := funcTypeParts(field.typ); isFunc {
				h.checkMemberAccess(sel.Pos(), defining, sel.Sel.Value, field.exported)
				h.transformArgs(call, params)
				call.Fun = geckoSelectNode(sel.Pos(), recv, field.name)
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

// upcastSelf is this as a *parent, for super helpers.
func (h *geckoInherit) upcastSelf(pos Pos, info, parent *geckoClassInfo) Expr {
	self := NewName(pos, "_geckoThis")
	if call := h.upcastCall(pos, info, parent, self); call != nil {
		return call
	}
	return self
}

/**
 * transformSelector handles a selector that is not a call: a
 * field, or a method value, which binds the receiver once and
 * dispatches virtually when the bound function is called. The
 * bind helper lives with the defining class, exported when the
 * class is, so a method value of an imported class binds the
 * same way as a local one.
 */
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
			if field, defining, ok := h.visibleField(parent, sel.Sel.Value); ok {
				h.checkMemberAccess(sel.Pos(), defining, sel.Sel.Value, field.exported)
				return geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), field.name), field.typ
			}
			if method, ok := h.visibleMethod(parent, sel.Sel.Value); ok {
				h.checkMemberAccess(sel.Pos(), method.defining, sel.Sel.Value, method.exported)
				call := geckoCallNode(sel.Pos(), h.bindSuperTarget(sel.Pos(), parent, method.source, method.exported),
					[]Expr{h.upcastSelf(sel.Pos(), info, parent)})
				return call, geckoTypeString(method.decl.Type)
			}
		}
		return geckoSelectNode(sel.Pos(), h.superReceiver(sel.Pos(), info), sel.Sel.Value), ""
	}
	if _, isPackage := h.packageMember(sel); isPackage {
		return sel, h.exprType(sel)
	}
	recv, recvType := h.transformExpr(sel.X, "")
	sel.X = recv
	info := h.valueClass(recvType)
	if info == nil {
		return sel, h.exprType(sel)
	}
	if field, defining, ok := h.visibleField(info, sel.Sel.Value); ok {
		h.checkMemberAccess(sel.Pos(), defining, sel.Sel.Value, field.exported)
		sel.Sel.Value = field.name
		return sel, field.typ
	}
	if method, ok := h.visibleMethod(info, sel.Sel.Value); ok {
		h.checkMemberAccess(sel.Pos(), method.defining, sel.Sel.Value, method.exported)
		if h.lhsDepth > 0 || !method.defining.open {
			sel.Sel.Value = method.lowered
			return sel, geckoTypeString(method.decl.Type)
		}
		if !strings.HasPrefix(recvType, "*") {
			recv = geckoUnaryNode(recv.Pos(), And, recv)
		}
		if up := h.upcastCall(recv.Pos(), info, method.defining, recv); up != nil {
			recv = up
		}
		call := geckoCallNode(sel.Pos(),
			h.methodBindTarget(sel.Pos(), method.defining, method.source, method.exported), []Expr{recv})
		return call, geckoTypeString(method.decl.Type)
	}
	if child := h.descendantMethod(info, sel.Sel.Value); child != nil && h.lhsDepth == 0 {
		h.p.errorAt(sel.Pos(), "method "+sel.Sel.Value+" is defined on "+
			child.sourceName+", not on "+info.sourceName+
			": it cannot be used through a *"+info.sourceName+" reference")
	}
	return sel, h.exprType(sel)
}

/**
 * transformComposite rewrites literal elements against the
 * element, value or field type the literal declares. A shorthand
 * literal marked with geckoInferredElem joins its class entries
 * to their common base, so [new Dog(), new Cat()] is a []*animal
 * without a written type, including a base in another package.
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
		fields = h.structField[strings.TrimPrefix(typ, "*")]
		if fields == nil {
			if info := h.classBySpelling(strings.TrimPrefix(typ, "*")); info != nil {
				for _, field := range h.visibleFields(info) {
					fields = append(fields, field.info)
				}
			}
		}
	}

	var entryTypes []string
	for i, elem := range lit.ElemList {
		if kv, ok := elem.(*KeyValueExpr); ok {
			want := valueType
			if fields != nil {
				if key, ok := kv.Key.(*Name); ok {
					for _, field := range fields {
						if field.source == key.Value || field.name == key.Value {
							want = field.typ
							kv.Key = NewName(key.Pos(), field.name)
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

// joinEntryTypes joins class pointer entry types to their common
// base pointer type, ignoring null entries.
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
		commonID := h.commonAncestor(h.ptrClass(joined), info)
		common := h.classes[commonID]
		if common == nil {
			return ""
		}
		joined = "*" + common.typeName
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

// visibleFields lists fields visible on info, nearest definition
// first, for composite-literal field types.
func (h *geckoInherit) visibleFields(info *geckoClassInfo) []struct {
	info     geckoFieldInfo
	defining *geckoClassInfo
} {
	type entry = struct {
		info     geckoFieldInfo
		defining *geckoClassInfo
	}
	var out []entry
	seen := make(map[string]bool)
	for _, cur := range h.chain(info) {
		for _, field := range h.structField[cur.id] {
			if field.name == cur.parentEmbed && cur.parent != "" {
				continue
			}
			if seen[field.source] {
				continue
			}
			seen[field.source] = true
			out = append(out, entry{field, cur})
		}
	}
	return out
}

// encodeName makes a source name safe to embed in a generated
// name without colliding speak with Speak.
func encodeName(name string) string {
	if name == "" {
		return ""
	}
	if name[0] >= 'A' && name[0] <= 'Z' {
		return "X" + name
	}
	return geckoTitle(name)
}

func slotName(source string) string { return "_geckoSlot" + encodeName(source) }
func implName(source string) string { return "_geckoImpl" + encodeName(source) }

// bindName is the slot-binding helper of an open class, exported
// when the class is so a subclass in another package can bind.
func bindName(info *geckoClassInfo) string {
	if info.exported {
		return "GeckoBind" + info.sourceName
	}
	return "_geckoBind" + encodeName(info.sourceName)
}

// initName is the composite-literal init helper of a class.
func initName(info *geckoClassInfo) string {
	if info.exported {
		return "GeckoInit" + info.sourceName
	}
	return "_geckoInit" + encodeName(info.sourceName)
}

/**
 * superName is the static parent-implementation helper of a class
 * for one visible method, exported only when both class and
 * method are, so a private method never leaks through it.
 */
func superName(info *geckoClassInfo, source string, exported bool) string {
	if info.exported && exported {
		return "GeckoSuper" + info.sourceName + encodeName(source)
	}
	return "_geckoSuper" + encodeName(info.sourceName) + encodeName(source)
}

func bindSuperName(info *geckoClassInfo, source string, exported bool) string {
	if info.exported && exported {
		return "GeckoBindSuper" + info.sourceName + encodeName(source)
	}
	return "_geckoBindSuper" + encodeName(info.sourceName) + encodeName(source)
}

func methodBindName(info *geckoClassInfo, source string, exported bool) string {
	if info.exported && exported {
		return "GeckoMethod" + info.sourceName + encodeName(source)
	}
	return "_geckoMethod" + encodeName(info.sourceName) + encodeName(source)
}

/**
 * upcastName is the local upcast helper from sub to ancestor. The
 * ancestor qualifier disambiguates two ancestors with one source
 * name in different packages.
 */
func (h *geckoInherit) upcastNameFor(sub, ancestor *geckoClassInfo) string {
	name := "_geckoUpcast" + encodeName(sub.sourceName)
	if ancestor.qualifier != "" {
		name += encodeName(ancestor.qualifier)
	}
	return name + encodeName(ancestor.sourceName)
}

func upcastName(sub, ancestor *geckoClassInfo) string {
	name := "_geckoUpcast" + encodeName(sub.sourceName)
	if ancestor.qualifier != "" {
		name += encodeName(ancestor.qualifier)
	}
	return name + encodeName(ancestor.sourceName)
}

/**
 * exportedUpcastName is deterministic from the two class names
 * and the ancestor package path, so a caller in another package
 * predicts the helper the defining package generated even when
 * two ancestors share a source name.
 */
func (h *geckoInherit) exportedUpcastName(sub, ancestor *geckoClassInfo) string {
	path := ancestor.pkgPath
	if path == "" {
		path = h.ownPath
	}
	var b strings.Builder
	for _, r := range path {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	suffix := b.String()
	if suffix != "" {
		suffix = "_" + suffix + "_"
	}
	return "GeckoUpcast" + sub.sourceName + suffix + ancestor.sourceName
}

// samePackage reports whether two classes are defined in one
// package. A synthetic class of this package has pkgPath "".
func (h *geckoInherit) samePackage(a, b *geckoClassInfo) bool {
	pa, pb := a.pkgPath, b.pkgPath
	if pa == "" {
		pa = h.ownPath
	}
	if pb == "" {
		pb = h.ownPath
	}
	return pa == pb
}

/**
 * embedPath is the embedded-field chain from info down to
 * ancestor, nearest first: self.<path...> reaches the ancestor
 * subobject.
 */
func (h *geckoInherit) embedPath(info, ancestor *geckoClassInfo) []string {
	var path []string
	seen := make(map[string]bool)
	for cur := info; cur != nil && cur != ancestor && !seen[cur.id]; cur = h.classes[cur.parent] {
		seen[cur.id] = true
		path = append(path, cur.parentEmbed)
	}
	return path
}

func (h *geckoInherit) subobject(pos Pos, self Expr, info, ancestor *geckoClassInfo) Expr {
	out := self
	for _, embed := range h.embedPath(info, ancestor) {
		out = geckoSelectNode(pos, out, embed)
	}
	return out
}

/**
 * upcastCall wraps expr, a *sub, as a *ancestor through the
 * helper that owns the conversion: the local helper when sub is
 * declared in this package, the exported helper of sub's package
 * otherwise. Nil when no conversion is needed.
 */
func (h *geckoInherit) upcastCall(pos Pos, sub, ancestor *geckoClassInfo, expr Expr) Expr {
	if sub == nil || ancestor == nil || sub == ancestor {
		return nil
	}
	if sub.qualifier == "" {
		return geckoCallNode(pos, NewName(pos, upcastName(sub, ancestor)), []Expr{expr})
	}
	if !sub.exported {
		return nil
	}
	target := geckoSelectNode(pos, NewName(pos, sub.qualifier), h.exportedUpcastName(sub, ancestor))
	return geckoCallNode(pos, target, []Expr{expr})
}

// initCall binds a composite-literal class value through its init
// helper, local or exported from its package.
func (h *geckoInherit) initCall(pos Pos, info *geckoClassInfo, expr Expr) Expr {
	if !info.hierarchy {
		return nil
	}
	if info.qualifier == "" {
		return geckoCallNode(pos, NewName(pos, initName(info)), []Expr{expr})
	}
	if !info.exported {
		return nil
	}
	target := geckoSelectNode(pos, NewName(pos, info.qualifier), initName(info))
	return geckoCallNode(pos, target, []Expr{expr})
}

// superCallTarget is the super helper of parent for source, in
// this package or exported from parent's package.
func (h *geckoInherit) superCallTarget(pos Pos, parent *geckoClassInfo, source string, exported bool) Expr {
	if parent.qualifier == "" {
		return NewName(pos, superName(parent, source, exported))
	}
	return geckoSelectNode(pos, NewName(pos, parent.qualifier), superName(parent, source, exported))
}

func (h *geckoInherit) bindSuperTarget(pos Pos, parent *geckoClassInfo, source string, exported bool) Expr {
	if parent.qualifier == "" {
		return NewName(pos, bindSuperName(parent, source, exported))
	}
	return geckoSelectNode(pos, NewName(pos, parent.qualifier), bindSuperName(parent, source, exported))
}

func (h *geckoInherit) methodBindTarget(pos Pos, defining *geckoClassInfo, source string, exported bool) Expr {
	if defining.qualifier == "" {
		return NewName(pos, methodBindName(defining, source, exported))
	}
	return geckoSelectNode(pos, NewName(pos, defining.qualifier), methodBindName(defining, source, exported))
}

// nearestOpen is info itself when open, else its nearest open
// ancestor: the class whose bind helper binds info's slots.
func (h *geckoInherit) nearestOpen(info *geckoClassInfo) *geckoClassInfo {
	for _, cur := range h.chain(info) {
		if cur.open {
			return cur
		}
	}
	return nil
}

/**
 * bindCall builds the call that binds info's concrete slots:
 * the nearest open class's bind helper, with a closure per
 * method info overrides and nil for the rest. An override whose
 * signature was already diagnosed incompatible, or that tries to
 * override a private method of another package, passes nil so
 * the generated code adds no second error in lowered names. A
 * covariant override result is upcast by the closure to the
 * visible result the bind helper expects.
 */
func (h *geckoInherit) bindCall(pos Pos, info *geckoClassInfo, self Expr) Expr {
	open := h.nearestOpen(info)
	if open == nil {
		return nil
	}
	virtual := h.virtualMethods(open)
	if len(virtual) == 0 {
		return nil
	}
	args := []Expr{self}
	if open != info {
		if up := h.upcastCall(pos, info, open, self); up != nil {
			args[0] = up
		}
	}
	for _, method := range virtual {
		args = append(args, h.overrideClosure(pos, info, method))
	}
	var target Expr
	if open.qualifier == "" {
		target = NewName(pos, bindName(open))
	} else {
		target = geckoSelectNode(pos, NewName(pos, open.qualifier), bindName(open))
	}
	return geckoCallNode(pos, target, args)
}

/**
 * overrideClosure is the closure info passes for one virtual
 * method of its nearest open class, or nil when info does not
 * validly override it.
 */
func (h *geckoInherit) overrideClosure(pos Pos, info *geckoClassInfo, method geckoVisibleMethod) Expr {
	own := h.ownMethod(info, method.source)
	if own == nil {
		return NewName(pos, "nil")
	}
	// The method info overrides is the visible one on its parent.
	if parent := h.classes[info.parent]; parent != nil {
		if base, ok := h.visibleMethod(parent, method.source); ok {
			if base.defining.qualifier != "" && !base.exported {
				return NewName(pos, "nil")
			}
			if !h.signatureCompatible(base, own) {
				return NewName(pos, "nil")
			}
		}
	}
	// Closure signature: the visible signature on the open class.
	params, argExprs, variadic := generatedParams(pos, method.decl)
	inner := new(FuncType)
	inner.pos = pos
	inner.expr.node.pos = pos
	inner.ParamList = params
	if method.decl.Type != nil {
		for _, field := range method.decl.Type.ResultList {
			inner.ResultList = append(inner.ResultList,
				geckoFieldExpr(pos, "", cloneType(field.Type)))
		}
	}
	/**
	 * Call info's implementation directly: the impl when info is
	 * open, the plain method when it is a leaf. Never the wrapper,
	 * which would recurse through the slot being bound. The
	 * receiver is captured from the constructor's this, so the
	 * closure and the object are one.
	 */
	impl := own.Name.Value
	if info.open {
		impl = implName(method.source)
	}
	call := geckoCallNode(pos,
		geckoSelectNode(pos, NewName(pos, "_geckoThis"), impl), argExprs)
	call.HasDots = variadic
	var result Expr = call
	if len(inner.ResultList) == 1 && own.Type != nil && len(own.Type.ResultList) == 1 {
		want := geckoTypeString(method.decl.Type.ResultList[0].Type)
		got := geckoTypeString(own.Type.ResultList[0].Type)
		if h.canonType(want) != h.canonType(got) {
			if sub := h.ptrClass(got); sub != nil {
				if base := h.ptrClass(want); base != nil {
					if up := h.upcastCall(pos, sub, base, call); up != nil {
						result = up
					}
				}
			}
		}
	}
	var body []Stmt
	if len(inner.ResultList) == 0 {
		body = append(body, exprStmt(pos, result))
	} else {
		body = append(body, geckoReturnNode(pos, result))
	}
	lit := &FuncLit{Type: inner, Body: geckoBlockNode(pos, body),
		expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	return lit
}

func exprStmt(pos Pos, x Expr) Stmt {
	return &ExprStmt{X: x, simpleStmt: simpleStmt{stmt: stmt{node: node{pos: pos}}}}
}

/**
 * bindConstructor makes a constructor bind the concrete slots
 * before any user code runs and rebind after super(...), whose
 * assignment copies the parent subobject from the temporary
 * parent object. A parent constructor that takes no arguments
 * and was not called with super(...) is called implicitly here,
 * including a parent in another package, whose constructor the
 * class parser could not see.
 */
func (h *geckoInherit) bindConstructor(info *geckoClassInfo) {
	ctor := info.ctorDecl
	if ctor == nil || ctor.Body == nil {
		return
	}
	pos := info.pos
	bindStmt := func() Stmt {
		call := h.bindCall(pos, info, NewName(pos, "_geckoThis"))
		if call == nil {
			return nil
		}
		return exprStmt(pos, call)
	}
	hasSuper := false
	for _, stmt := range ctor.Body.List {
		if h.isSuperAssign(info, stmt) {
			hasSuper = true
		}
	}
	var out []Stmt
	for i, stmt := range ctor.Body.List {
		out = append(out, stmt)
		if i == 0 {
			if !hasSuper {
				if parent := h.classes[info.parent]; parent != nil && parent.ctorParams == 0 {
					lhs := geckoSelectNode(pos, NewName(pos, "_geckoThis"), parent.embedName)
					ctorExpr := geckoTypeExpr(pos, geckoParentCtor(parent.qualifier, parent.embedName))
					rhs := geckoUnaryNode(pos, Mul, geckoCallNode(pos, ctorExpr, nil))
					out = append(out, geckoAssignNode(pos, lhs, rhs))
				}
			}
			if bind := bindStmt(); bind != nil {
				out = append(out, bind)
			}
		}
		if h.isSuperAssign(info, stmt) {
			if bind := bindStmt(); bind != nil {
				out = append(out, bind)
			}
		}
	}
	ctor.Body.List = out
}

/**
 * generatedDecls emits the helpers this file owns and renames
 * open-class methods to their implementations behind wrappers.
 * Ownership by declaring file, emitted unconditionally for every
 * open or hierarchy class declared here, is what makes each
 * helper exist exactly once in the package however the hierarchy
 * is split across files, and exported helpers exist for every
 * exported class whether or not this package subclasses it.
 */
func (h *geckoInherit) generatedDecls() []Decl {
	var decls []Decl
	for _, info := range h.order {
		if info.synthetic {
			continue
		}
		if info.open {
			h.addSlots(info)
			for _, method := range info.methods {
				if method.Name == nil {
					continue
				}
				decls = append(decls, h.wrapperDecl(info, method))
				decls = append(decls, h.methodBindDecl(info, method))
				method.Name.Value = implName(methodSource(info, method))
			}
			if len(h.virtualMethods(info)) > 0 {
				decls = append(decls, h.bindDecl(info))
			}
			for _, method := range h.virtualMethods(info) {
				if h.superHelperWanted(info, method) {
					decls = append(decls, h.superDecl(info, method))
					decls = append(decls, h.bindSuperDecl(info, method))
				}
			}
		}
		if info.hierarchy {
			for _, ancestor := range h.chain(info)[1:] {
				if ancestor.qualifier != "" && !ancestor.exported {
					/**
					 * An unexported ancestor of another package
					 * cannot be named here; conversions to it are
					 * that package's own helpers' business.
					 */
					continue
				}
				decls = append(decls, h.upcastDecl(info, ancestor, false))
				if info.exported {
					decls = append(decls, h.upcastDecl(info, ancestor, true))
				}
			}
			decls = append(decls, h.initDecl(info))
		}
	}
	return decls
}

/**
 * superHelperWanted reports whether info's super helper for a
 * method can be generated here: the implementation is in this
 * package segment, or the method is exported so the defining
 * package's exported super helper can be delegated to.
 */
func (h *geckoInherit) superHelperWanted(info *geckoClassInfo, method geckoVisibleMethod) bool {
	if h.samePackage(info, method.defining) {
		return true
	}
	return method.exported
}

/**
 * addSlots adds one dispatch slot field per method an open class
 * defines. The slot is always private: only the defining
 * package's bind helper assigns it, whoever the subclass is.
 */
func (h *geckoInherit) addSlots(info *geckoClassInfo) {
	if info.structDecl == nil {
		return
	}
	st, ok := info.structDecl.Type.(*StructType)
	if !ok {
		return
	}
	for _, method := range info.methods {
		source := methodSource(info, method)
		ft := cloneFuncType(method.Type)
		// Slot signature is the defining signature.
		st.FieldList = append(st.FieldList,
			geckoFieldExpr(info.pos, slotName(source), ft))
	}
}

/**
 * wrapperDecl is the method under its written name: it calls the
 * slot when bound and the implementation otherwise, so a nil
 * receiver or zero value still runs the implementation.
 */
func (h *geckoInherit) wrapperDecl(info *geckoClassInfo, method *FuncDecl) Decl {
	pos := info.pos
	source := methodSource(info, method)
	params, args, variadic := generatedParams(pos, method)
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = params
	if method.Type != nil {
		for _, field := range method.Type.ResultList {
			ft.ResultList = append(ft.ResultList,
				geckoFieldExpr(pos, "", cloneType(field.Type)))
		}
	}
	recv := geckoFieldNode(pos, "_geckoThis", "*"+info.typeName)
	callWith := func(fun Expr) Expr {
		call := geckoCallNode(pos, fun, args)
		call.HasDots = variadic
		return call
	}
	slotCall := callWith(geckoSelectNode(pos, NewName(pos, "_geckoThis"), slotName(source)))
	implCall := callWith(geckoSelectNode(pos, NewName(pos, "_geckoThis"), implName(source)))
	var body []Stmt
	cond := geckoBinaryNode(pos, AndAnd,
		geckoBinaryNode(pos, Neq, NewName(pos, "_geckoThis"), NewName(pos, "nil")),
		geckoBinaryNode(pos, Neq,
			geckoSelectNode(pos, NewName(pos, "_geckoThis"), slotName(source)),
			NewName(pos, "nil")))
	if len(ft.ResultList) == 0 {
		body = append(body, geckoIfThen(pos, cond, geckoBlockNode(pos, []Stmt{
			exprStmt(pos, slotCall), geckoReturnNode(pos, nil),
		})))
		body = append(body, exprStmt(pos, implCall))
	} else {
		body = append(body, geckoIfThen(pos, cond, geckoBlockNode(pos, []Stmt{
			geckoReturnNode(pos, slotCall),
		})))
		body = append(body, geckoReturnNode(pos, implCall))
	}
	return geckoFuncDeclNode(pos, method.Name.Value, ft, geckoBlockNode(pos, body), recv)
}

// methodBindDecl binds a receiver once for a method value; the
// bound function calls the wrapper, so it dispatches virtually.
func (h *geckoInherit) methodBindDecl(info *geckoClassInfo, method *FuncDecl) Decl {
	pos := info.pos
	source := methodSource(info, method)
	return h.bindFuncDecl(pos, methodBindName(info, source, method.Name != nil && geckoTitle(method.Name.Value) == method.Name.Value), info,
		func(args []Expr, variadic bool) Expr {
			call := geckoCallNode(pos,
				geckoSelectNode(pos, NewName(pos, "_geckoSelf"), method.Name.Value), args)
			call.HasDots = variadic
			return call
		}, method)
}

// bindSuperDecl binds a receiver for a super method value; the
// bound function runs the parent implementation statically.
func (h *geckoInherit) bindSuperDecl(info *geckoClassInfo, method geckoVisibleMethod) Decl {
	pos := info.pos
	return h.bindFuncDecl(pos, bindSuperName(info, method.source, method.exported), info,
		func(args []Expr, variadic bool) Expr {
			call := geckoCallNode(pos, NewName(pos, superName(info, method.source, method.exported)),
				append([]Expr{NewName(pos, "_geckoSelf")}, args...))
			call.HasDots = variadic
			return call
		}, method.decl)
}

/**
 * bindFuncDecl generates func(self *Class) func(args...) results
 * whose returned closure captures the receiver, matching
 * method-value binding.
 */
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
		innerBody = append(innerBody, exprStmt(pos, call))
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

/**
 * superDecl is the static implementation helper for one visible
 * method of info: the most-derived implementation visible on
 * info, run without slot dispatch. When that implementation is
 * in another package, it delegates to that package's super
 * helper through the package-boundary ancestor.
 */
func (h *geckoInherit) superDecl(info *geckoClassInfo, method geckoVisibleMethod) Decl {
	pos := info.pos
	params, args, variadic := generatedParams(pos, method.decl)
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = append([]*Field{geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName)}, params...)
	if method.decl.Type != nil {
		for _, field := range method.decl.Type.ResultList {
			ft.ResultList = append(ft.ResultList,
				geckoFieldExpr(pos, "", cloneType(field.Type)))
		}
	}
	var call Expr
	if h.samePackage(info, method.defining) {
		c := geckoCallNode(pos,
			geckoSelectNode(pos, NewName(pos, "_geckoSelf"), implName(method.source)), args)
		c.HasDots = variadic
		call = c
	} else {
		/**
		 * Highest ancestor in info's package segment; its parent
		 * is the package-boundary class whose super helper runs
		 * the implementation.
		 */
		seg := info
		for {
			parent := h.classes[seg.parent]
			if parent == nil || !h.samePackage(info, parent) {
				break
			}
			seg = parent
		}
		boundary := h.classes[seg.parent]
		var self Expr = NewName(pos, "_geckoSelf")
		if boundary != nil {
			if up := h.upcastCall(pos, info, boundary, self); up != nil {
				self = up
			}
			c := geckoCallNode(pos, h.superCallTarget(pos, boundary, method.source, method.exported),
				append([]Expr{self}, args...))
			c.HasDots = variadic
			call = c
		} else {
			c := geckoCallNode(pos,
				geckoSelectNode(pos, self, method.lowered), args)
			c.HasDots = variadic
			call = c
		}
	}
	// A covariant visible result is already the helper's result;
	// the implementation returns it directly.
	var body []Stmt
	if len(ft.ResultList) == 0 {
		body = append(body, exprStmt(pos, call))
	} else {
		body = append(body, geckoReturnNode(pos, call))
	}
	return geckoFuncDeclNode(pos, superName(info, method.source, method.exported), ft, geckoBlockNode(pos, body), nil)
}

/**
 * bindDecl is the slot-binding helper of an open class. It takes
 * a closure per virtual method visible on the class, in visible
 * order, and nil for "the implementation visible here". Slots
 * this class defines are assigned directly, with a nil replaced
 * by its own implementation. The rest delegate to the parent
 * class's bind helper — in this package or exported from the
 * parent's — with a covariant result adapted to the parent
 * signature and nil preserved exactly when the visible
 * implementation is an ancestor's, so the ancestor substitutes
 * its own. Recursion up the chain is what binds every slot,
 * however many packages the chain spans.
 */
func (h *geckoInherit) bindDecl(info *geckoClassInfo) Decl {
	pos := info.pos
	virtual := h.virtualMethods(info)
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = append(ft.ParamList, geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName))
	for i, method := range virtual {
		closureType := cloneFuncType(method.decl.Type)
		// Parameter names of the visible signature are not part
		// of the closure type the caller passes.
		for _, field := range closureType.ParamList {
			field.Name = nil
		}
		for _, field := range closureType.ResultList {
			field.Name = nil
		}
		ft.ParamList = append(ft.ParamList,
			geckoFieldExpr(pos, "_geckoM"+strconv.Itoa(i), closureType))
	}
	var body []Stmt
	// Delegation to the parent package, when the chain crosses.
	parent := h.classes[info.parent]
	delegate := parent != nil && len(h.virtualMethods(parent)) > 0
	for i, method := range virtual {
		param := "_geckoM" + strconv.Itoa(i)
		if method.defining == info {
			slot := geckoSelectNode(pos,
				h.subobject(pos, NewName(pos, "_geckoSelf"), info, method.defining),
				slotName(method.source))
			adapted := h.adaptClosure(pos, method, NewName(pos, param),
				h.slotSignature(method))
			impl := h.implClosure(pos, info, method, h.slotSignature(method))
			if adapted == nil {
				// No adaptation: assign param or impl directly.
				cond := geckoBinaryNode(pos, Neq, NewName(pos, param), NewName(pos, "nil"))
				body = append(body, geckoIfThen(pos, cond, geckoBlockNode(pos, []Stmt{
					geckoAssignNode(pos, slot, NewName(pos, param)),
				})))
				// else branch via a second if on nil.
				condNil := geckoBinaryNode(pos, Eql, NewName(pos, param), NewName(pos, "nil"))
				slot2 := geckoSelectNode(pos,
					h.subobject(pos, NewName(pos, "_geckoSelf"), info, method.defining),
					slotName(method.source))
				body = append(body, geckoIfThen(pos, condNil, geckoBlockNode(pos, []Stmt{
					geckoAssignNode(pos, slot2, impl),
				})))
			} else {
				cond := geckoBinaryNode(pos, Neq, NewName(pos, param), NewName(pos, "nil"))
				body = append(body, geckoIfThen(pos, cond, geckoBlockNode(pos, []Stmt{
					geckoAssignNode(pos, slot, adapted),
				})))
				condNil := geckoBinaryNode(pos, Eql, NewName(pos, param), NewName(pos, "nil"))
				slot2 := geckoSelectNode(pos,
					h.subobject(pos, NewName(pos, "_geckoSelf"), info, method.defining),
					slotName(method.source))
				body = append(body, geckoIfThen(pos, condNil, geckoBlockNode(pos, []Stmt{
					geckoAssignNode(pos, slot2, impl),
				})))
			}
		}
	}
	if delegate {
		args := []Expr{NewName(pos, "_geckoSelf")}
		if up := h.upcastCall(pos, info, parent, NewName(pos, "_geckoSelf")); up != nil {
			args[0] = up
		}
		for _, parentMethod := range h.virtualMethods(parent) {
			args = append(args, h.delegatedClosure(pos, info, virtual, parentMethod, &body))
		}
		var target Expr
		if parent.qualifier == "" {
			target = NewName(pos, bindName(parent))
		} else {
			target = geckoSelectNode(pos, NewName(pos, parent.qualifier), bindName(parent))
		}
		body = append(body, exprStmt(pos, geckoCallNode(pos, target, args)))
	}
	return geckoFuncDeclNode(pos, bindName(info), ft, geckoBlockNode(pos, body), nil)
}

// slotSignature is the defining signature of a virtual method:
// the type of its slot.
func (h *geckoInherit) slotSignature(method geckoVisibleMethod) *FuncDecl {
	// The defining class's own declaration of the method.
	if own := h.ownMethod(method.defining, method.source); own != nil {
		return own
	}
	return method.decl
}

/**
 * adaptClosure wraps a closure of method's visible signature
 * into the target signature when a covariant result differs,
 * returning nil when no adaptation is needed. The wrapper calls
 * the closure and upcasts its result.
 */
func (h *geckoInherit) adaptClosure(pos Pos, method geckoVisibleMethod, closure Expr, target *FuncDecl) Expr {
	if target == nil || target.Type == nil || method.decl.Type == nil {
		return nil
	}
	if len(target.Type.ResultList) != 1 || len(method.decl.Type.ResultList) != 1 {
		return nil
	}
	want := geckoTypeString(target.Type.ResultList[0].Type)
	got := geckoTypeString(method.decl.Type.ResultList[0].Type)
	if h.canonType(want) == h.canonType(got) {
		return nil
	}
	sub := h.ptrClass(got)
	base := h.ptrClass(want)
	if sub == nil || base == nil {
		return nil
	}
	params, args, variadic := generatedParams(pos, target)
	inner := new(FuncType)
	inner.pos = pos
	inner.expr.node.pos = pos
	inner.ParamList = params
	for _, field := range target.Type.ResultList {
		inner.ResultList = append(inner.ResultList,
			geckoFieldExpr(pos, "", cloneType(field.Type)))
	}
	call := geckoCallNode(pos, closure, args)
	call.HasDots = variadic
	var result Expr = call
	if up := h.upcastCall(pos, sub, base, call); up != nil {
		result = up
	}
	lit := &FuncLit{Type: inner, Body: geckoBlockNode(pos, []Stmt{
		geckoReturnNode(pos, result),
	}), expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	return lit
}

// implClosure is a closure of the target signature calling the
// implementation visible on info directly.
func (h *geckoInherit) implClosure(pos Pos, info *geckoClassInfo, method geckoVisibleMethod, target *FuncDecl) Expr {
	params, args, variadic := generatedParams(pos, target)
	inner := new(FuncType)
	inner.pos = pos
	inner.expr.node.pos = pos
	inner.ParamList = params
	if target.Type != nil {
		for _, field := range target.Type.ResultList {
			inner.ResultList = append(inner.ResultList,
				geckoFieldExpr(pos, "", cloneType(field.Type)))
		}
	}
	call := geckoCallNode(pos,
		geckoSelectNode(pos, NewName(pos, "_geckoSelf"), implName(method.source)), args)
	call.HasDots = variadic
	var result Expr = call
	if len(inner.ResultList) == 1 && method.decl.Type != nil && len(method.decl.Type.ResultList) == 1 {
		want := geckoTypeString(target.Type.ResultList[0].Type)
		got := geckoTypeString(method.decl.Type.ResultList[0].Type)
		if h.canonType(want) != h.canonType(got) {
			if sub := h.ptrClass(got); sub != nil {
				if base := h.ptrClass(want); base != nil {
					if up := h.upcastCall(pos, sub, base, call); up != nil {
						result = up
					}
				}
			}
		}
	}
	var body []Stmt
	if len(inner.ResultList) == 0 {
		body = append(body, exprStmt(pos, result))
	} else {
		body = append(body, geckoReturnNode(pos, result))
	}
	lit := &FuncLit{Type: inner, Body: geckoBlockNode(pos, body),
		expr: expr{node: node{pos: pos}}}
	lit.pos = pos
	return lit
}

/**
 * delegatedClosure is the argument info's bind passes to the
 * parent package's bind for one parent-visible method: the
 * caller's closure adapted to the parent signature, the visible
 * implementation when the caller passed nil and the visible
 * implementation is in info's segment, or nil when the visible
 * implementation is the parent's own.
 */
func (h *geckoInherit) delegatedClosure(pos Pos, info *geckoClassInfo, virtual []geckoVisibleMethod, parentMethod geckoVisibleMethod, body *[]Stmt) Expr {
	index := -1
	var method geckoVisibleMethod
	for i, candidate := range virtual {
		if candidate.source == parentMethod.source {
			index = i
			method = candidate
			break
		}
	}
	if index < 0 {
		return NewName(pos, "nil")
	}
	param := "_geckoM" + strconv.Itoa(index)
	visibleInSegment := method.defining == info
	adapted := h.adaptClosure(pos, method, NewName(pos, param), parentMethod.decl)
	if adapted == nil && !visibleInSegment {
		return NewName(pos, param)
	}
	// Need a conditional value: declare a variable of the parent
	// closure type and fill it before the delegation call.
	varName := "_geckoF" + strconv.Itoa(index)
	closureType := cloneFuncType(parentMethod.decl.Type)
	for _, field := range closureType.ParamList {
		field.Name = nil
	}
	for _, field := range closureType.ResultList {
		field.Name = nil
	}
	decl := &VarDecl{
		NameList: []*Name{NewName(pos, varName)},
		Type:     closureType,
	}
	decl.pos = pos
	decl.decl.node.pos = pos
	declStmt := &DeclStmt{DeclList: []Decl{decl}}
	declStmt.pos = pos
	*body = append(*body, declStmt)
	nonNil := adapted
	if nonNil == nil {
		nonNil = NewName(pos, param)
	}
	cond := geckoBinaryNode(pos, Neq, NewName(pos, param), NewName(pos, "nil"))
	*body = append(*body, geckoIfThen(pos, cond, geckoBlockNode(pos, []Stmt{
		geckoAssignNode(pos, NewName(pos, varName), nonNil),
	})))
	if visibleInSegment {
		impl := h.implClosure(pos, info, method, parentMethod.decl)
		condNil := geckoBinaryNode(pos, Eql, NewName(pos, param), NewName(pos, "nil"))
		*body = append(*body, geckoIfThen(pos, condNil, geckoBlockNode(pos, []Stmt{
			geckoAssignNode(pos, NewName(pos, varName), impl),
		})))
	}
	return NewName(pos, varName)
}

/**
 * boundaryAncestor is the first ancestor of info, strictly
 * below ancestor, that lives in another package: the class
 * whose exported upcast helper crosses the rest of the chain.
 */
func (h *geckoInherit) boundaryAncestor(info, ancestor *geckoClassInfo) *geckoClassInfo {
	seen := make(map[string]bool)
	for cur := h.classes[info.parent]; cur != nil && cur != ancestor && !seen[cur.id]; cur = h.classes[cur.parent] {
		seen[cur.id] = true
		if cur.qualifier != "" {
			return cur
		}
	}
	return nil
}

// upcastDecl returns the address of the ancestor subobject,
// nil-safely. The object is shared, never copied.
func (h *geckoInherit) upcastDecl(info, ancestor *geckoClassInfo, exported bool) Decl {
	pos := info.pos
	name := upcastName(info, ancestor)
	if exported {
		name = h.exportedUpcastName(info, ancestor)
	}
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = []*Field{geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName)}
	ft.ResultList = []*Field{geckoFieldNode(pos, "", "*"+ancestor.typeName)}
	cond := geckoBinaryNode(pos, Eql, NewName(pos, "_geckoSelf"), NewName(pos, "nil"))
	/**
	 * The embed chain may cross an unexported embedded class of
	 * another package, which this package cannot name. Compose
	 * through the exported upcast helper of the first ancestor
	 * in another package instead of reaching through its layout.
	 */
	var result Expr
	if boundary := h.boundaryAncestor(info, ancestor); boundary != nil {
		step := geckoUnaryNode(pos, And,
			h.subobject(pos, NewName(pos, "_geckoSelf"), info, boundary))
		target := geckoSelectNode(pos, NewName(pos, boundary.qualifier),
			h.exportedUpcastName(boundary, ancestor))
		result = geckoCallNode(pos, target, []Expr{step})
	} else {
		result = geckoUnaryNode(pos, And,
			h.subobject(pos, NewName(pos, "_geckoSelf"), info, ancestor))
	}
	body := []Stmt{
		geckoIfThen(pos, cond, geckoBlockNode(pos, []Stmt{
			geckoReturnNode(pos, NewName(pos, "nil")),
		})),
		geckoReturnNode(pos, result),
	}
	return geckoFuncDeclNode(pos, name, ft, geckoBlockNode(pos, body), nil)
}

// initDecl binds the concrete slots of a composite-literal class
// value, which never ran a constructor, and returns it.
func (h *geckoInherit) initDecl(info *geckoClassInfo) Decl {
	pos := info.pos
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	ft.ParamList = []*Field{geckoFieldNode(pos, "_geckoSelf", "*"+info.typeName)}
	ft.ResultList = []*Field{geckoFieldNode(pos, "", "*"+info.typeName)}
	var body []Stmt
	if call := h.bindCall(pos, info, NewName(pos, "_geckoSelf")); call != nil {
		// The bind call captures _geckoThis in override closures;
		// alias it so the same closure builder serves both.
		body = append(body, geckoDefineNode(pos, "_geckoThis", NewName(pos, "_geckoSelf")))
		body = append(body, geckoAssignNode(pos, NewName(pos, "_"), NewName(pos, "_geckoThis")))
		body = append(body, exprStmt(pos, call))
	}
	body = append(body, geckoReturnNode(pos, NewName(pos, "_geckoSelf")))
	return geckoFuncDeclNode(pos, initName(info), ft, geckoBlockNode(pos, body), nil)
}
