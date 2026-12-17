/**
 * Command gecko-lsp is a minimal Language Server for Gecko sources.
 *
 * It gives any editor or client that speaks LSP real Gecko highlighting:
 * the client asks for semantic tokens and this server classifies Gecko
 * keywords, types, declarations, strings, numbers and comments. It does
 * not type-check code; use `gecko fmt` and `gecko build` for that.
 */
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Semantic token type indices, matching the legend advertised by initialize.
const (
	tokTypeType      = 1
	tokTypeClass     = 2
	tokTypeInterface = 4
	tokTypeStruct    = 5
	tokTypeVariable  = 8
	tokTypeProperty  = 9
	tokTypeFunction  = 12
	tokTypeKeyword   = 15
	tokTypeComment   = 17
	tokTypeString    = 18
	tokTypeNumber    = 19
	tokTypeOperator  = 21
)

var tokenTypes = []string{
	"namespace", "type", "class", "enum", "interface", "struct",
	"typeParameter", "parameter", "variable", "property", "enumMember",
	"event", "function", "method", "macro", "keyword", "modifier",
	"comment", "string", "number", "regexp", "operator", "decorator",
}

var tokenModifiers = []string{"declaration", "definition", "readonly", "static"}

var keywords = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true,
	"constructor": true, "continue": true, "default": true, "defer": true,
	"else": true, "export": true, "extends": true, "false": true,
	"finally": true, "for": true, "from": true, "func": true, "go": true, "if": true,
	"import": true, "interface": true, "new": true, "null": true,
	"package": true, "private": true, "protected": true, "public": true,
	"range": true, "readonly": true, "return": true, "select": true,
	"super": true, "switch": true, "this": true, "throw": true,
	"true": true, "try": true, "type": true, "var": true, "while": true,
}

var builtinTypes = map[string]bool{
	"any": true, "bool": true, "boolean": true, "byte": true, "error": true,
	"float": true, "float64": true, "int": true, "Int": true, "number": true,
	"Number": true, "rune": true, "string": true, "String": true,
	"Boolean": true, "Any": true, "Byte": true,
}

var builtinFuncs = map[string]bool{
	"append": true, "input": true, "len": true, "make": true,
	"panic": true, "print": true, "println": true, "quote": true,
}

type token struct {
	line, col, length uint32
	typ               uint32
}

type document struct {
	text string
}

type server struct {
	mu   sync.Mutex
	docs map[string]*document
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type textDocumentItem struct {
	URI  string `json:"uri"`
	Text string `json:"text"`
}

type didChangeParams struct {
	TextDocument   textDocumentItem `json:"textDocument"`
	ContentChanges []struct {
		Text string `json:"text"`
	} `json:"contentChanges"`
}

type semanticTokensParams struct {
	TextDocument textDocumentItem `json:"textDocument"`
}

func main() {
	s := &server{docs: make(map[string]*document)}
	reader := bufio.NewReader(os.Stdin)
	for {
		length, err := readHeader(reader)
		if err == io.EOF {
			return
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "gecko-lsp:", err)
			return
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			fmt.Fprintln(os.Stderr, "gecko-lsp:", err)
			return
		}
		var req rpcRequest
		if err := json.Unmarshal(body, &req); err != nil {
			fmt.Fprintln(os.Stderr, "gecko-lsp: invalid JSON:", err)
			continue
		}
		if len(req.ID) == 0 {
			s.handleNotification(req.Method, req.Params)
			continue
		}
		result, rpcErr := s.handleRequest(req.Method, req.Params)
		raw := json.RawMessage("null")
		if rpcErr == nil {
			if encoded, err := json.Marshal(result); err == nil {
				raw = encoded
			}
		}
		writeResponse(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: raw, Error: rpcErr})
		if req.Method == "exit" {
			return
		}
	}
}

func readHeader(r *bufio.Reader) (int, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return 0, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			value := strings.TrimSpace(line[len("content-length:"):])
			length, err = strconv.Atoi(value)
			if err != nil {
				return 0, fmt.Errorf("invalid Content-Length %q", value)
			}
		}
	}
	if length < 0 {
		return 0, fmt.Errorf("missing Content-Length header")
	}
	return length, nil
}

func writeResponse(resp rpcResponse) {
	body, err := json.Marshal(resp)
	if err != nil {
		return
	}
	fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

func (s *server) handleNotification(method string, params json.RawMessage) {
	switch method {
	case "textDocument/didOpen":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
		}
		if json.Unmarshal(params, &p) == nil {
			s.setDocument(p.TextDocument.URI, p.TextDocument.Text)
		}
	case "textDocument/didChange":
		var p didChangeParams
		if json.Unmarshal(params, &p) == nil && len(p.ContentChanges) > 0 {
			s.setDocument(p.TextDocument.URI, p.ContentChanges[len(p.ContentChanges)-1].Text)
		}
	case "textDocument/didClose":
		var p semanticTokensParams
		if json.Unmarshal(params, &p) == nil {
			s.mu.Lock()
			delete(s.docs, p.TextDocument.URI)
			s.mu.Unlock()
		}
	}
}

func (s *server) setDocument(uri, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.docs[uri] = &document{text: text}
}

func (s *server) handleRequest(method string, params json.RawMessage) (interface{}, *rpcError) {
	switch method {
	case "initialize":
		return map[string]interface{}{
			"capabilities": map[string]interface{}{
				"textDocumentSync": 1,
				"semanticTokensProvider": map[string]interface{}{
					"legend": map[string]interface{}{
						"tokenTypes":     tokenTypes,
						"tokenModifiers": tokenModifiers,
					},
					"full":  true,
					"range": false,
				},
			},
			"serverInfo": map[string]interface{}{
				"name":    "gecko-lsp",
				"version": "1.0.0",
			},
		}, nil
	case "shutdown", "exit":
		return nil, nil
	case "textDocument/semanticTokens/full":
		var p semanticTokensParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid params"}
		}
		s.mu.Lock()
		doc := s.docs[p.TextDocument.URI]
		text := ""
		if doc != nil {
			text = doc.text
		}
		s.mu.Unlock()
		return map[string]interface{}{"data": encodeTokens(lex(text))}, nil
	default:
		return nil, nil
	}
}

// lex scans Gecko source and returns semantic tokens in source order.
func lex(src string) []token {
	var tokens []token
	i, line, col := 0, uint32(0), uint32(0)
	prevKeyword := ""

	add := func(l, c uint32, length int, typ uint32) {
		tokens = append(tokens, token{line: l, col: c, length: uint32(length), typ: typ})
	}

	for i < len(src) {
		c := src[i]
		if c == '\n' {
			i++
			line++
			col = 0
			continue
		}
		if c == '\r' || c == ' ' || c == '\t' {
			i++
			col++
			continue
		}

		startLine, startCol := line, col

		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			i += 2
			col += 2
			for i < len(src) && src[i] != '\n' {
				_, size := utf8.DecodeRuneInString(src[i:])
				i += size
				col++
			}
			add(startLine, startCol, int(col-startCol), tokTypeComment)
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			col += 2
			segLine, segCol := line, col
			for i < len(src) {
				if i+1 < len(src) && src[i] == '*' && src[i+1] == '/' {
					i += 2
					col += 2
					break
				}
				if src[i] == '\n' {
					if col > segCol {
						add(segLine, segCol, int(col-segCol), tokTypeComment)
					}
					i++
					line++
					col = 0
					segLine, segCol = line, col
					continue
				}
				_, size := utf8.DecodeRuneInString(src[i:])
				i += size
				col++
			}
			if col > segCol {
				add(segLine, segCol, int(col-segCol), tokTypeComment)
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote := c
			i++
			col++
			segLine, segCol := line, col
			multiline := false
			for i < len(src) {
				if quote != '`' && src[i] == '\\' && i+1 < len(src) {
					i += 2
					col += 2
					continue
				}
				if src[i] == quote {
					break
				}
				if src[i] == '\n' && quote != '`' {
					break
				}
				if src[i] == '\n' {
					if col > segCol {
						add(segLine, segCol, int(col-segCol), tokTypeString)
					}
					i++
					line++
					col = 0
					segLine, segCol = line, col
					multiline = true
					continue
				}
				_, size := utf8.DecodeRuneInString(src[i:])
				i += size
				col++
			}
			if i < len(src) && src[i] == quote {
				i++
				col++
			}
			if multiline {
				if col > segCol {
					add(segLine, segCol, int(col-segCol), tokTypeString)
				}
			} else if col > startCol {
				add(startLine, startCol, int(col-startCol), tokTypeString)
			}
			continue
		}
		if c >= '0' && c <= '9' {
			for i < len(src) && isIdentByte(src[i]) {
				i++
				col++
			}
			add(startLine, startCol, int(col-startCol), tokTypeNumber)
			continue
		}
		if isIdentStart(c) {
			wordStart := i
			for i < len(src) && isIdentByte(src[i]) {
				i++
				col++
			}
			word := src[wordStart:i]
			typ := uint32(tokTypeVariable)
			switch {
			case keywords[word]:
				typ = tokTypeKeyword
				prevKeyword = word
			case builtinTypes[word]:
				typ = tokTypeType
			case builtinFuncs[word]:
				typ = tokTypeFunction
			case prevKeyword == "class" || prevKeyword == "new":
				typ = tokTypeClass
			case prevKeyword == "interface":
				typ = tokTypeInterface
			case nextNonSpace(src, i) == '(':
				typ = tokTypeFunction
			case nextNonSpace(src, i) == ':':
				typ = tokTypeProperty
			}
			if typ != tokTypeKeyword {
				prevKeyword = ""
			}
			add(startLine, startCol, utf16Len(word), typ)
			continue
		}

		if strings.ContainsRune("+-*/%=<>!&|^~?:", rune(c)) {
			i++
			col++
			add(startLine, startCol, 1, tokTypeOperator)
			continue
		}
		i++
		col++
	}
	return tokens
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isIdentByte(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

func nextNonSpace(src string, i int) byte {
	for i < len(src) {
		switch src[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return src[i]
		}
	}
	return 0
}

func encodeTokens(tokens []token) []uint32 {
	data := make([]uint32, 0, len(tokens)*5)
	var prevLine, prevCol uint32
	for _, t := range tokens {
		deltaCol := t.col
		if t.line == prevLine {
			deltaCol = t.col - prevCol
		}
		data = append(data, t.line-prevLine, deltaCol, t.length, t.typ, 0)
		prevLine, prevCol = t.line, t.col
	}
	return data
}
