// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Command gksyntax rewrites Gecko control syntax.
//
// In translate mode (the default) it converts the Gecko spelling into plain Go
// so the backing compiler can consume it:
//
//	if (x) { ... }          -> if x { ... }
//	for () { ... }          -> for { ... }
//	for (i, v = range xs)  -> for i, v = range xs
//	while (x) { ... }       -> for x { ... }
//	switch (x) { ... }      -> switch x { ... }
//	case "a": { ... }       -> case "a": { ... } (unchanged, but required)
//
// Missing parentheses around a control expression, or a case clause without a
// braced block, are reported as errors with file, line and column.
//
// This is bootstrap tooling for the compiler's own Go sources: it accepts the
// legacy ':=' spelling there, even though Gecko projects must use
// 'var name = value'.
//
// In --migrate mode it performs the reverse conversion on existing Go sources.
// This mode is only used to migrate the repository itself.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
)

type syntaxError struct {
	file string
	line int
	col  int
	msg  string
}

func (e *syntaxError) Error() string {
	if e.file == "" {
		return fmt.Sprintf("line %d:%d: %s", e.line, e.col, e.msg)
	}
	return fmt.Sprintf("%s:%d:%d: %s", e.file, e.line, e.col, e.msg)
}

func syntaxErr(src []byte, file string, idx int, format string, args ...interface{}) error {
	line, col := 1, 1
	for i := 0; i < idx && i < len(src); i++ {
		if src[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return &syntaxError{file: file, line: line, col: col, msg: fmt.Sprintf(format, args...)}
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentByte(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// scanQuoted returns the index just after a string, rune or raw string literal.
func scanQuoted(src []byte, i int) int {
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
		case '\\':
			i += 2
		case quote:
			return i + 1
		case '\n':
			return i
		default:
			i++
		}
	}
	return i
}

// skipTrivia skips whitespace and comments. It is only used for lookahead; the
// original bytes are copied verbatim by the caller.
func skipTrivia(src []byte, i int) int {
	for i < len(src) {
		switch {
		case isSpace(src[i]):
			i++
		case src[i] == '/' && i+1 < len(src) && src[i+1] == '/':
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case src[i] == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < len(src) {
				i += 2
			} else {
				i = len(src)
			}
		default:
			return i
		}
	}
	return i
}

// copyTrivia writes a comment or quoted literal starting at i and returns the
// index just after it. It returns i unchanged when i does not start one.
func copyTrivia(out *bytes.Buffer, src []byte, i int) int {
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
	if src[i] == '"' || src[i] == '`' || src[i] == '\'' {
		j := scanQuoted(src, i)
		out.Write(src[i:j])
		return j
	}
	return i
}

// matchParen returns the index of the ')' matching the '(' at open.
func matchParen(src []byte, open int) (int, bool) {
	depth := 0
	for i := open; i < len(src); {
		switch src[i] {
		case '"', '`', '\'':
			i = scanQuoted(src, i)
		case '/':
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				var out bytes.Buffer
				i = copyTrivia(&out, src, i)
			} else {
				i++
			}
		case '(':
			depth++
			i++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
			i++
		default:
			i++
		}
	}
	return 0, false
}

// findCaseColon locates the ':' terminating a case/default label.
func findCaseColon(src []byte, start int) int {
	paren, bracket := 0, 0
	for i := start; i < len(src); {
		switch src[i] {
		case '"', '`', '\'':
			i = scanQuoted(src, i)
		case '/':
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				var out bytes.Buffer
				i = copyTrivia(&out, src, i)
			} else {
				i++
			}
		case '(':
			paren++
			i++
		case ')':
			paren--
			i++
		case '[':
			bracket++
			i++
		case ']':
			bracket--
			i++
		case ':':
			if paren == 0 && bracket == 0 {
				return i
			}
			i++
		case '{', '}':
			return -1
		default:
			i++
		}
	}
	return -1
}

// Translate enforces Gecko's mandatory-parenthesis control syntax and emits
// plain Go. It is deliberately token-aware so strings and comments are left
// untouched.
func Translate(src []byte, file string) ([]byte, error) {
	var out bytes.Buffer
	i := 0
	for i < len(src) {
		if next := copyTrivia(&out, src, i); next != i {
			i = next
			continue
		}
		if !isIdentStart(src[i]) {
			out.WriteByte(src[i])
			i++
			continue
		}

		start := i
		for i < len(src) && isIdentByte(src[i]) {
			i++
		}
		word := string(src[start:i])

		switch word {
		case "if", "for", "while", "switch":
			open := skipTrivia(src, i)
			if open >= len(src) || src[open] != '(' {
				return nil, syntaxErr(src, file, start,
					"%s requires parentheses: use %s (...) { ... }", word, word)
			}
			close, ok := matchParen(src, open)
			if !ok {
				return nil, syntaxErr(src, file, open, "unterminated parentheses after %s", word)
			}
			inner := strings.TrimSpace(string(src[open+1 : close]))
			keyword := word
			if keyword == "while" {
				keyword = "for"
			}
			trivia := src[i:open]
			out.WriteString(keyword)
			out.Write(trivia)
			if inner != "" {
				if len(trivia) == 0 || !isSpace(trivia[len(trivia)-1]) {
					out.WriteByte(' ')
				}
				out.WriteString(inner)
			}
			i = close + 1
		case "case", "default":
			colon := findCaseColon(src, i)
			if colon < 0 {
				return nil, syntaxErr(src, file, start, "missing ':' after %s", word)
			}
			block := skipTrivia(src, colon+1)
			if block >= len(src) || src[block] != '{' {
				return nil, syntaxErr(src, file, colon,
					"%s clause requires a braced block: use %s <expr>: { ... }", word, word)
			}
			out.WriteString(word)
		default:
			out.WriteString(word)
		}
	}
	return out.Bytes(), nil
}

func braceDepthAt(src []byte, idx int) int {
	depth := 0
	for i := 0; i < idx && i < len(src); {
		switch src[i] {
		case '"', '`', '\'':
			i = scanQuoted(src, i)
		case '/':
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				var out bytes.Buffer
				i = copyTrivia(&out, src, i)
			} else {
				i++
			}
		case '{':
			depth++
			i++
		case '}':
			depth--
			i++
		default:
			i++
		}
	}
	return depth
}

func findTopLevelBrace(src []byte, start int) int {
	paren, bracket := 0, 0
	for i := start; i < len(src); {
		switch src[i] {
		case '"', '`', '\'':
			i = scanQuoted(src, i)
		case '/':
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				var out bytes.Buffer
				i = copyTrivia(&out, src, i)
			} else {
				i++
			}
		case '(':
			paren++
			i++
		case ')':
			paren--
			i++
		case '[':
			bracket++
			i++
		case ']':
			bracket--
			i++
		case '{':
			if paren == 0 && bracket == 0 {
				return i
			}
			i++
		case '}':
			return -1
		default:
			i++
		}
	}
	return -1
}

func lineIndent(src []byte, idx int) string {
	start := idx
	for start > 0 && src[start-1] != '\n' {
		start--
	}
	end := start
	for end < len(src) && (src[end] == ' ' || src[end] == '\t') {
		end++
	}
	return string(src[start:end])
}

func findCaseBodyEnd(src []byte, colon int) int {
	base := braceDepthAt(src, colon)
	depth := base
	for i := colon + 1; i < len(src); {
		if src[i] == '"' || src[i] == '`' || src[i] == '\'' {
			i = scanQuoted(src, i)
			continue
		}
		if src[i] == '/' && i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
			var out bytes.Buffer
			i = copyTrivia(&out, src, i)
			continue
		}
		if isIdentStart(src[i]) {
			start := i
			for i < len(src) && isIdentByte(src[i]) {
				i++
			}
			word := string(src[start:i])
			if depth == base && (word == "case" || word == "default") {
				return start
			}
			continue
		}
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth < base {
				return i
			}
		}
		i++
	}
	return -1
}

type sourceEdit struct {
	pos  int
	del  int
	text string
	seq  int
}

// Migrate converts existing Go control syntax into Gecko syntax. It is used
// once by maintainers and is not part of the compiler. Using the Go AST avoids
// mistaking composite literal braces for statement block braces.
func Migrate(src []byte, file string) ([]byte, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	var edits []sourceEdit
	add := func(pos, del int, text string) {
		edits = append(edits, sourceEdit{pos: pos, del: del, text: text, seq: len(edits)})
	}

	wrapHeader := func(keyword token.Pos, keywordLen int, body *ast.BlockStmt) {
		kwEnd := off(keyword) + keywordLen
		brace := off(body.Lbrace)
		if kwEnd > brace {
			return
		}
		if len(bytes.TrimSpace(src[kwEnd:brace])) == 0 {
			add(kwEnd, brace-kwEnd, " () ")
			return
		}
		if src[kwEnd] == ' ' || src[kwEnd] == '\t' {
			add(kwEnd, 1, " (")
		} else {
			add(kwEnd, 0, "(")
		}
		if src[brace-1] == ' ' || src[brace-1] == '\t' {
			add(brace-1, 1, ") ")
		} else {
			add(brace, 0, ")")
		}
	}

	wrapCase := func(colon token.Pos, end token.Pos, bodyLen int, indent string) {
		at := off(colon) + 1
		if bodyLen == 0 {
			add(at, 0, " {}")
			return
		}
		add(at, 0, " {")
		add(off(end), 0, "\n"+indent+"}")
	}

	ast.Inspect(parsed, func(node ast.Node) bool {
		switch stmt := node.(type) {
		case *ast.IfStmt:
			wrapHeader(stmt.If, len("if"), stmt.Body)
		case *ast.ForStmt:
			wrapHeader(stmt.For, len("for"), stmt.Body)
		case *ast.RangeStmt:
			wrapHeader(stmt.For, len("for"), stmt.Body)
		case *ast.SwitchStmt:
			wrapHeader(stmt.Switch, len("switch"), stmt.Body)
		case *ast.TypeSwitchStmt:
			wrapHeader(stmt.Switch, len("switch"), stmt.Body)
		case *ast.CaseClause:
			wrapCase(stmt.Colon, stmt.End(), len(stmt.Body), lineIndent(src, off(stmt.Case)))
		case *ast.CommClause:
			wrapCase(stmt.Colon, stmt.End(), len(stmt.Body), lineIndent(src, off(stmt.Case)))
		}
		return true
	})

	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].pos != edits[j].pos {
			return edits[i].pos < edits[j].pos
		}
		return edits[i].seq < edits[j].seq
	})
	var out bytes.Buffer
	cursor := 0
	for _, edit := range edits {
		if edit.pos < cursor {
			continue
		}
		out.Write(src[cursor:edit.pos])
		out.WriteString(edit.text)
		cursor = edit.pos + edit.del
	}
	out.Write(src[cursor:])
	return out.Bytes(), nil
}

func main() {
	args := os.Args[1:]
	migrate := len(args) > 0 && args[0] == "--migrate"
	if migrate {
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: gksyntax [--migrate] file...")
		os.Exit(2)
	}
	for _, name := range args {
		data, err := os.ReadFile(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var out []byte
		if migrate {
			out, err = Migrate(data, name)
		} else {
			out, err = Translate(data, name)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if bytes.Equal(out, data) {
			continue
		}
		if err := os.WriteFile(name, out, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
