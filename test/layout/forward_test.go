package layout

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// forwarded are the packages that moved and keep a forwarding package at their old path, old
// path to new path. internal/forward writes the forwarding packages.
var forwarded = map[string]string{
	"player":          "actor/player",
	"mob":             "actor/mob",
	"circuit":         "block/circuit",
	"server/particle": "game/particle",
}

// TestForwarded checks that a moved package's forwarding package has exactly its public names, so
// a name added at the new place also works through the old path.
func TestForwarded(t *testing.T) {
	root := repoRoot(t)
	for old, now := range forwarded {
		have, want := publicNames(t, filepath.Join(root, old)), publicNames(t, filepath.Join(root, now))
		for n := range want {
			if !have[n] {
				t.Errorf("%s has no %s: run go run ./internal/forward", old, n)
			}
		}
		for n := range have {
			if !want[n] {
				t.Errorf("%s forwards %s, which %s no longer has: run go run ./internal/forward", old, n, now)
			}
		}
	}
}

// publicNames are the public types, functions, constants and variables of the package in dir.
func publicNames(t *testing.T, dir string) map[string]bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	add := func(id *ast.Ident) {
		if id.IsExported() {
			names[id.Name] = true
		}
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					add(d.Name)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						add(s.Name)
					case *ast.ValueSpec:
						for _, id := range s.Names {
							add(id)
						}
					}
				}
			}
		}
	}
	return names
}
