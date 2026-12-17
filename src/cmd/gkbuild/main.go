/**
 * Command gkbuild lowers the compiler's own Gecko sources with the frozen
 * frontend seed. It is bootstrap plumbing only: the sources it translates keep
 * the original Go logic and differ only in Gecko syntax.
 */
package main

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"

	"gecko/cmd/gkbuild/frontend"
)

type sourceUnit struct {
	path string
	data []byte
	file *frontend.File
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gkbuild file.gk...")
		os.Exit(2)
	}
	units := []sourceUnit{}
	seen := map[string]bool{}
	for _, path := range os.Args[1:] {
		if filepath.Ext(path) != ".gk" {
			fail(fmt.Errorf("not a .gk source: %s", path))
		}
		if seen[path] {
			fail(fmt.Errorf("duplicate source: %s", path))
		}
		seen[path] = true
		data, err := os.ReadFile(path)
		if err != nil {
			fail(err)
		}
		file, err := frontend.ParseWithMode(data, path, false)
		if err != nil {
			fail(err)
		}
		units = append(units, sourceUnit{path: path, data: data, file: file})
	}
	byDir := map[string][]*frontend.File{}
	for _, unit := range units {
		dir := filepath.Dir(unit.path)
		byDir[dir] = append(byDir[dir], unit.file)
	}
	namesByDir := map[string]*frontend.NameMap{}
	for dir, files := range byDir {
		names, err := frontend.BuildNameMap(files)
		if err != nil {
			fail(err)
		}
		namesByDir[dir] = names
	}
	for _, unit := range units {
		names := namesByDir[filepath.Dir(unit.path)]
		out, err := frontend.EmitGo(unit.data, unit.file, names)
		if err != nil {
			fail(err)
		}
		out = lowerNativeBuiltins(unit.path, out)
		destination := strings.TrimSuffix(unit.path, ".gk") + ".go"
		/**
		 * Never write through a pre-planted symlink: the destination is a
		 * generated file in a scratch tree, so an existing symlink there is
		 * either stale or hostile.
		 */
		if info, err := os.Lstat(destination); err == nil && info.Mode()&os.ModeSymlink != 0 {
			fail(fmt.Errorf("refusing to write through symlink: %s", destination))
		}
		if err := os.WriteFile(destination, out, 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gkbuild:", err)
	os.Exit(1)
}

func builtinSuffix(path string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(path))
	return fmt.Sprintf("%x", h.Sum32())
}

func isGoIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isGoIdentByte(c byte) bool {
	return isGoIdentStart(c) || c >= '0' && c <= '9'
}

func isGoSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func isGoCall(src []byte, at int) bool {
	for at < len(src) && isGoSpace(src[at]) {
		at++
	}
	return at < len(src) && src[at] == '('
}

func prevGoWord(src []byte, at int) string {
	j := at - 1
	for j >= 0 && isGoSpace(src[j]) {
		j--
	}
	if j >= 0 && src[j] == '.' {
		return "."
	}
	end := j + 1
	for j >= 0 && isGoIdentByte(src[j]) {
		j--
	}
	return string(src[j+1 : end])
}

func nativeBuiltinName(word string) string {
	return "_gecko" + strings.ToUpper(word[:1]) + word[1:]
}

/**
 * lowerNativeBuiltins applies the same print/println/quote bridge used by the
 * runtime translator to sources emitted by the frozen frontend seed. This lets
 * the compiler itself use native stderr output without a new keyword.
 */
func lowerNativeBuiltins(path string, src []byte) []byte {
	suffix := builtinSuffix(path)
	var out strings.Builder
	used := false
	usesFmt := false
	for i := 0; i < len(src); {
		if src[i] == '/' && i+1 < len(src) && src[i+1] == '/' {
			j := bytes.IndexByte(src[i:], '\n')
			if j < 0 {
				j = len(src)
			} else {
				j += i
			}
			out.Write(src[i:j])
			i = j
			continue
		}
		if src[i] == '/' && i+1 < len(src) && src[i+1] == '*' {
			j := bytes.Index(src[i+2:], []byte("*/"))
			if j < 0 {
				j = len(src) - 2
			} else {
				j += i + 4
			}
			out.Write(src[i:j])
			i = j
			continue
		}
		if q := src[i]; q == '"' || q == '\'' || q == '`' {
			j := i + 1
			for j < len(src) {
				if q != '`' && src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == q {
					j++
					break
				}
				j++
			}
			out.Write(src[i:j])
			i = j
			continue
		}
		if isGoIdentStart(src[i]) {
			j := i + 1
			for j < len(src) && isGoIdentByte(src[j]) {
				j++
			}
			word := string(src[i:j])
			if word == "_geckoFmt" {
				k := j
				for k < len(src) && isGoSpace(src[k]) {
					k++
				}
				if k < len(src) && src[k] == '.' {
					usesFmt = true
				}
			}
			prev := prevGoWord(src, i)
			isBuiltin := (word == "print" || word == "println" || word == "quote") &&
				isGoCall(src, j) && prev != "." && prev != "func" &&
				prev != "type" && prev != "var" && prev != "const"
			if isBuiltin {
				out.WriteString(nativeBuiltinName(word) + suffix)
				used = true
			} else {
				out.Write(src[i:j])
			}
			i = j
			continue
		}
		out.WriteByte(src[i])
		i++
	}
	text := out.String()
	if !used && !usesFmt {
		return []byte(text)
	}
	if (usesFmt || used) && !strings.Contains(text, `_geckoFmt "fmt"`) {
		text = injectBootstrapImport(text, `import _geckoFmt "fmt"`)
	}
	if used {
		if !strings.Contains(text, `import "reflect"`) {
			text = injectBootstrapImport(text, `import "reflect"`)
		}
		text += nativeBuiltinHelpers(suffix)
	}
	return []byte(text)
}

func injectBootstrapImport(src, line string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "package ") {
			result := append([]string{}, lines[:i+1]...)
			result = append(result, "")
			result = append(result, line)
			result = append(result, "")
			result = append(result, lines[i+1:]...)
			return strings.Join(result, "\n")
		}
	}
	return line + "\n" + src
}

func nativeBuiltinHelpers(suffix string) string {
	return fmt.Sprintf(`
type _geckoWriteTarget%s interface {
	Write(p []byte) (int, error)
}

func _geckoSplitWriter%s(args []any) (_geckoWriteTarget%s, []any) {
	if len(args) > 0 {
		if w, ok := args[0].(_geckoWriteTarget%s); ok {
			return w, args[1:]
		}
	}
	return nil, args
}

func _geckoNormalizePrintArgs%s(args []any) {
	for i, arg := range args {
		if arg == nil {
			args[i] = "null"
			continue
		}
		v := reflect.ValueOf(arg)
		switch v.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
			if v.IsNil() {
				args[i] = "null"
			}
		}
	}
}

func _geckoPrint%s(args ...any) {
	w, rest := _geckoSplitWriter%s(args)
	_geckoNormalizePrintArgs%s(rest)
	if w != nil {
		_geckoFmt.Fprint(w, rest...)
		return
	}
	_geckoFmt.Print(rest...)
}

func _geckoPrintln%s(args ...any) {
	w, rest := _geckoSplitWriter%s(args)
	_geckoNormalizePrintArgs%s(rest)
	if w != nil {
		_geckoFmt.Fprintln(w, rest...)
		return
	}
	_geckoFmt.Println(rest...)
}

func _geckoQuote%s(v any) string {
	return _geckoFmt.Sprintf("%%q", v)
}
`, suffix, suffix, suffix, suffix, suffix, suffix, suffix, suffix, suffix, suffix, suffix, suffix)
}
