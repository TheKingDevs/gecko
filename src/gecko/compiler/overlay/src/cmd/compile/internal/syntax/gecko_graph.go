// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syntax

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
)

/**
 * The package graph is the driver's view of one package, handed to the
 * compiler through GECKO_PACKAGE_GRAPH scoped by staged directory,
 * like the package globals/vars sets. The compiler parses one file at
 * a time; the graph is what lets it see the rest of the package:
 * classes and their parents, fields, methods, constructors, function
 * and global contracts, shapes and aliases, all in the spelling the
 * user wrote. Inheritance dispatch, upcasts and template format
 * checks read it, so a hierarchy or contract split across files of a
 * package behaves exactly as the same declarations in one file.
 *
 * The environment is a side channel and the graph is only as fresh
 * as the driver that produced it, but the driver is the one component
 * that knows the whole package, and the alternative, re-reading
 * sibling sources in the compiler, would duplicate the frontend's
 * extraction in a second place. Without a graph (the direct compiler
 * gate, a standard-library file) every pass keeps its same-file
 * behavior.
 */

type geckoGraphField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Embedded bool   `json:"embedded"`
	Exported bool   `json:"exported"`
}

type geckoGraphMethod struct {
	Name     string   `json:"name"`
	Receiver string   `json:"receiver"`
	Params   []string `json:"params"`
	/**
	 * Results is nil when the result type is neither written nor
	 * plainly inferable, and empty for a written void: the two must
	 * not be confused when an override is checked against it.
	 */
	Results  []string `json:"results"`
	Exported bool     `json:"exported"`
}

type geckoGraphClass struct {
	Name     string             `json:"name"`
	Parent   string             `json:"parent"`
	File     string             `json:"file"`
	Exported bool               `json:"exported"`
	Fields   []geckoGraphField  `json:"fields"`
	Methods  []geckoGraphMethod `json:"methods"`
	Ctor     []string           `json:"ctor"`
}

type geckoGraphGlobal struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Const    bool     `json:"const"`
	Exported bool     `json:"exported"`
	Params   []string `json:"params"`
	Results  []string `json:"results"`
}

type geckoGraphShape struct {
	Name     string            `json:"name"`
	Exported bool              `json:"exported"`
	Fields   []geckoGraphField `json:"fields"`
}

type geckoGraphEnum struct {
	Name     string   `json:"name"`
	Exported bool     `json:"exported"`
	Variants []string `json:"variants"`
}

type geckoGraphAlias struct {
	Name     string `json:"name"`
	Target   string `json:"target"`
	Exported bool   `json:"exported"`
}

type geckoGraphImport struct {
	Name    string            `json:"name"`
	Names   []string          `json:"names"`
	Aliases map[string]string `json:"aliases"`
	Path    string            `json:"path"`
}

type geckoPackageGraph struct {
	Version int                `json:"v"`
	Path    string             `json:"path"`
	Imports []geckoGraphImport `json:"imports"`
	Classes []geckoGraphClass  `json:"classes"`
	Funcs   []geckoGraphMethod `json:"funcs"`
	Globals []geckoGraphGlobal `json:"globals"`
	Shapes  []geckoGraphShape  `json:"shapes"`
	Aliases []geckoGraphAlias  `json:"aliases"`
	Enums   []geckoGraphEnum   `json:"enums"`
	Methods []geckoGraphMethod `json:"methods"`
	Exports []string           `json:"exports"`

	byClass map[string]*geckoGraphClass
	byEnum  map[string]*geckoGraphEnum
}

var (
	geckoMetadataOnce   sync.Once
	geckoMetadataValues map[string]string
)

/**
 * geckoBuildMetadata returns one value of the driver's build
 * metadata: the JSON file named by GECKO_BUILD_METADATA in the
 * staged tree, read once per process. The metadata used to travel
 * in environment variables, but a single environment string is
 * capped (128 KiB on Linux) and a project with enough packages
 * crossed it, failing the driver fork with "argument list too
 * long". The legacy environment variable stays as a fallback for
 * direct compiler invocations that set it by hand.
 */
func geckoBuildMetadata(key, legacyEnv string) string {
	geckoMetadataOnce.Do(func() {
		path := os.Getenv("GECKO_BUILD_METADATA")
		if path == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		var values map[string]string
		if json.Unmarshal(data, &values) == nil {
			geckoMetadataValues = values
		}
	})
	if value, ok := geckoMetadataValues[key]; ok {
		return value
	}
	return os.Getenv(legacyEnv)
}

/**
 * geckoLoadPackageGraphs reads every package graph the driver
 * supplied, keyed by canonical import path, and picks the graph of
 * the package directory of filename as the file's own. A hierarchy
 * that crosses packages is followed through these graphs: the
 * subclass file reads the base package's contract, and the base
 * package never needs to know the subclass exists, because virtual
 * dispatch is a slot the subclass constructor binds, not a switch
 * over subclasses the base would have to enumerate.
 */
func geckoLoadPackageGraphs(filename string) (*geckoPackageGraph, map[string]*geckoPackageGraph) {
	raw := geckoBuildMetadata("packageGraph", "GECKO_PACKAGE_GRAPH")
	if raw == "" || geckoInGoroot(filename) {
		return nil, nil
	}
	var byDir map[string]string
	if err := json.Unmarshal([]byte(raw), &byDir); err != nil {
		return nil, nil
	}
	byPath := make(map[string]*geckoPackageGraph)
	parsed := make(map[string]*geckoPackageGraph)
	for key, text := range byDir {
		var graph geckoPackageGraph
		if err := json.Unmarshal([]byte(text), &graph); err != nil || graph.Version != 1 {
			continue
		}
		graph.byClass = make(map[string]*geckoGraphClass)
		for i := range graph.Classes {
			graph.byClass[graph.Classes[i].Name] = &graph.Classes[i]
		}
		graph.byEnum = make(map[string]*geckoGraphEnum)
		for i := range graph.Enums {
			graph.byEnum[graph.Enums[i].Name] = &graph.Enums[i]
		}
		parsed[strings.TrimPrefix(key, "./")] = &graph
		if graph.Path != "" {
			byPath[graph.Path] = &graph
		}
	}
	dir := geckoStagedDir(filename)
	best := ""
	for key := range parsed {
		if key == "." {
			if dir == "." && len(key) > len(best) {
				best = key
			}
			continue
		}
		if dir == key || strings.HasSuffix(dir, "/"+key) {
			if len(key) > len(best) {
				best = key
			}
		}
	}
	if best == "" {
		return nil, byPath
	}
	return parsed[best], byPath
}

/**
 * geckoStagedDir is the package directory of a staged file relative
 * to the staged work module: "." for the root package, "lib" for a
 * subpackage, ".deps/<key>/sub" for a dependency package. The driver
 * names the work module in GECKO_IMPORT_BASE; without it the
 * directory as written is the best available spelling.
 */
func geckoStagedDir(filename string) string {
	slash := strings.ReplaceAll(filename, "\\", "/")
	dir := "."
	if at := strings.LastIndex(slash, "/"); at >= 0 {
		dir = slash[:at]
	}
	if base := os.Getenv("GECKO_IMPORT_BASE"); base != "" {
		base = strings.TrimSuffix(strings.ReplaceAll(base, "\\", "/"), "/")
		if dir == base {
			return "."
		}
		if strings.HasPrefix(dir, base+"/") {
			return strings.TrimPrefix(dir, base+"/")
		}
	}
	dir = strings.TrimPrefix(dir, "./")
	if dir == "" {
		dir = "."
	}
	return dir
}

// classTypeName is the lowered struct name of a graph class: the
// source spelling when exported, the private spelling otherwise.
func (g *geckoPackageGraph) classTypeName(class *geckoGraphClass) string {
	if class.Exported {
		return class.Name
	}
	return geckoLowerFirst(class.Name)
}

/**
 * memberName is the lowered spelling of a class member: an exported
 * member title-cases, exactly as the exported-fields rewrite does in
 * the declaring file, so every file spells the member the same way.
 */
func (p *parser) geckoMemberSpelling(name string, exported bool) string {
	if exported || p.geckoExportedFields[name] {
		return geckoTitle(name)
	}
	return name
}

/**
 * geckoQualifierForPath is the local package binding this file uses
 * for an import path, preferring a binding the user wrote over a
 * generated named-import alias. It is "" when this file does not
 * import the package, so generated code cannot name its types here.
 */
func (p *parser) geckoQualifierForPath(path string) string {
	best := ""
	for binding, candidate := range p.geckoImportPaths {
		if candidate != path {
			continue
		}
		if best == "" || (strings.HasPrefix(best, "_geckoImport") &&
			!strings.HasPrefix(binding, "_geckoImport")) ||
			(strings.HasPrefix(best, "_geckoImport") ==
				strings.HasPrefix(binding, "_geckoImport") && binding < best) {
			best = binding
		}
	}
	return best
}

// importPathForBinding resolves a package binding as written in this
// graph's package to its canonical import path.
func (g *geckoPackageGraph) importPathForBinding(binding string) string {
	if g == nil {
		return ""
	}
	for _, imp := range g.Imports {
		if imp.Name == binding {
			return imp.Path
		}
	}
	return ""
}

/**
 * originalForName is the exported name a named import of this
 * graph's package binds: itself, or the original of a renamed
 * import (import { Animal as Bicho } binds Bicho to Animal).
 */
func (g *geckoPackageGraph) originalForName(name string) string {
	if g == nil {
		return name
	}
	for _, imp := range g.Imports {
		if original, ok := imp.Aliases[name]; ok && original != "" {
			return original
		}
	}
	return name
}

// importPathForName resolves a named import of this graph's package.
func (g *geckoPackageGraph) importPathForName(name string) string {
	if g == nil {
		return ""
	}
	for _, imp := range g.Imports {
		for _, named := range imp.Names {
			if named == name {
				return imp.Path
			}
		}
	}
	return ""
}

/**
 * geckoClassIdentity is the canonical identity of a class named in a
 * graph: the lowered type name for a class of this file's package,
 * import path + "#" + class name for a class of another package.
 * Parent spellings in a graph (Animal, lib.Animal, a named import)
 * all resolve through the graph's own imports, never through the
 * importing file's bindings.
 */
func (p *parser) geckoGraphClassIdentity(graph *geckoPackageGraph, written string) string {
	written = strings.TrimSpace(written)
	if written == "" || graph == nil {
		return ""
	}
	if at := strings.LastIndex(written, "."); at > 0 {
		path := graph.importPathForBinding(written[:at])
		if path == "" {
			return ""
		}
		if p.geckoGraph != nil && path == p.geckoGraph.Path {
			if class := p.geckoGraph.byClass[written[at+1:]]; class != nil {
				return p.geckoGraph.classTypeName(class)
			}
			return geckoLowerFirst(written[at+1:])
		}
		return path + "#" + written[at+1:]
	}
	if path := graph.importPathForName(written); path != "" {
		original := graph.originalForName(written)
		if p.geckoGraph != nil && path == p.geckoGraph.Path {
			if class := p.geckoGraph.byClass[original]; class != nil {
				return p.geckoGraph.classTypeName(class)
			}
			return geckoLowerFirst(original)
		}
		return path + "#" + original
	}
	if graph == p.geckoGraph {
		if class := graph.byClass[written]; class != nil {
			return graph.classTypeName(class)
		}
		return geckoLowerFirst(written)
	}
	return graph.Path + "#" + written
}

// geckoClassSpelling renders a class identity as a type spelling
// usable in this file, or "" when its package is not imported here.
func (p *parser) geckoClassSpelling(identity string) string {
	if at := strings.LastIndex(identity, "#"); at > 0 {
		qualifier := p.geckoQualifierForPath(identity[:at])
		if qualifier == "" {
			return ""
		}
		return qualifier + "." + identity[at+1:]
	}
	return identity
}

/**
 * geckoGraphType normalizes a type as written in a package graph to
 * a spelling usable in this file: class names to their struct or
 * qualified names, number to float64, and an optional
 * T? to *T (a nilable type stays itself). A type this file cannot
 * name (an unexported type of another package, a package this file
 * does not import) becomes any, which callers treat as unknown
 * rather than as a wrong type.
 */
func (p *parser) geckoGraphType(text string) string {
	return p.geckoGraphTypeIn(p.geckoGraph, text)
}

func (p *parser) geckoGraphTypeIn(graph *geckoPackageGraph, text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "any"
	}
	if strings.HasSuffix(text, "?") {
		inner := p.geckoGraphTypeIn(graph, strings.TrimSpace(text[:len(text)-1]))
		switch {
		case inner == "any" || inner == "error" || inner == "null":
			return inner
		case strings.HasPrefix(inner, "*"), strings.HasPrefix(inner, "[]"),
			strings.HasPrefix(inner, "map["), strings.HasPrefix(inner, "chan"),
			strings.HasPrefix(inner, "func("), strings.HasPrefix(inner, "<-chan"):
			return inner
		default:
			return "*" + inner
		}
	}
	for _, prefix := range []string{"...", "*"} {
		if strings.HasPrefix(text, prefix) {
			return prefix + p.geckoGraphTypeIn(graph, text[len(prefix):])
		}
	}
	if strings.HasPrefix(text, "[]") {
		return "[]" + p.geckoGraphTypeIn(graph, text[2:])
	}
	if strings.HasPrefix(text, "[") {
		if end := geckoMatchClose(text, '[', ']'); end > 0 {
			return text[:end+1] + p.geckoGraphTypeIn(graph, text[end+1:])
		}
		return "any"
	}
	if strings.HasPrefix(text, "map[") {
		if end := geckoMatchClose(text[3:], '[', ']'); end >= 0 {
			return "map[" + p.geckoGraphTypeIn(graph, text[4:3+end]) + "]" +
				p.geckoGraphTypeIn(graph, text[3+end+1:])
		}
		return "any"
	}
	for _, prefix := range []string{"chan<- ", "<-chan ", "chan "} {
		if strings.HasPrefix(text, prefix) {
			return prefix + p.geckoGraphTypeIn(graph, text[len(prefix):])
		}
	}
	if strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")") {
		return p.geckoGraphTypeIn(graph, text[1:len(text)-1])
	}
	if strings.HasPrefix(text, "func") {
		return p.geckoGraphFuncTypeIn(graph, text)
	}
	// A generic instantiation Name[args] or pkg.Name[args].
	if at := strings.Index(text, "["); at > 0 && strings.HasSuffix(text, "]") {
		args := geckoSplitTypeList(text[at+1 : len(text)-1])
		for i, arg := range args {
			args[i] = p.geckoGraphTypeIn(graph, arg)
		}
		return p.geckoGraphTypeIn(graph, text[:at]) + "[" + strings.Join(args, ", ") + "]"
	}
	if at := strings.LastIndex(text, "."); at > 0 {
		/**
		 * pkg.Name as written in the graph's package: resolve the
		 * binding through that package's imports, then spell it
		 * with this file's binding for the same package.
		 */
		if graph != nil {
			if path := graph.importPathForBinding(text[:at]); path != "" {
				if p.geckoGraph != nil && path == p.geckoGraph.Path {
					return text[at+1:]
				}
				if qualifier := p.geckoQualifierForPath(path); qualifier != "" {
					return qualifier + "." + text[at+1:]
				}
				return "any"
			}
		}
		return text
	}
	switch text {
	case "number":
		return "float64"
	case "void":
		return ""
	case "null":
		return "null"
	}
	if graph != nil {
		if class := graph.byClass[text]; class != nil {
			if graph == p.geckoGraph {
				return graph.classTypeName(class)
			}
			if !class.Exported {
				return "any"
			}
			if qualifier := p.geckoQualifierForPath(graph.Path); qualifier != "" {
				return qualifier + "." + class.Name
			}
			return "any"
		}
		if graphEnum := graph.byEnum[text]; graphEnum != nil {
			if graph == p.geckoGraph {
				if graphEnum.Exported {
					return graphEnum.Name
				}
				return geckoLowerFirst(graphEnum.Name)
			}
			if !graphEnum.Exported {
				return "any"
			}
			if qualifier := p.geckoQualifierForPath(graph.Path); qualifier != "" {
				return qualifier + "." + graphEnum.Name
			}
			return "any"
		}
		for i := range graph.Shapes {
			if graph.Shapes[i].Name == text {
				if graph == p.geckoGraph {
					return text
				}
				if !graph.Shapes[i].Exported {
					return "any"
				}
				if qualifier := p.geckoQualifierForPath(graph.Path); qualifier != "" {
					return qualifier + "." + text
				}
				return "any"
			}
		}
		for i := range graph.Aliases {
			if graph.Aliases[i].Name == text {
				if graph == p.geckoGraph {
					return text
				}
				if !graph.Aliases[i].Exported {
					return "any"
				}
				if qualifier := p.geckoQualifierForPath(graph.Path); qualifier != "" {
					return qualifier + "." + text
				}
				return "any"
			}
		}
		if path := graph.importPathForName(text); path != "" {
			if p.geckoGraph != nil && path == p.geckoGraph.Path {
				return text
			}
			if qualifier := p.geckoQualifierForPath(path); qualifier != "" {
				return qualifier + "." + geckoTitle(text)
			}
			return "any"
		}
	}
	return text
}

// geckoGraphFuncTypeIn normalizes func(params): result and the Go
// spelling func(params) result, dropping parameter names.
func (p *parser) geckoGraphFuncTypeIn(graph *geckoPackageGraph, text string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(text, "func"))
	if !strings.HasPrefix(rest, "(") {
		return "any"
	}
	end := geckoMatchClose(rest, '(', ')')
	if end < 0 {
		return "any"
	}
	var params []string
	for _, part := range geckoSplitTypeList(rest[1:end]) {
		params = append(params, p.geckoGraphTypeIn(graph, geckoGraphParamType(part)))
	}
	out := "func(" + strings.Join(params, ", ") + ")"
	result := strings.TrimSpace(rest[end+1:])
	result = strings.TrimSpace(strings.TrimPrefix(result, ":"))
	if result == "" {
		return out
	}
	if strings.HasPrefix(result, "(") && strings.HasSuffix(result, ")") {
		var results []string
		for _, part := range geckoSplitTypeList(result[1 : len(result)-1]) {
			results = append(results, p.geckoGraphTypeIn(graph, geckoGraphParamType(part)))
		}
		return out + " (" + strings.Join(results, ", ") + ")"
	}
	return out + " " + p.geckoGraphTypeIn(graph, result)
}

// geckoGraphParamType strips a parameter name from "name: Type" or
// "name Type", leaving the type.
func geckoGraphParamType(part string) string {
	part = strings.TrimSpace(part)
	if at := strings.Index(part, ":"); at > 0 {
		return strings.TrimSpace(part[at+1:])
	}
	if fields := strings.Fields(part); len(fields) == 2 {
		return fields[1]
	}
	return part
}

// geckoGraphFuncDecl builds a synthetic declaration for a graph
// function or method: signature only, in lowered spellings.
func (p *parser) geckoGraphFuncDecl(pos Pos, name string, method geckoGraphMethod) (*FuncDecl, bool) {
	return p.geckoGraphFuncDeclIn(p.geckoGraph, pos, name, method)
}

func (p *parser) geckoGraphFuncDeclIn(graph *geckoPackageGraph, pos Pos, name string, method geckoGraphMethod) (*FuncDecl, bool) {
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	for _, param := range method.Params {
		ft.ParamList = append(ft.ParamList,
			geckoFieldExpr(pos, "", geckoTypeExpr(pos, p.geckoGraphTypeIn(graph, param))))
	}
	for _, result := range method.Results {
		ft.ResultList = append(ft.ResultList,
			geckoFieldExpr(pos, "", geckoTypeExpr(pos, p.geckoGraphTypeIn(graph, result))))
	}
	return geckoFuncDeclNode(pos, name, ft, nil, nil), method.Results == nil
}

/**
 * geckoGraphClassInfoIn builds the synthetic class info for a class
 * declared in another file: of this package when graph is the file's
 * own, of an imported package otherwise. An imported class keeps its
 * canonical identity and the qualified spelling this file uses for
 * it; its parent identity resolves through its own package's
 * imports, so a chain that crosses several packages links up.
 */
func (p *parser) geckoGraphClassInfoIn(graph *geckoPackageGraph, pos Pos, class *geckoGraphClass) *geckoClassInfo {
	own := graph == p.geckoGraph
	typeName := graph.classTypeName(class)
	identity := typeName
	qualifier := ""
	if !own {
		identity = graph.Path + "#" + class.Name
		qualifier = p.geckoQualifierForPath(graph.Path)
		if qualifier != "" {
			typeName = qualifier + "." + class.Name
		} else {
			typeName = class.Name
		}
	}
	info := &geckoClassInfo{
		id:            identity,
		sourceName:    class.Name,
		typeName:      typeName,
		ctorName:      geckoCtorName(class.Name),
		pkgPath:       graph.Path,
		qualifier:     qualifier,
		embedName:     graph.classTypeName(class),
		pos:           pos,
		exported:      class.Exported,
		synthetic:     true,
		file:          class.File,
		graph:         graph,
		ctorParams:    len(class.Ctor),
		methodSources: make(map[*FuncDecl]string),
		fieldSources:  make(map[string]string),
	}
	if own {
		info.pkgPath = ""
		info.embedName = typeName
	}
	if class.Parent != "" {
		info.parentSource = class.Parent
		info.parent = p.geckoGraphClassIdentity(graph, class.Parent)
		info.parentType = p.geckoClassSpelling(info.parent)
		if at := strings.LastIndex(info.parent, "#"); at > 0 {
			info.parentEmbed = info.parent[at+1:]
			info.parentQual = p.geckoQualifierForPath(info.parent[:at])
		} else {
			info.parentEmbed = info.parent
		}
	}
	for _, field := range class.Fields {
		name := p.geckoMemberSpelling(field.Name, field.Exported)
		info.graphFields = append(info.graphFields, geckoFieldInfo{
			name:     name,
			source:   field.Name,
			typ:      p.geckoGraphTypeIn(graph, field.Type),
			exported: field.Exported || geckoTitle(field.Name) == field.Name,
		})
		info.fieldSources[name] = field.Name
	}
	for _, method := range class.Methods {
		name := p.geckoMemberSpelling(method.Name, method.Exported)
		decl, unknown := p.geckoGraphFuncDeclIn(graph, pos, name, method)
		info.methods = append(info.methods, decl)
		info.methodSources[decl] = method.Name
		if unknown {
			if info.resultsUnknown == nil {
				info.resultsUnknown = make(map[string]bool)
			}
			info.resultsUnknown[name] = true
		}
	}
	for _, param := range class.Ctor {
		info.ctorParamTypes = append(info.ctorParamTypes, p.geckoGraphTypeIn(graph, param))
	}
	return info
}

/**
 * geckoSeedGraphNames teaches the name map the classes of the rest of
 * the package before names are rewritten, so a reference to a class
 * declared in another file lowers to that class's struct name, and
 * fixes the parent spelling of local classes whose parent is
 * exported (the embedding must name the exported struct). It also
 * records which graph classes this file declares, for the
 * inheritance pass.
 */
func (p *parser) geckoSeedGraphNames() {
	if p.geckoGraph == nil {
		return
	}
	if p.geckoNameMap == nil {
		p.geckoNameMap = make(map[string]string)
	}
	for i := range p.geckoGraph.Classes {
		class := &p.geckoGraph.Classes[i]
		if info, local := p.geckoClassInfo[class.Name]; local {
			/**
			 * The struct declaration carries the exported spelling;
			 * the info must agree or children in other files, whose
			 * parent names the exported type, never link to it.
			 */
			info.typeName = p.geckoGraph.classTypeName(class)
			info.id = info.typeName
			info.embedName = info.typeName
			info.exported = class.Exported
			info.graph = p.geckoGraph
			continue
		}
		p.geckoNameMap[class.Name] = p.geckoGraph.classTypeName(class)
	}
	for i := range p.geckoGraph.Enums {
		graphEnum := &p.geckoGraph.Enums[i]
		if _, local := p.geckoEnums[graphEnum.Name]; local {
			continue
		}
		if graphEnum.Exported {
			p.geckoNameMap[graphEnum.Name] = graphEnum.Name
		} else {
			p.geckoNameMap[graphEnum.Name] = geckoLowerFirst(graphEnum.Name)
		}
	}
	for _, info := range p.geckoClassInfo {
		if info == nil || info.parentSource == "" || info.parentQual != "" {
			continue
		}
		parent := p.geckoGraph.byClass[info.parentSource]
		if parent == nil {
			continue
		}
		want := p.geckoGraph.classTypeName(parent)
		if info.parent == want {
			continue
		}
		// The class declaration embedded the private spelling; the
		// parent struct carries the exported one.
		p.geckoNameMap[info.parent] = want
		p.geckoNameMap[info.parentSource] = want
		info.parent = want
		info.parentType = want
		info.parentEmbed = want
	}
}

/**
 * geckoGraphSortedClasses returns graph classes in declaration order
 * with parents before children where the graph allows it, so helper
 * generation order is stable.
 */
func (g *geckoPackageGraph) sortedClasses() []*geckoGraphClass {
	var out []*geckoGraphClass
	seen := make(map[string]bool)
	var visit func(class *geckoGraphClass)
	visit = func(class *geckoGraphClass) {
		if class == nil || seen[class.Name] {
			return
		}
		seen[class.Name] = true
		if class.Parent != "" {
			visit(g.byClass[class.Parent])
		}
		out = append(out, class)
	}
	names := make([]string, 0, len(g.Classes))
	for i := range g.Classes {
		names = append(names, g.Classes[i].Name)
	}
	sort.Strings(names)
	for _, name := range names {
		visit(g.byClass[name])
	}
	return out
}

/**
 * geckoSeedGraphFieldTypes seeds the print visitor's field types
 * from the package graph, so a template format spec on a field
 * declared in another file is checked against its declared type.
 * A name with two different types in the package is undecidable
 * and stays unknown.
 */
func (v *geckoPrintVisitor) geckoSeedGraphFieldTypes() {
	if v.p == nil || v.p.geckoGraph == nil {
		return
	}
	graph := v.p.geckoGraph
	add := func(name, typ string) {
		if v.fieldTypes == nil {
			v.fieldTypes = make(map[string]string)
		}
		if prev, dup := v.fieldTypes[name]; dup && prev != typ {
			v.fieldTypes[name] = ""
		} else if !dup {
			v.fieldTypes[name] = typ
		}
	}
	for i := range graph.Classes {
		for _, field := range graph.Classes[i].Fields {
			add(v.p.geckoMemberSpelling(field.Name, field.Exported),
				v.p.geckoGraphType(field.Type))
		}
	}
	for i := range graph.Shapes {
		for _, field := range graph.Shapes[i].Fields {
			if !field.Embedded {
				add(v.p.geckoMemberSpelling(field.Name, field.Exported),
					v.p.geckoGraphType(field.Type))
			}
		}
	}
}

/**
 * geckoGraphResult returns the single result type of a package
 * function or method by lowered name, when every declaration of
 * that name in the graph agrees on it.
 */
func (p *parser) geckoGraphResult(name string) string {
	graph := p.geckoGraph
	found := ""
	agree := true
	consider := func(results []string) {
		if len(results) != 1 {
			agree = false
			return
		}
		typ := p.geckoGraphType(results[0])
		if found == "" {
			found = typ
		} else if found != typ {
			agree = false
		}
	}
	for i := range graph.Funcs {
		if p.geckoMemberSpelling(graph.Funcs[i].Name, graph.Funcs[i].Exported) == name {
			consider(graph.Funcs[i].Results)
		}
	}
	for i := range graph.Classes {
		for _, method := range graph.Classes[i].Methods {
			if p.geckoMemberSpelling(method.Name, method.Exported) == name {
				consider(method.Results)
			}
		}
	}
	if !agree {
		return ""
	}
	return found
}

// geckoGraphGlobalType returns the declared type of a package
// global by lowered name.
func (p *parser) geckoGraphGlobalType(name string) string {
	for i := range p.geckoGraph.Globals {
		global := &p.geckoGraph.Globals[i]
		if p.geckoMemberSpelling(global.Name, global.Exported) == name &&
			global.Type != "" && global.Type != "func" {
			return p.geckoGraphType(global.Type)
		}
	}
	return ""
}
