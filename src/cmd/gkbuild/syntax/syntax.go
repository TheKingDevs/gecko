// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

/**
 * Package syntax owns the lowest-level Gecko source translation: the
 * mandatory-parenthesis control grammar, the braced-case rule, and the
 * position-bearing error value shared by the frontend and the CLI.
 */
package syntax

import (
	"bytes"
	"fmt"
	"strings"
)

/**
 * SyntaxError is the position-bearing error contract shared by the frontend
 * and the CLI. Its fields are exported so the frontend can rebase positions
 * onto the original .gk source after lowering.
 */
type SyntaxError struct {
	File string
	Line int
	Col  int
	Msg  string
}

func (e *SyntaxError) Error() string {
	if e.File == "" {
		return fmt.Sprintf("line %d:%d: %s", e.Line, e.Col, e.Msg)
	}
	return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Msg)
}

func NewError(src []byte, file string, idx int, format string, args ...interface{}) error {
	line, col := 1, 1
	for i := 0; i < idx && i < len(src); i++ {
		if src[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return &SyntaxError{File: file, Line: line, Col: col, Msg: fmt.Sprintf(format, args...)}
}

func IsSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func IsIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func IsIdentByte(c byte) bool {
	return IsIdentStart(c) || (c >= '0' && c <= '9')
}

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

func SkipTrivia(src []byte, i int) int {
	for i < len(src) {
		switch  {
		case IsSpace(src[i]): {
			i++
		}
		case src[i] == '/' && i+1 < len(src) && src[i+1] == '/': {
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
		}
		case src[i] == '/' && i+1 < len(src) && src[i+1] == '*': {
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < len(src) {
				i += 2
			} else {
				i = len(src)
			}
		}
		default: {
			return i
		}
		}
	}
	return i
}

func CopyTrivia(out *bytes.Buffer, src []byte, i int) int {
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

func matchParen(src []byte, open int) (int, bool) {
	depth := 0
	for i := open; i < len(src); {
		switch src[i] {
		case '"', '`', '\'': {
			i = scanQuoted(src, i)
		}
		case '/': {
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				var out bytes.Buffer
				i = CopyTrivia(&out, src, i)
			} else {
				i++
			}
		}
		case '(': {
			depth++
			i++
		}
		case ')': {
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
	return 0, false
}

func findCaseColon(src []byte, start int) int {
	paren, bracket := 0, 0
	for i := start; i < len(src); {
		switch src[i] {
		case '"', '`', '\'': {
			i = scanQuoted(src, i)
		}
		case '/': {
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				var out bytes.Buffer
				i = CopyTrivia(&out, src, i)
			} else {
				i++
			}
		}
		case '(': {
			paren++
			i++
		}
		case ')': {
			paren--
			i++
		}
		case '[': {
			bracket++
			i++
		}
		case ']': {
			bracket--
			i++
		}
		case ':': {
			if paren == 0 && bracket == 0 {
				return i
			}
			i++
		}
		case '{', '}': {
			return -1
		}
		default: {
			i++
		}
		}
	}
	return -1
}

// Translate enforces Gecko's mandatory parentheses in control syntax
// and rewrites it to plain Go. Strings and comments are copied verbatim.
func Translate(src []byte, file string) ([]byte, error) {
	var out bytes.Buffer
	i := 0
	for i < len(src) {
		if next := CopyTrivia(&out, src, i); next != i {
			i = next
			continue
		}
		if src[i] == ':' && i+1 < len(src) && src[i+1] == '=' {
			return nil, NewError(src, file, i, "':=' is not Gecko syntax: use 'var name = value'")
		}
		if !IsIdentStart(src[i]) {
			out.WriteByte(src[i])
			i++
			continue
		}

		start := i
		for i < len(src) && IsIdentByte(src[i]) {
			i++
		}
		word := string(src[start:i])

		switch word {
		case "if", "for", "while", "switch": {
			open := SkipTrivia(src, i)
			if open >= len(src) || src[open] != '(' {
				return nil, NewError(src, file, start,
					"%s requires parentheses: use %s (...) { ... }", word, word)
			}
			close, ok := matchParen(src, open)
			if !ok {
				return nil, NewError(src, file, open, "unterminated parentheses after %s", word)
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
				if len(trivia) == 0 || !IsSpace(trivia[len(trivia)-1]) {
					out.WriteByte(' ')
				}
				out.WriteString(inner)
			}
			i = close + 1
		}
		case "case", "default": {
			colon := findCaseColon(src, i)
			if colon < 0 {
				return nil, NewError(src, file, start, "missing ':' after %s", word)
			}
			block := SkipTrivia(src, colon+1)
			if block >= len(src) || src[block] != '{' {
				return nil, NewError(src, file, colon,
					"%s clause requires a braced block: use %s <expr>: { ... }", word, word)
			}
			out.WriteString(word)
		}
		default: {
			out.WriteString(word)
		}
		}
	}
	return out.Bytes(), nil
}
