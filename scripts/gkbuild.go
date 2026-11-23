// Command gkbuild lowers the compiler's own Gecko sources with the frozen
// frontend seed. It is bootstrap plumbing only: the sources it translates keep
// the original Go logic and differ only in Gecko syntax.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gecko.local/bootstrap/scripts/bootstrap/frontend"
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
	for _, path := range os.Args[1:] {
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
		destination := strings.TrimSuffix(unit.path, filepath.Ext(unit.path)) + ".go"
		if err := os.WriteFile(destination, out, 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gkbuild:", err)
	os.Exit(1)
}
