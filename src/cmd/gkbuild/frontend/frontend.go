// Package frontend tokenizes, parses, formats and emits Gecko sources.
// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package frontend

/**
 * This file is the first Gecko-native frontend. It tokenizes and parses .gk
 * sources with Gecko's mandatory-parenthesis grammar and builds a Gecko AST.
 * The backing Go toolchain is not involved in parsing or printing.
 */

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"gecko/cmd/gkbuild/syntax"
)

type gkTokenKind int

const (
	gkTokenIdent gkTokenKind = iota
	gkTokenNumber
	gkTokenString
	gkTokenChar
	gkTokenPunct
	gkTokenComment
	gkTokenNewline
	gkTokenEOF
)

type gkToken struct {
	kind       gkTokenKind
	text       string
	line, col  int
	offset, end int
}

type gkError struct {
	file      string
	line, col int
	msg       string
	src       []byte
	start, end int
}

const (
	gkColorReset         = "\x1b[0m"
	gkColorBold          = "\x1b[1m"
	gkColorDim           = "\x1b[2m"
	gkColorUnderline     = "\x1b[4m"
	gkColorRed           = "\x1b[31m"
	gkColorGreen         = "\x1b[32m"
	gkColorYellow        = "\x1b[33m"
	gkColorMagenta       = "\x1b[35m"
	gkColorCyan          = "\x1b[36m"
	gkColorGray          = "\x1b[90m"
	gkColorBrightRed     = "\x1b[91m"
	gkColorBrightGreen   = "\x1b[92m"
	gkColorBrightYellow  = "\x1b[93m"
	gkColorBrightBlue    = "\x1b[94m"
	gkColorBrightMagenta = "\x1b[95m"
	gkColorBrightCyan    = "\x1b[96m"
)

// Error keeps the message on one line and the location on one pointer line.
// Neither the path nor the message is repeated below the source frame.
func (e *gkError) Error() string {
	label, detail := gkErrorLabel(e.msg)
	labelColor := gkColorBold + gkColorBrightMagenta
	if label == "error" {
		labelColor = gkColorBold + gkColorBrightRed
	}
	head := gkPaint(labelColor, label) + ": " + gkPaintMessage(detail)
	snippet := e.snippet()
	if snippet == "" {
		if e.file == "" || e.line <= 0 {
			return head
		}
		return head + "\n" + gkLocation(e.file, e.line, e.col)
	}
	return head + "\n" + snippet
}

// ErrorPrefix returns the CLI error label with the shared color switches
// applied. Keeping it here avoids a second copy of the GECKO_COLOR rules.
func ErrorPrefix() string {
	return gkPaint(gkColorBold+gkColorRed, "gecko:")
}

// gkErrorLabel lifts a typed exception name out of the message so the name is
// shown once as a colored label instead of repeated after the source frame.
func gkErrorLabel(msg string) (label, detail string) {
	for _, prefix := range []string{"TypeError: ", "SyntaxError: "} {
		if strings.HasPrefix(msg, prefix) {
			return strings.TrimSuffix(prefix, ": "), strings.TrimPrefix(msg, prefix)
		}
	}
	return "error", msg
}

// gkPaintMessage colors actionable hints and quoted tokens in the single
// message line. Plain output is unaffected because gkPaint is a no-op there.
func gkPaintMessage(msg string) string {
	if !gkUseColor() || msg == "" {
		return msg
	}
	var out strings.Builder
	for i := 0; i < len(msg); {
		if strings.HasPrefix(msg[i:], "use ") && (i == 0 || msg[i-1] == ' ') {
			out.WriteString(gkPaint(gkColorBrightGreen, msg[i:]))
			break
		}
		c := msg[i]
		if c == '\'' || c == '"' || c == '`' {
			j := i + 1
			for j < len(msg) {
				if msg[j] == '\\' && c != '`' && j+1 < len(msg) {
					j += 2
					continue
				}
				if msg[j] == c {
					j++
					break
				}
				j++
			}
			out.WriteString(gkPaint(gkColorBrightYellow, msg[i:j]))
			i = j
			continue
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}

// gkDisplayPath shortens an absolute source path to the current working
// directory. The pointer stays precise without repeating a long path.
func gkDisplayPath(file string) string {
	if file == "" {
		return "<source>"
	}
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, file); err == nil && rel != "" {
			return filepath.ToSlash(rel)
		}
	}
	return file
}

func gkLocation(file string, line, col int) string {
	return "  " + gkPaint(gkColorBrightCyan, "-->") + " " +
		gkPaint(gkColorUnderline+gkColorCyan, gkDisplayPath(file)) + ":" +
		gkPaint(gkColorBrightYellow, strconv.Itoa(line)) + ":" +
		gkPaint(gkColorBrightYellow, strconv.Itoa(col))
}

/**
 * snippet renders a numbered source frame with a caret under the offending
 * token range. Error puts the message in its headline and the path, line and
 * column in this pointer, so neither detail needs to be repeated below.
 */
func (e *gkError) snippet() string {
	if len(e.src) == 0 || e.line <= 0 {
		return ""
	}
	lineStart, lineEnd := gkLineBounds(e.src, e.line)
	if lineStart < 0 {
		return ""
	}
	start, end := e.start, e.end
	if start < lineStart || start > lineEnd {
		start = lineStart + e.col - 1
	}
	if end <= start || end > lineEnd {
		end = start + 1
	}
	if start < lineStart {
		start = lineStart
	}
	if end > lineEnd {
		end = lineEnd
	}

	displayLine := gkExpandTabs(string(e.src[lineStart:lineEnd]))
	startCol := gkDisplayWidth(gkExpandTabs(string(e.src[lineStart:start])))
	endCol := gkDisplayWidth(gkExpandTabs(string(e.src[lineStart:end])))
	if endCol <= startCol {
		endCol = startCol + 1
	}
	before := gkRuneSlice(displayLine, 0, startCol)
	mark := gkRuneSlice(displayLine, startCol, endCol)
	after := gkRuneSlice(displayLine, endCol, gkDisplayWidth(displayLine))

	first := e.line - 2
	if first < 1 {
		first = 1
	}
	last := e.line + 2
	if total := gkLineCount(e.src); last > total {
		last = total
	}
	width := 2
	for n := first; n <= last; n++ {
		if len(strconv.Itoa(n)) > width {
			width = len(strconv.Itoa(n))
		}
	}

	var out strings.Builder
	out.WriteString(gkLocation(e.file, e.line, e.col))
	out.WriteString("\n" + gkEmptyGutter(width))
	for n := first; n <= last; n++ {
		nStart, nEnd := gkLineBounds(e.src, n)
		if nStart < 0 {
			continue
		}
		text := gkExpandTabs(string(e.src[nStart:nEnd]))
		marker := "  "
		number := gkPaint(gkColorDim, gkPaddedLine(n, width))
		if n == e.line {
			marker = gkPaint(gkColorBold+gkColorBrightRed, "> ")
			number = gkPaint(gkColorBold+gkColorBrightRed, gkPaddedLine(n, width))
			if gkLineLooksLikeComment(displayLine) {
				text = gkPaint(gkColorGreen, before) +
					gkPaint(gkColorBold+gkColorRed, mark) + gkPaint(gkColorGreen, after)
			} else {
				text = gkHighlightGecko(before) +
					gkPaint(gkColorBold+gkColorRed, mark) + gkHighlightGecko(after)
			}
		} else {
			text = gkHighlightGecko(text)
		}
		out.WriteString("\n" + marker + number +
			" " + gkPaint(gkColorDim, "|") + " " + text)
		if n == e.line {
			out.WriteString("\n" + gkEmptyGutter(width) + " " +
				strings.Repeat(" ", startCol) +
				gkPaint(gkColorBold+gkColorBrightRed, strings.Repeat("^", endCol-startCol)))
		}
	}
	out.WriteString("\n" + gkEmptyGutter(width))
	return out.String()
}

func gkEmptyGutter(width int) string {
	return "  " + strings.Repeat(" ", width) + " " + gkPaint(gkColorDim, "|")
}

func gkPaddedLine(n, width int) string {
	return fmt.Sprintf("%0*d", width, n)
}

func gkLineCount(src []byte) int {
	if len(src) == 0 {
		return 1
	}
	count := 1
	for _, b := range src {
		if b == '\n' {
			count++
		}
	}
	return count
}

func gkRuneSlice(text string, from, to int) string {
	runes := []rune(text)
	if from < 0 {
		from = 0
	}
	if to > len(runes) {
		to = len(runes)
	}
	if from >= to {
		return ""
	}
	return string(runes[from:to])
}

func gkLineLooksLikeComment(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") ||
		strings.HasPrefix(trimmed, "*")
}

// gkHighlightGecko adds lightweight syntax colors to a diagnostic preview.
// It never changes the source text, only the ANSI wrapping around tokens.
func gkHighlightGecko(line string) string {
	if !gkUseColor() || line == "" {
		return line
	}
	if gkLineLooksLikeComment(line) {
		return gkPaint(gkColorGreen, line)
	}
	var out strings.Builder
	for i := 0; i < len(line); {
		rest := line[i:]
		if strings.HasPrefix(rest, "//") || strings.HasPrefix(rest, "/*") {
			out.WriteString(gkPaint(gkColorGreen, rest))
			break
		}
		c := line[i]
		if c == '"' || c == '`' || c == '\'' {
			j := i + 1
			for j < len(line) {
				if line[j] == '\\' && c != '`' && j+1 < len(line) {
					j += 2
					continue
				}
				if line[j] == c {
					j++
					break
				}
				j++
			}
			out.WriteString(gkPaint(gkColorYellow, line[i:j]))
			i = j
			continue
		}
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < len(line) && gkIsHighlightWordByte(line[j]) {
				j++
			}
			out.WriteString(gkPaint(gkColorBrightCyan, line[i:j]))
			i = j
			continue
		}
		if gkIsHighlightIdentStart(c) {
			j := i + 1
			for j < len(line) && gkIsHighlightWordByte(line[j]) {
				j++
			}
			word := line[i:j]
			if color := gkGeckoWordColor(word); color != "" {
				out.WriteString(gkPaint(color, word))
			} else {
				out.WriteString(word)
			}
			i = j
			continue
		}
		if strings.ContainsRune("{}()[];,:=+-*/<>!&|?.", rune(c)) {
			out.WriteString(gkPaint(gkColorGray, string(c)))
		} else {
			out.WriteByte(c)
		}
		i++
	}
	return out.String()
}

func gkIsHighlightIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func gkIsHighlightWordByte(c byte) bool {
	return gkIsHighlightIdentStart(c) || (c >= '0' && c <= '9')
}

func gkGeckoWordColor(word string) string {
	switch word {
	case "package", "import", "from", "var", "const", "func", "return", "if", "else",
		"for", "while", "switch", "case", "default", "class", "constructor",
		"interface", "export", "new", "this", "extends", "super", "try", "catch",
		"finally", "throw", "go", "defer", "select", "break", "continue", "type",
		"public", "private", "protected", "readonly": {
		return gkColorBrightBlue
	}
	case "string", "number", "int", "boolean", "byte", "float", "float64", "rune",
		"error", "any", "void", "true", "false", "nil", "null": {
		return gkColorBrightCyan
	}
	case "print", "println", "quote", "input", "len", "append", "make", "delete", "cap": {
		return gkColorBrightYellow
	}
	}
	return ""
}

// gkOffsetAt maps a 1-based line and column to a source byte offset so
// translated errors can keep the original source in their diagnostic frame.
func gkOffsetAt(src []byte, line, col int) int {
	start, end := gkLineBounds(src, line)
	if start < 0 {
		return 0
	}
	offset := start + col - 1
	if offset > end {
		offset = end
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

func gkLineBounds(src []byte, line int) (start, end int) {
	if line <= 0 {
		return -1, -1
	}
	cur, start := 1, 0
	for i := 0; i <= len(src); i++ {
		if i < len(src) && src[i] != '\n' {
			continue
		}
		if cur == line {
			end = i
			if end > start && src[end-1] == '\r' {
				end--
			}
			return start, end
		}
		cur++
		start = i + 1
	}
	return -1, -1
}

// gkExpandTabs gives tab-indented source a stable visual width for carets.
func gkExpandTabs(text string) string {
	if !strings.Contains(text, "\t") {
		return text
	}
	var out strings.Builder
	col := 0
	for _, r := range text {
		if r == '\t' {
			n := 4 - col%4
			out.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		out.WriteRune(r)
		col++
	}
	return out.String()
}

func gkDisplayWidth(text string) int {
	return len([]rune(text))
}

func gkPaint(code, text string) string {
	if !gkUseColor() {
		return text
	}
	return code + text + gkColorReset
}

// gkUseColor mirrors gpm's color switches: GECKO_COLOR forces a mode, NO_COLOR
// disables it, FORCE_COLOR enables it, and a TTY stderr enables it by default.
func gkUseColor() bool {
	switch strings.ToLower(os.Getenv("GECKO_COLOR")) {
	case "always", "1", "true": {
		return true
	}
	case "never", "0", "false": {
		return false
	}
	}
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if v := os.Getenv("FORCE_COLOR"); v != "" && v != "0" {
		return true
	}
	info, err := os.Stderr.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return strings.ToLower(os.Getenv("TERM")) != "dumb"
}

/**
 * GkDoc is Gecko's TSDoc-style documentation comment. A leading doc-comment
 * block is kept as a normal comment token, but the frontend also understands
 * its tags so documentation can be checked against the declaration it describes.
 */
type gkGkDocTag struct {
	tag                    string
	typeText               string
	name                   string
	desc                   string
	tagStart, tagEnd       int
	typeStart, typeEnd     int
	nameStart, nameEnd     int
}

func gkIsGkDocComment(tok gkToken) bool {
	if tok.kind != gkTokenComment {
		return false
	}
	text := tok.text
	return len(text) >= 4 && strings.HasPrefix(text, "/**") && strings.HasSuffix(text, "*/")
}

func gkIsGkDocSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r'
}

func gkParseGkDoc(tok gkToken) []gkGkDocTag {
	tags := []gkGkDocTag{}
	if !gkIsGkDocComment(tok) {
		return tags
	}
	text := tok.text
	body := text[3 : len(text)-2]
	lineOffset := 0
	for lineOffset < len(body) {
		lineEnd := strings.IndexByte(body[lineOffset:], '\n')
		if lineEnd < 0 {
			lineEnd = len(body)
		} else {
			lineEnd += lineOffset
		}
		tags = append(tags, gkParseGkDocLine(tok, body[lineOffset:lineEnd], 3+lineOffset)...)
		lineOffset = lineEnd + 1
	}
	return tags
}

func gkParseGkDocLine(tok gkToken, line string, lineOffset int) []gkGkDocTag {
	tags := []gkGkDocTag{}
	at := strings.IndexByte(line, '@')
	if at < 0 {
		return tags
	}
	prefix := strings.TrimSpace(line[:at])
	if prefix != "" && prefix != "*" {
		return tags
	}
	rest := line[at+1:]
	tagLen := 0
	for tagLen < len(rest) && !gkIsGkDocSpace(rest[tagLen]) && rest[tagLen] != ':' {
		tagLen++
	}
	if tagLen == 0 {
		return tags
	}
	base := tok.offset + lineOffset + at + 1
	tag := gkGkDocTag{tag: rest[:tagLen], tagStart: base, tagEnd: base + tagLen}
	pos := tagLen
	if pos < len(rest) && rest[pos] == ':' {
		pos++
	}
	for pos < len(rest) && gkIsGkDocSpace(rest[pos]) {
		pos++
	}
	if pos < len(rest) && rest[pos] == '{' {
		close := strings.IndexByte(rest[pos:], '}')
		if close >= 0 {
			close += pos
			rawType := rest[pos+1 : close]
			tag.typeText = strings.TrimSpace(rawType)
			lead := len(rawType) - len(strings.TrimLeft(rawType, " \t\r"))
			tag.typeStart = base + pos + 1 + lead
			tag.typeEnd = tag.typeStart + len(tag.typeText)
			pos = close + 1
			for pos < len(rest) && gkIsGkDocSpace(rest[pos]) {
				pos++
			}
		}
	}
	if tag.tag == "param" {
		nameStart := pos
		for pos < len(rest) && !gkIsGkDocSpace(rest[pos]) && rest[pos] != '-' {
			pos++
		}
		tag.name = rest[nameStart:pos]
		tag.nameStart = base + nameStart
		tag.nameEnd = base + pos
		for pos < len(rest) && gkIsGkDocSpace(rest[pos]) {
			pos++
		}
		if pos < len(rest) && rest[pos] == '-' {
			pos++
			for pos < len(rest) && gkIsGkDocSpace(rest[pos]) {
				pos++
			}
			tag.desc = strings.TrimSpace(rest[pos:])
		}
	}
	tags = append(tags, tag)
	return tags
}

func gkIsKnownGkDocTypeWord(word string, declared map[string]bool) bool {
	switch word {
	case "String", "string", "Number", "number", "float", "float32", "float64",
		"Int", "int", "int8", "int16", "int32", "int64", "uint", "uint8",
		"uint16", "uint32", "uint64", "uintptr", "Boolean", "boolean", "bool",
		"Byte", "byte", "rune", "Any", "any", "error", "complex64", "complex128",
		"map", "chan", "func", "interface": {
		return true
	}
	}
	return declared[word]
}

func gkIsValidGkDocType(tokens []gkToken, declared map[string]bool) bool {
	identifiers := 0
	for i, tok := range tokens {
		if gkIsTriviaToken(tok) {
			continue
		}
		if tok.kind != gkTokenIdent {
			continue
		}
		identifiers++
		if gkIsKnownGkDocTypeWord(tok.text, declared) {
			continue
		}
		prevDot := i > 0 && gkIsPunctToken(tokens[i-1], ".")
		nextDot := i+1 < len(tokens) && gkIsPunctToken(tokens[i+1], ".")
		if prevDot || nextDot {
			continue
		}
		return false
	}
	return identifiers > 0
}

func gkMapGkDocType(text string, declared map[string]bool) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	tokens := gkTokenize([]byte(text))
	if !gkIsValidGkDocType(tokens, declared) {
		return ""
	}
	return gkMapTypeTokens(tokens)
}

func gkCollectTypeNames(tokens []gkToken) map[string]bool {
	names := map[string]bool{}
	for i, tok := range tokens {
		if tok.kind != gkTokenIdent ||
			(tok.text != "type" && tok.text != "interface" && tok.text != "class") {
			continue
		}
		j := gkSkipTriviaIndex(tokens, i+1)
		if j < len(tokens) && tokens[j].kind == gkTokenIdent {
			names[tokens[j].text] = true
		}
	}
	return names
}

type gkLexer struct {
	src        []byte
	i, line, col int
}

func gkNewLexer(src []byte) *gkLexer {
	return &gkLexer{src: src, line: 1, col: 1}
}

func (l *gkLexer) peek(n int) byte {
	if l.i+n >= len(l.src) {
		return 0
	}
	return l.src[l.i+n]
}

func (l *gkLexer) bump() byte {
	c := l.src[l.i]
	l.i++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *gkLexer) next() gkToken {
	for l.i < len(l.src) {
		c := l.peek(0)
		if c == ' ' || c == '\t' || c == '\r' {
			l.bump()
			continue
		}
		if c == '/' && l.peek(1) == '/' {
			start, line, col := l.i, l.line, l.col
			for l.i < len(l.src) && l.peek(0) != '\n' {
				l.bump()
			}
			return gkToken{kind: gkTokenComment, text: string(l.src[start:l.i]), line: line, col: col, offset: start, end: l.i}
		}
		if c == '/' && l.peek(1) == '*' {
			start, line, col := l.i, l.line, l.col
			l.bump()
			l.bump()
			for l.i < len(l.src) {
				if l.peek(0) == '*' && l.peek(1) == '/' {
					l.bump()
					l.bump()
					break
				}
				l.bump()
			}
			return gkToken{kind: gkTokenComment, text: string(l.src[start:l.i]), line: line, col: col, offset: start, end: l.i}
		}
		break
	}
	if l.i >= len(l.src) {
		return gkToken{kind: gkTokenEOF, text: "", line: l.line, col: l.col, offset: l.i, end: l.i}
	}
	start, line, col := l.i, l.line, l.col
	c := l.peek(0)
	if c == '\n' {
		l.bump()
		return gkToken{kind: gkTokenNewline, text: "\n", line: line, col: col, offset: start, end: l.i}
	}
	if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		for l.i < len(l.src) {
			d := l.peek(0)
			if d == '_' || (d >= 'a' && d <= 'z') || (d >= 'A' && d <= 'Z') || (d >= '0' && d <= '9') {
				l.bump()
				continue
			}
			break
		}
		return gkToken{kind: gkTokenIdent, text: string(l.src[start:l.i]), line: line, col: col, offset: start, end: l.i}
	}
	if c >= '0' && c <= '9' {
		for l.i < len(l.src) {
			d := l.peek(0)
			if (d >= '0' && d <= '9') || (d >= 'a' && d <= 'f') || (d >= 'A' && d <= 'F') || d == 'x' || d == 'X' || d == '_' || d == '.' {
				l.bump()
				continue
			}
			break
		}
		return gkToken{kind: gkTokenNumber, text: string(l.src[start:l.i]), line: line, col: col, offset: start, end: l.i}
	}
	if c == '"' || c == '`' || c == '\'' {
		quote := c
		l.bump()
		for l.i < len(l.src) {
			if quote != '`' && l.peek(0) == '\\' {
				l.bump()
				if l.i < len(l.src) {
					l.bump()
				}
				continue
			}
			if l.peek(0) == quote {
				l.bump()
				break
			}
			if quote != '`' && l.peek(0) == '\n' {
				break
			}
			l.bump()
		}
		kind := gkTokenString
		if quote == '\'' {
			kind = gkTokenChar
		}
		return gkToken{kind: kind, text: string(l.src[start:l.i]), line: line, col: col, offset: start, end: l.i}
	}
	if c == '=' && l.peek(1) == '>' {
		l.bump()
		l.bump()
		return gkToken{kind: gkTokenPunct, text: "=>", line: line, col: col, offset: start, end: l.i}
	}
	l.bump()
	return gkToken{kind: gkTokenPunct, text: string(l.src[start:l.i]), line: line, col: col, offset: start, end: l.i}
}

// --- AST -----------------------------------------------------------------

type gkStmt interface {
	gkStmtNode()
}

type gkDeclKind int

const (
	gkDeclRaw gkDeclKind = iota
	gkDeclFunc
	gkDeclExport
	gkDeclInterface
	gkDeclClass
)

type File struct {
	file  string
	src   []byte
	typed bool
	decls []gkDecl
}

type gkDecl struct {
	kind         gkDeclKind
	header       []gkToken
	body         *gkBlock
	raw          []gkToken
	doc          []gkToken
	docParamTypes map[string]string
	exp          *gkExport
	iface        *gkInterface
	class        *gkClass
}

type gkExport struct {
	names  []string
	tokens []gkToken
}

type gkField struct {
	name       string
	typeTokens []gkToken
}

type gkInterface struct {
	name       string
	typeParams []gkParam
	fields     []gkField
}

type gkParam struct {
	name       string
	typeTokens []gkToken
	property   bool
}

type gkMethod struct {
	name          string
	params        []gkParam
	resultTokens  []gkToken
	body          *gkBlock
	doc           []gkToken
	docParamTypes map[string]string
	ctor          bool
}

type gkClass struct {
	name    string
	parent  string
	methods []*gkMethod
	fields  []gkField
}

// NameMap translates Gecko identifiers to their backing Go names. A
// declaration is lowercase in Go until an export statement promotes it.
type NameMap struct {
	toGo    map[string]string
	exports map[string]string
	classes map[string]*gkClass
}

func gkTitle(name string) string {
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func gkLowerFirst(name string) string {
	if name == "" {
		return name
	}
	return strings.ToLower(name[:1]) + name[1:]
}

// gkSafeGoName keeps a private Gecko name from colliding with Go keywords or
// starting with a digit. The Gecko spelling is preserved everywhere else.
func gkSafeGoName(name string) string {
	if name == "" {
		return name
	}
	keyword := false
	switch name {
	case "break", "default", "func", "interface", "select", "case", "defer",
		"go", "map", "struct", "chan", "else", "goto", "package", "switch",
		"const", "fallthrough", "if", "range", "type", "continue", "for",
		"import", "return", "var": {
		keyword = true
	}
	}
	if keyword || (name[0] >= '0' && name[0] <= '9') {
		return "_" + name
	}
	return name
}

func (m *NameMap) goName(name string) string {
	if m == nil {
		return name
	}
	if goName, ok := m.toGo[name]; ok {
		return goName
	}
	return name
}

// gkIsVoidResult reports an explicit Gecko void result annotation, which
// lowers to no Go result at all.
func gkIsVoidResult(tokens []gkToken) bool {
	count := 0
	for _, tok := range tokens {
		if gkIsTriviaToken(tok) {
			continue
		}
		if tok.kind != gkTokenIdent || (tok.text != "void" && tok.text != "Void") {
			return false
		}
		count++
	}
	return count == 1
}

/**
 * gkLowerResultTokens converts a Gecko result annotation to its Go form.
 * It accepts unnamed results (string, (int, error)) and named results
 * (value: string, (n: int, err: error)); void means no result.
 */
func gkLowerResultTokens(tokens []gkToken) string {
	start, end := 0, len(tokens)
	if start < end && gkIsPunctToken(tokens[start], "(") && gkIsPunctToken(tokens[end-1], ")") {
		start++
		end--
	}
	if start >= end || gkIsVoidResult(tokens[start:end]) {
		return ""
	}
	parts := []string{}
	partStart := start
	depth := 0
	for i := start; i <= end; i++ {
		if i < end {
			tok := tokens[i]
			if tok.kind == gkTokenPunct {
				switch tok.text {
				case "(", "[", "{": {
					depth++
				}
				case ")", "]", "}": {
					depth--
				}
				}
			}
		}
		if i < end && !(depth == 0 && gkIsPunctToken(tokens[i], ",")) {
			continue
		}
		first := gkSkipTriviaIndex(tokens, partStart)
		last := i
		for last > first && (tokens[last-1].kind == gkTokenNewline || tokens[last-1].kind == gkTokenComment) {
			last--
		}
		if first < last {
			colon := -1
			innerDepth := 0
			for j := first; j < last; j++ {
				tok := tokens[j]
				if tok.kind != gkTokenPunct {
					continue
				}
				switch tok.text {
				case "(", "[", "{": {
					innerDepth++
				}
				case ")", "]", "}": {
					innerDepth--
				}
				case ":": {
					if innerDepth == 0 {
						colon = j
					}
				}
				}
			}
			if colon >= 0 {
				name := gkMapTypeTokens(tokens[first:colon])
				typeStart := gkSkipTriviaIndex(tokens, colon+1)
				if name != "" && typeStart < last {
					parts = append(parts, name+" "+gkMapTypeTokens(tokens[typeStart:last]))
				} else if typeStart < last {
					parts = append(parts, gkMapTypeTokens(tokens[typeStart:last]))
				}
			} else {
				parts = append(parts, gkMapTypeTokens(tokens[first:last]))
			}
		}
		partStart = i + 1
	}
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func gkMapTypeTokens(tokens []gkToken) string {
	var out strings.Builder
	prev := gkToken{}
	optional := false
	for _, tok := range tokens {
		if gkIsTriviaToken(tok) {
			continue
		}
		text := tok.text
		if gkIsPunctToken(tok, ":") {
			if out.Len() > 0 && !strings.HasSuffix(out.String(), " ") {
				out.WriteByte(' ')
			}
			prev = tok
			continue
		}
		if gkIsPunctToken(tok, "?") {
			optional = true
			continue
		}
		switch text {
		case "String", "string": {
			text = "string"
		}
		case "Number", "number", "float", "float64": {
			text = "float64"
		}
		case "Int", "int": {
			text = "int"
		}
		case "Boolean", "boolean", "bool": {
			text = "bool"
		}
		case "Byte", "byte": {
			text = "byte"
		}
		case "Any", "any": {
			text = "interface{}"
		}
		}
		if out.Len() > 0 && gkTypeNeedsSpace(prev, tok) {
			out.WriteByte(' ')
		}
		out.WriteString(text)
		prev = tok
	}
	if optional {
		return "*" + out.String()
	}
	return out.String()
}

func gkTypeNeedsSpace(prev, cur gkToken) bool {
	if cur.kind == gkTokenPunct || prev.kind == gkTokenPunct {
		return false
	}
	return true
}

/**
 * gkMapInferredType rewrites declared type names inside an inferred type to
 * their backing Go spelling. Inference works with Gecko source names, while
 * the emitter needs names such as *user or *Point exactly as the declaration
 * was lowered. Unknown names, builtins and composite punctuation stay intact.
 */
func gkMapInferredType(typ string, names *NameMap) string {
	if names == nil || typ == "" || typ == "interface{}" {
		return typ
	}
	tokens := gkTokenize([]byte(typ))
	var out strings.Builder
	last := 0
	for _, tok := range tokens {
		if tok.kind != gkTokenIdent {
			continue
		}
		goName, ok := names.toGo[tok.text]
		if !ok || goName == tok.text {
			continue
		}
		out.WriteString(typ[last:tok.offset])
		out.WriteString(goName)
		last = tok.end
	}
	out.WriteString(typ[last:])
	return out.String()
}

/**
 * The annotation scanner validates Gecko's TypeScript-style ':' annotations
 * and lowers them for the Go bridge. Opaque token regions (declaration
 * headers, local statements and inline function literals) are scanned with the
 * same rules, so the formatter and the compiler agree on what is valid Gecko.
 */
type gkAnnotationMode int

const (
	gkGroupParams gkAnnotationMode = iota
	gkGroupResults
	gkGroupTypeParams
	gkGroupArrowParams
	gkGroupFuncParams
)

type gkEdit struct {
	start int
	end   int
	text  string
}

type gkAnnotationScanner struct {
	file       string
	tokens     []gkToken
	edits      []gkEdit
	editing    bool
	typed      bool
	base       int
	fullSrc    []byte
	paramHints map[string]string
	err        error
}

func gkIsPunctToken(tok gkToken, text string) bool {
	return tok.kind == gkTokenPunct && tok.text == text
}

func gkIsIdentToken(tok gkToken, text string) bool {
	return tok.kind == gkTokenIdent && tok.text == text
}

func gkSkipTriviaIndex(tokens []gkToken, from int) int {
	for i := from; i < len(tokens); i++ {
		if tokens[i].kind == gkTokenNewline || tokens[i].kind == gkTokenComment {
			continue
		}
		return i
	}
	return len(tokens)
}

func gkSkipComments(tokens []gkToken, from int) int {
	i := from
	for i < len(tokens) && tokens[i].kind == gkTokenComment {
		i++
	}
	return i
}

func gkDelimitersMatch(open, close string) bool {
	return (open == "(" && close == ")") || (open == "[" && close == "]") || (open == "{" && close == "}")
}

func gkMatchDelimiter(tokens []gkToken, open int) int {
	if open < 0 || open >= len(tokens) || tokens[open].kind != gkTokenPunct {
		return -1
	}
	stack := []string{}
	for i := open; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[", "{": {
			stack = append(stack, tok.text)
		}
		case ")", "]", "}": {
			if len(stack) == 0 || !gkDelimitersMatch(stack[len(stack)-1], tok.text) {
				return -1
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return i
			}
		}
		}
	}
	return -1
}

/**
 * gkFindTypeEnd returns the index after the last token of a type expression.
 * stops lists punctuation that ends the expression at depth zero; an opening
 * brace can also end it, which is how a function result stops before its body.
 */
func gkFindTypeEnd(tokens []gkToken, from int, stops string, stopOpenBrace bool) int {
	depth := 0
	for i := from; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenNewline && depth == 0 {
			return i
		}
		if tok.kind == gkTokenComment {
			continue
		}
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[", "{": {
			if tok.text == "{" && depth == 0 && stopOpenBrace {
				return i
			}
			depth++
		}
		case ")", "]", "}": {
			if depth == 0 && strings.Contains(stops, tok.text) {
				return i
			}
			if depth > 0 {
				depth--
			}
		}
		default: {
			if depth == 0 && strings.Contains(stops, tok.text) {
				return i
			}
		}
		}
	}
	return len(tokens)
}

// gkFindExprEnd scans a value expression without treating commas or closing
// delimiters inside calls, literals and function literals as statement ends.
func gkFindExprEnd(tokens []gkToken, from int) int {
	depth := 0
	for i := from; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenNewline {
			return i
		}
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[", "{": {
			depth++
		}
		case ")", "]", "}": {
			if depth == 0 {
				return i
			}
			depth--
		}
		case ",", ";": {
			if depth == 0 {
				return i
			}
		}
		}
	}
	return len(tokens)
}

func gkSignificantCount(tokens []gkToken, from, to int) int {
	count := 0
	for i := from; i < to && i < len(tokens); i++ {
		if tokens[i].kind != gkTokenNewline && tokens[i].kind != gkTokenComment {
			count++
		}
	}
	return count
}

func gkLooksLikeTypeStart(tok gkToken) bool {
	if tok.kind == gkTokenIdent {
		return true
	}
	if tok.kind == gkTokenPunct {
		switch tok.text {
		case "*", "[", "(", "<-": {
			return true
		}
		}
	}
	return false
}

func (s *gkAnnotationScanner) fail(tok gkToken, format string, args ...interface{}) {
	s.failSpan(tok, tok, format, args...)
}

func (s *gkAnnotationScanner) failSpan(from, to gkToken, format string, args ...interface{}) {
	if s.err == nil {
		line, col := from.line, from.col
		start, end := from.offset, to.end
		if s.fullSrc != nil {
			start, end = s.base+from.offset, s.base+to.end
			line, col = gkLineColAt(s.fullSrc, start)
		}
		s.err = &gkError{
			file: s.file, line: line, col: col, msg: fmt.Sprintf(format, args...),
			src: s.fullSrc, start: start, end: end,
		}
	}
}

func (s *gkAnnotationScanner) edit(start, end int, text string) {
	if s.editing && start >= 0 && end >= start && end <= len(s.tokens) {
		s.edits = append(s.edits, gkEdit{start: s.tokens[start].offset, end: s.tokens[end-1].end, text: text})
	}
}

func (s *gkAnnotationScanner) editColon(index int) {
	s.edit(index, index+1, " ")
}

func (s *gkAnnotationScanner) editType(start, end int) {
	if end <= start {
		return
	}
	s.edit(start, end, gkMapTypeTokens(s.tokens[start:end]))
}

/**
 * scanArrow lowers `(params): Result => { ... }` to a Go function literal.
 * The parentheses around the arrow expression are kept so an IIFE such as
 * `((v: int) => { ... })(3)` stays valid after lowering.
 */
func (s *gkAnnotationScanner) scanArrow(i, to int) int {
	arrow := s.tokens[i]
	closeParen := -1
	for k := i - 1; k >= 0; k-- {
		if !gkIsPunctToken(s.tokens[k], ")") {
			continue
		}
		next := gkSkipTriviaIndex(s.tokens, k+1)
		if next < i && gkIsPunctToken(s.tokens[next], ":") {
			closeParen = k
			break
		}
		last := i
		for last > k+1 && (s.tokens[last-1].kind == gkTokenNewline || s.tokens[last-1].kind == gkTokenComment) {
			last--
		}
		if last == k+1 {
			closeParen = k
			break
		}
	}
	if closeParen < 0 {
		s.fail(arrow, "arrow requires a parameter list: use (v: int) => { ... }")
		return i + 1
	}
	depth := 0
	open := -1
	for k := closeParen; k >= 0; k-- {
		tok := s.tokens[k]
		if tok.kind != gkTokenPunct {
			continue
		}
		if tok.text == ")" || tok.text == "]" || tok.text == "}" {
			depth++
		} else if tok.text == "(" || tok.text == "[" || tok.text == "{" {
			depth--
			if depth == 0 && tok.text == "(" {
				open = k
				break
			}
		}
	}
	if open < 0 {
		s.fail(arrow, "arrow requires a parameter list: use (v: int) => { ... }")
		return i + 1
	}
	s.edit(open, open+1, "func(")
	s.scanGroup(open, closeParen, gkGroupArrowParams)
	result := gkSkipTriviaIndex(s.tokens, closeParen+1)
	if result < i {
		if !gkIsPunctToken(s.tokens[result], ":") {
			s.fail(s.tokens[result], "arrow results require ':': use '): Type'")
			return i + 1
		}
		last := i
		for last > result && (s.tokens[last-1].kind == gkTokenNewline || s.tokens[last-1].kind == gkTokenComment) {
			last--
		}
		if last <= result+1 {
			s.fail(s.tokens[result], "missing type after ':' for arrow result")
			return i + 1
		}
		s.edit(result, last, gkLowerResultTokens(s.tokens[result:last]))
	}
	s.edit(i, i+1, "")
	body := gkSkipTriviaIndex(s.tokens, i+1)
	if body >= to || !gkIsPunctToken(s.tokens[body], "{") {
		s.fail(arrow, "arrow requires a braced block: use => { ... }")
		return i + 1
	}
	close := gkMatchDelimiter(s.tokens, body)
	if close < 0 || close >= to {
		s.fail(arrow, "unterminated arrow block")
		return to
	}
	s.scan(body+1, close)
	return close + 1
}

func (s *gkAnnotationScanner) scan(from, to int) {
	i := from
	for i < to && s.err == nil {
		tok := s.tokens[i]
		if tok.kind == gkTokenNewline || tok.kind == gkTokenComment {
			i++
			continue
		}
		if gkIsIdentToken(tok, "var") || gkIsIdentToken(tok, "const") {
			i = s.scanVar(i, to)
		} else if gkIsIdentToken(tok, "struct") {
			s.fail(tok, "'struct' is not Gecko syntax: use 'interface Name { Field: Type }'")
			return
		} else if gkIsIdentToken(tok, "type") {
			i = s.scanTypeDecl(i, to)
		} else if gkIsIdentToken(tok, "func") {
			i = s.scanFunc(i, to)
		} else if gkIsPunctToken(tok, "=>") {
			i = s.scanArrow(i, to)
		} else {
			i++
		}
	}
}

/**
 * checkVarType reports an obvious literal/annotation mismatch with a source
 * span so the diagnostic can point at the offending value. It runs only on the
 * validation pass; the lowering pass must not rewrite the message.
 */
func (s *gkAnnotationScanner) checkVarType(name gkToken, typeTokens []gkToken, from, to int) {
	if s.err != nil || s.editing || len(typeTokens) == 0 {
		return
	}
	expected := gkPrimitiveTypeLabel(typeTokens)
	if expected == "" {
		return
	}
	actual := gkInferLiteralType(s.tokens, from, to)
	if !gkLiteralTypeMismatch(expected, actual) {
		return
	}
	first, last := gkTrimLiteralRange(s.tokens, from, to)
	if first >= last {
		return
	}
	s.failSpan(s.tokens[first], s.tokens[last-1], "TypeError: Expected a value %s in %s", expected, name.text)
}

func (s *gkAnnotationScanner) scanVar(from, to int) int {
	i := gkSkipTriviaIndex(s.tokens, from+1)
	if i < to && gkIsPunctToken(s.tokens[i], "(") {
		close := gkMatchDelimiter(s.tokens, i)
		if close < 0 || close >= to {
			return to
		}
		s.scanVar(i+1, close)
		return close + 1
	}
	explicit := false
	typeTokens := []gkToken{}
	for i < to && s.err == nil {
		i = gkSkipTriviaIndex(s.tokens, i)
		if i >= to || gkIsPunctToken(s.tokens[i], ";") || gkIsPunctToken(s.tokens[i], ")") {
			return i
		}
		if s.tokens[i].kind != gkTokenIdent {
			return i
		}
		name := s.tokens[i]
		i = gkSkipTriviaIndex(s.tokens, i+1)
		if i < to && gkIsPunctToken(s.tokens[i], ":") {
			explicit = true
			s.editColon(i)
			i = gkSkipTriviaIndex(s.tokens, i+1)
			end := gkFindTypeEnd(s.tokens, i, "=,;)}", false)
			if end <= i {
				s.fail(s.tokens[i], "missing type after ':' for %q", name.text)
				return i
			}
			typeTokens = s.tokens[i:end]
			s.editType(i, end)
			i = end
		} else if i >= to || (!gkIsPunctToken(s.tokens[i], "=") && !gkIsPunctToken(s.tokens[i], ",")) {
			s.fail(s.tokens[i], "variable types require ':': use '%s: Type'", name.text)
			return i
		}
		i = gkSkipComments(s.tokens, i)
		if i < to && gkIsPunctToken(s.tokens[i], "=") {
			if s.typed && !explicit {
				s.fail(s.tokens[i], "typed mode requires explicit types: use '%s: Type'", name.text)
				return i
			}
			i = gkSkipTriviaIndex(s.tokens, i+1)
			valueStart := i
			end := gkFindExprEnd(s.tokens, i)
			s.scan(i, end)
			s.checkVarType(name, typeTokens, valueStart, end)
			i = end
		}
		i = gkSkipComments(s.tokens, i)
		if i < to && gkIsPunctToken(s.tokens[i], ",") {
			i++
			explicit = false
			typeTokens = []gkToken{}
			continue
		}
		if s.typed && !explicit {
			s.fail(s.tokens[i], "typed mode requires explicit types: use '%s: Type'", name.text)
			return i
		}
		return i
	}
	return i
}

func (s *gkAnnotationScanner) scanTypeDecl(from, to int) int {
	i := gkSkipTriviaIndex(s.tokens, from+1)
	if i >= to || s.tokens[i].kind != gkTokenIdent {
		return from + 1
	}
	i = gkSkipTriviaIndex(s.tokens, i+1)
	if i < to && gkIsPunctToken(s.tokens[i], "[") {
		close := gkMatchDelimiter(s.tokens, i)
		if close < 0 || close >= to {
			return to
		}
		s.scanGroup(i, close, gkGroupTypeParams)
		i = gkSkipTriviaIndex(s.tokens, close+1)
	}
	return from + 1
}

func (s *gkAnnotationScanner) scanFunc(from, to int) int {
	i := gkSkipTriviaIndex(s.tokens, from+1)
	if i >= to {
		return to
	}
	// A parenthesized group followed by an identifier is a method receiver.
	if gkIsPunctToken(s.tokens[i], "(") {
		close := gkMatchDelimiter(s.tokens, i)
		after := gkSkipTriviaIndex(s.tokens, close+1)
		if close >= 0 && after < to && s.tokens[after].kind == gkTokenIdent &&
			!gkIsPunctToken(s.tokens[after], ":") {
			s.scanGroup(i, close, gkGroupParams)
			i = gkSkipTriviaIndex(s.tokens, close+1)
		}
	}
	if i < to && s.tokens[i].kind == gkTokenIdent && !gkIsPunctToken(s.tokens[i], "(") {
		i = gkSkipTriviaIndex(s.tokens, i+1)
	}
	if i < to && gkIsPunctToken(s.tokens[i], "[") {
		close := gkMatchDelimiter(s.tokens, i)
		if close < 0 || close >= to {
			return to
		}
		s.scanGroup(i, close, gkGroupTypeParams)
		i = gkSkipTriviaIndex(s.tokens, close+1)
	}
	if i >= to || !gkIsPunctToken(s.tokens[i], "(") {
		return i
	}
	close := gkMatchDelimiter(s.tokens, i)
	if close < 0 || close >= to {
		return to
	}
	s.scanGroup(i, close, gkGroupFuncParams)
	i = gkSkipTriviaIndex(s.tokens, close+1)
	if i < to && gkIsPunctToken(s.tokens[i], ":") {
		s.editColon(i)
		i = gkSkipTriviaIndex(s.tokens, i+1)
		if i >= to {
			return i
		}
		if gkIsPunctToken(s.tokens[i], "(") {
			resultsClose := gkMatchDelimiter(s.tokens, i)
			if resultsClose < 0 || resultsClose >= to {
				return to
			}
			s.scanGroup(i, resultsClose, gkGroupResults)
			return resultsClose + 1
		}
		end := gkFindTypeEnd(s.tokens, i, ",;)", true)
		if end <= i {
			s.fail(s.tokens[i], "missing result type after ':'")
			return i
		}
		s.edit(i, end, gkLowerResultTokens(s.tokens[i:end]))
		return end
	}
	if i < to && gkLooksLikeTypeStart(s.tokens[i]) {
		s.fail(s.tokens[i], "function results require ':': use '): Type'")
	}
	return i
}

func (s *gkAnnotationScanner) scanGroup(open, close int, mode gkAnnotationMode) {
	start := open + 1
	depth := 0
	for i := start; i <= close && s.err == nil; i++ {
		if i < close {
			tok := s.tokens[i]
			if tok.kind == gkTokenPunct {
				switch tok.text {
				case "(", "[", "{": {
					depth++
				}
				case ")", "]", "}": {
					if depth > 0 {
						depth--
					}
				}
				}
			}
		}
		if i < close && !(depth == 0 && gkIsPunctToken(s.tokens[i], ",")) {
			continue
		}
		s.scanPart(start, i, mode)
		start = i + 1
	}
}

func (s *gkAnnotationScanner) scanPart(from, to int, mode gkAnnotationMode) {
	first := gkSkipTriviaIndex(s.tokens, from)
	last := to
	for last > first && (s.tokens[last-1].kind == gkTokenNewline || s.tokens[last-1].kind == gkTokenComment) {
		last--
	}
	if first >= last {
		return
	}
	colon := -1
	depth := 0
	for i := first; i < last && colon < 0; i++ {
		tok := s.tokens[i]
		if tok.kind == gkTokenPunct {
			switch tok.text {
			case "(", "[", "{": {
				depth++
			}
			case ")", "]", "}": {
				if depth > 0 {
					depth--
				}
			}
			case ":": {
				if depth == 0 {
					colon = i
				}
			}
			}
		}
	}
	if colon >= 0 {
		typeStart := gkSkipTriviaIndex(s.tokens, colon+1)
		if typeStart >= last {
			s.fail(s.tokens[colon], "missing type after ':'")
			return
		}
		if mode == gkGroupResults {
			s.edit(first, last, gkLowerResultTokens(s.tokens[first:last]))
		} else {
			s.editColon(colon)
			s.editType(typeStart, last)
		}
		return
	}
	switch mode {
	case gkGroupParams, gkGroupTypeParams: {
		if mode == gkGroupTypeParams {
			s.fail(s.tokens[first], "type parameters require ':': use 'T: Constraint'")
		} else {
			s.fail(s.tokens[first], "parameter requires ':': use 'name: Type'")
		}
	}
	case gkGroupFuncParams: {
		if gkSignificantCount(s.tokens, first, last) == 1 && s.tokens[first].kind == gkTokenIdent {
			if s.typed && !s.editing {
				s.fail(s.tokens[first], "typed mode requires explicit types: use '%s: Type'", s.tokens[first].text)
				return
			}
			if name := gkNextIdent(s.tokens, first); name != "" {
				typ := "interface{}"
				if hint := s.paramHints[name]; hint != "" {
					typ = hint
				}
				s.edit(first, last, name+" "+typ)
			} else {
				s.fail(s.tokens[first], "parameter requires a name")
			}
			return
		}
		s.fail(s.tokens[first], "parameter requires ':': use 'name: Type'")
	}
	case gkGroupArrowParams: {
		if s.typed {
			s.fail(s.tokens[first], "typed mode requires explicit types: use 'v: Type'")
			return
		}
		if name := gkNextIdent(s.tokens, first); name != "" {
			s.edit(first, last, name+" interface{}")
		} else {
			s.fail(s.tokens[first], "arrow parameter requires a name: use '(v) => { ... }'")
		}
	}
	case gkGroupResults: {
		if gkSignificantCount(s.tokens, first, last) > 1 {
			s.fail(s.tokens[first], "named results require ':': use 'name: Type'")
			return
		}
		s.editType(first, last)
	}
	}
}

/**
 * Shorthand literals are lowered only on the Go-emission path. gecko fmt
 * prints the original bytes, so JS-like array, map and object literals stay
 * verbatim in Gecko source while the backing compiler sees ordinary Go
 * composite literals with inferred or annotation-provided types.
 */
type gkLiteralValue struct {
	text string
	typ  string
}

/**
 * gkIsPascalCase reports whether name is a valid declaration name for an
 * interface or class. PascalCase starts with an uppercase letter and contains
 * only letters and digits afterwards; separators and leading lowercase letters
 * are rejected.
 */
func gkIsPascalCase(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !unicode.IsUpper(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func gkIsGoKeyword(name string) bool {
	switch name {
	case "break", "default", "func", "interface", "select", "case", "defer",
		"go", "map", "struct", "chan", "else", "goto", "package", "switch",
		"const", "fallthrough", "if", "range", "type", "continue", "for",
		"import", "return", "var": {
		return true
	}
	}
	return false
}

func gkIsTriviaToken(tok gkToken) bool {
	return tok.kind == gkTokenNewline || tok.kind == gkTokenComment || tok.kind == gkTokenEOF
}

func gkTrimLiteralRange(tokens []gkToken, from, to int) (int, int) {
	for from < to && gkIsTriviaToken(tokens[from]) {
		from++
	}
	for to > from && gkIsTriviaToken(tokens[to-1]) {
		to--
	}
	return from, to
}

func gkJoinLiteralTokens(tokens []gkToken, from, to int) string {
	var out strings.Builder
	for i := from; i < to; i++ {
		if !gkIsTriviaToken(tokens[i]) {
			out.WriteString(tokens[i].text)
		}
	}
	return out.String()
}

// gkSplitLiteralEntries splits a delimited literal body on depth-zero commas.
func gkSplitLiteralEntries(tokens []gkToken, from, to int) [][2]int {
	entries := [][2]int{}
	start := from
	depth := 0
	for i := from; i <= to; i++ {
		if i < to {
			tok := tokens[i]
			if tok.kind == gkTokenPunct {
				switch tok.text {
				case "(", "[", "{": {
					depth++
				}
				case ")", "]", "}": {
					if depth > 0 {
						depth--
					}
				}
				case ",": {
					if depth > 0 {
						continue
					}
				}
				}
			}
			if !(depth == 0 && gkIsPunctToken(tok, ",")) {
				continue
			}
		}
		entryStart, entryEnd := gkTrimLiteralRange(tokens, start, i)
		if entryStart < entryEnd {
			entries = append(entries, [2]int{entryStart, entryEnd})
		}
		start = i + 1
	}
	return entries
}

func gkFindLiteralColon(tokens []gkToken, from, to int) int {
	depth := 0
	for i := from; i < to; i++ {
		tok := tokens[i]
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[", "{": {
			depth++
		}
		case ")", "]", "}": {
			if depth > 0 {
				depth--
			}
		}
		case ":": {
			if depth == 0 {
				return i
			}
		}
		}
	}
	return -1
}

// gkIsExprStartBefore rejects indexing, slicing and generic type brackets:
// only a value position may begin a shorthand literal.
func gkIsExprStartBefore(tokens []gkToken, at int) bool {
	tok, ok := gkPrevSignificant(tokens, at)
	if !ok {
		return true
	}
	if tok.kind == gkTokenIdent {
		return tok.text == "return"
	}
	if tok.kind == gkTokenPunct {
		// A colon here introduces a type annotation in top-level scanning.
		// Nested shorthand values bypass this check in lowerLiteralValue.
		return tok.text != "]" && tok.text != ")" && tok.text != "}" && tok.text != ":"
	}
	return true
}

func gkPrevLiteralIndex(tokens []gkToken, at int) int {
	for i := at - 1; i >= 0; i-- {
		if !gkIsTriviaToken(tokens[i]) {
			return i
		}
	}
	return -1
}

func gkPrevDelimiter(tokens []gkToken, close int) int {
	depth := 0
	for i := close; i >= 0; i-- {
		tok := tokens[i]
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case ")", "]", "}": {
			depth++
		}
		case "(", "[", "{": {
			depth--
			if depth == 0 {
				return i
			}
		}
		}
	}
	return -1
}

func gkIsControlKeyword(name string) bool {
	switch name {
	case "if", "else", "for", "while", "switch", "select", "try", "catch", "finally", "do", "func", "defer", "go": {
		return true
	}
	}
	return false
}

/**
 * gkIsTypeBraceBefore recognizes inline type bodies such as the type set in
 * interface{ ~int | ~string }. Those braces are type syntax, not shorthand
 * object literals.
 */
func gkIsTypeBraceBefore(tokens []gkToken, at int) bool {
	index := gkPrevLiteralIndex(tokens, at)
	if index < 0 || tokens[index].kind != gkTokenIdent {
		return false
	}
	switch tokens[index].text {
	case "interface", "struct": {
		return true
	}
	}
	return false
}

/**
 * gkIsBlockBraceBefore rejects statement and declaration braces, which are
 * not shorthand object literals even when the surrounding text reaches the
 * literal scanner as opaque tokens.
 */
func gkIsBlockBraceBefore(tokens []gkToken, at int) bool {
	index := gkPrevLiteralIndex(tokens, at)
	if index < 0 {
		return false
	}
	tok := tokens[index]
	switch tok.text {
	case "if", "else", "for", "while", "switch", "select", "try", "catch", "finally", "do", "default", "=>", ";", "}": {
		return true
	}
	case ":": {
		label := gkPrevLiteralIndex(tokens, index)
		return label >= 0 && (tokens[label].text == "case" || tokens[label].text == "default")
	}
	case ")": {
		open := gkPrevDelimiter(tokens, index)
		if open < 0 {
			return false
		}
		before := gkPrevLiteralIndex(tokens, open)
		return before >= 0 && gkIsControlKeyword(tokens[before].text)
	}
	}
	/**
	 * In Go emission syntax.Translate removes the mandatory control
	 * parentheses before annotation lowering, so the brace follows the last
	 * token of the condition instead of ')'. Recognize a control keyword at
	 * the start of the same source line to keep such blocks out of the
	 * shorthand-literal scanner.
	 */
	lineStart := 0
	for i := index; i >= 0; i-- {
		if tokens[i].kind == gkTokenNewline {
			lineStart = i + 1
			break
		}
	}
	for i := lineStart; i <= index; i++ {
		if gkIsTriviaToken(tokens[i]) {
			continue
		}
		return tokens[i].kind == gkTokenIdent && gkIsControlKeyword(tokens[i].text)
	}
	return false
}

/**
 * gkIsVerboseLiteralBrace recognizes the opening brace of an existing Go-style
 * composite literal such as Point{...}, []T{...}, [N]T{...} or box[T]{...}.
 * The whole literal, including nested element braces, must survive lowering.
 */
func gkIsVerboseLiteralBrace(tokens []gkToken, at int) bool {
	index := gkPrevLiteralIndex(tokens, at)
	if index < 0 {
		return false
	}
	tok := tokens[index]
	if tok.kind == gkTokenIdent {
		return !gkIsGoKeyword(tok.text) && !gkIsControlKeyword(tok.text)
	}
	if tok.kind != gkTokenPunct || (tok.text != "]" && tok.text != ")") {
		return false
	}
	open := gkPrevDelimiter(tokens, index)
	if open < 0 {
		return false
	}
	before := gkPrevLiteralIndex(tokens, open)
	return before >= 0 && tokens[before].kind == gkTokenIdent &&
		!gkIsGoKeyword(tokens[before].text) && !gkIsControlKeyword(tokens[before].text)
}

/**
 * gkIsVerboseArrayType recognizes the []T and [N]T prefixes used by Go-style
 * composite literals, make([]T, ...), conversions and type arguments. The
 * scanner visits the `[` before the element type, so these must stay intact
 * even when no `{` follows in the scanned expression.
 */
func gkIsVerboseArrayType(tokens []gkToken, open, close int) bool {
	for i := open + 1; i < close; i++ {
		tok := tokens[i]
		if tok.kind == gkTokenPunct && (tok.text == ":" || tok.text == ",") {
			return false
		}
	}
	next := gkSkipTriviaIndex(tokens, close+1)
	return next < len(tokens) && gkLooksLikeTypeStart(tokens[next])
}

func gkDerefExpected(typ string) (string, bool) {
	typ = strings.TrimSpace(typ)
	if strings.HasPrefix(typ, "*") {
		return strings.TrimSpace(typ[1:]), true
	}
	return typ, false
}

func gkArrayElementType(typ string) string {
	typ = strings.TrimSpace(typ)
	if !strings.HasPrefix(typ, "[") {
		return ""
	}
	depth := 0
	for i := 0; i < len(typ); i++ {
		switch typ[i] {
		case '[': {
			depth++
		}
		case ']': {
			depth--
			if depth == 0 {
				return strings.TrimSpace(typ[i+1:])
			}
		}
		}
	}
	return ""
}

func gkMapTypeParts(typ string) (string, string, bool) {
	typ = strings.TrimSpace(typ)
	if !strings.HasPrefix(typ, "map[") {
		return "", "", false
	}
	depth := 0
	for i := 3; i < len(typ); i++ {
		switch typ[i] {
		case '[': {
			depth++
		}
		case ']': {
			depth--
			if depth == 0 {
				key := strings.TrimSpace(typ[4:i])
				value := strings.TrimSpace(typ[i+1:])
				return key, value, key != "" && value != ""
			}
		}
		}
	}
	return "", "", false
}

/**
 * gkVerboseLiteralValue keeps an existing Go-style composite literal intact
 * while still supplying its type to an enclosing shorthand literal. Nested
 * shorthand entries need this because the enclosing anonymous struct type is
 * inferred from their values.
 */
func gkVerboseLiteralValue(tokens []gkToken, from, to int) (gkLiteralValue, bool) {
	open := -1
	depth := 0
	for i := from; i < to; i++ {
		tok := tokens[i]
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[": {
			depth++
		}
		case ")", "]": {
			if depth > 0 {
				depth--
			}
		}
		case "{": {
			if depth == 0 {
				open = i
			}
		}
		}
		if open >= 0 {
			break
		}
	}
	if open < 0 {
		return gkLiteralValue{}, false
	}
	close := gkMatchDelimiter(tokens, open)
	if close < 0 || close != to-1 {
		return gkLiteralValue{}, false
	}
	start, end := gkTrimLiteralRange(tokens, from, open)
	if start >= end {
		return gkLiteralValue{}, false
	}
	if gkIsPunctToken(tokens[start], "&") {
		start++
	}
	start, end = gkTrimLiteralRange(tokens, start, end)
	if start >= end {
		return gkLiteralValue{}, false
	}
	typ := gkMapTypeTokens(tokens[start:end])
	if typ == "" {
		return gkLiteralValue{}, false
	}
	return gkLiteralValue{text: gkJoinLiteralTokens(tokens, from, to), typ: typ}, true
}

func gkIsNamedType(typ string) bool {
	typ = strings.TrimSpace(typ)
	if typ == "" {
		return false
	}
	for _, part := range strings.Split(typ, ".") {
		if part == "" || gkIsGoKeyword(part) {
			return false
		}
		for _, r := range part {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				return false
			}
		}
	}
	return true
}

func gkInferLiteralType(tokens []gkToken, from, to int) string {
	from, to = gkTrimLiteralRange(tokens, from, to)
	if from >= to {
		return ""
	}
	if gkIsPunctToken(tokens[from], "(") {
		if close := gkMatchDelimiter(tokens, from); close == to-1 {
			return gkInferLiteralType(tokens, from+1, close)
		}
	}
	if gkIsPunctToken(tokens[from], "-") || gkIsPunctToken(tokens[from], "+") {
		return gkInferLiteralType(tokens, from+1, to)
	}
	from, to = gkTrimLiteralRange(tokens, from, to)
	if to != from+1 {
		return ""
	}
	tok := tokens[from]
	switch tok.kind {
	case gkTokenString: {
		return "string"
	}
	case gkTokenChar: {
		return "rune"
	}
	case gkTokenNumber: {
		if strings.ContainsAny(tok.text, ".eE") {
			return "float64"
		}
		return "int"
	}
	case gkTokenIdent: {
		if tok.text == "true" || tok.text == "false" {
			return "bool"
		}
	}
	}
	return ""
}

// gkPrimitiveTypeLabel returns the Gecko-facing name of a primitive
// annotation. Named, composite and any types are left to the backing compiler.
func gkPrimitiveTypeLabel(tokens []gkToken) string {
	typ := gkMapTypeTokens(tokens)
	switch typ {
	case "string": {
		return "string"
	}
	case "int": {
		return "int"
	}
	case "float64": {
		return "number"
	}
	case "bool": {
		return "boolean"
	}
	case "byte": {
		return "byte"
	}
	case "rune": {
		return "rune"
	}
	}
	return ""
}

// gkLiteralTypeMismatch only reports unambiguous primitive mismatches so
// assignable untyped constants such as `var n: number = 1` stay valid.
func gkLiteralTypeMismatch(expected, actual string) bool {
	if actual == "" {
		return false
	}
	switch expected {
	case "string": {
		return actual != "string"
	}
	case "boolean": {
		return actual != "bool"
	}
	case "int": {
		return actual == "string" || actual == "bool"
	}
	case "number": {
		return actual == "string" || actual == "bool"
	}
	case "byte": {
		return actual == "string" || actual == "bool" || actual == "float64"
	}
	case "rune": {
		return actual == "string" || actual == "bool"
	}
	}
	return false
}

// gkExpectedType returns the declared type for a top-level var/const
// statement. Nested literals receive their type from the enclosing literal.
func gkExpectedType(tokens []gkToken, from, to int) string {
	i := gkSkipTriviaIndex(tokens, from)
	if i >= to || (!gkIsIdentToken(tokens[i], "var") && !gkIsIdentToken(tokens[i], "const")) {
		return ""
	}
	i = gkSkipTriviaIndex(tokens, i+1)
	if i < to && gkIsPunctToken(tokens[i], "(") {
		depth := 0
		for j := i + 1; j < to; j++ {
			tok := tokens[j]
			if tok.kind == gkTokenPunct {
				switch tok.text {
				case "(", "[", "{": {
					depth++
				}
				case ")", "]", "}": {
					if depth == 0 {
						return ""
					}
					depth--
				}
				}
			}
			if depth == 0 && gkIsPunctToken(tok, ":") {
				end := gkFindTypeEnd(tokens, j+1, "=,;)}", false)
				if end > to {
					end = to
				}
				start, end := gkTrimLiteralRange(tokens, j+1, end)
				if start < end {
					return gkMapTypeTokens(tokens[start:end])
				}
				return ""
			}
		}
		return ""
	}
	for i < to {
		if tokens[i].kind != gkTokenIdent {
			return ""
		}
		i = gkSkipTriviaIndex(tokens, i+1)
		if i >= to {
			return ""
		}
		if gkIsPunctToken(tokens[i], ":") {
			end := gkFindTypeEnd(tokens, i+1, "=,;)}", false)
			if end > to {
				end = to
			}
			start, end := gkTrimLiteralRange(tokens, i+1, end)
			if start < end {
				return gkMapTypeTokens(tokens[start:end])
			}
			return ""
		}
		if gkIsPunctToken(tokens[i], ",") {
			i++
			continue
		}
		return ""
	}
	return ""
}

/**
 * lowerLiteralValue lowers one value. topLevel is true for values discovered
 * by scanLiterals; nested values already have a known value context and must
 * not be rejected by the statement-level type and block checks.
 */
func (s *gkAnnotationScanner) lowerLiteralValue(tokens []gkToken, from, to int, expected string, topLevel, opaque bool) (gkLiteralValue, bool) {
	from, to = gkTrimLiteralRange(tokens, from, to)
	if from >= to {
		return gkLiteralValue{}, false
	}
	tok := tokens[from]
	if !topLevel {
		if value, ok := gkVerboseLiteralValue(tokens, from, to); ok {
			return value, true
		}
	}
	if tok.kind == gkTokenPunct && (tok.text == "[" || tok.text == "{") {
		close := gkMatchDelimiter(tokens, from)
		if close < 0 || close >= to {
			s.fail(tok, "unterminated shorthand literal")
			return gkLiteralValue{}, false
		}
		if tok.text == "[" {
			if gkIsVerboseArrayType(tokens, from, close) {
				return gkLiteralValue{}, false
			}
			if topLevel && !gkIsExprStartBefore(tokens, from) {
				return gkLiteralValue{}, false
			}
			return s.lowerArrayLiteral(tokens, from, close, expected)
		}
		if topLevel && (gkIsVerboseLiteralBrace(tokens, from) || gkIsBlockBraceBefore(tokens, from) || gkIsTypeBraceBefore(tokens, from)) {
			return gkLiteralValue{}, false
		}
		return s.lowerObjectLiteral(tokens, from, close, expected)
	}
	text := gkJoinLiteralTokens(tokens, from, to)
	if opaque {
		return gkLiteralValue{text: text, typ: strings.TrimSpace(expected)}, true
	}
	typ := strings.TrimSpace(expected)
	if typ == "" {
		typ = gkInferLiteralType(tokens, from, to)
	}
	if typ == "" {
		s.fail(tok, "cannot infer type for shorthand literal value: add an explicit type")
		return gkLiteralValue{}, false
	}
	return gkLiteralValue{text: text, typ: typ}, true
}

func (s *gkAnnotationScanner) lowerArrayLiteral(tokens []gkToken, open, close int, expected string) (gkLiteralValue, bool) {
	base, pointer := gkDerefExpected(expected)
	elementType := gkArrayElementType(base)
	entries := gkSplitLiteralEntries(tokens, open+1, close)
	if len(entries) == 0 {
		if base == "" {
			s.fail(tokens[open], "cannot infer type for empty array literal")
			return gkLiteralValue{}, false
		}
		text := base + "{}"
		if pointer {
			text = "&" + text
		}
		return gkLiteralValue{text: text, typ: expected}, true
	}
	values := []gkLiteralValue{}
	for _, entry := range entries {
		value, ok := s.lowerLiteralValue(tokens, entry[0], entry[1], elementType, false, false)
		if !ok {
			return gkLiteralValue{}, false
		}
		values = append(values, value)
	}
	arrayType := base
	if arrayType == "" {
		arrayType = "[]" + values[0].typ
		for _, value := range values[1:] {
			if value.typ != values[0].typ {
				s.fail(tokens[entries[1][0]], "shorthand array literal elements must have the same type")
				return gkLiteralValue{}, false
			}
		}
	}
	parts := []string{}
	for _, value := range values {
		parts = append(parts, value.text)
	}
	text := arrayType + "{" + strings.Join(parts, ", ") + "}"
	if pointer {
		text = "&" + text
	}
	typ := expected
	if typ == "" {
		typ = arrayType
	}
	return gkLiteralValue{text: text, typ: typ}, true
}

func (s *gkAnnotationScanner) lowerObjectLiteral(tokens []gkToken, open, close int, expected string) (gkLiteralValue, bool) {
	base, pointer := gkDerefExpected(expected)
	keyExpected, valueExpected, isMap := gkMapTypeParts(base)
	named := (!isMap && base != "" && gkIsNamedType(base))
	entries := gkSplitLiteralEntries(tokens, open+1, close)
	if !isMap && !named && len(entries) > 0 {
		first := entries[0]
		colon := gkFindLiteralColon(tokens, first[0], first[1])
		if colon < 0 {
			s.fail(tokens[first[0]], "shorthand object entries require ':': use name: value")
			return gkLiteralValue{}, false
		}
		keyStart, keyEnd := gkTrimLiteralRange(tokens, first[0], colon)
		if keyStart < keyEnd && (tokens[keyStart].kind == gkTokenString || tokens[keyStart].kind == gkTokenNumber) {
			isMap = true
		}
	}
	if len(entries) == 0 {
		typ := base
		if isMap && typ == "" {
			s.fail(tokens[open], "cannot infer type for empty map literal")
			return gkLiteralValue{}, false
		}
		if typ == "" {
			typ = "struct{}"
		}
		text := typ + "{}"
		if pointer {
			text = "&" + text
		}
		return gkLiteralValue{text: text, typ: typ}, true
	}
	mapParts := []string{}
	objectParts := []string{}
	fields := []string{}
	keyType, valueType := keyExpected, valueExpected
	for index, entry := range entries {
		colon := gkFindLiteralColon(tokens, entry[0], entry[1])
		if colon < 0 {
			s.fail(tokens[entry[0]], "shorthand object entries require ':': use name: value")
			return gkLiteralValue{}, false
		}
		keyStart, keyEnd := gkTrimLiteralRange(tokens, entry[0], colon)
		valueStart, valueEnd := gkTrimLiteralRange(tokens, colon+1, entry[1])
		if keyStart >= keyEnd || valueStart >= valueEnd {
			s.fail(tokens[entry[0]], "shorthand object entries require a key and a value")
			return gkLiteralValue{}, false
		}
		if isMap {
			keyToken := tokens[keyStart]
			keyText := gkJoinLiteralTokens(tokens, keyStart, keyEnd)
			if keyType == "" {
				keyType = gkInferLiteralType(tokens, keyStart, keyEnd)
			}
			if keyType == "" {
				s.fail(keyToken, "cannot infer map key type")
				return gkLiteralValue{}, false
			}
			if keyToken.kind == gkTokenIdent {
				if keyType != "string" {
					s.fail(keyToken, "map keys must be literals or strings")
					return gkLiteralValue{}, false
				}
				keyText = strconv.Quote(keyToken.text)
			}
			value, ok := s.lowerLiteralValue(tokens, valueStart, valueEnd, valueExpected, false, false)
			if !ok {
				return gkLiteralValue{}, false
			}
			if valueType == "" {
				valueType = value.typ
			}
			if valueExpected == "" && value.typ != valueType {
				s.fail(tokens[valueStart], "shorthand map values must have the same type")
				return gkLiteralValue{}, false
			}
			mapParts = append(mapParts, keyText+": "+value.text)
			continue
		}
		if tokens[keyStart].kind != gkTokenIdent {
			s.fail(tokens[keyStart], "shorthand object keys must be identifiers")
			return gkLiteralValue{}, false
		}
		value, ok := s.lowerLiteralValue(tokens, valueStart, valueEnd, "", false, named)
		if !ok {
			return gkLiteralValue{}, false
		}
		name := tokens[keyStart].text
		objectParts = append(objectParts, name+": "+value.text)
		if !named {
			fields = append(fields, name+" "+value.typ)
		}
		_ = index
	}
	typ := base
	if isMap {
		if typ == "" {
			typ = "map[" + keyType + "]" + valueType
		}
		text := typ + "{" + strings.Join(mapParts, ", ") + "}"
		if pointer {
			text = "&" + text
		}
		return gkLiteralValue{text: text, typ: typ}, true
	}
	if typ == "" {
		typ = "struct{ " + strings.Join(fields, "; ") + " }"
	}
	text := typ + "{" + strings.Join(objectParts, ", ") + "}"
	if pointer {
		text = "&" + text
	}
	return gkLiteralValue{text: text, typ: typ}, true
}

func (s *gkAnnotationScanner) scanLiterals(from, to int) {
	for i := from; i < to && s.err == nil; {
		start := i
		end := to
		depth := 0
		for j := i; j < to; j++ {
			tok := s.tokens[j]
			if tok.kind == gkTokenNewline && depth == 0 {
				end = j
				break
			}
			if gkIsTriviaToken(tok) {
				continue
			}
			if tok.kind != gkTokenPunct {
				continue
			}
			switch tok.text {
			case "(", "[", "{": {
				depth++
			}
			case ")", "]", "}": {
				if depth > 0 {
					depth--
				}
			}
			case ";": {
				if depth == 0 {
					end = j
					break
				}
			}
			}
		}
		expected := gkExpectedType(s.tokens, start, end)
		for j := start; j < end && s.err == nil; {
			tok := s.tokens[j]
			if tok.kind != gkTokenPunct || (tok.text != "[" && tok.text != "{") {
				j++
				continue
			}
			close := gkMatchDelimiter(s.tokens, j)
			if close < 0 || close >= end {
				j++
				continue
			}
			if tok.text == "{" && (gkIsVerboseLiteralBrace(s.tokens, j) || gkIsTypeBraceBefore(s.tokens, j)) {
				j = close + 1
				continue
			}
			value, ok := s.lowerLiteralValue(s.tokens, j, close+1, expected, true, false)
			if !ok {
				j++
				continue
			}
			s.edit(j, close+1, value.text)
			j = close + 1
		}
		i = end + 1
	}
}

func gkCheckAnnotations(file string, src []byte, tokens []gkToken, typed bool) error {
	s := &gkAnnotationScanner{file: file, tokens: tokens, typed: typed, fullSrc: src}
	s.scan(0, len(tokens))
	return s.err
}

func gkLowerAnnotations(src []byte, file string, base int, fullSrc []byte, paramHints map[string]string) ([]byte, error) {
	tokens := gkTokenize(src)
	s := &gkAnnotationScanner{file: file, tokens: tokens, editing: true, base: base, fullSrc: fullSrc, paramHints: paramHints}
	s.scan(0, len(tokens))
	s.scanLiterals(0, len(tokens))
	if s.err != nil {
		return nil, s.err
	}
	sort.SliceStable(s.edits, func(i, j int) bool { return s.edits[i].start < s.edits[j].start })
	var out strings.Builder
	last := 0
	for _, edit := range s.edits {
		if edit.start < last || edit.start < 0 || edit.end > len(src) || edit.start > edit.end {
			continue
		}
		out.Write(src[last:edit.start])
		out.WriteString(edit.text)
		last = edit.end
	}
	out.Write(src[last:])
	return []byte(out.String()), nil
}

// gkDeclaredNames lists top-level names introduced by a declaration. Class
// fields and methods are included because they are private until exported too.
func gkDeclaredNames(decl *gkDecl) []string {
	switch decl.kind {
	case gkDeclFunc: {
		for i, tok := range decl.header {
			if tok.kind != gkTokenIdent || tok.text != "func" {
				continue
			}
			from := i + 1
			if j := gkNextSignificantToken(decl.header, from); j >= 0 &&
				decl.header[j].kind == gkTokenPunct && decl.header[j].text == "(" {
				depth := 0
				for k := j; k < len(decl.header); k++ {
					if decl.header[k].text == "(" {
						depth++
					} else if decl.header[k].text == ")" {
						depth--
						if depth == 0 {
							from = k + 1
							break
						}
					}
				}
			}
			name := gkNextIdent(decl.header, from)
			if name == "" {
				return nil
			}
			return []string{name}
		}
	}
	case gkDeclInterface: {
		if decl.iface != nil {
			return []string{decl.iface.name}
		}
	}
	case gkDeclClass: {
		if decl.class == nil {
			return nil
		}
		names := []string{decl.class.name}
		seen := map[string]bool{decl.class.name: true}
		add := func(name string) {
			if name == "" || seen[name] {
				return
			}
			seen[name] = true
			names = append(names, name)
		}
		for _, field := range decl.class.fields {
			add(field.name)
		}
		for _, method := range decl.class.methods {
			if !method.ctor {
				add(method.name)
			}
		}
		if ctor := gkConstructor(decl.class); ctor != nil {
			assignments := []gkAssign{}
			gkScanAssignments(ctor.body.stmts, &assignments)
			for _, assign := range assignments {
				add(assign.field)
			}
		}
		return names
	}
	case gkDeclRaw: {
		for i, tok := range decl.header {
			if tok.kind != gkTokenIdent {
				continue
			}
			if tok.text == "var" || tok.text == "const" || tok.text == "type" {
				next := gkNextSignificantToken(decl.header, i+1)
				if next >= 0 && decl.header[next].kind == gkTokenPunct && decl.header[next].text == "(" {
					return nil
				}
				if name := gkNextIdent(decl.header, i+1); name != "" {
					return []string{name}
				}
			}
			return nil
		}
	}
	}
	return nil
}

func gkNextSignificantToken(tokens []gkToken, from int) int {
	for i := from; i < len(tokens); i++ {
		if tokens[i].kind == gkTokenNewline || tokens[i].kind == gkTokenComment {
			continue
		}
		return i
	}
	return -1
}

func gkPrevSignificantToken(tokens []gkToken, from int) (gkToken, bool) {
	for i := from - 1; i >= 0; i-- {
		if tokens[i].kind == gkTokenNewline || tokens[i].kind == gkTokenComment {
			continue
		}
		return tokens[i], true
	}
	return gkToken{}, false
}

func gkNextIdent(tokens []gkToken, from int) string {
	if i := gkNextSignificantToken(tokens, from); i >= 0 && tokens[i].kind == gkTokenIdent {
		return tokens[i].text
	}
	return ""
}

type gkESImport struct {
	tokens    []gkToken
	pathToken gkToken
	def       string
	names     []string
	path      string
	alias     string
}

func gkESImportError(file string, tok gkToken, src []byte, format string, args ...interface{}) error {
	return &gkError{
		file: file, line: tok.line, col: tok.col, msg: fmt.Sprintf(format, args...),
		src: src, start: tok.offset, end: tok.end,
	}
}

// gkESImportEnd returns the end index of the import statement starting after
// the import keyword. Newlines and semicolons at depth zero terminate it.
func gkESImportEnd(tokens []gkToken, from int) int {
	depth := 0
	for i := from; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenNewline && depth == 0 {
			return i
		}
		if tok.kind == gkTokenComment || tok.kind == gkTokenString {
			continue
		}
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[", "{": {
			depth++
		}
		case ")", "]", "}": {
			if depth > 0 {
				depth--
			}
		}
		case ";": {
			if depth == 0 {
				return i
			}
		}
		}
	}
	return len(tokens)
}

func gkESImportNames(tokens []gkToken, left []int, file string, src []byte) ([]string, error) {
	names := []string{}
	expectName := true
	for _, idx := range left[1 : len(left)-1] {
		tok := tokens[idx]
		if tok.kind == gkTokenPunct && tok.text == "," {
			expectName = true
			continue
		}
		if tok.kind != gkTokenIdent || !expectName || tok.text == "_" {
			return nil, gkESImportError(file, tok, src, "import name requires an identifier")
		}
		names = append(names, tok.text)
		expectName = false
	}
	if len(names) == 0 {
		tok := tokens[left[0]]
		return nil, gkESImportError(file, tok, src, "import name list cannot be empty")
	}
	return names, nil
}

/**
 * gkParseESImports recognizes Gecko's ES-module-style imports inside a raw
 * token region. Go-style imports are rejected so every Gecko import uses a
 * local binding and an explicit from "module" clause.
 */
func gkParseESImports(tokens []gkToken, file string, src []byte) ([]gkESImport, error) {
	specs := []gkESImport{}
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind != gkTokenIdent || tok.text != "import" {
			continue
		}
		end := gkESImportEnd(tokens, i+1)
		sig := []int{}
		for j := i + 1; j < end; j++ {
			if tokens[j].kind == gkTokenNewline || tokens[j].kind == gkTokenComment {
				continue
			}
			sig = append(sig, j)
		}
		if len(sig) == 0 {
			return nil, gkESImportError(file, tok, src, "import requires a module path")
		}
		first := tokens[sig[0]]
		if first.kind == gkTokenPunct && first.text == "(" {
			return nil, gkESImportError(file, first, src, "grouped imports are not supported: use import name from \"module\"")
		}
		if first.kind == gkTokenString ||
			(first.kind == gkTokenIdent && len(sig) >= 2 && tokens[sig[1]].kind == gkTokenString) {
			return nil, gkESImportError(file, first, src, "go-style imports are not supported: use import name from \"module\"")
		}
		fromPos := -1
		for n, idx := range sig {
			if tokens[idx].kind == gkTokenIdent && tokens[idx].text == "from" {
				fromPos = n
				break
			}
		}
		if fromPos < 0 {
			return nil, gkESImportError(file, first, src, "invalid import syntax")
		}
		if fromPos+2 != len(sig) || tokens[sig[fromPos+1]].kind != gkTokenString {
			return nil, gkESImportError(file, tokens[sig[fromPos]], src, "import requires 'from \"module\"'")
		}
		pathTok := tokens[sig[fromPos+1]]
		path, err := strconv.Unquote(pathTok.text)
		if err != nil || path == "" {
			return nil, gkESImportError(file, pathTok, src, "import path must be a non-empty string literal")
		}
		spec := gkESImport{tokens: tokens[i:end], pathToken: pathTok, path: path,
			alias: "_geckoImport" + strconv.Itoa(tok.offset)}
		left := sig[:fromPos]
		if len(left) == 1 && tokens[left[0]].kind == gkTokenIdent {
			spec.def = tokens[left[0]].text
		} else if len(left) >= 2 && gkIsPunctToken(tokens[left[0]], "{") &&
			gkIsPunctToken(tokens[left[len(left)-1]], "}") {
			spec.names, err = gkESImportNames(tokens, left, file, src)
			if err != nil {
				return nil, err
			}
		} else if len(left) >= 4 && tokens[left[0]].kind == gkTokenIdent &&
			gkIsPunctToken(tokens[left[1]], ",") && gkIsPunctToken(tokens[left[2]], "{") &&
			gkIsPunctToken(tokens[left[len(left)-1]], "}") {
			spec.def = tokens[left[0]].text
			spec.names, err = gkESImportNames(tokens, left[2:], file, src)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, gkESImportError(file, first, src, "invalid import syntax: use import x, { a, b } from \"module\"")
		}
		specs = append(specs, spec)
		i = end - 1
	}
	return specs, nil
}

func gkLowerESImports(data []byte, tokens []gkToken, file string, base int, src []byte) ([]byte, error) {
	specs, err := gkParseESImports(tokens, file, src)
	if err != nil || len(specs) == 0 {
		return data, err
	}
	var out strings.Builder
	last := 0
	for _, spec := range specs {
		from := spec.tokens[0].offset - base
		to := spec.tokens[len(spec.tokens)-1].end - base
		if from < last || from < 0 || to > len(data) || from > to {
			continue
		}
		out.Write(data[last:from])
		parts := []string{}
		if spec.def != "" {
			parts = append(parts, "import "+gkSafeGoName(spec.def)+" "+spec.pathToken.text)
		}
		if len(spec.names) > 0 {
			parts = append(parts, "import "+spec.alias+" "+spec.pathToken.text)
		}
		out.WriteString(strings.Join(parts, "\n"))
		last = to
	}
	out.Write(data[last:])
	return []byte(out.String()), nil
}

// BuildNameMap computes Go names from every source in a package, so an
// export in one file also applies to references in another file.
func BuildNameMap(files []*File) (*NameMap, error) {
	declared := map[string]bool{}
	exports := map[string]bool{}
	classes := map[string]*gkClass{}
	interfaces := map[string]*gkInterface{}
	interfaceFields := map[string]string{}
	exportTokens := map[string]gkToken{}
	exportFiles := map[string]*File{}
	importSpecs := []gkESImport{}
	for _, file := range files {
		for i := range file.decls {
			decl := &file.decls[i]
			switch decl.kind {
			case gkDeclExport: {
				if decl.exp != nil {
					for i, name := range decl.exp.names {
						exports[name] = true
						if i < len(decl.exp.tokens) {
							exportTokens[name] = decl.exp.tokens[i]
							exportFiles[name] = file
						}
					}
				}
			}
			case gkDeclClass: {
				if decl.class != nil {
					classes[decl.class.name] = decl.class
				}
			}
			case gkDeclInterface: {
				if decl.iface != nil {
					interfaces[decl.iface.name] = decl.iface
					for _, field := range decl.iface.fields {
						interfaceFields[field.name] = decl.iface.name
					}
				}
			}
			case gkDeclRaw: {
				specs, err := gkParseESImports(decl.header, file.file, file.src)
				if err != nil {
					return nil, err
				}
				importSpecs = append(importSpecs, specs...)
			}
			}
			for _, name := range gkDeclaredNames(decl) {
				declared[name] = true
			}
		}
	}
	// Interface fields are part of the interface's visibility: exporting the
	// interface promotes them, but naming a field directly is a mistake.
	for name := range exports {
		if owner, ok := interfaceFields[name]; ok && !declared[name] {
			tok := exportTokens[name]
			file := exportFiles[name]
			msg := fmt.Sprintf("cannot export interface field %q directly: use 'export %s'", name, owner)
			return nil, &gkError{
				file: file.file, line: tok.line, col: tok.col, msg: msg,
				src: file.src, start: tok.offset, end: tok.end,
			}
		}
	}
	fieldExports := []string{}
	for name := range exports {
		if iface := interfaces[name]; iface != nil {
			for _, field := range iface.fields {
				fieldExports = append(fieldExports, field.name)
			}
		}
	}
	for _, name := range fieldExports {
		exports[name] = true
	}
	names := &NameMap{toGo: map[string]string{}, exports: map[string]string{}, classes: classes}
	owners := map[string]string{}
	register := func(name, goName, owner string) error {
		if prev, ok := owners[goName]; ok && prev != owner {
			return fmt.Errorf("%q and %q both map to Go name %q", prev, name, goName)
		}
		owners[goName] = owner
		names.toGo[name] = goName
		return nil
	}
	for name := range declared {
		goName := gkSafeGoName(gkLowerFirst(name))
		if exports[name] {
			goName = gkSafeGoName(gkTitle(name))
		}
		if err := register(name, goName, name); err != nil {
			return nil, err
		}
	}
	for name := range exports {
		goName := gkSafeGoName(gkTitle(name))
		if err := register(name, goName, name); err != nil {
			return nil, err
		}
	}
	importNames := map[string]bool{}
	for _, spec := range importSpecs {
		if spec.def != "" {
			if importNames[spec.def] {
				return nil, fmt.Errorf("duplicate import name %q", spec.def)
			}
			importNames[spec.def] = true
			if err := register(spec.def, gkSafeGoName(spec.def), "import "+spec.def); err != nil {
				return nil, err
			}
		}
		for _, name := range spec.names {
			if importNames[name] {
				return nil, fmt.Errorf("duplicate import name %q", name)
			}
			importNames[name] = true
			goName := spec.alias + "." + gkTitle(name)
			if err := register(name, goName, "import "+name); err != nil {
				return nil, err
			}
		}
	}
	for name, goName := range names.toGo {
		if exports[name] {
			names.exports[name] = goName
		}
	}
	return names, nil
}

type gkBlock struct {
	stmts []gkStmt
	term  []gkToken
}

func (*gkBlock) gkStmtNode() {}

type gkSimple struct {
	tokens []gkToken
}

func (*gkSimple) gkStmtNode() {}

type gkIf struct {
	cond      []gkToken
	body      *gkBlock
	elseIf    *gkIf
	elseBlock *gkBlock
}

func (*gkIf) gkStmtNode() {}

type gkFor struct {
	cond []gkToken
	body *gkBlock
}

func (*gkFor) gkStmtNode() {}

type gkWhile struct {
	cond []gkToken
	body *gkBlock
}

func (*gkWhile) gkStmtNode() {}

type gkTry struct {
	body      *gkBlock
	catchVar  []gkToken
	catchBody *gkBlock
	finally   *gkBlock
}

func (*gkTry) gkStmtNode() {}

type gkThrow struct {
	tokens []gkToken
	term   []gkToken
}

func (*gkThrow) gkStmtNode() {}

type gkSwitch struct {
	tag    []gkToken
	shared []gkStmt
	cases  []*gkCase
	sel    bool
	term   []gkToken
}

func (*gkSwitch) gkStmtNode() {}

type gkCase struct {
	leading []gkToken
	label   []gkToken
	body    *gkBlock
	def     bool
}

func (*gkCase) gkStmtNode() {}

// --- Parser --------------------------------------------------------------

type gkParser struct {
	file      string
	src       []byte
	tokens    []gkToken
	pos       int
	typed     bool
	typeNames map[string]bool
}

func Parse(src []byte, file string) (*File, error) {
	return ParseWithMode(src, file, false)
}

/**
 * ParseWithMode parses sources for a manifest type mode. Common mode keeps
 * inference; typed mode requires explicit types on every declaration and
 * arrow parameter. Formatting always uses Parse so it stays mode-agnostic.
 */
func ParseWithMode(src []byte, file string, typed bool) (*File, error) {
	lexer := gkNewLexer(src)
	var tokens []gkToken
	for  {
		tok := lexer.next()
		tokens = append(tokens, tok)
		if tok.kind == gkTokenEOF {
			break
		}
	}
	p := &gkParser{file: file, src: src, tokens: tokens, typed: typed}
	return p.parseFile()
}

func (p *gkParser) fail(tok gkToken, format string, args ...interface{}) error {
	return &gkError{
		file: p.file, line: tok.line, col: tok.col, msg: fmt.Sprintf(format, args...),
		src: p.src, start: tok.offset, end: tok.end,
	}
}

// failOffsets reports a diagnostic over an exact source byte range, which GkDoc
// uses to point at a tag name or type inside a documentation comment.
func (p *gkParser) failOffsets(start, end int, format string, args ...interface{}) error {
	if start < 0 {
		start = 0
	}
	if start > len(p.src) {
		start = len(p.src)
	}
	if end < start || end > len(p.src) {
		end = start
		if end < len(p.src) {
			end++
		}
	}
	line, col := gkLineColAt(p.src, start)
	return &gkError{
		file: p.file, line: line, col: col, msg: fmt.Sprintf(format, args...),
		src: p.src, start: start, end: end,
	}
}

func (p *gkParser) checkAnnotations(tokens []gkToken) error {
	return gkCheckAnnotations(p.file, p.src, tokens, p.typed)
}

/**
 * checkGkDocParams validates @param tags against a declaration's parameters.
 * In common mode a documented type also becomes the parameter's type during
 * lowering; in typed mode it must agree with the explicit annotation.
 */
func (p *gkParser) checkGkDocParams(doc []gkToken, owner string, params []gkParam) (map[string]string, error) {
	hints := map[string]string{}
	if len(doc) == 0 {
		return hints, nil
	}
	byName := map[string]gkParam{}
	for _, param := range params {
		byName[param.name] = param
	}
	seen := map[string]bool{}
	for _, tok := range doc {
		if !gkIsGkDocComment(tok) {
			continue
		}
		for _, tag := range gkParseGkDoc(tok) {
			if tag.tag != "param" {
				continue
			}
			if tag.name == "" {
				return nil, p.failOffsets(tag.tagStart, tag.tagEnd,
					"GkDoc @param requires a name: use @param { Type } name - description")
			}
			if tag.typeText == "" {
				return nil, p.failOffsets(tag.nameStart, tag.nameEnd,
					"GkDoc @param %q requires a type: use @param { Type } %s", tag.name, tag.name)
			}
			typed := gkMapGkDocType(tag.typeText, p.typeNames)
			if typed == "" {
				return nil, p.failOffsets(tag.typeStart, tag.typeEnd,
					"GkDoc @param type %q is not a valid Gecko type", tag.typeText)
			}
			param, found := byName[tag.name]
			if !found {
				return nil, p.failOffsets(tag.nameStart, tag.nameEnd,
					"GkDoc @param %q does not match a parameter in %s", tag.name, owner)
			}
			if seen[tag.name] {
				return nil, p.failOffsets(tag.nameStart, tag.nameEnd,
					"GkDoc @param %q is documented more than once in %s", tag.name, owner)
			}
			seen[tag.name] = true
			declared := gkMapTypeTokens(param.typeTokens)
			if declared == "" {
				hints[tag.name] = typed
				continue
			}
			if declared != typed {
				return nil, p.failOffsets(tag.typeStart, tag.typeEnd,
					"GkDoc @param %q type does not match %s: expected %s, got %s",
					tag.name, owner, declared, typed)
			}
		}
	}
	return hints, nil
}

func (p *gkParser) checkGkDoc(doc, header []gkToken) (map[string]string, error) {
	if len(header) == 0 {
		return map[string]string{}, nil
	}
	name, params, _, ok := gkFuncHeaderParts(header)
	if !ok {
		return map[string]string{}, nil
	}
	return p.checkGkDocParams(doc, name, gkParseParams(params))
}

func (p *gkParser) cur() gkToken {
	return p.tokens[p.pos]
}

func (p *gkParser) advance() gkToken {
	tok := p.tokens[p.pos]
	if tok.kind != gkTokenEOF {
		p.pos++
	}
	return tok
}

func (p *gkParser) skipNewlines() {
	for p.cur().kind == gkTokenNewline {
		p.advance()
	}
}

/**
 * gkNextTokenIndex returns the next significant token, skipping newlines and
 * comments. Raw token slices (conditions, simple statements, headers) are not
 * parsed statement by statement, so control keywords hidden inside them need
 * the same mandatory-parentheses check as the rest of the source.
 */
func gkNextTokenIndex(tokens []gkToken, from int) int {
	for i := from; i < len(tokens); i++ {
		if tokens[i].kind == gkTokenNewline || tokens[i].kind == gkTokenComment {
			continue
		}
		return i
	}
	return -1
}

func gkPrevSignificant(tokens []gkToken, from int) (gkToken, bool) {
	for i := from - 1; i >= 0; i-- {
		if tokens[i].kind == gkTokenNewline || tokens[i].kind == gkTokenComment {
			continue
		}
		return tokens[i], true
	}
	return gkToken{}, false
}

// gkIsDefine reports whether the token at i starts ':='. Gecko uses
// 'var name = value' instead, so the short declaration is rejected.
func gkIsDefine(tokens []gkToken, i int) bool {
	if i+1 >= len(tokens) {
		return false
	}
	colon, eq := tokens[i], tokens[i+1]
	return colon.kind == gkTokenPunct && colon.text == ":" &&
		eq.kind == gkTokenPunct && eq.text == "=" &&
		colon.end == eq.offset
}

/**
 * gkFindCaseColonTokens finds the ':' that ends a case expression, skipping
 * balanced parentheses and brackets. It mirrors the textual translator so
 * nested expressions such as case f(x): are accepted.
 */
func gkFindCaseColonTokens(tokens []gkToken, from int) int {
	paren, bracket := 0, 0
	for i := from; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenNewline || tok.kind == gkTokenComment {
			continue
		}
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(": {
			paren++
		}
		case ")": {
			if paren > 0 {
				paren--
			}
		}
		case "[": {
			bracket++
		}
		case "]": {
			if bracket > 0 {
				bracket--
			}
		}
		case ":": {
			if paren == 0 && bracket == 0 {
				return i
			}
		}
		case "{", "}": {
			return -1
		}
		}
	}
	return -1
}

func (p *gkParser) checkRaw(tokens []gkToken) error {
	for i, tok := range tokens {
		if tok.kind == gkTokenPunct && tok.text == ":" && gkIsDefine(tokens, i) {
			return p.fail(tok, "':=' is not Gecko syntax: use 'var name = value'")
		}
		if tok.kind != gkTokenIdent {
			continue
		}
		switch tok.text {
		case "nil": {
			return p.fail(tok, "'nil' is not Gecko syntax: use 'null'")
		}
		case "if", "for", "while", "switch": {
			next := gkNextTokenIndex(tokens, i+1)
			if next < 0 || tokens[next].kind != gkTokenPunct || tokens[next].text != "(" {
				return p.fail(tok, "%s requires parentheses: use %s (...) { ... }", tok.text, tok.text)
			}
		}
		case "case", "default": {
			colon := gkFindCaseColonTokens(tokens, i+1)
			if colon < 0 || tokens[colon].kind != gkTokenPunct || tokens[colon].text != ":" {
				return p.fail(tok, "missing ':' after %s", tok.text)
			}
			block := gkNextTokenIndex(tokens, colon+1)
			if block < 0 || tokens[block].kind != gkTokenPunct || tokens[block].text != "{" {
				return p.fail(tok, "%s clause requires a braced block: use %s <expr>: { ... }", tok.text, tok.text)
			}
		}
		case "try", "catch", "finally", "throw": {
			return p.fail(tok, "%s is only valid as a statement, not inside a function literal", tok.text)
		}
		}
	}
	return nil
}

/**
 * gkIsDeclStart reports whether keyword starts a new top-level declaration
 * rather than an identifier inside an expression or type literal. Unlike
 * gkPrevSignificant, it keeps newline tokens: "import \"fmt\"\nfunc main" has
 * a declaration on the next line even though the previous significant token
 * is a string literal.
 */
func gkIsDeclStart(tokens []gkToken, pos int, keyword string) bool {
	i := pos - 1
	for i >= 0 && tokens[i].kind == gkTokenComment {
		i--
	}
	if i < 0 {
		return true
	}
	prev := tokens[i]
	if prev.kind == gkTokenNewline || prev.text == ";" || prev.text == "}" {
		return true
	}
	if keyword == "func" && (prev.text == "=" || prev.text == ",") {
		return false
	}
	return false
}

func gkIsSemi(tok gkToken) bool {
	return tok.kind == gkTokenPunct && tok.text == ";"
}

/**
 * gkConsumeSemi consumes a trailing semicolon, which Gecko treats as an
 * optional statement terminator. The token is kept in the AST so gecko fmt can
 * preserve the spelling.
 */
func (p *gkParser) gkConsumeSemi() []gkToken {
	if gkIsSemi(p.cur()) {
		return []gkToken{p.advance()}
	}
	return nil
}

func (p *gkParser) parseFile() (*File, error) {
	file := &File{file: p.file, src: p.src, typed: p.typed}
	p.typeNames = gkCollectTypeNames(p.tokens)
	pendingDoc := []gkToken{}
	attachDoc := func(decl *gkDecl) error {
		if len(pendingDoc) == 0 {
			return nil
		}
		hints, err := p.checkGkDoc(pendingDoc, decl.header)
		if err != nil {
			return err
		}
		decl.doc = pendingDoc
		decl.docParamTypes = hints
		pendingDoc = nil
		return nil
	}
	for p.cur().kind != gkTokenEOF {
		p.skipNewlines()
		for gkIsSemi(p.cur()) {
			p.advance()
		}
		if p.cur().kind == gkTokenEOF {
			break
		}
		if gkIsGkDocComment(p.cur()) {
			pendingDoc = append(pendingDoc, p.advance())
			for p.cur().kind == gkTokenNewline {
				pendingDoc = append(pendingDoc, p.advance())
			}
			continue
		}
		if p.cur().kind == gkTokenIdent {
			switch p.cur().text {
			case "func": {
				decl, err := p.parseDecl()
				if err != nil {
					return nil, err
				}
				decl.kind = gkDeclFunc
				if err := attachDoc(decl); err != nil {
					return nil, err
				}
				file.decls = append(file.decls, *decl)
				continue
			}
			case "export": {
				decl, err := p.parseExport()
				if err != nil {
					return nil, err
				}
				if err := attachDoc(decl); err != nil {
					return nil, err
				}
				file.decls = append(file.decls, *decl)
				continue
			}
			case "interface": {
				decl, err := p.parseInterface()
				if err != nil {
					return nil, err
				}
				if err := attachDoc(decl); err != nil {
					return nil, err
				}
				file.decls = append(file.decls, *decl)
				continue
			}
			case "class": {
				decl, err := p.parseClass()
				if err != nil {
					return nil, err
				}
				if err := attachDoc(decl); err != nil {
					return nil, err
				}
				file.decls = append(file.decls, *decl)
				continue
			}
			}
		}
		start := p.pos
		depth, paren, bracket := 0, 0, 0
		for p.cur().kind != gkTokenEOF {
			tok := p.cur()
			top := depth == 0 && paren == 0 && bracket == 0
			if top && tok.kind == gkTokenIdent &&
				(tok.text == "func" || tok.text == "export" || tok.text == "interface" || tok.text == "class") &&
				gkIsDeclStart(p.tokens, p.pos, tok.text) {
				break
			}
			if top && gkIsGkDocComment(tok) {
				break
			}
			if top && gkIsSemi(tok) {
				p.advance()
				break
			}
			p.advance()
			if tok.kind == gkTokenPunct && tok.text == "{" {
				depth++
			} else if tok.kind == gkTokenPunct && tok.text == "}" {
				depth--
			} else if tok.kind == gkTokenPunct && tok.text == "(" {
				paren++
			} else if tok.kind == gkTokenPunct && tok.text == ")" {
				paren--
			} else if tok.kind == gkTokenPunct && tok.text == "[" {
				bracket++
			} else if tok.kind == gkTokenPunct && tok.text == "]" {
				bracket--
			}
		}
		header := p.tokens[start:p.pos]
		if err := p.checkRaw(header); err != nil {
			return nil, err
		}
		if _, err := gkParseESImports(header, p.file, p.src); err != nil {
			return nil, err
		}
		if err := p.checkAnnotations(header); err != nil {
			return nil, err
		}
		decl := &gkDecl{header: header, kind: gkDeclRaw}
		if err := attachDoc(decl); err != nil {
			return nil, err
		}
		file.decls = append(file.decls, *decl)
	}
	if len(pendingDoc) > 0 {
		file.decls = append(file.decls, gkDecl{header: pendingDoc, kind: gkDeclRaw})
	}
	return file, nil
}

func (p *gkParser) skipTrivia() {
	for p.cur().kind == gkTokenNewline || p.cur().kind == gkTokenComment {
		p.advance()
	}
}

func gkTokensContain(tokens []gkToken, word string) bool {
	for _, tok := range tokens {
		if tok.kind == gkTokenIdent && tok.text == word {
			return true
		}
	}
	return false
}

func (p *gkParser) parseExport() (*gkDecl, error) {
	start := p.pos
	p.advance() // export
	names := []string{}
	nameTokens := []gkToken{}
	p.skipTrivia()
	if p.cur().kind == gkTokenPunct && p.cur().text == "{" {
		p.advance()
		for p.cur().kind != gkTokenEOF {
			for p.cur().kind == gkTokenNewline || p.cur().kind == gkTokenComment || p.cur().text == "," {
				p.advance()
			}
			if p.cur().kind == gkTokenPunct && p.cur().text == "}" {
				p.advance()
				break
			}
			if p.cur().kind != gkTokenIdent {
				return nil, p.fail(p.cur(), "expected a name in export list")
			}
			name := p.advance()
			names = append(names, name.text)
			nameTokens = append(nameTokens, name)
			p.skipTrivia()
		}
	} else {
		if p.cur().kind != gkTokenIdent {
			return nil, p.fail(p.cur(), "export requires a name or a braced list")
		}
		name := p.advance()
		names = append(names, name.text)
		nameTokens = append(nameTokens, name)
		for p.cur().kind == gkTokenPunct && p.cur().text == "," {
			p.advance()
			if p.cur().kind != gkTokenIdent {
				return nil, p.fail(p.cur(), "expected a name in export list")
			}
			name := p.advance()
			names = append(names, name.text)
			nameTokens = append(nameTokens, name)
		}
		for p.cur().kind != gkTokenEOF && p.cur().kind != gkTokenNewline && p.cur().text != ";" {
			p.advance()
		}
	}
	if len(names) == 0 {
		return nil, p.fail(p.cur(), "export list cannot be empty")
	}
	p.gkConsumeSemi()
	return &gkDecl{kind: gkDeclExport, raw: p.tokens[start:p.pos], exp: &gkExport{names: names, tokens: nameTokens}}, nil
}

func (p *gkParser) parseFields() ([]gkField, error) {
	fields := []gkField{}
	for p.cur().kind != gkTokenEOF {
		for p.cur().kind == gkTokenNewline || p.cur().kind == gkTokenComment ||
			p.cur().text == "," || p.cur().text == ";" {
			p.advance()
		}
		if p.cur().kind == gkTokenPunct && p.cur().text == "}" {
			p.advance()
			return fields, nil
		}
		if p.cur().kind != gkTokenIdent {
			return nil, p.fail(p.cur(), "expected a field name")
		}
		name := p.advance().text
		p.skipTrivia()
		if p.cur().kind != gkTokenPunct || p.cur().text != ":" {
			return nil, p.fail(p.cur(), "expected ':' after field %q", name)
		}
		p.advance()
		start := p.pos
		depth := 0
		for p.cur().kind != gkTokenEOF {
			tok := p.cur()
			if depth == 0 && (tok.kind == gkTokenNewline || tok.text == "," || tok.text == ";" ||
				(tok.kind == gkTokenPunct && tok.text == "}")) {
				break
			}
			if tok.kind == gkTokenPunct && (tok.text == "[" || tok.text == "{" || tok.text == "(") {
				depth++
			} else if tok.kind == gkTokenPunct && (tok.text == "]" || tok.text == "}" || tok.text == ")") {
				depth--
			}
			p.advance()
		}
		typeTokens := p.tokens[start:p.pos]
		if len(typeTokens) == 0 {
			return nil, p.fail(p.cur(), "missing type for field %q", name)
		}
		fields = append(fields, gkField{name: name, typeTokens: typeTokens})
	}
	return nil, p.fail(p.cur(), "unterminated field list")
}

func (p *gkParser) parseInterface() (*gkDecl, error) {
	start := p.pos
	p.advance() // interface
	p.skipTrivia()
	if p.cur().kind != gkTokenIdent {
		return nil, p.fail(p.cur(), "interface requires a name")
	}
	nameTok := p.advance()
	name := nameTok.text
	if !gkIsPascalCase(name) {
		return nil, p.fail(nameTok, "interface name must be PascalCase: use 'interface User'")
	}
	p.skipTrivia()
	typeParams := []gkParam{}
	if p.cur().kind == gkTokenPunct && p.cur().text == "[" {
		open := p.pos
		close := gkMatchDelimiter(p.tokens, open)
		if close < 0 {
			return nil, p.fail(p.cur(), "unterminated type parameters for interface %s", name)
		}
		typeParams = gkParseParams(p.tokens[open+1 : close])
		for _, param := range typeParams {
			if len(param.typeTokens) == 0 {
				return nil, p.fail(p.tokens[open], "type parameter requires ':': use '[T: any]'")
			}
		}
		p.pos = close + 1
		p.skipTrivia()
	}
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected '{' after interface %s", name)
	}
	p.advance()
	fields, err := p.parseFields()
	if err != nil {
		return nil, err
	}
	p.gkConsumeSemi()
	return &gkDecl{kind: gkDeclInterface, raw: p.tokens[start:p.pos], iface: &gkInterface{name: name, typeParams: typeParams, fields: fields}}, nil
}

func gkParseParams(tokens []gkToken) []gkParam {
	params := []gkParam{}
	start := 0
	depth := 0
	for i := 0; i <= len(tokens); i++ {
		if i < len(tokens) {
			tok := tokens[i]
			if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
				depth++
			} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
				depth--
			}
		}
		if i < len(tokens) && !(depth == 0 && tokens[i].kind == gkTokenPunct && tokens[i].text == ",") {
			continue
		}
		part := tokens[start:i]
		start = i + 1
		colon := -1
		partDepth := 0
		for j, tok := range part {
			if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
				partDepth++
			} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
				partDepth--
			} else if partDepth == 0 && tok.kind == gkTokenPunct && tok.text == ":" {
				colon = j
				break
			}
		}
		property := false
		modifierEnd := len(part)
		if colon >= 0 {
			modifierEnd = colon
		}
		for _, tok := range part[:modifierEnd] {
			if tok.kind == gkTokenIdent && gkIsClassModifier(tok.text) {
				property = true
				break
			}
		}
		if colon >= 0 {
			name := ""
			for j := colon - 1; j >= 0; j-- {
				if part[j].kind == gkTokenIdent && !gkIsClassModifier(part[j].text) {
					name = part[j].text
					break
				}
			}
			if name != "" {
				params = append(params, gkParam{name: name, typeTokens: part[colon+1:], property: property})
			}
			continue
		}
		name := ""
		for _, tok := range part {
			if tok.kind == gkTokenIdent && !gkIsClassModifier(tok.text) {
				name = tok.text
				break
			}
		}
		if name != "" {
			params = append(params, gkParam{name: name, property: property})
		}
	}
	return params
}

/**
 * gkFirstUntypedParam reports the first parameter that has no ': Type'
 * annotation. Class headers and top-level functions need this check while
 * parsing their bodies instead of relying on gkAnnotationScanner alone.
 */
func gkFirstUntypedParam(tokens []gkToken) (string, gkToken, bool) {
	start := 0
	depth := 0
	for i := 0; i <= len(tokens); i++ {
		if i < len(tokens) {
			tok := tokens[i]
			if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
				depth++
			} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
				depth--
			}
		}
		if i < len(tokens) && !(depth == 0 && tokens[i].kind == gkTokenPunct && tokens[i].text == ",") {
			continue
		}
		part := tokens[start:i]
		start = i + 1
		typed := false
		partDepth := 0
		for _, tok := range part {
			if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
				partDepth++
			} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
				partDepth--
			} else if partDepth == 0 && tok.kind == gkTokenPunct && tok.text == ":" {
				typed = true
				break
			}
		}
		if typed {
			continue
		}
		for _, tok := range part {
			if tok.kind == gkTokenIdent && !gkIsClassModifier(tok.text) {
				return tok.text, tok, true
			}
		}
	}
	return "", gkToken{}, false
}

func (p *gkParser) parseMethod(name string, ctor bool) (*gkMethod, error) {
	headerStart := p.pos - 1
	p.skipTrivia()
	if p.cur().kind != gkTokenPunct || p.cur().text != "(" {
		return nil, p.fail(p.cur(), "expected '(' after method %s", name)
	}
	p.advance()
	start := p.pos
	depth := 1
	for p.cur().kind != gkTokenEOF {
		tok := p.cur()
		if tok.kind == gkTokenPunct && tok.text == "(" {
			depth++
		} else if tok.kind == gkTokenPunct && tok.text == ")" {
			depth--
			if depth == 0 {
				break
			}
		}
		p.advance()
	}
	if p.cur().kind == gkTokenEOF {
		return nil, p.fail(p.cur(), "unterminated parameter list for %s", name)
	}
	paramTokens := p.tokens[start:p.pos]
	params := gkParseParams(paramTokens)
	p.advance()
	p.skipTrivia()
	result := []gkToken{}
	if p.cur().kind == gkTokenPunct && p.cur().text == ":" {
		p.advance()
		resultStart := p.pos
		resultEnd := gkFindTypeEnd(p.tokens, p.pos, ",;)", true)
		result = p.tokens[resultStart:resultEnd]
		p.pos = resultEnd
		p.skipTrivia()
		if ctor {
			return nil, p.fail(p.cur(), "constructor cannot declare a result")
		}
	} else if gkLooksLikeTypeStart(p.cur()) {
		return nil, p.fail(p.cur(), "method results require ':': use '): Type'")
	}
	if err := p.checkAnnotations(p.tokens[headerStart:p.pos]); err != nil {
		return nil, err
	}
	if p.typed {
		if paramName, tok, ok := gkFirstUntypedParam(paramTokens); ok {
			return nil, p.fail(tok, "typed mode requires explicit types: use '%s: Type'", paramName)
		}
	}
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected a body for method %s", name)
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	if p.typed && !ctor && len(result) == 0 {
		exprs := [][]gkToken{}
		gkScanReturnExprs(body.stmts, &exprs)
		if len(exprs) > 0 {
			return nil, p.fail(p.tokens[headerStart], "typed mode requires explicit types: use '): Type'")
		}
	}
	return &gkMethod{name: name, params: params, resultTokens: result, body: body, ctor: ctor}, nil
}

func (p *gkParser) parseClass() (*gkDecl, error) {
	start := p.pos
	p.advance() // class
	p.skipTrivia()
	if p.cur().kind != gkTokenIdent {
		return nil, p.fail(p.cur(), "class requires a name")
	}
	nameTok := p.advance()
	name := nameTok.text
	if !gkIsPascalCase(name) {
		return nil, p.fail(nameTok, "class name must be PascalCase: use 'class Person'")
	}
	parent := ""
	p.skipTrivia()
	if p.cur().kind == gkTokenIdent && p.cur().text == "extends" {
		p.advance()
		p.skipTrivia()
		if p.cur().kind != gkTokenIdent {
			return nil, p.fail(p.cur(), "expected a parent class after extends")
		}
		parentTok := p.advance()
		parent = parentTok.text
		if !gkIsPascalCase(parent) {
			return nil, p.fail(parentTok, "parent class name must be PascalCase: use 'class Animal'")
		}
		p.skipTrivia()
	}
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected '{' after class %s", name)
	}
	p.advance()
	class := &gkClass{name: name, parent: parent, methods: []*gkMethod{}, fields: []gkField{}}
	pendingDoc := []gkToken{}
	for p.cur().kind != gkTokenEOF {
		for p.cur().kind == gkTokenNewline || p.cur().kind == gkTokenComment ||
			p.cur().text == "," || p.cur().text == ";" {
			if gkIsGkDocComment(p.cur()) {
				pendingDoc = append(pendingDoc, p.advance())
			} else {
				p.advance()
			}
		}
		if p.cur().kind == gkTokenPunct && p.cur().text == "}" {
			p.advance()
			p.gkConsumeSemi()
			return &gkDecl{kind: gkDeclClass, raw: p.tokens[start:p.pos], class: class}, nil
		}
		if p.cur().kind != gkTokenIdent {
			return nil, p.fail(p.cur(), "expected a method or field in class %s", name)
		}
		memberStart := p.pos
		if p.cur().kind == gkTokenIdent && gkIsClassModifier(p.cur().text) {
			next := gkSkipTriviaIndex(p.tokens, p.pos+1)
			if next < len(p.tokens) && p.tokens[next].kind == gkTokenIdent {
				p.advance()
				p.skipTrivia()
				memberStart = p.pos
			}
		}
		memberName := p.advance().text
		p.skipTrivia()
		if p.cur().kind == gkTokenPunct && p.cur().text == "(" {
			ctor := memberName == "constructor"
			method, err := p.parseMethod(memberName, ctor)
			if err != nil {
				return nil, err
			}
			if len(pendingDoc) > 0 {
				hints, err := p.checkGkDocParams(pendingDoc, memberName, method.params)
				if err != nil {
					return nil, err
				}
				method.doc = pendingDoc
				method.docParamTypes = hints
				pendingDoc = nil
			}
			tokens := p.tokens[memberStart:p.pos]
			if !ctor && gkTokensContain(tokens, "super") {
				return nil, p.fail(p.cur(), "super is only valid in a constructor")
			}
			if ctor && parent == "" && gkTokensContain(tokens, "super") {
				return nil, p.fail(p.cur(), "super requires a class with extends")
			}
			if ctor && gkConstructor(class) != nil {
				return nil, p.fail(p.cur(), "class %s already has a constructor", name)
			}
			class.methods = append(class.methods, method)
			continue
		}
		if p.cur().kind != gkTokenPunct || p.cur().text != ":" {
			return nil, p.fail(p.cur(), "expected '(' or ':' after %s", memberName)
		}
		p.advance() // ':'
		startField := p.pos
		depth := 0
		for p.cur().kind != gkTokenEOF {
			tok := p.cur()
			if depth == 0 && (tok.kind == gkTokenNewline || tok.text == "," || tok.text == ";" ||
				(tok.kind == gkTokenPunct && tok.text == "}")) {
				break
			}
			if tok.kind == gkTokenPunct && (tok.text == "[" || tok.text == "{" || tok.text == "(") {
				depth++
			} else if tok.kind == gkTokenPunct && (tok.text == "]" || tok.text == "}" || tok.text == ")") {
				depth--
			}
			p.advance()
		}
		class.fields = append(class.fields, gkField{name: memberName, typeTokens: p.tokens[startField:p.pos]})
	}
	return nil, p.fail(p.cur(), "unterminated class %s", name)
}

// gkSkipBraceGroup consumes a balanced { ... } group inside a declaration
// header, such as the body of an interface or struct type.
func (p *gkParser) gkSkipBraceGroup() {
	depth := 0
	for p.cur().kind != gkTokenEOF {
		tok := p.cur()
		p.advance()
		if tok.kind == gkTokenPunct && tok.text == "{" {
			depth++
		} else if tok.kind == gkTokenPunct && tok.text == "}" && depth > 0 {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

/**
 * gkFuncHeaderParts splits a function header into its name, parameter tokens
 * and optional result annotation. Headers it cannot describe stay on the
 * generic raw emission path.
 */
func gkFuncHeaderParts(tokens []gkToken) (name string, params []gkToken, result []gkToken, ok bool) {
	i := gkSkipTriviaIndex(tokens, 0)
	if i >= len(tokens) || !gkIsIdentToken(tokens[i], "func") {
		return
	}
	i = gkSkipTriviaIndex(tokens, i+1)
	if i < len(tokens) && gkIsPunctToken(tokens[i], "(") {
		close := gkMatchDelimiter(tokens, i)
		if close < 0 || close >= len(tokens) {
			return
		}
		i = gkSkipTriviaIndex(tokens, close+1)
	}
	if i >= len(tokens) || tokens[i].kind != gkTokenIdent {
		return
	}
	name = tokens[i].text
	i = gkSkipTriviaIndex(tokens, i+1)
	if i < len(tokens) && gkIsPunctToken(tokens[i], "[") {
		close := gkMatchDelimiter(tokens, i)
		if close < 0 || close >= len(tokens) {
			return
		}
		i = gkSkipTriviaIndex(tokens, close+1)
	}
	if i >= len(tokens) || !gkIsPunctToken(tokens[i], "(") {
		return
	}
	close := gkMatchDelimiter(tokens, i)
	if close < 0 || close >= len(tokens) {
		return
	}
	params = tokens[i+1 : close]
	i = gkSkipTriviaIndex(tokens, close+1)
	if i < len(tokens) && gkIsPunctToken(tokens[i], ":") {
		from, to := gkTrimLiteralRange(tokens, i+1, len(tokens))
		result = tokens[from:to]
	}
	return name, params, result, true
}

func (p *gkParser) parseDecl() (*gkDecl, error) {
	start := p.pos
	parenDepth, bracketDepth := 0, 0
	for p.cur().kind != gkTokenEOF {
		tok := p.cur()
		if tok.kind == gkTokenPunct && tok.text == "{" {
			prev, hasPrev := gkPrevSignificant(p.tokens, p.pos)
			typeLiteral := hasPrev && (prev.text == "struct" || prev.text == "interface")
			if parenDepth == 0 && bracketDepth == 0 && !typeLiteral {
				headerEnd := p.pos
				body, err := p.parseBlock()
				if err != nil {
					return nil, err
				}
				header := p.tokens[start:headerEnd]
				if err := p.checkRaw(header); err != nil {
					return nil, err
				}
				if err := p.checkAnnotations(header); err != nil {
					return nil, err
				}
				if p.typed {
					if _, paramTokens, result, ok := gkFuncHeaderParts(header); ok {
						if paramName, tok, untyped := gkFirstUntypedParam(paramTokens); untyped {
							return nil, p.fail(tok, "typed mode requires explicit types: use '%s: Type'", paramName)
						}
						if len(result) == 0 {
							exprs := [][]gkToken{}
							gkScanReturnExprs(body.stmts, &exprs)
							if len(exprs) > 0 {
								return nil, p.fail(header[0], "typed mode requires explicit types: use '): Type'")
							}
						}
					}
				}
				return &gkDecl{header: header, body: body}, nil
			}
			p.gkSkipBraceGroup()
			continue
		}
		switch tok.text {
		case "(": {
			parenDepth++
		}
		case ")": {
			if parenDepth > 0 {
				parenDepth--
			}
		}
		case "[": {
			bracketDepth++
		}
		case "]": {
			if bracketDepth > 0 {
				bracketDepth--
			}
		}
		}
		p.advance()
	}
	return nil, p.fail(p.cur(), "missing function body")
}

func (p *gkParser) parseBlock() (*gkBlock, error) {
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected '{' to start a block")
	}
	p.advance()
	block := &gkBlock{}
	for p.cur().kind != gkTokenEOF {
		p.skipNewlines()
		for gkIsSemi(p.cur()) {
			p.advance()
		}
		if p.cur().kind == gkTokenPunct && p.cur().text == "}" {
			p.advance()
			block.term = p.gkConsumeSemi()
			return block, nil
		}
		stmt, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		block.stmts = append(block.stmts, stmt)
	}
	return nil, p.fail(p.cur(), "unterminated block")
}

func (p *gkParser) parseStmt() (gkStmt, error) {
	tok := p.cur()
	if tok.kind == gkTokenComment {
		p.advance()
		return &gkSimple{tokens: []gkToken{tok}}, nil
	}
	if tok.kind != gkTokenIdent && tok.text != "(" {
		if tok.text == "{" {
			return p.parseBlock()
		}
		return nil, p.fail(tok, "unexpected token %q in statement", tok.text)
	}
	switch tok.text {
	case "if": {
		return p.parseIf()
	}
	case "for": {
		return p.parseFor()
	}
	case "while": {
		return p.parseWhile()
	}
	case "switch", "select": {
		return p.parseSwitch()
	}
	case "case", "default": {
		return nil, p.fail(tok, "%s is only valid inside switch or select", tok.text)
	}
	case "try": {
		return p.parseTry()
	}
	case "throw": {
		return p.parseThrow()
	}
	case "catch", "finally": {
		return nil, p.fail(tok, "%s is only valid after try", tok.text)
	}
	}
	start := p.pos
	depth := 0
	for p.cur().kind != gkTokenEOF {
		tok := p.cur()
		if depth == 0 && tok.kind == gkTokenNewline {
			break
		}
		if depth == 0 && gkIsSemi(tok) {
			p.advance()
			break
		}
		if depth == 0 && tok.kind == gkTokenPunct && tok.text == "}" {
			break
		}
		if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
			depth++
		} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
			depth--
		}
		p.advance()
	}
	if p.pos == start {
		p.advance()
	}
	tokens := p.tokens[start:p.pos]
	if err := p.checkRaw(tokens); err != nil {
		return nil, err
	}
	if err := p.checkAnnotations(tokens); err != nil {
		return nil, err
	}
	return &gkSimple{tokens: tokens}, nil
}

func (p *gkParser) parseParens(keyword gkToken) ([]gkToken, error) {
	p.skipNewlines()
	if p.cur().kind != gkTokenPunct || p.cur().text != "(" {
		return nil, p.fail(keyword, "%s requires parentheses: use %s (...) { ... }", keyword.text, keyword.text)
	}
	p.advance()
	start := p.pos
	depth := 1
	for p.cur().kind != gkTokenEOF {
		tok := p.cur()
		if tok.kind == gkTokenPunct && tok.text == "(" {
			depth++
		} else if tok.kind == gkTokenPunct && tok.text == ")" {
			depth--
			if depth == 0 {
				cond := p.tokens[start:p.pos]
				if err := p.checkRaw(cond); err != nil {
					return nil, err
				}
				if err := p.checkAnnotations(cond); err != nil {
					return nil, err
				}
				p.advance()
				return cond, nil
			}
		}
		p.advance()
	}
	return nil, p.fail(keyword, "unterminated parentheses after %s", keyword.text)
}

func (p *gkParser) parseIf() (*gkIf, error) {
	keyword := p.advance()
	cond, err := p.parseParens(keyword)
	if err != nil {
		return nil, err
	}
	p.skipNewlines()
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected block after if (...)")
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	node := &gkIf{cond: cond, body: body}
	p.skipNewlines()
	if p.cur().kind == gkTokenIdent && p.cur().text == "else" {
		p.advance()
		p.skipNewlines()
		if p.cur().kind == gkTokenIdent && p.cur().text == "if" {
			elseIf, err := p.parseIf()
			if err != nil {
				return nil, err
			}
			node.elseIf = elseIf
		} else {
			if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
				return nil, p.fail(p.cur(), "expected block after else")
			}
			block, err := p.parseBlock()
			if err != nil {
				return nil, err
			}
			node.elseBlock = block
		}
	}
	return node, nil
}

func (p *gkParser) parseCatchVar(keyword gkToken) ([]gkToken, error) {
	tokens, err := p.parseParens(keyword)
	if err != nil {
		return nil, err
	}
	i := gkSkipTriviaIndex(tokens, 0)
	if i >= len(tokens) || tokens[i].kind != gkTokenIdent {
		return nil, p.fail(keyword, "catch requires one variable name: use catch (e)")
	}
	if gkNextSignificantToken(tokens, i+1) >= 0 {
		return nil, p.fail(tokens[i], "catch accepts a single variable name")
	}
	name := tokens[i].text
	if name == "_" || gkSafeGoName(name) != name {
		return nil, p.fail(tokens[i], "%q cannot be a catch variable name", name)
	}
	return tokens, nil
}

func (p *gkParser) parseTry() (*gkTry, error) {
	keyword := p.advance()
	p.skipNewlines()
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(keyword, "try requires a braced block: use try { ... }")
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	node := &gkTry{body: body}
	p.skipNewlines()
	if p.cur().kind == gkTokenIdent && p.cur().text == "catch" {
		catchKw := p.advance()
		name, err := p.parseCatchVar(catchKw)
		if err != nil {
			return nil, err
		}
		p.skipNewlines()
		if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
			return nil, p.fail(p.cur(), "catch requires a braced block: use catch (e) { ... }")
		}
		catchBody, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		node.catchVar, node.catchBody = name, catchBody
		p.skipNewlines()
	}
	if p.cur().kind == gkTokenIdent && p.cur().text == "finally" {
		finKw := p.advance()
		p.skipNewlines()
		if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
			return nil, p.fail(finKw, "finally requires a braced block: use finally { ... }")
		}
		fin, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		node.finally = fin
		p.skipNewlines()
	}
	if p.cur().kind == gkTokenIdent && (p.cur().text == "catch" || p.cur().text == "finally") {
		return nil, p.fail(p.cur(), "duplicate or misplaced %s clause in try", p.cur().text)
	}
	if node.catchBody == nil && node.finally == nil {
		return nil, p.fail(keyword, "try requires catch or finally")
	}
	return node, nil
}

func (p *gkParser) parseThrow() (*gkThrow, error) {
	keyword := p.advance()
	start := p.pos
	depth := 0
	for p.cur().kind != gkTokenEOF {
		tok := p.cur()
		if depth == 0 && (tok.kind == gkTokenNewline || tok.text == ";" || tok.text == "}") {
			break
		}
		if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
			depth++
		} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
			depth--
		}
		p.advance()
	}
	tokens := p.tokens[start:p.pos]
	if len(tokens) == 0 {
		return nil, p.fail(keyword, "throw requires an expression")
	}
	if err := p.checkRaw(tokens); err != nil {
		return nil, err
	}
	if err := p.checkAnnotations(tokens); err != nil {
		return nil, err
	}
	return &gkThrow{tokens: tokens, term: p.gkConsumeSemi()}, nil
}

func (p *gkParser) parseFor() (*gkFor, error) {
	keyword := p.advance()
	cond, err := p.parseParens(keyword)
	if err != nil {
		return nil, err
	}
	p.skipNewlines()
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected block after for (...)")
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &gkFor{cond: cond, body: body}, nil
}

func (p *gkParser) parseWhile() (*gkWhile, error) {
	keyword := p.advance()
	cond, err := p.parseParens(keyword)
	if err != nil {
		return nil, err
	}
	p.skipNewlines()
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected block after while (...)")
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &gkWhile{cond: cond, body: body}, nil
}

// gkIsClauseToken reports whether tok starts a switch or select clause.
func gkIsClauseToken(tok gkToken) bool {
	return tok.kind == gkTokenIdent && (tok.text == "case" || tok.text == "default")
}

/**
 * sharedVarName validates one switch-level declaration and returns its name.
 * Shared declarations are deliberately simple: one named var per statement.
 * Their types and initializers still go through the ordinary var lowering.
 */
func (p *gkParser) sharedVarName(stmt *gkSimple, failTok gkToken) (gkToken, error) {
	first := gkNextTokenIndex(stmt.tokens, 0)
	if first < 0 || !gkIsIdentToken(stmt.tokens[first], "var") {
		return gkToken{}, p.fail(failTok, "switch declarations must be var statements: use 'var name = value' before the first case")
	}
	nameIdx := gkNextTokenIndex(stmt.tokens, first+1)
	if nameIdx < 0 || nameIdx >= len(stmt.tokens) {
		return gkToken{}, p.fail(stmt.tokens[first], "switch variable requires a name")
	}
	if gkIsPunctToken(stmt.tokens[nameIdx], "(") {
		return gkToken{}, p.fail(stmt.tokens[nameIdx], "switch declarations cannot be grouped: use one 'var name = value' per line")
	}
	if stmt.tokens[nameIdx].kind != gkTokenIdent {
		return gkToken{}, p.fail(stmt.tokens[first], "switch variable requires a name")
	}
	nameTok := stmt.tokens[nameIdx]
	if nameTok.text == "_" {
		return gkToken{}, p.fail(nameTok, "switch variable cannot be '_'")
	}
	next := gkNextTokenIndex(stmt.tokens, nameIdx+1)
	if next >= 0 && gkIsPunctToken(stmt.tokens[next], ",") {
		return gkToken{}, p.fail(stmt.tokens[next], "switch supports one variable per declaration: use separate 'var' statements")
	}
	return nameTok, nil
}

// parseSwitchShared reads the optional declarations before the first clause.
// They are emitted in a wrapper block so every case can see them.
func (p *gkParser) parseSwitchShared(node *gkSwitch) error {
	seen := map[string]bool{}
	for p.cur().kind != gkTokenEOF {
		p.skipNewlines()
		for gkIsSemi(p.cur()) {
			p.advance()
		}
		if p.cur().kind == gkTokenPunct && p.cur().text == "}" {
			return nil
		}
		if gkIsClauseToken(p.cur()) {
			return nil
		}
		if p.cur().kind == gkTokenComment {
			next := gkNextTokenIndex(p.tokens, p.pos+1)
			if next < 0 || gkIsClauseToken(p.tokens[next]) || gkIsPunctToken(p.tokens[next], "}") {
				return nil
			}
			stmt, err := p.parseStmt()
			if err != nil {
				return err
			}
			node.shared = append(node.shared, stmt)
			continue
		}
		startTok := p.cur()
		if startTok.kind == gkTokenIdent && (startTok.text == "public" || startTok.text == "private") {
			return p.fail(startTok, "%s case is not supported: use case <expr>: { ... }", startTok.text)
		}
		stmt, err := p.parseStmt()
		if err != nil {
			return err
		}
		simple, ok := stmt.(*gkSimple)
		if !ok || len(simple.tokens) == 0 {
			return p.fail(startTok, "switch declarations must be var statements: use 'var name = value' before the first case")
		}
		nameTok, err := p.sharedVarName(simple, startTok)
		if err != nil {
			return err
		}
		if seen[nameTok.text] {
			return p.fail(nameTok, "switch variable %q is already declared in this switch", nameTok.text)
		}
		seen[nameTok.text] = true
		node.shared = append(node.shared, stmt)
	}
	return nil
}

func (p *gkParser) parseSwitch() (*gkSwitch, error) {
	keyword := p.advance()
	node := &gkSwitch{sel: keyword.text == "select"}
	if !node.sel {
		tag, err := p.parseParens(keyword)
		if err != nil {
			return nil, err
		}
		node.tag = tag
	}
	p.skipNewlines()
	if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
		return nil, p.fail(p.cur(), "expected block after %s", keyword.text)
	}
	p.advance()
	if !node.sel {
		if err := p.parseSwitchShared(node); err != nil {
			return nil, err
		}
	}
	var leading []gkToken
	for p.cur().kind != gkTokenEOF {
		p.skipNewlines()
		for p.cur().kind == gkTokenComment {
			leading = append(leading, p.advance())
			p.skipNewlines()
		}
		if p.cur().kind == gkTokenPunct && p.cur().text == "}" {
			p.advance()
			node.term = p.gkConsumeSemi()
			return node, nil
		}
		caseTok := p.cur()
		if caseTok.kind == gkTokenIdent && (caseTok.text == "public" || caseTok.text == "private") {
			return nil, p.fail(caseTok, "%s case is not supported: use case <expr>: { ... }", caseTok.text)
		}
		if !gkIsClauseToken(caseTok) {
			return nil, p.fail(caseTok, "expected case or default in %s", keyword.text)
		}
		p.advance()
		clause := &gkCase{def: caseTok.text == "default", leading: leading}
		leading = nil
		if !clause.def {
			start := p.pos
			depth := 0
			for p.cur().kind != gkTokenEOF {
				tok := p.cur()
				if depth == 0 && tok.kind == gkTokenPunct && tok.text == ":" {
					label := p.tokens[start:p.pos]
					if err := p.checkRaw(label); err != nil {
						return nil, err
					}
					if err := p.checkAnnotations(label); err != nil {
						return nil, err
					}
					clause.label = label
					p.advance()
					break
				}
				if tok.kind == gkTokenPunct && (tok.text == "(" || tok.text == "[" || tok.text == "{") {
					depth++
				} else if tok.kind == gkTokenPunct && (tok.text == ")" || tok.text == "]" || tok.text == "}") {
					depth--
				}
				p.advance()
			}
			if len(clause.label) == 0 {
				return nil, p.fail(caseTok, "missing ':' after case")
			}
		} else {
			if p.cur().kind != gkTokenPunct || p.cur().text != ":" {
				return nil, p.fail(caseTok, "missing ':' after default")
			}
			p.advance()
		}
		p.skipNewlines()
		if p.cur().kind != gkTokenPunct || p.cur().text != "{" {
			if clause.def {
				return nil, p.fail(p.cur(), "default clause requires a braced block: use default: { ... }")
			}
			return nil, p.fail(p.cur(), "%s clause requires a braced block: use %s <expr>: { ... }", caseTok.text, caseTok.text)
		}
		body, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		clause.body = body
		node.cases = append(node.cases, clause)
	}
	return nil, p.fail(p.cur(), "unterminated %s", keyword.text)
}

// --- Printer -------------------------------------------------------------

type gkPrinter struct {
	src        []byte
	out        *strings.Builder
	goMode     bool
	typed      bool
	file       string
	names      *NameMap
	paramHints map[string]string
	receiver   string
	parent     string
	inCtor     bool
	err        error
}

func Print(src []byte, file *File) []byte {
	out, _ := gkPrintMode(src, file, false, nil)
	return out
}

/**
 * EmitGo lowers the Gecko AST to Go source. The native AST, not a textual
 * rewriter of the whole file, decides where control syntax changes; opaque
 * token regions (expressions, function literals) are lowered in place.
 */
func EmitGo(src []byte, file *File, names *NameMap) ([]byte, error) {
	return gkPrintMode(src, file, true, names)
}

func gkPrintMode(src []byte, file *File, goMode bool, names *NameMap) ([]byte, error) {
	p := &gkPrinter{src: src, out: &strings.Builder{}, goMode: goMode, typed: file.typed, file: file.file, names: names}
	funcResults := map[int]string{}
	funcParams := map[int]map[string]string{}
	if goMode && !file.typed {
		funcResults, funcParams = gkInferCommonFuncs(file, names)
	}
	wrote := false
	for index, decl := range file.decls {
		// Export declarations disappear from Go output and must not leave
		// empty declaration slots behind.
		if goMode && decl.kind == gkDeclExport {
			continue
		}
		if wrote {
			p.out.WriteString("\n\n")
		}
		wrote = true
		p.writeDoc(decl.doc)
		switch decl.kind {
		case gkDeclFunc: {
			hints := map[string]string{}
			for name, typ := range decl.docParamTypes {
				hints[name] = typ
			}
			if goMode && !file.typed {
				for name, typ := range funcParams[index] {
					if hints[name] == "" {
						hints[name] = typ
					}
				}
			}
			if len(hints) == 0 {
				p.paramHints = nil
			} else {
				p.paramHints = hints
			}
			header := p.lowerRaw(decl.header)
			p.paramHints = nil
			if goMode && decl.body != nil {
				if typ := funcResults[index]; typ != "" {
					header = gkAppendFuncResult(header, typ)
				}
			}
			p.out.Write(header)
			if decl.body != nil {
				p.out.WriteByte(' ')
				p.block(decl.body, "")
			}
		}
		case gkDeclRaw: {
			p.raw(decl.header)
			if decl.body != nil {
				p.out.WriteByte(' ')
				p.block(decl.body, "")
			}
		}
		case gkDeclExport: {
			if !p.goMode {
				p.raw(decl.raw)
			}
		}
		case gkDeclInterface: {
			if p.goMode {
				p.emitInterface(decl.iface, names)
			} else {
				p.raw(decl.raw)
			}
		}
		case gkDeclClass: {
			if p.goMode {
				p.emitClass(decl.class, names)
			} else {
				p.raw(decl.raw)
			}
		}
		}
	}
	p.out.WriteByte('\n')
	return []byte(p.out.String()), p.err
}

func (p *gkPrinter) raw(tokens []gkToken) {
	p.out.Write(p.lowerRaw(tokens))
}

// writeDoc preserves GkDoc comments in both formatted and Go output. The
// original bytes are used so @param braces, casing and line endings survive.
func (p *gkPrinter) writeDoc(tokens []gkToken) {
	start, end := -1, -1
	for _, tok := range tokens {
		if !gkIsGkDocComment(tok) {
			continue
		}
		if start < 0 {
			start = tok.offset
		}
		end = tok.end
	}
	if start < 0 || end > len(p.src) || start > end {
		return
	}
	p.out.Write(p.src[start:end])
	p.out.WriteByte('\n')
}

/**
 * lowerRaw lowers a token region without writing it. Function declarations
 * use the returned bytes so an inferred result can be inserted after the
 * parameter list before the header reaches the output.
 */
func (p *gkPrinter) lowerRaw(tokens []gkToken) []byte {
	if len(tokens) == 0 {
		return nil
	}
	start := tokens[0].offset
	end := tokens[len(tokens)-1].end
	if start < 0 || end > len(p.src) || start > end {
		return nil
	}
	data := bytesTrimSpace(p.src[start:end])
	if p.goMode {
		loweredImports, err := gkLowerESImports(data, tokens, p.file, start, p.src)
		if err != nil {
			if p.err == nil {
				p.err = err
			}
			return nil
		}
		data = loweredImports
		text, err := gkLowerTemplates(data, p.file)
		if err != nil {
			if p.err == nil {
				if syn, ok := err.(*syntax.SyntaxError); ok {
					first := tokens[0]
					line := first.line + syn.Line - 1
					col := syn.Col
					if syn.Line == 1 {
						col = first.col + syn.Col - 1
					}
					offset := gkOffsetAt(p.src, line, col)
					p.err = &gkError{
						file: p.file, line: line, col: col, msg: syn.Msg,
						src: p.src, start: offset, end: offset + 1,
					}
				} else {
					p.err = err
				}
			}
			return nil
		}
		text, err = syntax.Translate(text, p.file)
		if err != nil {
			if p.err == nil {
				if syn, ok := err.(*syntax.SyntaxError); ok {
					first := tokens[0]
					line := first.line + syn.Line - 1
					col := syn.Col
					if syn.Line == 1 {
						col = first.col + syn.Col - 1
					}
					offset := gkOffsetAt(p.src, line, col)
					p.err = &gkError{
						file: p.file, line: line, col: col, msg: syn.Msg,
						src: p.src, start: offset, end: offset + 1,
					}
				} else {
					p.err = err
				}
			}
			return nil
		}
		lowered, err := gkLowerAnnotations(text, p.file, start, p.src, p.paramHints)
		if err != nil {
			if p.err == nil {
				p.err = err
			}
			return nil
		}
		applied := gkApplyNames(gkRewriteNull(gkLowerNullSafety(lowered)), p.names)
		if p.receiver != "" {
			applied = gkRewriteClassTokens(applied, p.receiver, p.parent, p.inCtor)
		}
		return applied
	}
	return data
}

/**
 * gkAppendFuncResult inserts an inferred result after the last tokenized ')'
 * in a function header. Tokenizing keeps parentheses inside comments from
 * being mistaken for the parameter list.
 */
func gkAppendFuncResult(header []byte, result string) []byte {
	tokens := gkTokenize(header)
	close := -1
	for i, tok := range tokens {
		if gkIsPunctToken(tok, ")") {
			close = i
		}
	}
	if close < 0 {
		return header
	}
	at := tokens[close].end
	if at < 0 || at > len(header) {
		return header
	}
	var out strings.Builder
	out.Write(header[:at])
	out.WriteByte(' ')
	out.WriteString(result)
	out.Write(header[at:])
	return []byte(out.String())
}

func bytesTrimSpace(data []byte) []byte {
	return []byte(strings.TrimSpace(string(data)))
}

func gkScanQuotedBytes(src []byte, i int) int {
	quote := src[i]
	i++
	if quote == '`' {
		for i < len(src) && src[i] != '`' {
			i++
		}
		if i < len(src) {
			i++
		}
		return i
	}
	for i < len(src) {
		switch src[i] {
		case '\\': {
			i += 2
		}
		case quote: {
			return i + 1
		}
		case '\n': {
			return i
		}
		default: {
			i++
		}
		}
	}
	return i
}

func gkCopyTriviaBytes(out *strings.Builder, src []byte, i int) int {
	if src[i] == '/' && i+1 < len(src) && src[i+1] == '/' {
		j := i + 2
		for j < len(src) && src[j] != '\n' {
			j++
		}
		out.Write(src[i:j])
		return j
	}
	if src[i] == '/' && i+1 < len(src) && src[i+1] == '*' {
		j := i + 2
		for j+1 < len(src) && !(src[j] == '*' && src[j+1] == '/') {
			j++
		}
		if j+1 < len(src) {
			j += 2
		} else {
			j = len(src)
		}
		out.Write(src[i:j])
		return j
	}
	if src[i] == '"' || src[i] == '\'' {
		j := gkScanQuotedBytes(src, i)
		out.Write(src[i:j])
		return j
	}
	return i
}

func gkLineColAt(src []byte, idx int) (int, int) {
	line, col := 1, 1
	for i := 0; i < idx && i < len(src); i++ {
		if src[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

func gkTemplateSyntaxErr(src []byte, file string, idx int, format string, args ...interface{}) error {
	line, col := gkLineColAt(src, idx)
	return &syntax.SyntaxError{File: file, Line: line, Col: col, Msg: fmt.Sprintf(format, args...)}
}

func gkFindTemplateExprEnd(src []byte, start int) (int, bool) {
	depth := 1
	for i := start; i < len(src); {
		switch src[i] {
		case '"', '\'', '`': {
			i = gkScanQuotedBytes(src, i)
		}
		case '/': {
			if i+1 < len(src) && src[i+1] == '/' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
			} else if i+1 < len(src) && src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				if i+1 < len(src) {
					i += 2
				} else {
					i = len(src)
				}
			} else {
				i++
			}
		}
		case '{': {
			depth++
			i++
		}
		case '}': {
			depth--
			if depth == 0 {
				return i, true
			}
			i++
		}
		default: {
			i++
		}
		}
	}
	return len(src), false
}

func gkEscapeTemplateText(text []byte) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\': {
			out.WriteString(`\\`)
		}
		case '"': {
			out.WriteString(`\"`)
		}
		case '\n': {
			out.WriteString(`\n`)
		}
		case '\r': {
			out.WriteString(`\r`)
		}
		case '\t': {
			out.WriteString(`\t`)
		}
		default: {
			out.WriteByte(text[i])
		}
		}
	}
	return out.String()
}

func gkTemplateHasInterpolation(src []byte, i int) bool {
	for j := i + 1; j < len(src); j++ {
		if src[j] == '`' {
			return false
		}
		if src[j] == '$' && j+1 < len(src) && src[j+1] == '{' {
			return true
		}
	}
	return false
}

func gkLowerTernaryExpr(src []byte, file string) ([]byte, error) {
	depthParen, depthBracket, depthBrace := 0, 0, 0
	question := -1
	for i := 0; i < len(src); {
		c := src[i]
		if c == '"' || c == '\'' || c == '`' {
			i = gkScanQuotedBytes(src, i)
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				continue
			}
			if src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				if i+1 < len(src) {
					i += 2
				}
				continue
			}
		}
		switch c {
		case '(': { depthParen++ }
		case ')': { if depthParen > 0 { depthParen-- } }
		case '[': { depthBracket++ }
		case ']': { if depthBracket > 0 { depthBracket-- } }
		case '{': { depthBrace++ }
		case '}': { if depthBrace > 0 { depthBrace-- } }
		case '?': {
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				question = i
				i++
				goto foundQuestion
			}
		}
		}
		i++
	}
foundQuestion:
	if question < 0 {
		return src, nil
	}
	colon := -1
	depthParen, depthBracket, depthBrace = 0, 0, 0
	for i := question + 1; i < len(src); {
		c := src[i]
		if c == '"' || c == '\'' || c == '`' {
			i = gkScanQuotedBytes(src, i)
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				continue
			}
			if src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				if i+1 < len(src) {
					i += 2
				}
				continue
			}
		}
		switch c {
		case '(': { depthParen++ }
		case ')': { if depthParen > 0 { depthParen-- } }
		case '[': { depthBracket++ }
		case ']': { if depthBracket > 0 { depthBracket-- } }
		case '{': { depthBrace++ }
		case '}': { if depthBrace > 0 { depthBrace-- } }
		case ':': {
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				colon = i
				i++
				goto foundColon
			}
		}
		}
		i++
	}
foundColon:
	if colon < 0 {
		return src, nil
	}
	cond := bytesTrimSpace(src[:question])
	thenPart := bytesTrimSpace(src[question+1 : colon])
	elsePart := bytesTrimSpace(src[colon+1:])
	if len(cond) == 0 || len(thenPart) == 0 || len(elsePart) == 0 {
		return src, nil
	}
	condLowered, err := gkLowerTernaryExpr(cond, file)
	if err != nil { return nil, err }
	thenLowered, err := gkLowerTernaryExpr(thenPart, file)
	if err != nil { return nil, err }
	elseLowered, err := gkLowerTernaryExpr(elsePart, file)
	if err != nil { return nil, err }
	var out strings.Builder
	out.WriteString("map[bool]any{true: (")
	out.Write(thenLowered)
	out.WriteString("), false: (")
	out.Write(elseLowered)
	out.WriteString(")}[(")
	out.Write(condLowered)
	out.WriteString(")]")
	return []byte(out.String()), nil
}

func gkLowerTemplateLiteral(src []byte, i int, file string) (string, int, error) {
	if !gkTemplateHasInterpolation(src, i) {
		j := gkScanQuotedBytes(src, i)
		return string(src[i:j]), j, nil
	}
	j := i + 1
	start := j
	var parts strings.Builder
	for j < len(src) {
		if src[j] == '`' {
			if j > start {
				parts.WriteString(", \"")
				parts.WriteString(gkEscapeTemplateText(src[start:j]))
				parts.WriteString("\"")
			}
			expr := parts.String()
			if strings.HasPrefix(expr, ", ") {
				expr = expr[2:]
			}
			return "_geckoFmt.Sprint(" + expr + ")", j + 1, nil
		}
		if src[j] == '$' && j+1 < len(src) && src[j+1] == '{' {
			if j > start {
				parts.WriteString(", \"")
				parts.WriteString(gkEscapeTemplateText(src[start:j]))
				parts.WriteString("\"")
			}
			end, ok := gkFindTemplateExprEnd(src, j+2)
			if !ok {
				return "", j, gkTemplateSyntaxErr(src, file, j+1, "unterminated template expression")
			}
			inner := strings.TrimSpace(string(src[j+2 : end]))
			if inner == "" {
				return "", j, gkTemplateSyntaxErr(src, file, j+2, "empty template expression")
			}
			exprLowered, err := gkLowerTemplates([]byte(inner), file)
			if err != nil {
				return "", j, err
			}
			exprLowered, err = gkLowerTernaryExpr(exprLowered, file)
			if err != nil {
				return "", j, err
			}
			parts.WriteString(", (")
			parts.Write(exprLowered)
			parts.WriteString(")")
			j = end + 1
			start = j
			continue
		}
		j++
	}
	return "", j, gkTemplateSyntaxErr(src, file, i, "unterminated template string")
}

/**
 * gkLowerTemplates rewrites interpolated backtick template strings into
 * _geckoFmt.Sprint(parts...) in Go-lowered regions. Plain backtick strings are
 * left unchanged so existing raw-string semantics are preserved.
 */
func gkLowerTemplates(src []byte, file string) ([]byte, error) {
	var out strings.Builder
	for i := 0; i < len(src); {
		if next := gkCopyTriviaBytes(&out, src, i); next != i {
			i = next
			continue
		}
		if src[i] == '`' {
			lowered, next, err := gkLowerTemplateLiteral(src, i, file)
			if err != nil {
				return nil, err
			}
			out.WriteString(lowered)
			i = next
			continue
		}
		out.WriteByte(src[i])
		i++
	}
	return []byte(out.String()), nil
}

func gkTokenize(src []byte) []gkToken {
	lexer := gkNewLexer(src)
	tokens := []gkToken{}
	for  {
		tok := lexer.next()
		tokens = append(tokens, tok)
		if tok.kind == gkTokenEOF {
			return tokens
		}
	}
}

func gkWriteReplacement(out *strings.Builder, src []byte, last int, tok gkToken, replacement string) int {
	out.Write(src[last:tok.offset])
	out.WriteString(replacement)
	return tok.end
}

// gkCtorName returns the Go constructor helper name for a Gecko class. The
// helper is exported so classes can be constructed from other packages.
func gkCtorName(typeName string) string {
	return "New" + gkTitle(typeName)
}

/**
 * gkRewriteNull maps the Gecko null literal to Go's nil in lowered output.
 * Selector members (obj.null) and declared identifiers are left alone; the
 * corpus renames any bare `var null` declarations before this keyword exists.
 */
func gkRewriteNull(src []byte) []byte {
	tokens := gkTokenize(src)
	var out strings.Builder
	last := 0
	for i, tok := range tokens {
		if tok.kind != gkTokenIdent || tok.text != "null" {
			continue
		}
		prev, hasPrev := gkPrevSignificantToken(tokens, i)
		if hasPrev && prev.kind == gkTokenPunct && prev.text == "." {
			continue
		}
		last = gkWriteReplacement(&out, src, last, tok, "nil")
	}
	out.Write(src[last:])
	return []byte(out.String())
}

// gkNullValueEndToken reports whether a token can end the left operand of a
// postfix null-safety operator. This keeps prefix '!' and '!=' untouched.
func gkNullValueEndToken(tok gkToken) bool {
	if tok.kind == gkTokenIdent {
		/**
		 * Keywords such as `return` use the identifier token kind, but they
		 * cannot end a value expression. Excluding them keeps `return !fn()`
		 * as boolean negation instead of force-unwrapping the call result.
		 */
		switch tok.text {
		case "return", "throw", "yield", "case", "var", "const",
			"if", "else", "for", "while", "switch", "select",
			"try", "catch", "finally", "do", "func", "go", "defer",
			"package", "import", "from", "export", "break", "continue":
			return false
		}
		return true
	}
	if tok.kind == gkTokenNumber || tok.kind == gkTokenString || tok.kind == gkTokenChar {
		return true
	}
	if tok.kind != gkTokenPunct {
		return false
	}
	return tok.text == ")" || tok.text == "]" || tok.text == "}"
}

/**
 * gkNullExprStart finds the first token of the expression ending just before
 * 'at'. Boundaries are commas, assignments, operators, opening delimiters,
 * newlines and statement keywords at depth zero.
 */
func gkNullExprStart(tokens []gkToken, at int) int {
	depth := 0
	for i := at - 1; i >= 0; i-- {
		tok := tokens[i]
		if tok.kind == gkTokenNewline {
			return i + 1
		}
		if tok.kind == gkTokenComment {
			continue
		}
		if tok.kind == gkTokenPunct {
			switch tok.text {
			case ")", "]", "}": {
				depth++
			}
			case "(", "[", "{": {
				if depth > 0 {
					depth--
				} else {
					return i + 1
				}
			}
			default: {
				if depth == 0 {
					if tok.text == "." {
						continue
					}
					if tok.text == "?" {
						next := gkNextTokenIndex(tokens, i+1)
						if next >= 0 && tokens[next].kind == gkTokenPunct &&
							(tokens[next].text == "?" || tokens[next].text == ".") &&
							tokens[next].offset == tok.end {
							continue
						}
					}
					return i + 1
				}
			}
			}
			continue
		}
		if depth == 0 && tok.kind == gkTokenIdent {
			switch tok.text {
			case "return", "case", "var", "const", "throw", "yield": {
				return i + 1
			}
			}
		}
	}
	return 0
}

/**
 * gkNullExprEnd finds the end of the right operand of '??'. It stops at the
 * usual statement delimiters and at another optional-chain operator so nested
 * expressions are lowered by a later iteration of the main scan.
 */
func gkNullExprEnd(tokens []gkToken, from int) int {
	depth := 0
	for i := from; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenNewline {
			return i
		}
		if tok.kind != gkTokenPunct {
			continue
		}
		switch tok.text {
		case "(", "[", "{": {
			depth++
		}
		case ")", "]", "}": {
			if depth == 0 {
				return i
			}
			depth--
		}
		case ",", ";", ":": {
			if depth == 0 {
				return i
			}
		}
		case "?": {
			if depth == 0 {
				next := gkNextTokenIndex(tokens, i+1)
				if next >= 0 && tokens[next].kind == gkTokenPunct &&
					(tokens[next].text == "?" || tokens[next].text == ".") &&
					tokens[next].offset == tok.end {
					return i
				}
			}
		}
		}
	}
	return len(tokens)
}

/**
 * gkNullMemberEnd returns the index after a safe-navigation member: an
 * identifier, an optional call with balanced arguments, and any following
 * ordinary selector chain.
 */
func gkNullMemberEnd(tokens []gkToken, from int) int {
	i := from
	if i >= len(tokens) || tokens[i].kind != gkTokenIdent {
		return from
	}
	i++
	for i < len(tokens) {
		if tokens[i].kind == gkTokenPunct && tokens[i].text == "(" {
			depth := 0
			for ; i < len(tokens); i++ {
				if tokens[i].kind != gkTokenPunct {
					continue
				}
				if tokens[i].text == "(" {
					depth++
				} else if tokens[i].text == ")" {
					depth--
					if depth == 0 {
						i++
						break
					}
				}
			}
			continue
		}
		if tokens[i].kind == gkTokenPunct && tokens[i].text == "." {
			next := gkNextTokenIndex(tokens, i+1)
			if next >= 0 && tokens[next].kind == gkTokenIdent {
				i = next + 1
				continue
			}
		}
		break
	}
	return i
}

/**
 * gkLowerNullSafety lowers Gecko's '?.', '??' and postfix '!' into Go closures
 * that short-circuit on nil. The generated code keeps the receiver statically
 * typed so ordinary field and method access still compiles.
 */
func gkLowerNullSafety(src []byte) []byte {
	tokens := gkTokenize(src)
	edits := []gkEdit{}
	for i := len(tokens) - 1; i >= 0; i-- {
		tok := tokens[i]
		if tok.kind != gkTokenPunct {
			continue
		}
		next := gkNextTokenIndex(tokens, i+1)
		if tok.text == "?" && next >= 0 && tokens[next].kind == gkTokenPunct &&
			tokens[next].offset == tok.end {
			if tokens[next].text == "?" {
				end := gkNullExprEnd(tokens, next+1)
				if end <= next+1 {
					continue
				}
				start := gkNullExprStart(tokens, i)
				lhs := string(gkLowerNullSafety(bytesTrimSpace(src[tokens[start].offset:tok.offset])))
				rhs := string(gkLowerNullSafety(bytesTrimSpace(src[tokens[next].end:tokens[end-1].end])))
				text := "func() any { _geckoV := " + lhs +
					"; if _geckoIsNil(_geckoV) { return " + rhs +
					" }; return _geckoV }()"
				edits = append(edits, gkEdit{start: tokens[start].offset, end: tokens[end-1].end, text: text})
				i = start
				continue
			}
			if tokens[next].text == "." {
				member := gkNextTokenIndex(tokens, next+1)
				if member < 0 || tokens[member].kind != gkTokenIdent {
					continue
				}
				memberEnd := gkNullMemberEnd(tokens, member)
				start := gkNullExprStart(tokens, i)
				lhs := string(gkLowerNullSafety(bytesTrimSpace(src[tokens[start].offset:tok.offset])))
				memberText := string(bytesTrimSpace(src[tokens[member].offset:tokens[memberEnd-1].end]))
				text := "func() any { _geckoV := " + lhs +
					"; if _geckoIsNil(_geckoV) { return nil }; return _geckoV." +
					memberText + " }()"
				edits = append(edits, gkEdit{start: tokens[start].offset, end: tokens[memberEnd-1].end, text: text})
				i = start
				continue
			}
		}
		if tok.text == "!" {
			prev, ok := gkPrevSignificantToken(tokens, i)
			if !ok || !gkNullValueEndToken(prev) {
				continue
			}
			following := gkNextTokenIndex(tokens, i+1)
			if following >= 0 && tokens[following].kind == gkTokenPunct && tokens[following].text == "=" {
				continue
			}
			start := gkNullExprStart(tokens, i)
			lhs := string(gkLowerNullSafety(bytesTrimSpace(src[tokens[start].offset:tok.offset])))
			text := "func() any { _geckoV := " + lhs +
				"; if _geckoIsNil(_geckoV) { panic(\"attempt to unwrap null\") }; return _geckoUnwrap(_geckoV) }()"
			edits = append(edits, gkEdit{start: tokens[start].offset, end: tok.end, text: text})
			i = start
		}
	}
	if len(edits) == 0 {
		return src
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out strings.Builder
	last := 0
	for _, edit := range edits {
		if edit.start < last {
			continue
		}
		out.Write(src[last:edit.start])
		out.WriteString(edit.text)
		last = edit.end
	}
	out.Write(src[last:])
	return []byte(out.String())
}

/**
 * gkApplyNames rewrites identifiers in lowered token regions without touching
 * strings, comments or import paths. Class names become constructor helpers
 * when they are called like Person(...) or new Person(...).
 */
func gkApplyNames(src []byte, names *NameMap) []byte {
	if names == nil || len(names.toGo) == 0 {
		return src
	}
	tokens := gkTokenize(src)
	var out strings.Builder
	last := 0
	skipPackage := false
	nextImportedCtor := false
	for i, tok := range tokens {
		if tok.kind != gkTokenIdent {
			continue
		}
		if skipPackage {
			skipPackage = false
			continue
		}
		if tok.text == "package" {
			skipPackage = true
			continue
		}
		/**
		 * A named import maps to a selector such as _geckoImport.Println.
		 * When it appears after a dot (f.Println), it is a member of f, not
		 * the imported binding, so leave it alone. Field accesses (u.name)
		 * map to plain renamed identifiers and still need rewriting.
		 */
		if prev, ok := gkPrevSignificantToken(tokens, i); ok &&
			prev.kind == gkTokenPunct && prev.text == "." &&
			strings.Contains(names.goName(tok.text), ".") {
			continue
		}
		if nextImportedCtor {
			nextImportedCtor = false
			goName := names.goName(tok.text)
			if idx := strings.LastIndex(goName, "."); idx >= 0 {
				ctor := goName[:idx+1] + gkCtorName(goName[idx+1:])
				last = gkWriteReplacement(&out, src, last, tok, ctor)
				continue
			}
		}
		goName := names.goName(tok.text)
		if tok.text == "new" {
			next := gkNextSignificantToken(tokens, i+1)
			if next >= 0 && tokens[next].kind == gkTokenIdent {
				nextName := tokens[next].text
				isClass := names.classes[nextName] != nil
				isImport := strings.Contains(names.goName(nextName), ".")
				if isClass || isImport {
					call := gkNextSignificantToken(tokens, next+1)
					if call >= 0 && tokens[call].kind == gkTokenPunct && tokens[call].text == "(" {
						if isImport {
							nextImportedCtor = true
						}
						// The class name already lowers to new<Type>(...); the
						// Gecko `new` keyword has no Go counterpart.
						last = gkWriteReplacement(&out, src, last, tok, "")
						continue
					}
				}
			}
		}
		if names.classes[tok.text] != nil {
			next := gkNextSignificantToken(tokens, i+1)
			if next >= 0 && tokens[next].kind == gkTokenPunct && tokens[next].text == "(" {
				last = gkWriteReplacement(&out, src, last, tok, gkCtorName(goName))
				continue
			}
		}
		if goName == tok.text {
			continue
		}
		last = gkWriteReplacement(&out, src, last, tok, goName)
	}
	out.Write(src[last:])
	return []byte(out.String())
}

// gkRewriteClassTokens maps this to the generated receiver and super(...) to
// initialization of the embedded parent struct.
func gkRewriteClassTokens(src []byte, receiver, parent string, inCtor bool) []byte {
	tokens := gkTokenize(src)
	var out strings.Builder
	last := 0
	for i, tok := range tokens {
		if tok.kind != gkTokenIdent {
			continue
		}
		replacement := ""
		if tok.text == "this" {
			replacement = receiver
		} else if tok.text == "super" && inCtor && parent != "" {
			next := gkNextSignificantToken(tokens, i+1)
			if next >= 0 && tokens[next].kind == gkTokenPunct && tokens[next].text == "(" {
				replacement = receiver + "." + parent + " = *" + gkCtorName(parent)
			}
		}
		if replacement == "" {
			continue
		}
		last = gkWriteReplacement(&out, src, last, tok, replacement)
	}
	out.Write(src[last:])
	return []byte(out.String())
}

func gkNameOrLower(name string, names *NameMap) string {
	if names != nil {
		if goName, ok := names.toGo[name]; ok {
			return goName
		}
	}
	return gkSafeGoName(gkLowerFirst(name))
}

type gkAssign struct {
	field string
	param string
}

func gkSimpleAssignment(tokens []gkToken) (gkAssign, bool) {
	i := gkNextSignificantToken(tokens, 0)
	if i < 0 || tokens[i].kind != gkTokenIdent || tokens[i].text != "this" {
		return gkAssign{}, false
	}
	i = gkNextSignificantToken(tokens, i+1)
	if i < 0 || tokens[i].text != "." {
		return gkAssign{}, false
	}
	i = gkNextSignificantToken(tokens, i+1)
	if i < 0 || tokens[i].kind != gkTokenIdent {
		return gkAssign{}, false
	}
	field := tokens[i].text
	i = gkNextSignificantToken(tokens, i+1)
	if i < 0 || tokens[i].text != "=" {
		return gkAssign{}, false
	}
	i = gkNextSignificantToken(tokens, i+1)
	if i < 0 || tokens[i].kind != gkTokenIdent {
		return gkAssign{}, false
	}
	return gkAssign{field: field, param: tokens[i].text}, true
}

func gkScanAssignments(stmts []gkStmt, out *[]gkAssign) {
	for _, stmt := range stmts {
		switch node := stmt.(type) {
		case *gkSimple: {
			if assign, ok := gkSimpleAssignment(node.tokens); ok {
				*out = append(*out, assign)
			}
		}
		case *gkBlock: {
			gkScanAssignments(node.stmts, out)
		}
		case *gkIf: {
			gkScanAssignments(node.body.stmts, out)
			if node.elseIf != nil {
				gkScanAssignments([]gkStmt{node.elseIf}, out)
			}
			if node.elseBlock != nil {
				gkScanAssignments(node.elseBlock.stmts, out)
			}
		}
		case *gkFor: {
			gkScanAssignments(node.body.stmts, out)
		}
		case *gkWhile: {
			gkScanAssignments(node.body.stmts, out)
		}
		case *gkTry: {
			gkScanAssignments(node.body.stmts, out)
			if node.catchBody != nil {
				gkScanAssignments(node.catchBody.stmts, out)
			}
			if node.finally != nil {
				gkScanAssignments(node.finally.stmts, out)
			}
		}
		case *gkSwitch: {
			gkScanAssignments(node.shared, out)
			for _, clause := range node.cases {
				gkScanAssignments(clause.body.stmts, out)
			}
		}
		}
	}
}

func gkConstructor(class *gkClass) *gkMethod {
	for _, method := range class.methods {
		if method.ctor {
			return method
		}
	}
	return nil
}

/**
 * gkIsClassModifier accepts the TypeScript-style modifiers that may prefix
 * class members and constructor parameters. Gecko's visibility is controlled
 * by export, so the modifiers are syntax sugar only.
 */
func gkIsClassModifier(text string) bool {
	switch text {
	case "public", "private", "protected", "readonly": {
		return true
	}
	}
	return false
}

/**
 * gkClassFields returns the declared fields plus the fields introduced by
 * TypeScript-style parameter properties and by this.field assignments in the
 * constructor. A modifier-marked parameter is promoted unless it is already
 * assigned to a differently named field.
 */
func gkClassFields(class *gkClass) ([]gkField, map[string]string) {
	fields := append([]gkField{}, class.fields...)
	assignments := []gkAssign{}
	if ctor := gkConstructor(class); ctor != nil {
		gkScanAssignments(ctor.body.stmts, &assignments)
	}
	fieldTypes := map[string]string{}
	for _, field := range fields {
		fieldTypes[field.name] = gkMapTypeTokens(field.typeTokens)
	}
	assignedParams := map[string]bool{}
	for _, assign := range assignments {
		assignedParams[assign.param] = true
	}
	paramTypes := map[string]string{}
	if ctor := gkConstructor(class); ctor != nil {
		for _, param := range ctor.params {
			typ := gkMapTypeTokens(param.typeTokens)
			if typ == "" {
				typ = ctor.docParamTypes[param.name]
			}
			if typ == "" {
				for _, assign := range assignments {
					if assign.param == param.name && fieldTypes[assign.field] != "" {
						typ = fieldTypes[assign.field]
						break
					}
				}
			}
			if typ == "" {
				typ = "interface{}"
			}
			paramTypes[param.name] = typ
		}
	}
	for _, assign := range assignments {
		if fieldTypes[assign.field] != "" {
			continue
		}
		typ := paramTypes[assign.param]
		if typ == "" {
			typ = "interface{}"
		}
		fields = append(fields, gkField{name: assign.field, typeTokens: []gkToken{{kind: gkTokenIdent, text: typ}}})
		fieldTypes[assign.field] = typ
	}
	if ctor := gkConstructor(class); ctor != nil {
		for _, param := range ctor.params {
			if !param.property || param.name == "_" || fieldTypes[param.name] != "" || assignedParams[param.name] {
				continue
			}
			typ := paramTypes[param.name]
			if typ == "" {
				typ = "interface{}"
			}
			fields = append(fields, gkField{name: param.name, typeTokens: []gkToken{{kind: gkTokenIdent, text: typ}}})
			fieldTypes[param.name] = typ
		}
	}
	return fields, paramTypes
}

/**
 * gkScanReturnExprs collects value-return expressions from a function or
 * method body. Function literals stay opaque token regions, so their returns
 * are not mistaken for returns of the enclosing declaration.
 */
func gkScanReturnExprs(stmts []gkStmt, out *[][]gkToken) {
	for _, stmt := range stmts {
		switch node := stmt.(type) {
		case *gkSimple: {
			i := gkNextSignificantToken(node.tokens, 0)
			if i < 0 || node.tokens[i].kind != gkTokenIdent || node.tokens[i].text != "return" {
				continue
			}
			from, to := gkTrimLiteralRange(node.tokens, i+1, len(node.tokens))
			if from < to {
				*out = append(*out, node.tokens[from:to])
			}
		}
		case *gkBlock: {
			gkScanReturnExprs(node.stmts, out)
		}
		case *gkIf: {
			gkScanReturnExprs(node.body.stmts, out)
			if node.elseIf != nil {
				gkScanReturnExprs([]gkStmt{node.elseIf}, out)
			}
			if node.elseBlock != nil {
				gkScanReturnExprs(node.elseBlock.stmts, out)
			}
		}
		case *gkFor: {
			gkScanReturnExprs(node.body.stmts, out)
		}
		case *gkWhile: {
			gkScanReturnExprs(node.body.stmts, out)
		}
		case *gkTry: {
			gkScanReturnExprs(node.body.stmts, out)
			if node.catchBody != nil {
				gkScanReturnExprs(node.catchBody.stmts, out)
			}
			if node.finally != nil {
				gkScanReturnExprs(node.finally.stmts, out)
			}
		}
		case *gkSwitch: {
			gkScanReturnExprs(node.shared, out)
			for _, clause := range node.cases {
				gkScanReturnExprs(clause.body.stmts, out)
			}
		}
		}
	}
}

func gkInferNameType(tokens []gkToken, from, to int, paramTypes, fieldTypes map[string]string) string {
	start, end := gkTrimLiteralRange(tokens, from, to)
	if start < end && gkIsPunctToken(tokens[start], "(") {
		if close := gkMatchDelimiter(tokens, start); close == end-1 {
			return gkInferNameType(tokens, start+1, close, paramTypes, fieldTypes)
		}
	}
	if end == start+3 && gkIsIdentToken(tokens[start], "this") &&
		gkIsPunctToken(tokens[start+1], ".") && tokens[start+2].kind == gkTokenIdent {
		if typ := fieldTypes[tokens[start+2].text]; typ != "" {
			return typ
		}
	}
	if end == start+2 && gkIsPunctToken(tokens[start], "*") && tokens[start+1].kind == gkTokenIdent {
		name := tokens[start+1].text
		typ := paramTypes[name]
		if typ == "" {
			typ = fieldTypes[name]
		}
		if strings.HasPrefix(typ, "*") {
			return strings.TrimSpace(typ[1:])
		}
		return ""
	}
	if end != start+1 || tokens[start].kind != gkTokenIdent {
		return ""
	}
	name := tokens[start].text
	if name == "null" {
		return "interface{}"
	}
	if typ := paramTypes[name]; typ != "" {
		return typ
	}
	return fieldTypes[name]
}

/**
 * gkInferNewType recognizes `new Class(...)` and returns the pointer type the
 * constructor helper produces. Class name casing is mapped later, when the
 * inferred type reaches the emitter.
 */
func gkInferNewType(tokens []gkToken, from, to int) string {
	from, to = gkTrimLiteralRange(tokens, from, to)
	if from >= to || !gkIsIdentToken(tokens[from], "new") {
		return ""
	}
	name := gkNextTokenIndex(tokens, from+1)
	if name < 0 || name >= to || tokens[name].kind != gkTokenIdent {
		return ""
	}
	open := gkNextTokenIndex(tokens, name+1)
	if open < 0 || open >= to || !gkIsPunctToken(tokens[open], "(") {
		return ""
	}
	close := gkMatchDelimiter(tokens, open)
	if close < 0 || close != to-1 {
		return ""
	}
	return "*" + tokens[name].text
}

/**
 * gkMethodCallName recognizes a call to another method on the same instance.
 * An unknown result is reported as unresolved so inference can defer that
 * method until its callee has been processed.
 */
func gkMethodCallName(tokens []gkToken, from, to int) (string, bool) {
	start, end := gkTrimLiteralRange(tokens, from, to)
	if end < start+5 || !gkIsIdentToken(tokens[start], "this") ||
		!gkIsPunctToken(tokens[start+1], ".") || tokens[start+2].kind != gkTokenIdent ||
		!gkIsPunctToken(tokens[start+3], "(") || !gkIsPunctToken(tokens[end-1], ")") {
		return "", false
	}
	depth := 0
	for i := start + 3; i < end; i++ {
		if gkIsPunctToken(tokens[i], "(") {
			depth++
		} else if gkIsPunctToken(tokens[i], ")") {
			depth--
		}
		if depth == 0 && i != end-1 {
			return "", false
		}
	}
	return tokens[start+2].text, true
}

/**
 * gkFuncCallName recognizes a call to a top-level function. The caller resolves
 * the name against known results so inference can retry after the callee is
 * known.
 */
func gkFuncCallName(tokens []gkToken, from, to int) (string, bool) {
	start, end := gkTrimLiteralRange(tokens, from, to)
	if end < start+3 || tokens[start].kind != gkTokenIdent ||
		!gkIsPunctToken(tokens[start+1], "(") || !gkIsPunctToken(tokens[end-1], ")") {
		return "", false
	}
	depth := 0
	for i := start + 1; i < end; i++ {
		if gkIsPunctToken(tokens[i], "(") {
			depth++
		} else if gkIsPunctToken(tokens[i], ")") {
			depth--
		}
		if depth == 0 && i != end-1 {
			return "", false
		}
	}
	return tokens[start].text, true
}

/**
 * gkInferOperatorType recognizes boolean and arithmetic expressions whose
 * result type is unambiguous even though the whole expression is not a single
 * literal. Comparison and logical operators always produce bool. Arithmetic
 * follows the operands so `a + b` can infer int, float64 or string.
 */
func gkInferOperatorType(tokens []gkToken, from, to int, paramTypes, fieldTypes map[string]string) string {
	from, to = gkTrimLiteralRange(tokens, from, to)
	depth := 0
	boolean := false
	plus := false
	arithmetic := false
	float := false
	hasString := false
	for i := from; i < to; i++ {
		tok := tokens[i]
		if tok.kind == gkTokenPunct {
			switch tok.text {
			case "(", "[", "{": {
				depth++
				continue
			}
			case ")", "]", "}": {
				if depth > 0 {
					depth--
				}
				continue
			}
			case "+", "+=": {
				if depth == 0 {
					plus = true
					arithmetic = true
				}
				continue
			}
			case "-", "*", "/", "%": {
				if depth == 0 {
					arithmetic = true
				}
				continue
			}
			case "==", "!=", "<", "<=", ">", ">=", "&&", "||", "!": {
				if depth == 0 {
					boolean = true
				}
				continue
			}
			}
		}
		if depth != 0 || tok.kind != gkTokenString {
			continue
		}
		if plus {
			hasString = true
		}
	}
	if boolean {
		return "bool"
	}
	if !arithmetic {
		return ""
	}
	if hasString {
		return "string"
	}
	operandTypes := []string{}
	partStart := from
	partDepth := 0
	for i := from; i <= to; i++ {
		if i < to {
			tok := tokens[i]
			if gkIsPunctToken(tok, "(") || gkIsPunctToken(tok, "[") || gkIsPunctToken(tok, "{") {
				partDepth++
			} else if gkIsPunctToken(tok, ")") || gkIsPunctToken(tok, "]") || gkIsPunctToken(tok, "}") {
				if partDepth > 0 {
					partDepth--
				}
			}
		}
		if i < to && (partDepth != 0 || !gkIsPunctToken(tokens[i], "+") &&
			!gkIsPunctToken(tokens[i], "+=") && !gkIsPunctToken(tokens[i], "-") &&
			!gkIsPunctToken(tokens[i], "*") && !gkIsPunctToken(tokens[i], "/") &&
			!gkIsPunctToken(tokens[i], "%")) {
			continue
		}
		start, end := gkTrimLiteralRange(tokens, partStart, i)
		if start < end {
			if typ := gkInferLiteralType(tokens, start, end); typ != "" {
				operandTypes = append(operandTypes, typ)
			} else if typ := gkInferNameType(tokens, start, end, paramTypes, fieldTypes); typ != "" && typ != "interface{}" {
				operandTypes = append(operandTypes, typ)
			}
		}
		partStart = i + 1
	}
	for _, typ := range operandTypes {
		if typ == "float64" {
			float = true
		}
	}
	if float {
		return "float64"
	}
	if len(operandTypes) > 0 {
		return "int"
	}
	return "interface{}"
}

/**
 * gkInferReturnType lowers an implicitly typed return expression to a backing
 * Go type. Literals keep their natural type; anything else falls back to the
 * empty interface, which keeps common-mode omission valid without inventing a
 * type the source never declared. Calls to methods whose result is not known
 * yet return "" so emitClass can retry after the callee has been inferred.
 */
func gkInferReturnType(expr []gkToken, paramTypes, fieldTypes, methodTypes map[string]string) string {
	from, to := gkInferTrim(expr, 0, len(expr))
	if from >= to {
		return ""
	}
	if gkIsPunctToken(expr[from], "(") {
		if close := gkMatchDelimiter(expr, from); close == to-1 {
			return gkInferReturnType(expr[from+1:close], paramTypes, fieldTypes, methodTypes)
		}
	}
	if gkIsPunctToken(expr[from], "&") {
		inner := gkInferReturnType(expr[from+1:to], paramTypes, fieldTypes, methodTypes)
		if inner != "" && inner != "interface{}" {
			return "*" + inner
		}
		return ""
	}
	if gkIsPunctToken(expr[from], "*") {
		inner := gkInferReturnType(expr[from+1:to], paramTypes, fieldTypes, methodTypes)
		if strings.HasPrefix(inner, "*") {
			return strings.TrimSpace(inner[1:])
		}
		return ""
	}
	entries := gkSplitLiteralEntries(expr, from, to)
	if len(entries) == 0 {
		entries = [][2]int{{from, to}}
	}
	types := []string{}
	for _, entry := range entries {
		start, end := gkTrimLiteralRange(expr, entry[0], entry[1])
		if name, ok := gkMethodCallName(expr, start, end); ok {
			if typ := methodTypes[name]; typ != "" {
				types = append(types, typ)
				continue
			}
			return ""
		}
		if name, ok := gkFuncCallName(expr, start, end); ok {
			if typ := paramTypes[name]; typ != "" {
				if !strings.HasPrefix(typ, "func(") {
					return ""
				}
				result := gkFuncResultType(typ)
				if result == "" {
					return ""
				}
				types = append(types, result)
				continue
			}
			if typ, known := methodTypes[name]; known {
				if typ == "" {
					return ""
				}
				types = append(types, typ)
				continue
			}
			return ""
		}
		typ := gkInferLiteralType(expr, start, end)
		if typ == "" {
			typ = gkInferNewType(expr, start, end)
		}
		if typ == "" {
			typ = gkInferOperatorType(expr, start, end, paramTypes, fieldTypes)
		}
		if typ == "" {
			if literal, ok := gkVerboseLiteralValue(expr, start, end); ok {
				typ = literal.typ
			}
		}
		if typ == "" {
			typ = gkInferNameType(expr, start, end, paramTypes, fieldTypes)
		}
		if typ == "" {
			typ = "interface{}"
		}
		types = append(types, typ)
	}
	if len(types) == 1 {
		return types[0]
	}
	return "(" + strings.Join(types, ", ") + ")"
}

// gkIsNullExpr reports whether an expression is exactly the null literal.
func gkIsNullExpr(expr []gkToken) bool {
	from, to := gkInferTrim(expr, 0, len(expr))
	return to == from+1 && gkIsIdentToken(expr[from], "null")
}

/**
 * gkIsNilAssignableType reports whether a null return can flow into the
 * inferred result. Go permits nil for reference types, but not for values such
 * as int or string, where the result must stay interface{}.
 */
func gkIsNilAssignableType(typ string) bool {
	typ = strings.TrimSpace(typ)
	if typ == "" || typ == "interface{}" || strings.HasPrefix(typ, "*") ||
		strings.HasPrefix(typ, "[]") || strings.HasPrefix(typ, "map[") ||
		strings.HasPrefix(typ, "func(") || strings.HasPrefix(typ, "chan ") ||
		strings.HasPrefix(typ, "<-chan ") || strings.HasPrefix(typ, "chan<-") {
		return true
	}
	return strings.HasPrefix(typ, "[") && strings.Contains(typ, "]")
}

func gkInferReturnTypes(exprs [][]gkToken, paramTypes, fieldTypes, resultTypes map[string]string) string {
	if len(exprs) == 0 {
		return ""
	}
	inferred := ""
	sawNull := false
	for _, expr := range exprs {
		if gkIsNullExpr(expr) {
			sawNull = true
			continue
		}
		typ := gkInferReturnType(expr, paramTypes, fieldTypes, resultTypes)
		if typ == "" {
			return ""
		}
		if inferred == "" {
			inferred = typ
			continue
		}
		if typ == inferred {
			continue
		}
		if strings.HasPrefix(inferred, "(") || strings.HasPrefix(typ, "(") {
			return ""
		}
		return "interface{}"
	}
	if sawNull && !gkIsNilAssignableType(inferred) {
		return "interface{}"
	}
	return inferred
}

func gkInferMethodResult(method *gkMethod, paramTypes, fieldTypes, methodTypes map[string]string) string {
	exprs := [][]gkToken{}
	gkScanReturnExprs(method.body.stmts, &exprs)
	return gkInferReturnTypes(exprs, paramTypes, fieldTypes, methodTypes)
}

// gkFuncResultType extracts the result of a lowered function type such as
// "func(int) string". It returns an empty string for void function types.
func gkFuncResultType(sig string) string {
	if !strings.HasPrefix(sig, "func(") {
		return ""
	}
	depth := 0
	for i := 4; i < len(sig); i++ {
		if sig[i] == '(' {
			depth++
			continue
		}
		if sig[i] == ')' {
			depth--
			if depth == 0 {
				return strings.TrimSpace(sig[i+1:])
			}
		}
	}
	return ""
}

/**
 * gkFuncValueType builds a lowered function type from a declaration's header
 * and its resolved parameter/result types. It lets a function passed as a
 * value type an otherwise untyped callback parameter in common mode.
 */
func gkFuncValueType(header []gkToken, paramTypes map[string]string, result string) string {
	_, params, _, ok := gkFuncHeaderParts(header)
	if !ok {
		return ""
	}
	parts := []string{}
	for _, param := range gkParseParams(params) {
		typ := paramTypes[param.name]
		if typ == "" {
			typ = "interface{}"
		}
		parts = append(parts, typ)
	}
	sig := "func(" + strings.Join(parts, ", ") + ")"
	if result != "" {
		sig += " " + result
	}
	return sig
}

func gkFuncParamTypesWithHints(header []gkToken, hints map[string]string, inferred map[string]string) map[string]string {
	types := map[string]string{}
	_, params, _, ok := gkFuncHeaderParts(header)
	if !ok {
		return types
	}
	for _, param := range gkParseParams(params) {
		typ := gkMapTypeTokens(param.typeTokens)
		if typ == "" {
			typ = hints[param.name]
		}
		if typ == "" {
			typ = inferred[param.name]
		}
		if typ == "" {
			typ = "interface{}"
		}
		if gkParamIsVariadic(params, param.name) && !strings.HasPrefix(typ, "...") {
			typ = "..." + typ
		}
		types[param.name] = typ
	}
	return types
}

/**
 * gkParamIsVariadic reports whether a parameter's type tokens begin with an
 * ellipsis. The lexer emits one punctuation token per dot, so "..." is three
 * consecutive "." tokens rather than a single token.
 */
func gkParamIsVariadic(params []gkToken, name string) bool {
	for _, param := range gkParseParams(params) {
		if param.name != name {
			continue
		}
		first := gkSkipTriviaIndex(param.typeTokens, 0)
		if first+2 < len(param.typeTokens) &&
			gkIsPunctToken(param.typeTokens[first], ".") &&
			gkIsPunctToken(param.typeTokens[first+1], ".") &&
			gkIsPunctToken(param.typeTokens[first+2], ".") {
			return true
		}
	}
	return false
}

/**
 * gkCommonFunc records one top-level function whose common-mode types may be
 * omitted. Inferred parameters stay separate from explicit annotations and
 * GkDoc hints so the source spelling is never overwritten by inference.
 */
type gkCommonFunc struct {
	index    int
	name     string
	header   []gkToken
	params   []gkParam
	hints    map[string]string
	body     *gkBlock
	explicit bool
	result   string
	inferred map[string]string
	variadic map[string]bool
}

func (info *gkCommonFunc) declaredType(name string) string {
	for _, param := range info.params {
		if param.name != name {
			continue
		}
		if typ := gkMapTypeTokens(param.typeTokens); typ != "" {
			return typ
		}
		return info.hints[name]
	}
	return ""
}

type gkCommonCtx struct {
	infos     []*gkCommonFunc
	byName    map[string]*gkCommonFunc
	results   map[string]string
	funcTypes map[string]string
	locals    map[*gkCommonFunc]map[string]string
	names     *NameMap
}

func (ctx *gkCommonCtx) mapType(typ string) string {
	return gkMapInferredType(typ, ctx.names)
}

func (ctx *gkCommonCtx) paramTypes(info *gkCommonFunc) map[string]string {
	return gkFuncParamTypesWithHints(info.header, info.hints, info.inferred)
}

/**
 * bodyTypes combines parameters with inferred local variables. Call-site and
 * body inference need both: `show(&age)` is only informative once `age` is
 * known, and a local shadowing a parameter must win inside the body.
 */
func (ctx *gkCommonCtx) bodyTypes(info *gkCommonFunc) map[string]string {
	types := ctx.paramTypes(info)
	for name, typ := range ctx.locals[info] {
		types[name] = typ
	}
	return types
}

func (ctx *gkCommonCtx) rebuildFuncTypes() {
	for _, info := range ctx.infos {
		if info.result == "" {
			continue
		}
		ctx.funcTypes[info.name] = gkFuncValueType(info.header, ctx.paramTypes(info), info.result)
	}
}

/**
 * gkInferShorthandLiteralType recognizes JS-like array literals used as call
 * arguments, so a parameter can be inferred from map([1, 2, 3]) without an
 * annotation. Verbose literals are handled by gkInferReturnType instead.
 */
func gkInferShorthandLiteralType(tokens []gkToken, from, to int) string {
	from, to = gkTrimLiteralRange(tokens, from, to)
	if from >= to || !gkIsPunctToken(tokens[from], "[") {
		return ""
	}
	close := gkMatchDelimiter(tokens, from)
	if close != to-1 || gkIsVerboseArrayType(tokens, from, close) {
		return ""
	}
	entries := gkSplitLiteralEntries(tokens, from+1, close)
	if len(entries) == 0 {
		return ""
	}
	element := ""
	for _, entry := range entries {
		start, end := gkTrimLiteralRange(tokens, entry[0], entry[1])
		typ := gkInferLiteralType(tokens, start, end)
		if typ == "" {
			return ""
		}
		if element == "" {
			element = typ
		} else if element != typ {
			element = "interface{}"
		}
	}
	return "[]" + element
}

func (ctx *gkCommonCtx) exprType(tokens []gkToken, from, to int, paramTypes map[string]string) string {
	from, to = gkInferTrim(tokens, from, to)
	if from >= to {
		return ""
	}
	if name, ok := gkFuncCallName(tokens, from, to); ok {
		if typ := paramTypes[name]; typ != "" {
			if !strings.HasPrefix(typ, "func(") {
				return ""
			}
			return ctx.mapType(gkFuncResultType(typ))
		}
		if typ, known := ctx.results[name]; known {
			return ctx.mapType(typ)
		}
		return ""
	}
	if to == from+1 && tokens[from].kind == gkTokenIdent {
		if typ := ctx.funcTypes[tokens[from].text]; typ != "" {
			return ctx.mapType(typ)
		}
		if typ := paramTypes[tokens[from].text]; typ != "" {
			return ctx.mapType(typ)
		}
	}
	if typ := gkInferShorthandLiteralType(tokens, from, to); typ != "" {
		return ctx.mapType(typ)
	}
	return ctx.mapType(gkInferReturnType(tokens[from:to], paramTypes, map[string]string{}, ctx.results))
}

type gkTokenRegion struct {
	info   *gkCommonFunc
	tokens []gkToken
}

func gkAppendTokenRegion(out *[][]gkToken, tokens []gkToken) {
	if len(tokens) > 0 {
		*out = append(*out, tokens)
	}
}

/**
 * gkScanStmtTokens collects every opaque expression region in a body. Each
 * region keeps the enclosing function so call-site inference can resolve bare
 * parameter names used as arguments.
 */
func gkScanStmtTokens(stmts []gkStmt, out *[][]gkToken) {
	for _, stmt := range stmts {
		switch node := stmt.(type) {
		case *gkSimple: {
			gkAppendTokenRegion(out, node.tokens)
		}
		case *gkBlock: {
			gkScanStmtTokens(node.stmts, out)
		}
		case *gkIf: {
			gkAppendTokenRegion(out, node.cond)
			gkScanStmtTokens(node.body.stmts, out)
			if node.elseIf != nil {
				gkScanStmtTokens([]gkStmt{node.elseIf}, out)
			}
			if node.elseBlock != nil {
				gkScanStmtTokens(node.elseBlock.stmts, out)
			}
		}
		case *gkFor: {
			gkAppendTokenRegion(out, node.cond)
			gkScanStmtTokens(node.body.stmts, out)
		}
		case *gkWhile: {
			gkAppendTokenRegion(out, node.cond)
			gkScanStmtTokens(node.body.stmts, out)
		}
		case *gkTry: {
			gkAppendTokenRegion(out, node.catchVar)
			gkScanStmtTokens(node.body.stmts, out)
			if node.catchBody != nil {
				gkScanStmtTokens(node.catchBody.stmts, out)
			}
			if node.finally != nil {
				gkScanStmtTokens(node.finally.stmts, out)
			}
		}
		case *gkThrow: {
			gkAppendTokenRegion(out, node.tokens)
		}
		case *gkSwitch: {
			gkAppendTokenRegion(out, node.tag)
			gkScanStmtTokens(node.shared, out)
			for _, clause := range node.cases {
				gkAppendTokenRegion(out, clause.label)
				if clause.body != nil {
					gkScanStmtTokens(clause.body.stmts, out)
				}
			}
		}
		}
	}
}

func gkScanTokenCalls(tokens []gkToken, visit func(string, [][2]int)) {
	for i := 0; i+1 < len(tokens); i++ {
		if tokens[i].kind != gkTokenIdent || !gkIsPunctToken(tokens[i+1], "(") {
			continue
		}
		if i > 0 && gkIsPunctToken(tokens[i-1], ".") {
			continue
		}
		close := gkMatchDelimiter(tokens, i+1)
		if close < 0 || close >= len(tokens) {
			continue
		}
		visit(tokens[i].text, gkSplitLiteralEntries(tokens, i+2, close))
		i++
	}
}

/**
 * gkOperatorAt returns the backing operator at i and its token width. The
 * lexer emits compound and two-character operators as separate punctuation
 * tokens, so "+=" is "+" followed by "=" rather than one token.
 */
func gkOperatorAt(tokens []gkToken, i int) (string, int) {
	if i >= len(tokens) || tokens[i].kind != gkTokenPunct {
		return "", 0
	}
	text := tokens[i].text
	if i+1 < len(tokens) && gkIsPunctToken(tokens[i+1], "=") {
		switch text {
		case "+", "-", "*", "/", "%", "=", "!", "<", ">": {
			return text + "=", 2
		}
		}
	}
	if i+1 < len(tokens) {
		if text == "&" && gkIsPunctToken(tokens[i+1], "|") {
			return "&&", 2
		}
		if text == "|" && gkIsPunctToken(tokens[i+1], "|") {
			return "||", 2
		}
	}
	switch text {
	case "+", "-", "*", "/", "%", "!", "&&", "||": {
		return text, 1
	}
	}
	return "", 0
}

/**
 * gkInferTrim removes trivia and optional statement semicolons around an
 * expression. Parser token regions keep terminators, but inference should see
 * only the expression itself.
 */
func gkInferTrim(tokens []gkToken, from, to int) (int, int) {
	for  {
		from, to = gkTrimLiteralRange(tokens, from, to)
		if from < to && gkIsPunctToken(tokens[from], ";") {
			from++
			continue
		}
		if to > from && gkIsPunctToken(tokens[to-1], ";") {
			to--
			continue
		}
		return from, to
	}
}

/**
 * gkTopLevelComma finds a depth-zero comma in [from, to). It lets operand
 * inference stop at an entry separator such as `return n / 2, n % 2`, where
 * the next operator belongs to a different return value.
 */
func gkTopLevelComma(tokens []gkToken, from, to int, last bool) int {
	depth := 0
	found := -1
	for i := from; i < to && i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenPunct {
			if gkIsPunctToken(tok, "(") || gkIsPunctToken(tok, "[") || gkIsPunctToken(tok, "{") {
				depth++
				continue
			}
			if gkIsPunctToken(tok, ")") || gkIsPunctToken(tok, "]") || gkIsPunctToken(tok, "}") {
				if depth > 0 {
					depth--
				}
				continue
			}
			if depth == 0 && gkIsPunctToken(tok, ",") {
				found = i
				if !last {
					return found
				}
			}
		}
	}
	return found
}

func gkTrimReturnPrefix(tokens []gkToken, from, to int) (int, int) {
	from, to = gkInferTrim(tokens, from, to)
	if from < to && tokens[from].kind == gkTokenIdent &&
		(tokens[from].text == "return" || tokens[from].text == "throw") {
		return gkInferTrim(tokens, from+1, to)
	}
	return from, to
}

func gkIsSingleName(tokens []gkToken, from, to int, name string) bool {
	from, to = gkInferTrim(tokens, from, to)
	return to == from+1 && tokens[from].kind == gkTokenIdent && tokens[from].text == name
}

/**
 * gkInferParamFromOperators infers a parameter from the other operand of a
 * binary expression. Comparisons still yield the operand type: `n > 0` makes
 * n an int even though the expression itself is a bool.
 */
func gkInferParamFromOperators(tokens []gkToken, name string, ctx *gkCommonCtx, paramTypes map[string]string) string {
	ops := [][2]int{}
	depth := 0
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == gkTokenPunct {
			if gkIsPunctToken(tok, "(") || gkIsPunctToken(tok, "[") || gkIsPunctToken(tok, "{") {
				depth++
				continue
			}
			if gkIsPunctToken(tok, ")") || gkIsPunctToken(tok, "]") || gkIsPunctToken(tok, "}") {
				if depth > 0 {
					depth--
				}
				continue
			}
		}
		if depth != 0 {
			continue
		}
		_, width := gkOperatorAt(tokens, i)
		if width == 0 {
			continue
		}
		ops = append(ops, [2]int{i, width})
		i += width - 1
	}
	for k, op := range ops {
		leftStart := 0
		if k > 0 {
			leftStart = ops[k-1][0] + ops[k-1][1]
		}
		rightEnd := len(tokens)
		if k+1 < len(ops) {
			rightEnd = ops[k+1][0]
		}
		if comma := gkTopLevelComma(tokens, leftStart, op[0], true); comma >= 0 {
			leftStart = comma + 1
		}
		if comma := gkTopLevelComma(tokens, op[0]+op[1], rightEnd, false); comma >= 0 {
			rightEnd = comma
		}
		leftFrom, leftTo := gkTrimReturnPrefix(tokens, leftStart, op[0])
		rightFrom, rightTo := gkInferTrim(tokens, op[0]+op[1], rightEnd)
		if gkIsSingleName(tokens, leftFrom, leftTo, name) {
			if typ := ctx.exprType(tokens, rightFrom, rightTo, paramTypes); typ != "" && typ != "interface{}" {
				return typ
			}
		}
		if gkIsSingleName(tokens, rightFrom, rightTo, name) {
			if typ := ctx.exprType(tokens, leftFrom, leftTo, paramTypes); typ != "" && typ != "interface{}" {
				return typ
			}
		}
	}
	return ""
}

func gkInferParamCallType(tokens []gkToken, name string, ctx *gkCommonCtx, paramTypes map[string]string, result string) string {
	if result == "" {
		return ""
	}
	found := ""
	gkScanTokenCalls(tokens, func(call string, args [][2]int) {
		if call != name || found != "" {
			return
		}
		types := []string{}
		for _, arg := range args {
			typ := ctx.exprType(tokens, arg[0], arg[1], paramTypes)
			if typ == "" || typ == "interface{}" {
				return
			}
			types = append(types, typ)
		}
		found = "func(" + strings.Join(types, ", ") + ") " + result
	})
	return found
}

/**
 * inferLocals gives inferred local declarations a backing type so address-of
 * and dereference expressions can be used as call arguments. Like the other
 * inference passes, it runs to a fixed point because a local initializer may
 * call a function whose result is inferred later.
 */
func (ctx *gkCommonCtx) inferLocals() bool {
	progress := false
	for _, info := range ctx.infos {
		if info.body == nil {
			continue
		}
		types := ctx.locals[info]
		if types == nil {
			types = map[string]string{}
			ctx.locals[info] = types
		}
		known := ctx.bodyTypes(info)
		regions := [][]gkToken{}
		gkScanStmtTokens(info.body.stmts, &regions)
		for _, tokens := range regions {
			from, to := gkInferTrim(tokens, 0, len(tokens))
			if from >= to || !gkIsIdentToken(tokens[from], "var") {
				continue
			}
			if from+1 < to && gkIsPunctToken(tokens[from+1], "(") {
				continue
			}
			eq := -1
			depth := 0
			for i := from + 1; i < to; i++ {
				tok := tokens[i]
				if tok.kind == gkTokenPunct {
					switch tok.text {
					case "(", "[", "{": {
						depth++
						continue
					}
					case ")", "]", "}": {
						if depth > 0 {
							depth--
						}
						continue
					}
					}
				}
				if depth == 0 && gkIsPunctToken(tok, "=") {
					eq = i
					break
				}
			}
			if eq < 0 || eq+1 >= to {
				continue
			}
			names := gkSplitLiteralEntries(tokens, from+1, eq)
			values := gkSplitLiteralEntries(tokens, eq+1, to)
			if len(names) == 0 || len(values) == 0 {
				continue
			}
			for i, entry := range names {
				start, end := gkTrimLiteralRange(tokens, entry[0], entry[1])
				if start >= end || tokens[start].kind != gkTokenIdent {
					continue
				}
				name := tokens[start].text
				if name == "_" {
					continue
				}
				typ := ""
				if colon := gkFindLiteralColon(tokens, start, end); colon >= 0 {
					typ = gkMapInferredType(gkMapTypeTokens(tokens[colon+1:end]), ctx.names)
				} else if i < len(values) {
					value := values[i]
					typ = ctx.exprType(tokens, value[0], value[1], known)
				}
				if typ == "" || typ == "interface{}" || types[name] == typ {
					continue
				}
				types[name] = typ
				known[name] = typ
				progress = true
			}
		}
	}
	return progress
}

func (ctx *gkCommonCtx) inferFromBodies() bool {
	progress := false
	for _, info := range ctx.infos {
		if info.body == nil {
			continue
		}
		regions := [][]gkToken{}
		gkScanStmtTokens(info.body.stmts, &regions)
		for _, param := range info.params {
			if info.declaredType(param.name) != "" || info.inferred[param.name] != "" {
				continue
			}
			paramTypes := ctx.bodyTypes(info)
			for _, tokens := range regions {
				if typ := gkInferParamFromOperators(tokens, param.name, ctx, paramTypes); typ != "" {
					info.inferred[param.name] = typ
					progress = true
					break
				}
				if typ := gkInferParamCallType(tokens, param.name, ctx, paramTypes, info.result); typ != "" {
					info.inferred[param.name] = typ
					progress = true
					break
				}
			}
		}
	}
	return progress
}

func (ctx *gkCommonCtx) inferFromCalls(regions []gkTokenRegion) bool {
	progress := false
	for _, region := range regions {
		callerTypes := ctx.bodyTypes(region.info)
		gkScanTokenCalls(region.tokens, func(name string, args [][2]int) {
			callee := ctx.byName[name]
			if callee == nil || len(callee.params) == 0 {
				return
			}
			last := len(callee.params) - 1
			for argIndex, arg := range args {
				if argIndex > last {
					break
				}
				param := callee.params[argIndex]
				variadic := strings.HasPrefix(callee.declaredType(param.name), "...") || callee.variadic[param.name]
				if argIndex == last && (variadic || len(args) > len(callee.params)) {
					param = callee.params[last]
					variadic = true
				}
				if callee.declaredType(param.name) != "" || callee.inferred[param.name] != "" {
					continue
				}
				typ := ctx.exprType(region.tokens, arg[0], arg[1], callerTypes)
				if typ == "" || typ == "interface{}" {
					continue
				}
				if variadic && !strings.HasPrefix(typ, "...") {
					typ = "..." + typ
				}
				callee.inferred[param.name] = typ
				if variadic {
					callee.variadic[param.name] = true
				}
				progress = true
			}
		})
	}
	return progress
}

func (ctx *gkCommonCtx) inferResults() bool {
	progress := false
	for _, info := range ctx.infos {
		if info.result != "" || info.body == nil {
			continue
		}
		exprs := [][]gkToken{}
		gkScanReturnExprs(info.body.stmts, &exprs)
		if len(exprs) == 0 {
			continue
		}
		typ := gkInferReturnTypes(exprs, ctx.bodyTypes(info), map[string]string{}, ctx.results)
		if typ == "" || typ == "interface{}" {
			// An untyped result is only a fallback: parameter inference may
			// still make the body more specific on a later pass.
			continue
		}
		typ = ctx.mapType(typ)
		info.result = typ
		ctx.results[info.name] = typ
		progress = true
	}
	return progress
}

/**
 * gkInferCommonFuncs resolves omitted parameter and result types together.
 * Bodies infer operand and callback types first; call sites then type the
 * remaining parameters from actual arguments, including functions passed as
 * values and variadic argument lists.
 */
func gkInferCommonFuncs(file *File, names *NameMap) (map[int]string, map[int]map[string]string) {
	ctx := &gkCommonCtx{
		infos:     []*gkCommonFunc{},
		byName:    map[string]*gkCommonFunc{},
		results:   map[string]string{},
		funcTypes: map[string]string{},
		locals:    map[*gkCommonFunc]map[string]string{},
		names:     names,
	}
	for i, decl := range file.decls {
		if decl.kind != gkDeclFunc || decl.body == nil {
			continue
		}
		name, params, result, ok := gkFuncHeaderParts(decl.header)
		if !ok {
			continue
		}
		info := &gkCommonFunc{
			index:    i,
			name:     name,
			header:   decl.header,
			params:   gkParseParams(params),
			hints:    decl.docParamTypes,
			body:     decl.body,
			inferred: map[string]string{},
			variadic: map[string]bool{},
		}
		if len(result) > 0 {
			if typ := gkLowerResultTokens(result); typ != "" {
				info.result = typ
				info.explicit = true
			}
		}
		ctx.infos = append(ctx.infos, info)
		ctx.byName[name] = info
	}
	for _, info := range ctx.infos {
		ctx.results[info.name] = info.result
	}
	ctx.rebuildFuncTypes()
	regions := []gkTokenRegion{}
	for _, info := range ctx.infos {
		local := [][]gkToken{}
		gkScanStmtTokens(info.body.stmts, &local)
		for _, tokens := range local {
			regions = append(regions, gkTokenRegion{info: info, tokens: tokens})
		}
	}
	for  {
		progress := false
		if ctx.inferFromBodies() {
			progress = true
		}
		if ctx.inferLocals() {
			progress = true
		}
		if ctx.inferResults() {
			progress = true
		}
		ctx.rebuildFuncTypes()
		if ctx.inferFromCalls(regions) {
			progress = true
		}
		if ctx.inferLocals() {
			progress = true
		}
		if ctx.inferResults() {
			progress = true
		}
		ctx.rebuildFuncTypes()
		if !progress {
			break
		}
	}
	results := map[int]string{}
	params := map[int]map[string]string{}
	for _, info := range ctx.infos {
		if info.result == "" && !info.explicit {
			exprs := [][]gkToken{}
			gkScanReturnExprs(info.body.stmts, &exprs)
			if len(exprs) > 0 {
				info.result = "interface{}"
				ctx.results[info.name] = "interface{}"
			}
		}
		if info.result != "" && !info.explicit {
			results[info.index] = gkMapInferredType(info.result, names)
		}
		if len(info.inferred) > 0 {
			mapped := map[string]string{}
			for name, typ := range info.inferred {
				mapped[name] = gkMapInferredType(typ, names)
			}
			params[info.index] = mapped
		}
	}
	return results, params
}

func (p *gkPrinter) emitInterface(node *gkInterface, names *NameMap) {
	p.out.WriteString("type " + gkNameOrLower(node.name, names))
	if len(node.typeParams) > 0 {
		p.out.WriteByte('[')
		for i, param := range node.typeParams {
			if i > 0 {
				p.out.WriteString(", ")
			}
			p.out.WriteString(param.name)
			p.out.WriteByte(' ')
			p.out.WriteString(gkMapInferredType(gkMapTypeTokens(param.typeTokens), names))
		}
		p.out.WriteByte(']')
	}
	p.out.WriteString(" struct {\n")
	for _, field := range node.fields {
		p.out.WriteByte('\t')
		p.out.WriteString(gkNameOrLower(field.name, names))
		p.out.WriteByte(' ')
		p.out.WriteString(gkMapInferredType(gkMapTypeTokens(field.typeTokens), names))
		p.out.WriteByte('\n')
	}
	p.out.WriteString("}")
}

func (p *gkPrinter) emitClass(class *gkClass, names *NameMap) {
	typeName := gkNameOrLower(class.name, names)
	ctorName := gkCtorName(typeName)
	parentName := ""
	if class.parent != "" {
		parentName = gkNameOrLower(class.parent, names)
	}
	fields, paramTypes := gkClassFields(class)
	fieldTypes := map[string]string{}
	for _, field := range fields {
		fieldTypes[field.name] = gkMapTypeTokens(field.typeTokens)
	}
	resultTypes := map[string]string{}
	pending := []*gkMethod{}
	for _, method := range class.methods {
		if method.ctor {
			continue
		}
		if len(method.resultTokens) > 0 {
			resultTypes[method.name] = gkMapInferredType(gkLowerResultTokens(method.resultTokens), names)
			continue
		}
		if !p.typed {
			pending = append(pending, method)
		}
	}
	if !p.typed {
		for len(pending) > 0 {
			progress := false
			remaining := []*gkMethod{}
			for _, method := range pending {
				methodParams := map[string]string{}
				for _, param := range method.params {
					typ := gkMapTypeTokens(param.typeTokens)
					if typ == "" {
						typ = method.docParamTypes[param.name]
					}
					if typ == "" {
						typ = "interface{}"
					}
					methodParams[param.name] = gkMapInferredType(typ, names)
				}
				if typ := gkInferMethodResult(method, methodParams, fieldTypes, resultTypes); typ != "" {
					resultTypes[method.name] = gkMapInferredType(typ, names)
					progress = true
					continue
				}
				remaining = append(remaining, method)
			}
			if !progress {
				for _, method := range remaining {
					exprs := [][]gkToken{}
					gkScanReturnExprs(method.body.stmts, &exprs)
					if len(exprs) > 0 {
						resultTypes[method.name] = "interface{}"
					}
				}
				break
			}
			pending = remaining
		}
	}
	p.out.WriteString("type " + typeName + " struct {\n")
	if parentName != "" {
		p.out.WriteString("\t" + parentName + "\n")
	}
	for _, field := range fields {
		p.out.WriteByte('\t')
		p.out.WriteString(gkNameOrLower(field.name, names))
		p.out.WriteByte(' ')
		p.out.WriteString(gkMapInferredType(gkMapTypeTokens(field.typeTokens), names))
		p.out.WriteByte('\n')
	}
	p.out.WriteString("}")

	ctor := gkConstructor(class)
	params := []string{}
	if ctor != nil {
		for _, param := range ctor.params {
			params = append(params, gkNameOrLower(param.name, names)+" "+gkMapInferredType(paramTypes[param.name], names))
		}
	}
	p.out.WriteString("\n\n")
	if ctor != nil {
		p.writeDoc(ctor.doc)
	}
	p.out.WriteString("func " + ctorName + "(" + strings.Join(params, ", ") + ") *" + typeName + " {\n")
	p.out.WriteString("\t_geckoThis := &" + typeName + "{}\n")
	if ctor == nil && parentName != "" && gkParentHasDefaultCtor(class.parent, names) {
		p.out.WriteString("\t_geckoThis." + parentName + " = *" + gkCtorName(parentName) + "()\n")
	}
	if ctor != nil {
		fieldNames := map[string]bool{}
		for _, field := range fields {
			fieldNames[field.name] = true
		}
		assignments := []gkAssign{}
		gkScanAssignments(ctor.body.stmts, &assignments)
		assignedParams := map[string]bool{}
		for _, assign := range assignments {
			assignedParams[assign.param] = true
		}
		for _, param := range ctor.params {
			if !param.property || param.name == "_" || !fieldNames[param.name] || assignedParams[param.name] {
				continue
			}
			name := gkNameOrLower(param.name, names)
			p.out.WriteString("\t_geckoThis." + name + " = " + name + "\n")
		}
		p.receiver = "_geckoThis"
		p.parent = parentName
		p.inCtor = true
		for _, stmt := range ctor.body.stmts {
			p.out.WriteString("\t")
			p.stmt(stmt, "\t")
			p.out.WriteByte('\n')
		}
		p.receiver = ""
		p.parent = ""
		p.inCtor = false
	}
	p.out.WriteString("\treturn _geckoThis\n}")
	for _, method := range class.methods {
		if method.ctor {
			continue
		}
		methodParams := []string{}
		for _, param := range method.params {
			typ := gkMapTypeTokens(param.typeTokens)
			if typ == "" {
				typ = method.docParamTypes[param.name]
			}
			if typ == "" {
				typ = "interface{}"
			}
			methodParams = append(methodParams, gkNameOrLower(param.name, names)+" "+gkMapInferredType(typ, names))
		}
		results := ""
		if typ := resultTypes[method.name]; typ != "" {
			results = " " + typ
		}
		p.out.WriteString("\n\n")
		p.writeDoc(method.doc)
		p.out.WriteString("func (_geckoThis *" + typeName + ") " +
			gkNameOrLower(method.name, names) + "(" + strings.Join(methodParams, ", ") + ")" + results + " {\n")
		p.receiver = "_geckoThis"
		p.parent = parentName
		p.inCtor = false
		for _, stmt := range method.body.stmts {
			p.out.WriteString("\t")
			p.stmt(stmt, "\t")
			p.out.WriteByte('\n')
		}
		p.receiver = ""
		p.parent = ""
		p.out.WriteString("}")
	}
}

func gkParentHasDefaultCtor(name string, names *NameMap) bool {
	if names == nil || names.classes[name] == nil {
		return false
	}
	parent := names.classes[name]
	ctor := gkConstructor(parent)
	return ctor == nil || len(ctor.params) == 0
}

func (p *gkPrinter) stmts(list []gkStmt, indent string) {
	for _, stmt := range list {
		p.out.WriteString(indent)
		p.stmt(stmt, indent)
		p.out.WriteByte('\n')
	}
}

func (p *gkPrinter) block(block *gkBlock, indent string) {
	p.out.WriteString("{\n")
	p.stmts(block.stmts, indent+"\t")
	p.out.WriteString(indent)
	p.out.WriteByte('}')
	if !p.goMode && len(block.term) > 0 {
		p.raw(block.term)
	}
}

func (p *gkPrinter) stmt(stmt gkStmt, indent string) {
	switch node := stmt.(type) {
	case *gkBlock: {
		p.block(node, indent)
	}
	case *gkSimple: {
		p.raw(node.tokens)
	}
	case *gkIf: {
		p.out.WriteString("if ")
		if !p.goMode {
			p.out.WriteByte('(')
		}
		p.raw(node.cond)
		if !p.goMode {
			p.out.WriteByte(')')
		}
		p.out.WriteByte(' ')
		p.block(node.body, indent)
		if node.elseIf != nil {
			p.out.WriteString(" else ")
			p.stmt(node.elseIf, indent)
		} else if node.elseBlock != nil {
			p.out.WriteString(" else ")
			p.block(node.elseBlock, indent)
		}
	}
	case *gkFor: {
		p.out.WriteString("for ")
		if !p.goMode {
			p.out.WriteByte('(')
		}
		if len(node.cond) > 0 {
			p.raw(node.cond)
		}
		if !p.goMode {
			p.out.WriteString(") ")
		} else if len(node.cond) > 0 {
			p.out.WriteByte(' ')
		}
		p.block(node.body, indent)
	}
	case *gkWhile: {
		if p.goMode {
			p.out.WriteString("for ")
			if len(node.cond) > 0 {
				p.raw(node.cond)
				p.out.WriteByte(' ')
			}
		} else {
			p.out.WriteString("while (")
			p.raw(node.cond)
			p.out.WriteString(") ")
		}
		p.block(node.body, indent)
	}
	case *gkTry: {
		if !p.goMode {
			p.out.WriteString("try ")
			p.block(node.body, indent)
			if node.catchBody != nil {
				p.out.WriteString(" catch (")
				p.raw(node.catchVar)
				p.out.WriteString(") ")
				p.block(node.catchBody, indent)
			}
			if node.finally != nil {
				p.out.WriteString(" finally ")
				p.block(node.finally, indent)
			}
			return
		}
		// recover() only works when called directly by a deferred function,
		// so the try block becomes an IIFE whose lifetime scopes the catch.
		p.out.WriteString("func() {\n")
		if node.finally != nil {
			p.out.WriteString(indent + "\tdefer func()")
			p.block(node.finally, indent+"\t")
			p.out.WriteString("()\n")
		}
		if node.catchBody != nil {
			name := gkNameOrLower(gkNextIdent(node.catchVar, 0), p.names)
			p.out.WriteString(indent + "\tdefer func() {\n")
			p.out.WriteString(indent + "\t\tif " + name + " := recover(); " + name + " != nil ")
			p.block(node.catchBody, indent+"\t\t")
			p.out.WriteString("\n" + indent + "\t}()\n")
		}
		p.stmts(node.body.stmts, indent+"\t")
		p.out.WriteString(indent + "}()")
	}
	case *gkThrow: {
		if p.goMode {
			p.out.WriteString("panic(")
			p.raw(node.tokens)
			p.out.WriteByte(')')
		} else {
			p.out.WriteString("throw ")
			p.raw(node.tokens)
			if len(node.term) > 0 {
				p.raw(node.term)
			}
		}
	}
	case *gkSwitch: {
		/**
		 * Shared declarations are switch-scoped. In Go output a wrapper block
		 * initializes them once on entry and hides them from later statements;
		 * in source syntax they stay inside the switch before the first case.
		 */
		wrapped := p.goMode && len(node.shared) > 0
		switchIndent := indent
		if wrapped {
			p.out.WriteString("{\n")
			switchIndent = indent + "\t"
			p.stmts(node.shared, switchIndent)
			p.out.WriteString(switchIndent)
		}
		if node.sel {
			p.out.WriteString("select")
		} else if p.goMode {
			p.out.WriteString("switch ")
			if len(node.tag) > 0 {
				p.raw(node.tag)
				p.out.WriteByte(' ')
			}
		} else {
			p.out.WriteString("switch (")
			p.raw(node.tag)
			p.out.WriteByte(')')
		}
		p.out.WriteString(" {\n")
		if !wrapped && len(node.shared) > 0 {
			p.stmts(node.shared, switchIndent)
		}
		for _, clause := range node.cases {
			for _, comment := range clause.leading {
				p.out.WriteString(switchIndent)
				p.raw([]gkToken{comment})
				p.out.WriteByte('\n')
			}
			p.out.WriteString(switchIndent)
			if clause.def {
				p.out.WriteString("default")
			} else {
				p.out.WriteString("case ")
				p.raw(clause.label)
			}
			p.out.WriteString(": ")
			p.block(clause.body, switchIndent)
			p.out.WriteByte('\n')
		}
		p.out.WriteString(switchIndent)
		p.out.WriteByte('}')
		if wrapped {
			p.out.WriteString("\n")
			p.out.WriteString(indent)
			p.out.WriteByte('}')
		}
		if !p.goMode && len(node.term) > 0 {
			p.raw(node.term)
		}
	}
	}
}
