package syntax

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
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
	// Results is nil when the result type is neither written nor
	// plainly inferable, and empty for a written void: the two must
	// not be confused when an override is checked against it.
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

type geckoGraphAlias struct {
	Name     string `json:"name"`
	Target   string `json:"target"`
	Exported bool   `json:"exported"`
}

type geckoPackageGraph struct {
	Version int                `json:"v"`
	Classes []geckoGraphClass  `json:"classes"`
	Funcs   []geckoGraphMethod `json:"funcs"`
	Globals []geckoGraphGlobal `json:"globals"`
	Shapes  []geckoGraphShape  `json:"shapes"`
	Aliases []geckoGraphAlias  `json:"aliases"`
	Methods []geckoGraphMethod `json:"methods"`
	Exports []string           `json:"exports"`

	byClass map[string]*geckoGraphClass
}

// geckoLoadPackageGraph reads the graph for the package directory of
// filename, or nil when the driver supplied none for it.
func geckoLoadPackageGraph(filename string) *geckoPackageGraph {
	raw := os.Getenv("GECKO_PACKAGE_GRAPH")
	if raw == "" || geckoInGoroot(filename) {
		return nil
	}
	var byDir map[string]string
	if err := json.Unmarshal([]byte(raw), &byDir); err != nil {
		return nil
	}
	dir := geckoStagedDir(filename)
	best := ""
	for key := range byDir {
		key = strings.TrimPrefix(key, "./")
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
		return nil
	}
	var graph geckoPackageGraph
	if err := json.Unmarshal([]byte(byDir[best]), &graph); err != nil {
		return nil
	}
	if graph.Version != 1 {
		return nil
	}
	graph.byClass = make(map[string]*geckoGraphClass)
	for i := range graph.Classes {
		graph.byClass[graph.Classes[i].Name] = &graph.Classes[i]
	}
	return &graph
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

// memberName is the lowered spelling of a class member: an exported
// member title-cases, exactly as the exported-fields rewrite does in
// the declaring file, so every file spells the member the same way.
func (p *parser) geckoMemberSpelling(name string, exported bool) string {
	if exported || p.geckoExportedFields[name] {
		return geckoTitle(name)
	}
	return name
}

/**
 * geckoGraphType normalizes a type as written in the graph to the
 * compiler's lowered spelling: class names to their struct names,
 * number/boolean to float64/bool, and an optional T? to *T (a
 * nilable type stays itself). Anything it cannot read becomes any,
 * which callers treat as unknown rather than as a wrong type.
 */
func (p *parser) geckoGraphType(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "any"
	}
	if strings.HasSuffix(text, "?") {
		inner := p.geckoGraphType(strings.TrimSpace(text[:len(text)-1]))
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
			return prefix + p.geckoGraphType(text[len(prefix):])
		}
	}
	if strings.HasPrefix(text, "[]") {
		return "[]" + p.geckoGraphType(text[2:])
	}
	if strings.HasPrefix(text, "[") {
		if end := geckoMatchClose(text, '[', ']'); end > 0 {
			return text[:end+1] + p.geckoGraphType(text[end+1:])
		}
		return "any"
	}
	if strings.HasPrefix(text, "map[") {
		if end := geckoMatchClose(text[3:], '[', ']'); end >= 0 {
			return "map[" + p.geckoGraphType(text[4:3+end]) + "]" +
				p.geckoGraphType(text[3+end+1:])
		}
		return "any"
	}
	for _, prefix := range []string{"chan<- ", "<-chan ", "chan "} {
		if strings.HasPrefix(text, prefix) {
			return prefix + p.geckoGraphType(text[len(prefix):])
		}
	}
	if strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")") {
		return p.geckoGraphType(text[1 : len(text)-1])
	}
	if strings.HasPrefix(text, "func") {
		return p.geckoGraphFuncType(text)
	}
	// A generic instantiation Name[args] or pkg.Name[args].
	if at := strings.Index(text, "["); at > 0 && strings.HasSuffix(text, "]") {
		args := geckoSplitTypeList(text[at+1 : len(text)-1])
		for i, arg := range args {
			args[i] = p.geckoGraphType(arg)
		}
		return p.geckoGraphType(text[:at]) + "[" + strings.Join(args, ", ") + "]"
	}
	if at := strings.LastIndex(text, "."); at > 0 {
		// pkg.Name as written: the member is already the exported
		// spelling the user wrote.
		return text
	}
	switch text {
	case "number":
		return "float64"
	case "boolean":
		return "bool"
	case "void":
		return ""
	case "null":
		return "null"
	}
	if p.geckoGraph != nil {
		if class := p.geckoGraph.byClass[text]; class != nil {
			return p.geckoGraph.classTypeName(class)
		}
	}
	return text
}

// geckoGraphFuncType normalizes func(params): result and the Go
// spelling func(params) result, dropping parameter names.
func (p *parser) geckoGraphFuncType(text string) string {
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
		params = append(params, p.geckoGraphType(geckoGraphParamType(part)))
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
			results = append(results, p.geckoGraphType(geckoGraphParamType(part)))
		}
		return out + " (" + strings.Join(results, ", ") + ")"
	}
	return out + " " + p.geckoGraphType(result)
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
	ft := new(FuncType)
	ft.pos = pos
	ft.expr.node.pos = pos
	for _, param := range method.Params {
		ft.ParamList = append(ft.ParamList,
			geckoFieldExpr(pos, "", geckoTypeExpr(pos, p.geckoGraphType(param))))
	}
	for _, result := range method.Results {
		ft.ResultList = append(ft.ResultList,
			geckoFieldExpr(pos, "", geckoTypeExpr(pos, p.geckoGraphType(result))))
	}
	return geckoFuncDeclNode(pos, name, ft, nil, nil), method.Results == nil
}

// geckoGraphClassInfo builds the synthetic class info for a class
// declared in another file of the package.
func (p *parser) geckoGraphClassInfo(pos Pos, class *geckoGraphClass) *geckoClassInfo {
	typeName := p.geckoGraph.classTypeName(class)
	info := &geckoClassInfo{
		sourceName: class.Name,
		typeName:   typeName,
		ctorName:   geckoCtorName(typeName),
		pos:        pos,
		exported:   class.Exported,
		synthetic:  true,
		file:       class.File,
		ctorParams: len(class.Ctor),
	}
	if class.Parent != "" {
		info.parentSource = class.Parent
		if parent := p.geckoGraph.byClass[class.Parent]; parent != nil {
			info.parent = p.geckoGraph.classTypeName(parent)
		} else {
			info.parent = geckoLowerFirst(class.Parent)
		}
	}
	for _, field := range class.Fields {
		info.graphFields = append(info.graphFields, geckoFieldInfo{
			name: p.geckoMemberSpelling(field.Name, field.Exported),
			typ:  p.geckoGraphType(field.Type),
		})
	}
	for _, method := range class.Methods {
		name := p.geckoMemberSpelling(method.Name, method.Exported)
		decl, unknown := p.geckoGraphFuncDecl(pos, name, method)
		info.methods = append(info.methods, decl)
		if unknown {
			if info.resultsUnknown == nil {
				info.resultsUnknown = make(map[string]bool)
			}
			info.resultsUnknown[name] = true
		}
	}
	for _, param := range class.Ctor {
		info.ctorParamTypes = append(info.ctorParamTypes, p.geckoGraphType(param))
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
			// The struct declaration carries the exported spelling;
			// the info must agree or children in other files, whose
			// parent names the exported type, never link to it.
			info.typeName = p.geckoGraph.classTypeName(class)
			info.exported = class.Exported
			continue
		}
		p.geckoNameMap[class.Name] = p.geckoGraph.classTypeName(class)
	}
	for _, info := range p.geckoClassInfo {
		if info == nil || info.parentSource == "" {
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
	}
}

// geckoGraphSortedClasses returns graph classes in declaration order
// with parents before children where the graph allows it, so helper
// generation order is stable.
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

// geckoGraphResult returns the single result type of a package
// function or method by lowered name, when every declaration of
// that name in the graph agrees on it.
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
