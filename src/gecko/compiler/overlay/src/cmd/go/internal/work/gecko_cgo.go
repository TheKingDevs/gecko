// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

/**
 * Gecko cgo files: the cgo tool only accepts .go inputs, so a .gk file
 * that imports "C" is translated to Go source in the object directory
 * (as <name>.gk.go, which keeps every generated-file name the driver
 * already derives from the .gk name) and that file is handed to cgo.
 * The translation is token based and preserves line numbers, comments
 * and the cgo preamble exactly, so //line directives cgo emits (mapped
 * back to the .gk path with -trimpath) still name the user's file and
 * line. Constructs with no direct Go spelling (classes, arrows,
 * try/catch, null-safety operators, named imports, inferred function
 * signatures) are refused with the construct and the way out named,
 * instead of being silently mistranslated; they belong in a non-cgo
 * .gk file of the same package, which the compiler frontend handles.
 */

import (
	"fmt"
	"internal/geckoalias"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
)

// Bump when the translation changes, so cached cgo outputs are rebuilt.
const geckoCgoTranslatorVersion = "1"

/**
 * translateGeckoCgoFiles replaces every .gk input with its translated
 * .gk.go file in objdir and returns the trimpath pairs that map the
 * translated paths back to the original .gk paths for cgo's //line
 * directives. .go inputs (Go dependencies, swig output) pass through.
 */
func (b *Builder) translateGeckoCgoFiles(a *Action, objdir string, cgofiles []string) ([]string, [][2]string, error) {
	p := a.Package
	var pkgNames map[string]bool
	out := make([]string, len(cgofiles))
	var trimpath [][2]string
	for i, file := range cgofiles {
		out[i] = file
		if !strings.HasSuffix(file, ".gk") {
			continue
		}
		if pkgNames == nil {
			pkgNames = geckoPackageNames(p.Dir, append(append([]string{}, p.GoFiles...), p.CgoFiles...))
		}
		actual := file
		if fsys.Replaced(file) {
			actual = fsys.Actual(file)
		}
		src, err := os.ReadFile(actual)
		if err != nil {
			return nil, nil, err
		}
		translated, err := translateGeckoCgoSource(file, p.ImportPath, src, pkgNames)
		if err != nil {
			return nil, nil, err
		}
		dst := objdir + filepath.Base(file) + ".go"
		if !cfg.BuildN {
			if err := os.WriteFile(dst, translated, 0o666); err != nil {
				return nil, nil, err
			}
		}
		out[i] = dst
		trimpath = append(trimpath, [2]string{dst, file})
	}
	return out, trimpath, nil
}

/**
 * geckoPackageNames collects the top-level names declared by the
 * package's own files, so the translator can tell a shadowed native
 * (a package-level print, range or error) and a loop variable that
 * reuses a package-level declaration from a fresh binding.
 */
func geckoPackageNames(dir string, files []string) map[string]bool {
	names := make(map[string]bool)
	for _, file := range files {
		path := file
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, file)
		}
		if fsys.Replaced(path) {
			path = fsys.Actual(path)
		}
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		toks := lexGecko(src)
		depth := 0
		for i, tok := range toks {
			switch tok.text {
			case "{":
				depth++
				continue
			case "}":
				depth--
				continue
			}
			if depth != 0 || tok.kind != gkIdent {
				continue
			}
			switch tok.text {
			case "func", "var", "const", "type", "interface", "class", "enum":
				// The declared name is the first identifier after the
				// keyword, skipping a method receiver.
				j := nextSigTok(toks, i)
				if j < len(toks) && toks[j].text == "(" {
					if close := matchTok(toks, j); close >= 0 {
						j = nextSigTok(toks, close)
					}
				}
				if j < len(toks) && toks[j].kind == gkIdent {
					names[toks[j].text] = true
				}
			}
		}
	}
	return names
}

type gkTokKind int

const (
	gkIdent gkTokKind = iota
	gkNumber
	gkString // double-quoted or raw/template backquoted
	gkRune
	gkComment
	gkOp
)

type gkTok struct {
	text       string
	kind       gkTokKind
	line       int
	start, end int
	repl       *string // replacement text; nil keeps the original
	prefix     string
	suffix     string
}

func (t *gkTok) drop() {
	empty := ""
	t.repl = &empty
}

func (t *gkTok) replace(text string) {
	t.repl = &text
}

func lexGecko(src []byte) []*gkTok {
	var toks []*gkTok
	line := 1
	i := 0
	for i < len(src) {
		c := src[i]
		if c == '\n' {
			line++
			i++
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' {
			i++
			continue
		}
		start, tokLine := i, line
		kind := gkOp
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			kind = gkComment
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			kind = gkComment
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i = min(i+2, len(src))
		case c == '"':
			kind = gkString
			i++
			for i < len(src) && src[i] != '"' && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i = min(i+1, len(src))
		case c == '\'':
			kind = gkRune
			i++
			for i < len(src) && src[i] != '\'' && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i = min(i+1, len(src))
		case c == '`':
			kind = gkString
			i = scanGeckoTemplate(src, i)
			line += strings.Count(string(src[start:i]), "\n")
		case isGeckoIdentStart(src, i):
			kind = gkIdent
			for i < len(src) && isGeckoIdentPart(src, i) {
				_, size := utf8.DecodeRune(src[i:])
				i += size
			}
		case c >= '0' && c <= '9':
			kind = gkNumber
			for i < len(src) {
				ch := src[i]
				if ch == '.' && (i+1 >= len(src) || src[i+1] < '0' || src[i+1] > '9') {
					break
				}
				if ch == '_' || ch == '.' || ch >= '0' && ch <= '9' ||
					ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' {
					i++
					continue
				}
				break
			}
		default:
			matched := ""
			for _, op := range []string{
				"...", "?.", "??", "?:", "=>", ":=", "==", "!=", "<=", ">=",
				"&&", "||", "++", "--", "+=", "-=", "*=", "/=", "%=", "&=",
				"|=", "^=", "<<=", ">>=", "&^=", "<<", ">>", "&^", "<-",
			} {
				if strings.HasPrefix(string(src[i:]), op) {
					matched = op
					break
				}
			}
			if matched != "" {
				i += len(matched)
			} else {
				_, size := utf8.DecodeRune(src[i:])
				i += max(size, 1)
			}
		}
		toks = append(toks, &gkTok{
			text: string(src[start:i]), kind: kind, line: tokLine,
			start: start, end: i,
		})
	}
	return toks
}

/**
 * scanGeckoTemplate returns the offset just past a backquoted string,
 * following ${...} interpolations so nested templates and strings do
 * not end it early.
 */
func scanGeckoTemplate(src []byte, i int) int {
	i++ // opening backquote
	for i < len(src) {
		switch src[i] {
		case '`':
			return i + 1
		case '$':
			if i+1 < len(src) && src[i+1] == '{' {
				i = scanGeckoInterpolation(src, i+2)
				continue
			}
			i++
		default:
			i++
		}
	}
	return i
}

func scanGeckoInterpolation(src []byte, i int) int {
	depth := 1
	for i < len(src) && depth > 0 {
		switch src[i] {
		case '{':
			depth++
			i++
		case '}':
			depth--
			i++
		case '"', '\'':
			quote := src[i]
			i++
			for i < len(src) && src[i] != quote && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i = min(i+1, len(src))
		case '`':
			i = scanGeckoTemplate(src, i)
		case '/':
			if i+1 < len(src) && src[i+1] == '/' {
				for i < len(src) && src[i] != '\n' {
					i++
				}
			} else if i+1 < len(src) && src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				i = min(i+2, len(src))
			} else {
				i++
			}
		default:
			i++
		}
	}
	return i
}

func isGeckoIdentStart(src []byte, i int) bool {
	c := src[i]
	if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
		return true
	}
	if c < utf8.RuneSelf {
		return false
	}
	r, _ := utf8.DecodeRune(src[i:])
	return unicode.IsLetter(r)
}

func isGeckoIdentPart(src []byte, i int) bool {
	c := src[i]
	if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
		return true
	}
	if c < utf8.RuneSelf {
		return false
	}
	r, _ := utf8.DecodeRune(src[i:])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// nextSigTok returns the index of the next non-comment token after i.
func nextSigTok(toks []*gkTok, i int) int {
	for j := i + 1; j < len(toks); j++ {
		if toks[j].kind != gkComment {
			return j
		}
	}
	return len(toks)
}

// matchTok returns the index of the bracket matching toks[i], or -1.
func matchTok(toks []*gkTok, i int) int {
	open := toks[i].text
	var close string
	switch open {
	case "(":
		close = ")"
	case "[":
		close = "]"
	case "{":
		close = "}"
	default:
		return -1
	}
	depth := 0
	for j := i; j < len(toks); j++ {
		if toks[j].kind == gkComment {
			continue
		}
		switch toks[j].text {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

type gkScope struct {
	names map[string]bool
	types map[string]string
}

type gkPending struct {
	names     []string
	types     map[string]string
	hasResult bool
	isFunc    bool
	ifInit    bool // scope also covers the else branch
}

type gkTranslator struct {
	file        string // original .gk path, for alias resolution
	base        string // base name, for diagnostics
	importPath  string
	src         []byte
	toks        []*gkTok
	sig         []int // indices into toks, comments excluded
	pkgNames    map[string]bool
	imports     map[string]string // local name -> path
	pkgNameTok  int               // sig index of the package name
	scopes      []*gkScope
	depth       int
	pending     *gkPending
	elseScope   *gkPending
	funcStack   []bool // hasResult per enclosing function body
	diagFile    string // file named in diagnostics (//line aware)
	lineDelta   int
	needFmt     bool
	needErrors  bool
	needStrconv bool
	err         error
}

func translateGeckoCgoSource(file, importPath string, src []byte, pkgNames map[string]bool) ([]byte, error) {
	tr := &gkTranslator{
		file: file, base: filepath.Base(file), importPath: importPath,
		src: src, toks: lexGecko(src), pkgNames: pkgNames,
		imports: make(map[string]string), pkgNameTok: -1,
	}
	for i, tok := range tr.toks {
		if tok.kind != gkComment {
			tr.sig = append(tr.sig, i)
		}
	}
	tr.scopes = []*gkScope{{names: make(map[string]bool), types: make(map[string]string)}}
	tr.diagFile = file
	// A staged copy carries a leading //line directive naming the
	// original file; diagnostics follow it, like the compiler's.
	if len(tr.toks) > 0 && tr.toks[0].kind == gkComment {
		if diagFile, line, ok := parseLineDirective(tr.toks[0].text); ok {
			tr.diagFile = diagFile
			tr.lineDelta = line - tr.toks[0].line - 1
		}
	}
	tr.collectImports()
	tr.walk(0, len(tr.sig))
	if tr.err != nil {
		return nil, tr.err
	}
	if err := tr.injectImports(); err != nil {
		return nil, err
	}
	return tr.render(), nil
}

// collectImports records this file's import bindings up front, so the
// native print/template lowering knows the local fmt/errors names.
func (tr *gkTranslator) collectImports() {
	for i := 0; i < len(tr.sig); i++ {
		if tr.text(i) != "import" || tr.prevText(i) == "." {
			continue
		}
		j := i + 1
		if j+2 < len(tr.sig) && tr.tok(j).kind == gkIdent && tr.text(j+1) == "from" &&
			tr.tok(j+2).kind == gkString {
			if path, err := strconv.Unquote(tr.text(j + 2)); err == nil {
				tr.imports[tr.text(j)] = path
			}
		}
	}
}

func (tr *gkTranslator) tok(i int) *gkTok {
	if i < 0 || i >= len(tr.sig) {
		return &gkTok{}
	}
	return tr.toks[tr.sig[i]]
}

func (tr *gkTranslator) text(i int) string { return tr.tok(i).text }

func (tr *gkTranslator) prevText(i int) string {
	if i <= 0 {
		return ""
	}
	return tr.text(i - 1)
}

func (tr *gkTranslator) fail(i int, format string, args ...any) {
	if tr.err != nil {
		return
	}
	line, col := 1, 1
	if i >= 0 && i < len(tr.sig) {
		tok := tr.tok(i)
		line = tok.line
		col = tok.start - lastNewline(tr.src, tok.start)
	}
	tr.err = fmt.Errorf("%s:%d:%d: %s", tr.diagFile, line+tr.lineDelta, col, fmt.Sprintf(format, args...))
}

// parseLineDirective parses a //line file:line:col directive.
func parseLineDirective(comment string) (string, int, bool) {
	rest, ok := strings.CutPrefix(comment, "//line ")
	if !ok {
		return "", 0, false
	}
	rest = strings.TrimSpace(rest)
	col := strings.LastIndex(rest, ":")
	if col < 0 {
		return "", 0, false
	}
	rest = rest[:col]
	lineSep := strings.LastIndex(rest, ":")
	if lineSep < 0 {
		return "", 0, false
	}
	line, err := strconv.Atoi(rest[lineSep+1:])
	if err != nil {
		return "", 0, false
	}
	return rest[:lineSep], line, true
}

func lastNewline(src []byte, upto int) int {
	for i := min(upto, len(src)) - 1; i >= 0; i-- {
		if src[i] == '\n' {
			return i
		}
	}
	return -1
}

func (tr *gkTranslator) unsupported(i int, construct string) {
	tr.fail(i, "not supported in a Gecko cgo file yet: %s; move that code to a non-cgo .gk file in the same package", construct)
}

func (tr *gkTranslator) render() []byte {
	var b strings.Builder
	pos := 0
	for _, tok := range tr.toks {
		b.Write(tr.src[pos:tok.start])
		b.WriteString(tok.prefix)
		if tok.repl != nil {
			b.WriteString(*tok.repl)
		} else {
			b.WriteString(tok.text)
		}
		b.WriteString(tok.suffix)
		pos = tok.end
	}
	b.Write(tr.src[pos:])
	return []byte(b.String())
}

// renderRange renders sig tokens [start, end) with their replacements,
// for building conversion wrappers around an initializer.
func (tr *gkTranslator) renderRange(start, end int) string {
	if start >= end {
		return ""
	}
	var b strings.Builder
	pos := tr.tok(start).start
	for i := start; i < end; i++ {
		tok := tr.tok(i)
		b.Write(tr.src[pos:tok.start])
		b.WriteString(tok.prefix)
		if tok.repl != nil {
			b.WriteString(*tok.repl)
		} else {
			b.WriteString(tok.text)
		}
		b.WriteString(tok.suffix)
		pos = tok.end
	}
	return b.String()
}

func (tr *gkTranslator) declared(name string) bool {
	for _, scope := range tr.scopes {
		if scope.names[name] {
			return true
		}
	}
	return tr.pkgNames[name]
}

func (tr *gkTranslator) localDeclared(name string) bool {
	for _, scope := range tr.scopes[1:] {
		if scope.names[name] {
			return true
		}
	}
	return false
}

func (tr *gkTranslator) varType(name string) string {
	for i := len(tr.scopes) - 1; i >= 0; i-- {
		if typ, ok := tr.scopes[i].types[name]; ok {
			return typ
		}
	}
	return ""
}

func (tr *gkTranslator) declare(name, typ string) {
	scope := tr.scopes[len(tr.scopes)-1]
	scope.names[name] = true
	if typ != "" {
		scope.types[name] = typ
	}
}

// matchSig returns the sig index of the bracket matching sig index i.
func (tr *gkTranslator) matchSig(i int) int {
	open := tr.text(i)
	var close string
	switch open {
	case "(":
		close = ")"
	case "[":
		close = "]"
	case "{":
		close = "}"
	default:
		return -1
	}
	depth := 0
	for j := i; j < len(tr.sig); j++ {
		switch tr.text(j) {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// splitTop splits sig range [start, end) at top-level separators.
func (tr *gkTranslator) splitTop(start, end int, sep string) [][2]int {
	var parts [][2]int
	depth := 0
	partStart := start
	for i := start; i < end; i++ {
		switch tr.text(i) {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
		default:
			if depth == 0 && tr.text(i) == sep {
				parts = append(parts, [2]int{partStart, i})
				partStart = i + 1
			}
		}
	}
	return append(parts, [2]int{partStart, end})
}

// findTop returns the first sig index in [start, end) holding text at
// nesting depth zero, or -1.
func (tr *gkTranslator) findTop(start, end int, text string) int {
	depth := 0
	for i := start; i < end; i++ {
		switch tr.text(i) {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
		default:
			if depth == 0 && tr.text(i) == text {
				return i
			}
		}
	}
	return -1
}

/**
 * walk translates sig tokens [start, end). Handlers advance the index
 * past the header they consumed; bodies and initializers are walked
 * token by token so nested constructs are translated in place.
 */
func (tr *gkTranslator) walk(start, end int) {
	for i := start; i < end && tr.err == nil; {
		tok := tr.tok(i)
		text := tok.text
		prev := tr.prevText(i)

		if tok.kind == gkString && strings.HasPrefix(text, "`") && strings.Contains(text, "${") {
			tr.translateTemplate(i)
			i++
			continue
		}
		if prev == "." {
			i++
			continue
		}
		switch text {
		case "{":
			tr.openBrace()
			i++
			continue
		case "}":
			tr.closeBrace(i)
			i++
			continue
		case "=>":
			tr.unsupported(i, "arrow functions")
		case "?.", "??", "?:":
			tr.unsupported(i, "null-safety operators (?. ?? ?:)")
		case "?":
			tr.unsupported(i, "optional values outside a type annotation")
		case "!":
			if prev != "" && prev != "(" && prev != "," && prev != "=" && prev != "return" &&
				prev != "{" && prev != ";" && prev != "!" && prev != "&&" && prev != "||" {
				tr.unsupported(i, "the non-null assertion (!)")
			}
		}
		if tok.kind != gkIdent {
			i++
			continue
		}
		// A field name in a composite literal or a label is not a keyword.
		if tr.text(i+1) == ":" && (prev == "{" || prev == ",") {
			i++
			continue
		}
		switch text {
		case "package":
			if tr.pkgNameTok < 0 && i+1 < end {
				tr.pkgNameTok = i + 1
			}
			i += 2
		case "import":
			i = tr.translateImport(i, end)
		case "export":
			i = tr.translateExport(i, end)
		case "func":
			i = tr.translateFunc(i, end)
		case "var", "const":
			i = tr.translateVarConst(i, end, false)
		case "type":
			i = tr.translateTypeDecl(i, end)
		case "interface":
			i = tr.translateInterface(i, end)
		case "if", "for", "while", "switch":
			i = tr.translateHeader(i, end)
		case "select":
			i++
		case "case":
			i = tr.translateCase(i, end)
		case "default":
			if tr.text(i+1) == "{" {
				tr.tok(i).suffix += ":"
			}
			i++
		case "return":
			tr.checkReturn(i, end)
			i++
		case "class", "enum":
			if tr.depth == 0 && tr.tok(i+1).kind == gkIdent &&
				(tr.text(i+2) == "{" || tr.text(i+2) == "extends" || tr.text(i+2) == "[") {
				tr.unsupported(i, text+" declarations")
			}
			i++
		case "try", "catch", "finally", "throw":
			if tr.text(i+1) != ":" && tr.text(i+1) != "=" && tr.text(i+1) != "(" {
				tr.unsupported(i, "try/catch/throw")
			}
			i++
		case "this", "super":
			tr.unsupported(i, "class members (this/super)")
			i++
		case "boolean":
			tr.fail(i, "boolean is not a type in Gecko: use bool")
			i++
		case "number":
			tr.tok(i).replace("float64")
			i++
		case "null":
			tr.tok(i).replace("nil")
			i++
		case "print", "println":
			i = tr.translatePrint(i, end)
		case "input":
			if tr.text(i+1) == "(" && !tr.declared(text) {
				tr.unsupported(i, "input()")
			}
			i++
		case "quote":
			i = tr.translateQuote(i, end)
		case "error":
			i = tr.translateErrorCall(i, end)
		case "range":
			if tr.text(i+1) == "(" && !tr.declared(text) {
				tr.unsupported(i, "the range() builtin")
			}
			i++
		case "new":
			if tr.tok(i+1).kind == gkIdent && tr.text(i+2) == "(" {
				tr.unsupported(i, "class construction (new Name(...))")
			}
			i++
		case ":=":
			i++
		default:
			if tr.text(i+1) == ":=" {
				// Go-style short declaration: register the names.
				for j := i; j < end && tr.text(j) != ":="; j++ {
					if tr.tok(j).kind == gkIdent {
						tr.declare(tr.text(j), "")
					}
				}
			}
			i++
		}
	}
}

func (tr *gkTranslator) openBrace() {
	tr.depth++
	scope := &gkScope{names: make(map[string]bool), types: make(map[string]string)}
	if tr.pending != nil {
		for _, name := range tr.pending.names {
			scope.names[name] = true
		}
		for name, typ := range tr.pending.types {
			scope.types[name] = typ
		}
		if tr.pending.isFunc {
			tr.funcStack = append(tr.funcStack, tr.pending.hasResult)
		} else {
			tr.funcStack = append(tr.funcStack, true)
		}
		if tr.pending.ifInit {
			tr.elseScope = tr.pending
		}
		tr.pending = nil
	} else if len(tr.funcStack) > 0 {
		tr.funcStack = append(tr.funcStack, tr.funcStack[len(tr.funcStack)-1])
	} else {
		tr.funcStack = append(tr.funcStack, true)
	}
	tr.scopes = append(tr.scopes, scope)
}

func (tr *gkTranslator) closeBrace(i int) {
	tr.depth--
	if len(tr.scopes) > 1 {
		tr.scopes = tr.scopes[:len(tr.scopes)-1]
	}
	if len(tr.funcStack) > 0 {
		tr.funcStack = tr.funcStack[:len(tr.funcStack)-1]
	}
	if tr.elseScope != nil {
		if tr.text(i+1) == "else" {
			pending := tr.elseScope
			pending.ifInit = false
			tr.pending = pending
		}
		tr.elseScope = nil
	}
}

func (tr *gkTranslator) checkReturn(i, end int) {
	if len(tr.funcStack) == 0 || tr.funcStack[len(tr.funcStack)-1] {
		return
	}
	next := i + 1
	if next < end && tr.text(next) != "}" && tr.text(next) != ";" &&
		tr.tok(next).line == tr.tok(i).line {
		tr.unsupported(i, "inferred function results (add a ': Type' result)")
	}
}

// translateCase walks a case expression up to its top-level colon.
func (tr *gkTranslator) translateCase(i, end int) int {
	depth := 0
	j := i + 1
	for j < end {
		switch tr.text(j) {
		case "(", "[", "{":
			depth++
		case ")", "]":
			depth--
		case "}":
			if depth == 0 {
				tr.walk(i+1, j)
				return j
			}
			depth--
		case ":":
			if depth == 0 {
				tr.walk(i+1, j)
				return j + 1
			}
		}
		j++
	}
	tr.walk(i+1, end)
	return end
}

/**
 * translateImport rewrites `import name from "path"` to the Go spelling
 * and resolves manifest aliases/short imports through geckoalias, the
 * same map the compiler and loader use.
 */
func (tr *gkTranslator) translateImport(i, end int) int {
	j := i + 1
	if j >= end {
		return end
	}
	switch {
	case tr.tok(j).kind == gkString:
		tr.resolveImportPath(j)
		return j + 1
	case tr.text(j) == "(":
		close := tr.matchSig(j)
		if close < 0 {
			return end
		}
		for k := j + 1; k < close; {
			if tr.tok(k).kind == gkIdent && tr.text(k+1) == "from" && tr.tok(k+2).kind == gkString {
				tr.tok(k + 1).drop()
				if tr.text(k+2) == "\"C\"" {
					tr.tok(k).drop()
				}
				tr.resolveImportPath(k + 2)
				k += 3
			} else if tr.tok(k).kind == gkString {
				tr.resolveImportPath(k)
				k++
			} else {
				k++
			}
		}
		return close + 1
	case tr.text(j) == "{":
		tr.unsupported(i, "named imports (import { name } from ...); use a default import in the cgo file")
		return j + 1
	case tr.tok(j).kind == gkIdent && tr.text(j+1) == ",":
		tr.unsupported(i, "combined imports (import name, { other } from ...); use a default import in the cgo file")
		return j + 1
	case tr.tok(j).kind == gkIdent && tr.text(j+1) == "from" && tr.tok(j+2).kind == gkString:
		tr.tok(j + 1).drop()
		if tr.text(j+2) == "\"C\"" {
			// The cgo pseudo-package cannot be named, even as C.
			tr.tok(j).drop()
		}
		tr.resolveImportPath(j + 2)
		return j + 3
	default:
		return j + 1
	}
}

func (tr *gkTranslator) resolveImportPath(i int) {
	lit := tr.text(i)
	if resolved := geckoalias.Resolve(tr.file, lit); resolved != lit {
		tr.tok(i).replace(resolved)
	}
}

/**
 * translateExport drops the export spelling. An exported name is
 * capitalized in the compiled package, so a lowercase export would
 * need a rename the other files already expect; that is refused.
 */
func (tr *gkTranslator) translateExport(i, end int) int {
	if tr.depth != 0 {
		tr.unsupported(i, "export inside a function")
		return i + 1
	}
	j := i + 1
	if j >= end {
		return end
	}
	switch {
	case tr.text(j) == "{":
		close := tr.matchSig(j)
		if close < 0 {
			return end
		}
		for k := j + 1; k < close; k++ {
			if tr.tok(k).kind == gkIdent && !isExportedName(tr.text(k)) {
				tr.unsupported(k, "exporting the lowercase name "+tr.text(k))
			}
			tr.tok(k).drop()
		}
		tr.tok(i).drop()
		tr.tok(j).drop()
		tr.tok(close).drop()
		return close + 1
	case tr.tok(j).kind == gkIdent && (j+1 >= end || tr.tok(j+1).line != tr.tok(j).line || tr.text(j+1) == ";"):
		if !isExportedName(tr.text(j)) {
			tr.unsupported(j, "exporting the lowercase name "+tr.text(j))
		}
		tr.tok(i).drop()
		tr.tok(j).drop()
		return j + 1
	default:
		// export func/var/const/type/interface ...: drop the keyword
		// and let the declaration handler run; check the name first.
		name := tr.declName(j, end)
		if name != "" && !isExportedName(name) {
			tr.unsupported(j, "exporting the lowercase name "+name)
		}
		tr.tok(i).drop()
		return j
	}
}

func isExportedName(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

// declName returns the name a declaration at sig index i declares.
func (tr *gkTranslator) declName(i, end int) string {
	j := i + 1
	if tr.text(i) == "func" && tr.text(j) == "(" {
		if close := tr.matchSig(j); close >= 0 {
			j = close + 1
		}
	}
	if j < end && tr.tok(j).kind == gkIdent {
		return tr.text(j)
	}
	return ""
}

// translateInterface handles `interface Name { fields }` (a shape,
// becoming a struct type) and anonymous `interface { methods }`.
func (tr *gkTranslator) translateInterface(i, end int) int {
	j := i + 1
	if tr.text(j) == "{" {
		close := tr.matchSig(j)
		if close < 0 {
			return end
		}
		tr.translateInterfaceSpecs(j+1, close)
		return close + 1
	}
	if tr.tok(j).kind != gkIdent {
		return j
	}
	name := tr.text(j)
	tr.declare(name, "")
	k := j + 1
	if tr.text(k) == "[" {
		if close := tr.matchSig(k); close >= 0 {
			tr.translateTypeParams(k, close)
			k = close + 1
		}
	}
	if tr.text(k) != "{" {
		return k
	}
	close := tr.matchSig(k)
	if close < 0 {
		return end
	}
	// A shape with method specs is a method interface; fields make a struct.
	kind := "struct"
	for s := k + 1; s < close; s++ {
		if tr.tok(s).kind == gkIdent && tr.text(s+1) == "(" &&
			(tr.tok(s).line != tr.tok(s-1).line || tr.prevText(s) == "{" || tr.prevText(s) == ";" || tr.prevText(s) == ",") {
			kind = "interface"
			break
		}
	}
	tr.tok(i).replace("type")
	tr.tok(k - 1).suffix += " " + kind
	if kind == "struct" {
		tr.translateFieldSpecs(k+1, close)
	} else {
		tr.translateInterfaceSpecs(k+1, close)
	}
	return close + 1
}

// translateFieldSpecs rewrites `Name: Type` field specs in [start, end).
func (tr *gkTranslator) translateFieldSpecs(start, end int) {
	for _, spec := range tr.splitSpecs(start, end) {
		colon := tr.findTop(spec[0], spec[1], ":")
		if colon < 0 {
			// Embedded field: a plain type.
			tr.translateType(spec[0], spec[1])
			continue
		}
		tr.tok(colon).drop()
		tr.translateType(colon+1, spec[1])
	}
}

// translateInterfaceSpecs rewrites method specs `Name(params): Result`.
func (tr *gkTranslator) translateInterfaceSpecs(start, end int) {
	for _, spec := range tr.splitSpecs(start, end) {
		if spec[0] >= spec[1] {
			continue
		}
		if tr.tok(spec[0]).kind == gkIdent && tr.text(spec[0]+1) == "(" {
			tr.translateSignature(spec[0]+1, spec[1], nil)
		} else {
			tr.translateType(spec[0], spec[1])
		}
	}
}

/**
 * splitSpecs splits declaration specs separated by commas, semicolons
 * or newlines at nesting depth zero. Separating commas become
 * semicolons, which Go field/method lists accept.
 */
func (tr *gkTranslator) splitSpecs(start, end int) [][2]int {
	var specs [][2]int
	depth := 0
	specStart := start
	flush := func(upto int) {
		if specStart < upto {
			specs = append(specs, [2]int{specStart, upto})
		}
	}
	for i := start; i < end; i++ {
		switch tr.text(i) {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
		case ",", ";":
			if depth == 0 {
				flush(i)
				if tr.text(i) == "," {
					tr.tok(i).replace(";")
				}
				specStart = i + 1
			}
		default:
			if depth == 0 && i > specStart && tr.tok(i).line != tr.tok(i-1).line &&
				!specContinues(tr.prevText(i)) {
				flush(i)
				specStart = i
			}
		}
	}
	flush(end)
	return specs
}

func specContinues(prev string) bool {
	switch prev {
	case ":", ",", ".", "|", "&", "*", "<-", "map", "chan", "func", "interface", "struct", "type", "=":
		return true
	}
	return false
}

// translateTypeDecl handles `type Name [=] Type` and grouped types.
func (tr *gkTranslator) translateTypeDecl(i, end int) int {
	j := i + 1
	if tr.text(j) == "(" {
		close := tr.matchSig(j)
		if close < 0 {
			return end
		}
		for _, spec := range tr.splitSpecs(j+1, close) {
			tr.translateTypeSpec(spec[0], spec[1])
		}
		return close + 1
	}
	// A single spec runs to the end of its line at depth zero, or to a
	// closing brace of an enclosing block.
	specEnd := tr.specEnd(j, end)
	tr.translateTypeSpec(j, specEnd)
	return specEnd
}

func (tr *gkTranslator) translateTypeSpec(start, end int) {
	if start >= end || tr.tok(start).kind != gkIdent {
		return
	}
	tr.declare(tr.text(start), "")
	k := start + 1
	if tr.text(k) == "[" {
		if close := tr.matchSig(k); close >= 0 && close < end {
			tr.translateTypeParams(k, close)
			k = close + 1
		}
	}
	if tr.text(k) == "=" {
		k++
	}
	if k < end {
		tr.translateType(k, end)
	}
}

/**
 * specEnd finds the end of a declaration spec starting at start: the
 * first newline at depth zero that does not continue the spec, a
 * semicolon, or end.
 */
func (tr *gkTranslator) specEnd(start, end int) int {
	depth := 0
	for i := start; i < end; i++ {
		switch tr.text(i) {
		case "(", "[", "{":
			depth++
		case ")", "]":
			depth--
		case "}":
			if depth == 0 {
				return i
			}
			depth--
		case ";":
			if depth == 0 {
				return i
			}
		default:
			if depth == 0 && i > start && tr.tok(i).line != tr.tok(i-1).line &&
				!specContinues(tr.prevText(i)) && tr.text(i) != "." {
				return i
			}
		}
	}
	return end
}

// translateTypeParams rewrites `[T: constraint, U: any]` in place.
func (tr *gkTranslator) translateTypeParams(open, close int) {
	for _, part := range tr.splitTop(open+1, close, ",") {
		if colon := tr.findTop(part[0], part[1], ":"); colon >= 0 {
			tr.tok(colon).drop()
			tr.translateType(colon+1, part[1])
		}
	}
}

// translateFunc handles function declarations, literals and types.
func (tr *gkTranslator) translateFunc(i, end int) int {
	j := i + 1
	pending := &gkPending{types: make(map[string]string), isFunc: true}
	// Method receiver: func (r: T) Name(...)
	if tr.text(j) == "(" {
		if close := tr.matchSig(j); close >= 0 && tr.tok(close+1).kind == gkIdent &&
			(tr.text(close+2) == "(" || tr.text(close+2) == "[") {
			tr.translateParams(j, close, pending)
			j = close + 1
		}
	}
	if tr.tok(j).kind == gkIdent {
		if tr.depth == 0 {
			tr.declare(tr.text(j), "")
		}
		j++
	}
	if tr.text(j) == "[" {
		if close := tr.matchSig(j); close >= 0 {
			tr.translateTypeParams(j, close)
			j = close + 1
		}
	}
	if tr.text(j) != "(" {
		return j
	}
	next, hasResult := tr.translateSignature(j, end, pending)
	pending.hasResult = hasResult
	if tr.text(next) == "{" {
		tr.pending = pending
	}
	return next
}

/**
 * translateSignature translates a parameter list at sig index open and
 * the optional `: Result` after it, returning the sig index just past
 * the signature and whether a result was declared.
 */
func (tr *gkTranslator) translateSignature(open, end int, pending *gkPending) (int, bool) {
	close := tr.matchSig(open)
	if close < 0 || close >= end {
		return end, false
	}
	tr.translateParams(open, close, pending)
	j := close + 1
	if tr.text(j) != ":" {
		return j, false
	}
	tr.tok(j).drop()
	j++
	if tr.text(j) == "(" {
		if resultClose := tr.matchSig(j); resultClose >= 0 {
			tr.translateParams(j, resultClose, pending)
			return resultClose + 1, true
		}
		return end, true
	}
	typeEnd := tr.typeSpanEnd(j, end)
	tr.translateType(j, typeEnd)
	return typeEnd, true
}

/**
 * translateParams rewrites `name: Type` parameters between the parens
 * at open/close. A nil pending means the names are not registered
 * (interface method specs).
 */
func (tr *gkTranslator) translateParams(open, close int, pending *gkPending) {
	if open+1 >= close {
		return
	}
	var pendingNames []int // sig indices of names awaiting their type
	flushUnnamed := func(part [2]int) {
		// A lone segment with no colon: an unnamed typed parameter,
		// or an untyped name whose type Gecko would infer.
		if part[0] >= part[1] {
			return
		}
		if part[1]-part[0] == 1 && tr.tok(part[0]).kind == gkIdent &&
			!isTypeName(tr.text(part[0])) {
			tr.unsupported(part[0], "untyped parameters (add ': Type')")
			return
		}
		tr.translateType(part[0], part[1])
	}
	for _, part := range tr.splitTop(open+1, close, ",") {
		if part[0] >= part[1] {
			continue
		}
		colon := tr.findTop(part[0], part[1], ":")
		if colon < 0 {
			if part[1]-part[0] == 1 && tr.tok(part[0]).kind == gkIdent {
				pendingNames = append(pendingNames, part[0])
			} else {
				for _, name := range pendingNames {
					flushUnnamed([2]int{name, name + 1})
				}
				pendingNames = nil
				flushUnnamed(part)
			}
			continue
		}
		// Names are the pending segments plus this segment's head.
		var names []int
		names = append(names, pendingNames...)
		pendingNames = nil
		for k := part[0]; k < colon; k++ {
			if tr.tok(k).kind == gkIdent {
				if tr.text(k) == "public" || tr.text(k) == "private" || tr.text(k) == "protected" {
					tr.unsupported(k, "class parameter properties")
					continue
				}
				names = append(names, k)
			}
		}
		if eq := tr.findTop(colon+1, part[1], "="); eq >= 0 {
			tr.unsupported(eq, "default parameter values")
		}
		tr.tok(colon).drop()
		tr.translateType(colon+1, part[1])
		if pending != nil {
			typ := strings.TrimSpace(tr.renderRange(colon+1, part[1]))
			for _, name := range names {
				pending.names = append(pending.names, tr.text(name))
				pending.types[tr.text(name)] = typ
			}
		}
	}
	for _, name := range pendingNames {
		flushUnnamed([2]int{name, name + 1})
	}
}

func isTypeName(name string) bool {
	switch name {
	case "any", "bool", "byte", "rune", "string", "error",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "number", "complex64", "complex128":
		return true
	}
	return isExportedName(name)
}

// typeSpanEnd returns the sig index just past the type starting at i.
func (tr *gkTranslator) typeSpanEnd(i, end int) int {
	if i >= end {
		return end
	}
	switch tr.text(i) {
	case "*", "...", "<-", "~":
		return tr.typeSpanEnd(i+1, end)
	case "[":
		close := tr.matchSig(i)
		if close < 0 {
			return end
		}
		// Slice/array element, or a generic instantiation handled by
		// the identifier case below when it follows a name.
		return tr.typeSpanEnd(close+1, end)
	case "map":
		if tr.text(i+1) == "[" {
			if close := tr.matchSig(i + 1); close >= 0 {
				return tr.typeSpanEnd(close+1, end)
			}
		}
		return i + 1
	case "chan":
		j := i + 1
		if tr.text(j) == "<-" {
			j++
		}
		return tr.typeSpanEnd(j, end)
	case "func":
		j := i + 1
		if tr.text(j) == "(" {
			next, _ := tr.signatureSpanEnd(j, end)
			return next
		}
		return j
	case "interface", "struct":
		j := i + 1
		if tr.text(j) == "{" {
			if close := tr.matchSig(j); close >= 0 {
				return close + 1
			}
		}
		return j
	case "(":
		if close := tr.matchSig(i); close >= 0 {
			return close + 1
		}
		return end
	default:
		if tr.tok(i).kind != gkIdent {
			return i + 1
		}
		j := i + 1
		for tr.text(j) == "." && tr.tok(j+1).kind == gkIdent {
			j += 2
		}
		if tr.text(j) == "[" {
			if close := tr.matchSig(j); close >= 0 {
				j = close + 1
			}
		}
		if tr.text(j) == "?" {
			j++
		}
		// Constraint union: A | B
		if tr.text(j) == "|" {
			return tr.typeSpanEnd(j+1, end)
		}
		return j
	}
}

// signatureSpanEnd is typeSpanEnd for a parameter list plus result,
// without translating.
func (tr *gkTranslator) signatureSpanEnd(open, end int) (int, bool) {
	close := tr.matchSig(open)
	if close < 0 {
		return end, false
	}
	j := close + 1
	if tr.text(j) != ":" {
		return j, false
	}
	j++
	if tr.text(j) == "(" {
		if resultClose := tr.matchSig(j); resultClose >= 0 {
			return resultClose + 1, true
		}
		return end, true
	}
	return tr.typeSpanEnd(j, end), true
}

// translateType rewrites Gecko type spellings in sig range [start, end).
func (tr *gkTranslator) translateType(start, end int) {
	for i := start; i < end && tr.err == nil; {
		text := tr.text(i)
		switch {
		case text == "boolean" && tr.prevText(i) != ".":
			tr.fail(i, "boolean is not a type in Gecko: use bool")
			i++
		case text == "number" && tr.prevText(i) != ".":
			tr.tok(i).replace("float64")
			i++
		case text == "null" && tr.prevText(i) != ".":
			tr.tok(i).replace("nil")
			i++
		case text == "func" && tr.text(i+1) == "(":
			next, _ := tr.translateSignature(i+1, end, nil)
			i = next
		case text == "interface" && tr.text(i+1) == "{":
			close := tr.matchSig(i + 1)
			if close < 0 {
				return
			}
			tr.translateInterfaceSpecs(i+2, close)
			i = close + 1
		case text == "struct" && tr.text(i+1) == "{":
			close := tr.matchSig(i + 1)
			if close < 0 {
				return
			}
			tr.translateFieldSpecs(i+2, close)
			i = close + 1
		case text == "?":
			// Optional type T? is a nullable pointer *T.
			tr.tok(i).drop()
			if startTok := tr.optionalTypeStart(start, i); startTok >= 0 {
				tr.tok(startTok).prefix += "*"
			}
			i++
		case text == "=>":
			tr.unsupported(i, "arrow functions")
			i++
		default:
			i++
		}
	}
}

// optionalTypeStart finds where the type before a `?` at sig index q
// begins, so the pointer star lands in front of it.
func (tr *gkTranslator) optionalTypeStart(start, q int) int {
	i := q - 1
	if i < start {
		return -1
	}
	if tr.text(i) == "]" {
		// Generic instantiation: walk back over the brackets.
		depth := 0
		for i >= start {
			switch tr.text(i) {
			case "]":
				depth++
			case "[":
				depth--
				if depth == 0 {
					i--
					goto name
				}
			}
			i--
		}
		return -1
	}
name:
	for i-2 >= start && tr.text(i-1) == "." && tr.tok(i-2).kind == gkIdent {
		i -= 2
	}
	if i < start {
		return -1
	}
	return i
}

/**
 * translateVarConst handles var/const declarations. In a header
 * (for/if/switch initializer) the declaration becomes a short
 * declaration, which is the only spelling Go allows there.
 */
func (tr *gkTranslator) translateVarConst(i, end int, header bool) int {
	j := i + 1
	if tr.text(j) == "(" {
		close := tr.matchSig(j)
		if close < 0 {
			return end
		}
		for _, spec := range tr.splitSpecs(j+1, close) {
			tr.translateVarSpec(i, spec[0], spec[1], header)
		}
		return close + 1
	}
	specEnd := tr.specEnd(j, end)
	tr.translateVarSpec(i, j, specEnd, header)
	return specEnd
}

/**
 * translateVarSpec translates one `names [: Type] [= values]` spec.
 * kw is the sig index of the var/const keyword (for grouped specs it
 * is shared and only rewritten once, by the first spec).
 */
func (tr *gkTranslator) translateVarSpec(kw, start, end int, header bool) {
	eq := tr.findTop(start, end, "=")
	colon := tr.findTop(start, end, ":")
	headEnd := end
	if eq >= 0 {
		headEnd = eq
	}
	var names []int
	for k := start; k < headEnd; k++ {
		if colon >= 0 && k > colon {
			break
		}
		if tr.tok(k).kind == gkIdent {
			names = append(names, k)
		}
	}
	typ := ""
	if colon >= 0 {
		typeEnd := headEnd
		tr.tok(colon).drop()
		tr.translateType(colon+1, typeEnd)
		typ = strings.TrimSpace(tr.renderRange(colon+1, typeEnd))
	}
	for _, name := range names {
		tr.declare(tr.text(name), typ)
	}
	if header {
		// var x: T = v  ->  x := T(v);  var x = v -> x := v;
		// var x: T      ->  x := *new(T)
		tr.tok(kw).drop()
		if colon >= 0 {
			for k := colon; k < headEnd; k++ {
				tr.tok(k).drop()
			}
		}
		if eq >= 0 {
			tr.tok(eq).replace(":=")
			if typ != "" && len(names) == 1 {
				tr.tok(eq + 1).prefix += typ + "("
				tr.tok(end - 1).suffix += ")"
			} else if typ != "" {
				tr.unsupported(kw, "typed multi-name declarations in a loop/if header")
			}
		} else if typ != "" && len(names) == 1 {
			tr.tok(names[0]).suffix += " := *new(" + typ + ")"
		} else {
			tr.unsupported(kw, "uninitialized declarations in a loop/if header")
		}
	}
	if eq >= 0 {
		if tr.text(kw) == "const" && !header && tr.constIsRuntime(eq+1, end) {
			// A const with a runtime initializer is an immutable
			// binding in Gecko; Go spells that var.
			tr.tok(kw).replace("var")
		}
		tr.walk(eq+1, end)
	}
}

/**
 * constIsRuntime reports whether a const initializer is a runtime
 * value (a call, a template, a local variable) rather than a
 * compile-time constant.
 */
func (tr *gkTranslator) constIsRuntime(start, end int) bool {
	for i := start; i < end; i++ {
		tok := tr.tok(i)
		if tok.kind == gkString && strings.Contains(tok.text, "${") {
			return true
		}
		if tok.kind != gkIdent || tr.prevText(i) == "." {
			continue
		}
		if tr.localDeclared(tok.text) {
			return true
		}
		if tr.text(i+1) == "(" && !isTypeName(tok.text) && tok.text != "C" {
			return true
		}
		if (tok.text == "print" || tok.text == "println" || tok.text == "error") &&
			tr.text(i+1) == "(" {
			return true
		}
	}
	return false
}

// translateHeader handles if/for/while/switch parenthesized headers.
func (tr *gkTranslator) translateHeader(i, end int) int {
	kw := tr.text(i)
	j := i + 1
	if tr.text(j) != "(" {
		// switch/select without a header, or a bare switch { }.
		return j
	}
	close := tr.matchSig(j)
	if close < 0 {
		return end
	}
	tr.tok(j).drop()
	tr.tok(close).drop()
	if kw == "while" {
		tr.tok(i).replace("for")
	}
	parts := tr.splitTop(j+1, close, ";")
	// Empty header (a tagless switch): nothing to translate.
	if len(parts) == 1 && parts[0][0] >= parts[0][1] {
		return close + 1
	}
	var loopNames []string
	current := tr.scopes[len(tr.scopes)-1]
	preexisting := make(map[string]bool, len(current.names))
	for name := range current.names {
		preexisting[name] = true
	}
	if kw == "for" && len(parts) == 1 {
		loopNames = tr.translateForClause(parts[0][0], parts[0][1])
	} else {
		for idx, part := range parts {
			if part[0] >= part[1] {
				continue
			}
			if idx == 0 && len(parts) > 1 {
				loopNames = tr.translateInit(part[0], part[1])
			} else {
				tr.walk(part[0], part[1])
			}
		}
	}
	for _, name := range loopNames {
		if !preexisting[name] {
			delete(current.names, name)
			delete(current.types, name)
		}
	}
	if len(loopNames) > 0 || kw == "if" || kw == "switch" {
		pending := &gkPending{names: loopNames, types: make(map[string]string)}
		if kw == "if" && len(parts) > 1 {
			pending.ifInit = true
		}
		if len(loopNames) > 0 {
			tr.pending = pending
		}
	}
	return close + 1
}

// translateInit translates a for/if/switch initializer and returns the
// names it declares, for the body scope.
func (tr *gkTranslator) translateInit(start, end int) []string {
	if tr.text(start) == "var" || tr.text(start) == "const" {
		if tr.text(start) == "const" {
			tr.unsupported(start, "const in a loop/if header")
			return nil
		}
		before := len(tr.scopes[len(tr.scopes)-1].names)
		_ = before
		var names []string
		eq := tr.findTop(start, end, "=")
		colon := tr.findTop(start, end, ":")
		headEnd := end
		if eq >= 0 {
			headEnd = eq
		}
		for k := start + 1; k < headEnd; k++ {
			if colon >= 0 && k > colon {
				break
			}
			if tr.tok(k).kind == gkIdent {
				names = append(names, tr.text(k))
			}
		}
		tr.translateVarConst(start, end, true)
		return names
	}
	// Assignment to fresh names creates loop variables in Gecko.
	if eq := tr.findTop(start, end, "="); eq >= 0 {
		if names, fresh, ok := tr.assignmentTargets(start, eq); ok {
			if fresh {
				tr.tok(eq).replace(":=")
				for _, name := range names {
					tr.declare(name, "")
				}
				tr.walk(eq+1, end)
				return names
			}
			tr.walk(start, end)
			return nil
		}
	}
	tr.walk(start, end)
	return nil
}

/**
 * assignmentTargets analyzes `a, b = ...` targets in [start, eq):
 * the plain names, whether they are all fresh (to be declared), and
 * whether the target list is a plain name/selector list at all.
 */
func (tr *gkTranslator) assignmentTargets(start, eq int) (names []string, fresh bool, ok bool) {
	parts := tr.splitTop(start, eq, ",")
	declaredCount, freshCount := 0, 0
	for _, part := range parts {
		if part[0] >= part[1] {
			return nil, false, false
		}
		if part[1]-part[0] == 1 && tr.tok(part[0]).kind == gkIdent {
			name := tr.text(part[0])
			if name == "_" {
				declaredCount++
				continue
			}
			names = append(names, name)
			if tr.declared(name) {
				declaredCount++
			} else {
				freshCount++
			}
			continue
		}
		// Selector/index target: it already exists.
		declaredCount++
	}
	if freshCount > 0 && declaredCount > 0 {
		tr.unsupported(start, "a header that creates some variables and reuses others; declare the new ones before the loop")
		return names, false, true
	}
	return names, freshCount > 0, true
}

// translateForClause handles the single-part for forms: range, of, in
// and the plain condition form. It returns declared loop names.
func (tr *gkTranslator) translateForClause(start, end int) []string {
	// for (var v of xs), for (var k, v of xs), for (var v = range ch)
	hasVar := false
	if tr.text(start) == "var" {
		hasVar = true
		tr.tok(start).drop()
		start++
	}
	// Range form: targets = range collection
	if eq := tr.findTop(start, end, "="); eq >= 0 && tr.text(eq+1) == "range" {
		names, fresh, _ := tr.assignmentTargets(start, eq)
		if hasVar || fresh {
			tr.tok(eq).replace(":=")
			for _, name := range names {
				tr.declare(name, "")
			}
		}
		tr.walk(eq+2, end)
		if hasVar || fresh {
			return names
		}
		return nil
	}
	// of/in forms: target of collection, target in collection, and
	// the pair form key, value of collection.
	for i := start; i < end; i++ {
		if (tr.text(i) == "of" || tr.text(i) == "in") && tr.tok(i).kind == gkIdent &&
			i > start && tr.prevText(i) != "." {
			if len(tr.splitTop(start, i, ",")) == 2 {
				if tr.text(i) == "in" {
					tr.unsupported(i, "for (key, value in xs); use 'for (key, value of xs)' to bind both")
					return nil
				}
				names, fresh, _ := tr.assignmentTargets(start, i)
				op := " = range"
				if hasVar || fresh {
					op = " := range"
					for _, name := range names {
						tr.declare(name, "")
					}
				}
				tr.tok(i).replace(op)
				tr.walk(i+1, end)
				if hasVar || fresh {
					return names
				}
				return nil
			}
			target := start
			name := tr.text(target)
			fresh := hasVar || (tr.tok(target).kind == gkIdent && name != "_" && !tr.declared(name))
			op := " = range"
			if fresh {
				op = " := range"
				tr.declare(name, "")
			}
			if tr.text(i) == "of" {
				tr.tok(target).prefix += "_, "
			}
			tr.tok(i).replace(op)
			tr.walk(i+1, end)
			if fresh && name != "_" {
				return []string{name}
			}
			return nil
		}
	}
	if hasVar {
		tr.unsupported(start, "var in a condition-only for header")
	}
	tr.walk(start, end)
	return nil
}

// callArgs splits a call's argument list at sig index open.
func (tr *gkTranslator) callArgs(open, end int) ([][2]int, int) {
	close := tr.matchSig(open)
	if close < 0 || close > end {
		return nil, end
	}
	if open+1 >= close {
		return nil, close
	}
	return tr.splitTop(open+1, close, ","), close
}

/**
 * translatePrint lowers statement-position print/println to fmt.
 * The writer form is recognized for os.Stdout/os.Stderr; any other
 * first argument is a value, as in the common cgo wrapper case.
 */
func (tr *gkTranslator) translatePrint(i, end int) int {
	name := tr.text(i)
	if tr.text(i+1) != "(" || tr.localDeclared(name) || tr.pkgNames[name] {
		return i + 1
	}
	prev := tr.prevText(i)
	switch prev {
	case "=", ":=", "(", ",", "return", ":", "+", "-", "*", "/", "%",
		"&&", "||", "!", "<", ">", "<=", ">=", "==", "!=", "[", "case":
		tr.unsupported(i, name+"() as a value; use it as a statement in the cgo file")
		return i + 1
	}
	args, close := tr.callArgs(i+1, end)
	tr.needFmt = true
	fn := "Print"
	if name == "println" {
		fn = "Println"
	}
	if len(args) > 0 && tr.isStdWriter(args[0]) {
		tr.tok(i).replace(tr.fmtName() + ".F" + fn)
	} else {
		tr.tok(i).replace(tr.fmtName() + "." + fn)
	}
	for _, arg := range args {
		tr.walk(arg[0], arg[1])
	}
	return close + 1
}

func (tr *gkTranslator) isStdWriter(arg [2]int) bool {
	if arg[1]-arg[0] != 3 {
		return false
	}
	osName := tr.importLocal("os")
	return osName != "" && tr.text(arg[0]) == osName && tr.text(arg[0]+1) == "." &&
		(tr.text(arg[0]+2) == "Stdout" || tr.text(arg[0]+2) == "Stderr")
}

func (tr *gkTranslator) importLocal(path string) string {
	for local, imported := range tr.imports {
		if imported == path {
			return local
		}
	}
	return ""
}

func (tr *gkTranslator) fmtName() string {
	if local := tr.importLocal("fmt"); local != "" {
		return local
	}
	if tr.pkgNames["fmt"] || tr.declared("fmt") {
		return "gkfmt"
	}
	return "fmt"
}

func (tr *gkTranslator) errorsName() string {
	if local := tr.importLocal("errors"); local != "" {
		return local
	}
	if tr.pkgNames["errors"] || tr.declared("errors") {
		return "gkerrors"
	}
	return "errors"
}

func (tr *gkTranslator) strconvName() string {
	if local := tr.importLocal("strconv"); local != "" {
		return local
	}
	if tr.pkgNames["strconv"] || tr.declared("strconv") {
		return "gkstrconv"
	}
	return "strconv"
}

// translateQuote lowers quote(x) to strconv.Quote(x).
func (tr *gkTranslator) translateQuote(i, end int) int {
	if tr.text(i+1) != "(" || tr.localDeclared("quote") || tr.pkgNames["quote"] {
		return i + 1
	}
	args, close := tr.callArgs(i+1, end)
	tr.needStrconv = true
	tr.tok(i).replace(tr.strconvName() + ".Quote")
	for _, arg := range args {
		tr.walk(arg[0], arg[1])
	}
	return close + 1
}

/**
 * translateErrorCall lowers the error(...) constructor: a message
 * becomes errors.New, a message with causes becomes fmt.Errorf with
 * %w wrapping, and error(err)/error(null) stay the value itself.
 */
func (tr *gkTranslator) translateErrorCall(i, end int) int {
	if tr.text(i+1) != "(" || tr.localDeclared("error") || tr.pkgNames["error"] {
		return i + 1
	}
	args, close := tr.callArgs(i+1, end)
	if len(args) == 0 {
		tr.unsupported(i, "error() with no message")
		return close + 1
	}
	first := args[0]
	isMessage := false
	if first[1]-first[0] == 1 {
		tok := tr.tok(first[0])
		if tok.kind == gkString || tok.text == "null" {
			isMessage = tok.kind == gkString
		} else if tr.varType(tok.text) == "string" {
			isMessage = true
		}
	} else if tr.findTop(first[0], first[1], "+") >= 0 {
		isMessage = true
	}
	if len(args) == 1 && !isMessage {
		// error(err) is err; error(null) is nil.
		tr.tok(i).drop()
		tr.tok(i + 1).drop()
		tr.tok(close).drop()
		tr.walk(first[0], first[1])
		return close + 1
	}
	if len(args) == 1 {
		tr.needErrors = true
		tr.tok(i).replace(tr.errorsName() + ".New")
	} else {
		tr.needFmt = true
		tr.tok(i).replace(tr.fmtName() + ".Errorf")
		format := "%s" + strings.Repeat(": %w", len(args)-1)
		tr.tok(i + 1).suffix += strconv.Quote(format) + ", "
	}
	for _, arg := range args {
		tr.walk(arg[0], arg[1])
	}
	return close + 1
}

// translateTemplate lowers a template string to concatenation with
// fmt.Sprint for each interpolation, on the same line.
func (tr *gkTranslator) translateTemplate(i int) {
	tok := tr.tok(i)
	text := tok.text
	inner := text[1 : len(text)-1]
	var b strings.Builder
	rest := inner
	first := true
	for {
		idx := strings.Index(rest, "${")
		if idx < 0 {
			break
		}
		if idx > 0 {
			if !first {
				b.WriteString(" + ")
			}
			b.WriteString(strconv.Quote(rest[:idx]))
			first = false
		}
		end := scanGeckoInterpolation([]byte(rest), idx+2)
		expr := rest[idx+2 : end-1]
		if spec := templateFormatSpec(expr); spec != "" {
			tr.unsupported(i, "template format specs (${x:"+spec+"})")
			return
		}
		translated, err := tr.translateFragment(expr)
		if err != nil {
			tr.err = err
			return
		}
		if !first {
			b.WriteString(" + ")
		}
		tr.needFmt = true
		b.WriteString(tr.fmtName() + ".Sprint(" + translated + ")")
		first = false
		rest = rest[end:]
	}
	if rest != "" || first {
		if !first {
			b.WriteString(" + ")
		}
		b.WriteString(strconv.Quote(rest))
	}
	tok.replace(b.String())
}

// templateFormatSpec returns the format spec of an interpolation, if
// it carries one at nesting depth zero.
func templateFormatSpec(expr string) string {
	depth := 0
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ':':
			if depth == 0 {
				// A slice colon or a case colon is not a spec; a
				// spec starts with a flag, digit, dot or verb.
				rest := strings.TrimSpace(expr[i+1:])
				if rest != "" && strings.ContainsRune("+-# 0123456789.vVqQsSdTbBoOxXfFeEgGcCUp%", rune(rest[0])) {
					return rest
				}
				return ""
			}
		case '"', '\'', '`':
			quote := expr[i]
			i++
			for i < len(expr) && expr[i] != quote {
				if expr[i] == '\\' {
					i++
				}
				i++
			}
		}
	}
	return ""
}

// translateFragment translates an interpolation expression with the
// current scope and imports.
func (tr *gkTranslator) translateFragment(expr string) (string, error) {
	sub := &gkTranslator{
		file: tr.file, base: tr.base, importPath: tr.importPath,
		src: []byte(expr), toks: lexGecko([]byte(expr)),
		pkgNames: tr.pkgNames, imports: tr.imports, pkgNameTok: -1,
		scopes: tr.scopes, depth: tr.depth, funcStack: tr.funcStack,
		diagFile: tr.diagFile, lineDelta: tr.lineDelta,
	}
	for idx, tok := range sub.toks {
		if tok.kind != gkComment {
			sub.sig = append(sub.sig, idx)
		}
	}
	sub.walk(0, len(sub.sig))
	if sub.err != nil {
		return "", sub.err
	}
	tr.needFmt = tr.needFmt || sub.needFmt
	tr.needErrors = tr.needErrors || sub.needErrors
	tr.needStrconv = tr.needStrconv || sub.needStrconv
	return strings.TrimSpace(string(sub.render())), nil
}

// injectImports adds the fmt/errors/strconv imports the lowering
// needs, on the package clause line so line numbers do not move.
func (tr *gkTranslator) injectImports() error {
	var inject []string
	add := func(need bool, path, local string) error {
		if !need || tr.importLocal(path) != "" {
			return nil
		}
		if tr.importPath == path {
			return fmt.Errorf("%s: native print/template/error lowering needs the %s package, which this package cannot import; move it to a non-cgo .gk file in the same package", tr.base, path)
		}
		if local == path[strings.LastIndex(path, "/")+1:] {
			inject = append(inject, fmt.Sprintf("import %q", path))
		} else {
			inject = append(inject, fmt.Sprintf("import %s %q", local, path))
		}
		return nil
	}
	if err := add(tr.needFmt, "fmt", tr.fmtName()); err != nil {
		return err
	}
	if err := add(tr.needErrors, "errors", tr.errorsName()); err != nil {
		return err
	}
	if err := add(tr.needStrconv, "strconv", tr.strconvName()); err != nil {
		return err
	}
	if len(inject) == 0 {
		return nil
	}
	if tr.pkgNameTok < 0 {
		return fmt.Errorf("%s: no package clause found", tr.base)
	}
	tr.tok(tr.pkgNameTok).suffix += "; " + strings.Join(inject, "; ")
	return nil
}
