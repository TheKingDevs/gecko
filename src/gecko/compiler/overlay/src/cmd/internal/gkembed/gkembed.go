// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package gkembed is the one place that knows how embedded-resource
// patterns are spelled in Gecko source, shared by the CLI staging
// step and the bundled driver so the two can never disagree about
// which assets a program embeds. This Go spelling is the stage0
// mirror of src/cmd/internal/gkembed/gkembed.gk, which the CLI
// builds; keep the two in step.
//
// Two spellings declare patterns: the native typed include
//
//	import embed, { include } from "embed";
//	const logo: []byte = include("assets/logo.png");
//	const assets: embed.FS = include("assets", "templates/*.html");
//
// and the inherited //go:embed directive, kept for compatibility
// with Go dependencies. ScanPatterns collects the patterns of both
// from one source file. It is a token scan, not a parse: whether a
// declaration is well formed (a typed package-level const, literal
// patterns, the right cardinality for the annotated type) is the
// frontend's and compiler's verdict, delivered with a diagnostic
// that teaches the form. Extraction only needs the pattern set, and
// it only collects an include call whose binding provably comes
// from the "embed" import, at package level, in a const
// declaration: a user function named include, a shadowed local or a
// call inside a function body contributes nothing.
package gkembed

import (
	"go/scanner"
	"go/token"
	"io/fs"
	"path"
	"strconv"
	"strings"
)

// Pattern is one embedded-resource pattern found in a source file,
// with the position of the pattern literal or directive so errors
// can name the declaration that asked for it.
type Pattern struct {
	Pattern string
	Line    int
	Col     int
}

type gkTok struct {
	tok  token.Token
	lit  string
	line int
	col  int
}

// ScanPatterns returns every embed pattern declared in src, in
// source order: //go:embed directive patterns and the literal
// arguments of typed include declarations. Malformed directives
// and malformed include calls contribute nothing; the compiler
// reports them when it reaches the declaration.
func ScanPatterns(src []byte) []Pattern {
	toks := scanTokens(src)
	bindings := includeBindings(toks)
	var patterns []Pattern
	depth := 0
	inConst := false
	sawAssign := false
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.tok == token.LBRACE {
			depth++
			continue
		}
		if t.tok == token.RBRACE {
			if depth > 0 {
				depth--
			}
			continue
		}
		if t.tok == token.COMMENT {
			patterns = append(patterns, directivePatterns(t)...)
			continue
		}
		if depth != 0 {
			continue
		}
		if t.tok == token.SEMICOLON {
			inConst = false
			sawAssign = false
			continue
		}
		if t.tok == token.CONST {
			inConst = true
			sawAssign = false
			continue
		}
		if t.tok == token.VAR || t.tok == token.TYPE || t.tok == token.FUNC || t.tok == token.IMPORT {
			inConst = false
			sawAssign = false
			continue
		}
		if t.tok == token.ASSIGN {
			sawAssign = true
			continue
		}
		if !inConst || !sawAssign || t.tok != token.IDENT || !bindings[t.lit] {
			continue
		}
		if i+1 >= len(toks) || toks[i+1].tok != token.LPAREN {
			continue
		}
		// Collect the call arguments. Only a call whose every
		// argument is a double-quoted string literal contributes
		// patterns: anything else is a malformed include the
		// frontend rejects, and staging must not guess at it.
		var args []Pattern
		ok := true
		j := i + 2
		for ; j < len(toks); j++ {
			a := toks[j]
			if a.tok == token.RPAREN {
				break
			}
			if a.tok == token.COMMA || a.tok == token.SEMICOLON {
				continue
			}
			if a.tok != token.STRING || !strings.HasPrefix(a.lit, "\"") {
				ok = false
				break
			}
			value, err := strconv.Unquote(a.lit)
			if err != nil {
				ok = false
				break
			}
			args = append(args, Pattern{Pattern: value, Line: a.line, Col: a.col})
		}
		if ok && j < len(toks) && len(args) > 0 {
			patterns = append(patterns, args...)
			i = j
		}
	}
	return patterns
}

func scanTokens(src []byte) []gkTok {
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	var sc scanner.Scanner
	sc.Init(file, src, nil, scanner.ScanComments)
	var toks []gkTok
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		position := fset.Position(pos)
		toks = append(toks, gkTok{tok: tok, lit: lit, line: position.Line, col: position.Column})
	}
	return toks
}

// includeBindings returns the local names bound to the include
// intrinsic by an import of "embed": include itself, or any alias
// written with as. Origin decides, never the spelling alone.
func includeBindings(toks []gkTok) map[string]bool {
	bindings := map[string]bool{}
	for i := 0; i < len(toks); i++ {
		if toks[i].tok != token.IMPORT {
			continue
		}
		// One import statement: collect the named bindings inside
		// braces, then the module path string that ends it. The
		// Gecko forms are import name from "path",
		// import { a, b as c } from "path" and the combination;
		// the inherited Go forms name no braces and bind nothing
		// here. A grouped import is not Gecko syntax and the
		// frontend rejects it, so it binds nothing either.
		named := map[string]string{}
		j := i + 1
		for ; j < len(toks); j++ {
			t := toks[j]
			if t.tok == token.STRING {
				path, err := strconv.Unquote(t.lit)
				if err == nil && path == "embed" {
					for local, orig := range named {
						if orig == "include" {
							bindings[local] = true
						}
					}
				}
				break
			}
			if t.tok == token.SEMICOLON || t.tok == token.CONST || t.tok == token.VAR || t.tok == token.FUNC || t.tok == token.TYPE {
				break
			}
			if t.tok != token.LBRACE {
				continue
			}
			j++
			for ; j < len(toks) && toks[j].tok != token.RBRACE; j++ {
				if toks[j].tok != token.IDENT {
					continue
				}
				orig := toks[j].lit
				local := orig
				if j+2 < len(toks) && toks[j+1].tok == token.IDENT && toks[j+1].lit == "as" && toks[j+2].tok == token.IDENT {
					local = toks[j+2].lit
					j += 2
				}
				named[local] = orig
			}
		}
		i = j
	}
	return bindings
}

// directivePatterns extracts the patterns of one //go:embed
// comment. A quoted pattern is one pattern, spaces included,
// exactly as the compiler reads the directive.
func directivePatterns(t gkTok) []Pattern {
	text := t.lit
	if !strings.HasPrefix(text, "//go:embed") {
		return nil
	}
	rest := text[len("//go:embed"):]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return nil
	}
	var patterns []Pattern
	rest = strings.TrimSpace(rest)
	i := 0
	for i < len(rest) {
		for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t') {
			i++
		}
		if i >= len(rest) {
			break
		}
		var field string
		if rest[i] == '"' || rest[i] == '`' {
			quoteByte := rest[i]
			j := i + 1
			for j < len(rest) && rest[j] != quoteByte {
				if quoteByte == '"' && rest[j] == '\\' && j+1 < len(rest) {
					j++
				}
				j++
			}
			if j >= len(rest) {
				return nil
			}
			if quoteByte == '"' {
				unquoted, err := strconv.Unquote(rest[i : j+1])
				if err != nil {
					return nil
				}
				field = unquoted
			} else {
				field = rest[i+1 : j]
			}
			i = j + 1
		} else {
			j := i
			for j < len(rest) && rest[j] != ' ' && rest[j] != '\t' {
				j++
			}
			field = rest[i:j]
			i = j
		}
		if field != "" {
			patterns = append(patterns, Pattern{Pattern: field, Line: t.line, Col: t.col})
		}
	}
	return patterns
}

// ValidPattern reports whether pattern is in the canonical form an
// embed pattern must be written in: an optional all: prefix, then
// a slash-separated relative path with no empty, "." or ".."
// element and no backslash, whose glob syntax path.Match accepts.
// Nothing is normalized silently: a pattern outside this form is
// an error teaching the form, never a corrected guess.
func ValidPattern(pattern string) bool {
	glob := strings.TrimPrefix(pattern, "all:")
	if glob == "" || glob == "." || strings.Contains(glob, "\\") {
		return false
	}
	if !fs.ValidPath(glob) {
		return false
	}
	_, err := path.Match(glob, "")
	return err == nil
}

// SensitiveName reports whether a file name commonly holds
// credentials. Such files are never copied into the package cache
// or a build workspace, and never embedded: a local source tree (or
// a cloned repository pointing at one) must not leak its secrets
// into an installed package, and a downloaded package has no
// business shipping private keys either. It is a name heuristic,
// not a guarantee: a secret inside an innocently named file is
// the author's responsibility, which the documentation states.
func SensitiveName(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case ".env", ".envrc", ".npmrc", ".netrc", ".git-credentials", "credentials", "credentials.json", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa":
		return true
	}
	if strings.HasPrefix(lower, ".env.") || strings.HasPrefix(lower, "id_rsa.") || strings.HasPrefix(lower, "id_ed25519.") || strings.HasPrefix(lower, "id_ecdsa.") || strings.HasPrefix(lower, "id_dsa.") {
		return true
	}
	for _, suffix := range []string{".pem", ".key", ".p12", ".pfx", ".keystore", ".jks"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

// CredentialComponent returns the first path component of rel (a
// slash-separated path relative to the package) that names a known
// credential file, or "" when none does. A pattern that matches a
// credential explicitly, by glob or through all: is refused by
// this check; a credential merely inside a matched directory is
// excluded from the tree instead, never embedded either way.
func CredentialComponent(rel string) string {
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			continue
		}
		if SensitiveName(part) {
			return part
		}
	}
	return ""
}
