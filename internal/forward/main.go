// Command forward writes the forwarding packages: small packages at an old import path whose
// names are the names of the package's new place, so code that imports the old path keeps
// building. Every type is an alias (old and new are the same type), every function calls the new
// one, every constant is the new one. A variable holds the value the new one had at start.
//
//	go run ./internal/forward
//
// Run it after adding, renaming or removing a public name in a package listed in moves;
// test/layout fails until the forwarding packages match.
//
// API: internal (a tool of this repo).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// module is this repo's module path with a slash.
const module = "github.com/helix-bedrock/helix/"

// move is one package that changed its import path.
type move struct {
	// from is the old path, to the new one, both from the repo root.
	from, to string
	// names are the names that changed too, old name to new name. When it is not empty the
	// package was merged into another one, and only these names are forwarded.
	names map[string]string
}

// moves are all packages that keep a forwarding package.
var moves = []move{
	{from: "player", to: "actor/player"},
	{from: "mob", to: "actor/mob"},
	{from: "circuit", to: "block/circuit"},
	{from: "server/particle", to: "game/particle"},
	{from: "block/frostedice", to: "block/liquid", names: map[string]string{
		"Name": "FrostedIce", "Ice": "Ice", "Ticker": "FrostedIceTicker", "NewTicker": "NewFrostedIceTicker",
	}},
	{from: "game/mobevent", to: "game/gamerule", names: map[string]string{
		"Event": "MobEvent", "Events": "MobEvents", "All": "AllMobEvents", "Load": "LoadMobEvents",
		"PillagerPatrols": "PillagerPatrols", "WanderingTrader": "WanderingTrader", "EnderDragon": "EnderDragon",
	}},
}

func main() {
	for _, m := range moves {
		if err := write(m); err != nil {
			fmt.Fprintln(os.Stderr, "forward:", m.from+":", err)
			os.Exit(1) //nolint:forbidigo // a command's own exit code
		}
	}
}

// load reads the public names of the package at path from its compiled form.
func load(path string) (*types.Package, error) {
	cmd := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Export", "./"+path) //nolint:gosec // a path of the table above
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	export := map[string]string{}
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var p struct{ ImportPath, Export string }
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		export[p.ImportPath] = p.Export
	}
	open := func(p string) (io.ReadCloser, error) { return os.Open(export[p]) }
	return importer.ForCompiler(token.NewFileSet(), "gc", open).Import(module + path)
}

// imports names the packages a forwarding package uses.
type imports struct {
	target *types.Package
	byPath map[string]string
	taken  map[string]bool
}

// name is the name p is imported under: "moved" for the new place, else its own, with a number
// when two packages share it.
func (im *imports) name(p *types.Package) string {
	if n, ok := im.byPath[p.Path()]; ok {
		return n
	}
	n := p.Name()
	if p == im.target {
		n = "moved"
	}
	for i := 2; im.taken[n]; i++ {
		n = fmt.Sprintf("%s%d", p.Name(), i)
	}
	im.taken[n], im.byPath[p.Path()] = true, n
	return n
}

// typeParams are a generic name's type parameters as declared and as used.
func (im *imports) typeParams(list *types.TypeParamList) (decl, use string) {
	if list.Len() == 0 {
		return "", ""
	}
	var d, u []string
	for t := range list.TypeParams() {
		d = append(d, t.Obj().Name()+" "+types.TypeString(t.Constraint(), im.name))
		u = append(u, t.Obj().Name())
	}
	return "[" + strings.Join(d, ", ") + "]", "[" + strings.Join(u, ", ") + "]"
}

// declare is the forwarding declaration of o under the name old.
func (im *imports) declare(old string, o types.Object) string {
	doc := fmt.Sprintf("// %s is %s.%s.\n", old, im.target.Name(), o.Name())
	switch o := o.(type) {
	case *types.TypeName:
		var list *types.TypeParamList
		if n, ok := o.Type().(*types.Named); ok && !o.IsAlias() {
			list = n.TypeParams()
		}
		d, u := im.typeParams(list)
		return fmt.Sprintf("%stype %s%s = moved.%s%s\n\n", doc, old, d, o.Name(), u)
	case *types.Const:
		return fmt.Sprintf("%sconst %s = moved.%s\n\n", doc, old, o.Name())
	case *types.Var:
		return fmt.Sprintf("// %s is the value %s.%s had at start; setting it changes nothing.\nvar %s = moved.%s\n\n",
			old, im.target.Name(), o.Name(), old, o.Name())
	case *types.Func:
		return doc + im.function(old, o)
	}
	return ""
}

// function is a function that calls o.
func (im *imports) function(old string, o *types.Func) string {
	sig := o.Signature()
	d, u := im.typeParams(sig.TypeParams())
	in, args := make([]string, 0, sig.Params().Len()), make([]string, 0, sig.Params().Len())
	for i := range sig.Params().Len() {
		p, a := sig.Params().At(i).Type(), fmt.Sprintf("a%d", i)
		t := types.TypeString(p, im.name)
		args = append(args, a)
		if s, ok := p.(*types.Slice); ok && sig.Variadic() && i == sig.Params().Len()-1 {
			t, args[i] = "..."+types.TypeString(s.Elem(), im.name), a+"..."
		}
		in = append(in, a+" "+t)
	}
	res, ret := "", ""
	if sig.Results().Len() > 0 {
		res, ret = types.TypeString(sig.Results(), im.name)+" ", "return "
	}
	return fmt.Sprintf("func %s%s(%s) %s{ %smoved.%s%s(%s) }\n\n",
		old, d, strings.Join(in, ", "), res, ret, o.Name(), u, strings.Join(args, ", "))
}

// write makes m's forwarding package.
func write(m move) error {
	pkg, err := load(m.to)
	if err != nil {
		return err
	}
	names := m.names
	if len(names) == 0 {
		names = map[string]string{}
		for _, n := range pkg.Scope().Names() {
			if token.IsExported(n) {
				names[n] = n
			}
		}
	}
	im := &imports{target: pkg, byPath: map[string]string{}, taken: map[string]bool{}}
	im.name(pkg)
	olds := make([]string, 0, len(names))
	for n := range names {
		olds = append(olds, n)
	}
	slices.Sort(olds)
	var body strings.Builder
	for _, old := range olds {
		o := pkg.Scope().Lookup(names[old])
		if o == nil {
			return fmt.Errorf("%s has no %s", m.to, names[old])
		}
		body.WriteString(im.declare(old, o))
	}
	name := filepath.Base(m.from)
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by internal/forward; DO NOT EDIT.\n\n"+
		"// Package %s forwards to %s, where this package is now.\n//\n// API: stable until it is removed.\n//\n"+
		"// Deprecated: import %s%s.\npackage %s\n\nimport (\n", name, m.to, module, m.to, name)
	paths := make([]string, 0, len(im.byPath))
	for p := range im.byPath {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		if n := im.byPath[p]; n == "moved" || n != filepath.Base(p) {
			fmt.Fprintf(&b, "\t%s %q\n", n, p)
		} else {
			fmt.Fprintf(&b, "\t%q\n", p)
		}
	}
	b.WriteString(")\n\n" + body.String())
	src, err := format.Source(b.Bytes())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.from, 0o755); err != nil { //nolint:gosec // a source folder
		return err
	}
	return os.WriteFile(filepath.Join(m.from, "moved.go"), src, 0o644) //nolint:gosec // a source file
}
