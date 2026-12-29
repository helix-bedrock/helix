// Package layout checks the code structure rules of AGENTS.md ("Code structure") on the source
// files themselves: which package may import which, file and package sizes, file names, the API
// line of each package and where tests live. It reads files only and builds nothing, so it runs
// in about a second. Rules that the code broke when they were written down are in debt.txt;
// those entries may shrink or be removed, never grow or be added.
//
// API: internal (a test of the repo's own files).
package layout

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// module is the module path the import rule looks for.
const module = "github.com/helix-bedrock/helix"

// Size limits of the structure rules.
const (
	fileMax       = 800    // most lines in one file, tests too
	fileMin       = 80     // fewest lines in a file that is not exempt
	pkgMax        = 20_000 // most lines of code (tests not counted) in one package
	pkgMin        = 150    // fewest lines of code in one package (not of a mob family)
	unprefixedMax = 40     // most files without an area prefix in one package
)

// mobFamilies is where every mob family has its own package, however small.
const mobFamilies = "actor/mob/"

// printDebt prints every violation in debt.txt form instead of failing, for review by a person.
var printDebt = flag.Bool("debt.print", false, "print today's violations in debt.txt form")

// layers gives each package its layer: a package may import its own layer or a lower one.
// Patterns ending in "/*" match every package below that folder. A package that matches no
// entry fails the test, so a new package must be placed here on purpose.
var layers = []struct {
	pattern string
	layer   int
}{
	// 9 programs and tests from outside
	{"cmd/*", 9}, {"debug/sim", 9}, {"test/*", 9},
	// 8 the server: boot, config, plugins
	{".", 8}, {"internal/servertest", 8},
	// 7 features built on the players
	{"command/vanilla", 7}, {"server/chat", 7}, {"game/endfight", 7}, {"world/open", 7},
	{"internal/playertest", 7},
	// 6 actors: players and live entities (player, mob and circuit only forward to the new places)
	{"player", 6}, {"actor/player", 6},
	// 5 mob brains, debug drawing over the subjects
	{"mob", 5}, {"actor/mob", 5}, {"debug/view", 5},
	// 4 subjects: block families, game systems with world state, rules that left player
	{"block/*", 4}, {"circuit", 4}, {"game/portal", 4}, {"game/respawn", 4}, {"game/ride", 4}, {"game/village", 4}, {"game/worldmap", 4},
	{"game/vibration", 4}, {"game/weather", 4}, {"game/structure", 4}, {"actor/loose", 4}, {"actor/vehicle", 4}, {"actor/projectile", 4}, {"actor/mob/*", 4},
	// 3 the world in memory
	{"world", 3}, {"world/generator", 3}, {"world/level", 3}, {"internal/regiontest", 3},
	// 2 tables frozen at boot
	{"game/item", 2}, {"game/container", 2}, {"game/enchant", 2}, {"game/trade", 2}, {"server/registry", 2}, {"internal/regtest", 2},
	// 1 values: never import world or the registry
	{"game/*", 1}, {"command", 1}, {"server/*", 1}, {"debug/memwatch", 1}, {"debug/playback/image", 1}, {"debug/playback/film", 1}, {"debug/playback", 7}, {"internal/inside", 1}, {"internal/nbtnum", 1}, {"internal/alloctest", 1}, {"internal/testwait", 1},
}

// layerOf returns the layer of package dir (slash path from the repo root), or 0 if none fits.
// An exact entry wins over a folder pattern.
func layerOf(dir string) int {
	for _, l := range layers {
		if l.pattern == dir {
			return l.layer
		}
	}
	for _, l := range layers {
		if p, ok := strings.CutSuffix(l.pattern, "/*"); ok && strings.HasPrefix(dir, p+"/") {
			return l.layer
		}
	}
	return 0
}

// areas is the closed list of file areas per package: every file name starts with one of them and
// an underscore, or is the area's main file (the area name alone).
var areas = map[string][]string{
	"actor/player": {"player", "mob", "item", "container", "block", "combat", "effect", "projectile",
		"vehicle", "entity", "portal", "end", "structure", "command", "event", "host", "debug"},
}

// bannedNames are file names that say nothing about the topic.
var bannedNames = map[string]bool{"misc": true, "util": true, "utils": true, "helper": true,
	"helpers": true, "common": true, "types": true, "constants": true}

// buildSuffixes are file name endings that pick an operating system, architecture or build tag.
var buildSuffixes = []string{"_windows", "_linux", "_darwin", "_unix", "_other", "_amd64", "_arm64",
	"_race", "_norace"}

// file is one Go file of the repo.
type file struct {
	rel   string // slash path from the repo root
	dir   string // package folder, "." for the root
	base  string // name without ".go" and "_test"
	test  bool
	ext   bool // package name ends in _test
	lines int
	gen   bool // generated code
	build bool // only for some builds
	main  bool // package main
	doc   string
	imps  []string
}

// forwards reports whether f is the one file of a forwarding package at an old import path.
func (f file) forwards() bool { return f.gen && f.base == "moved" }

// repoRoot is the folder of go.mod, two levels above this file.
func repoRoot(t *testing.T) string {
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(self), "..", ".."))
}

// load reads every Go file of the repo outside testdata, vendor and hidden folders.
func load(t *testing.T, root string) []file {
	var out []file
	fs := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if p != root && (n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		af, err := parser.ParseFile(fs, p, src, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		f := file{rel: rel, dir: pathDir(rel), lines: bytes.Count(src, []byte("\n")), main: af.Name.Name == "main"}
		f.base = strings.TrimSuffix(pathBase(rel), ".go")
		f.base, f.test = strings.CutSuffix(f.base, "_test")
		f.ext = strings.HasSuffix(af.Name.Name, "_test")
		f.gen = ast.IsGenerated(af)
		for _, s := range buildSuffixes {
			if strings.HasSuffix(f.base, s) {
				f.build = true
			}
		}
		for _, c := range af.Comments {
			if c.Pos() < af.Package && strings.HasPrefix(c.List[0].Text, "//go:build") {
				f.build = true
			}
		}
		if af.Doc != nil {
			f.doc = af.Doc.Text()
		}
		for _, im := range af.Imports {
			v, _ := strconv.Unquote(im.Path.Value)
			if v == module {
				f.imps = append(f.imps, ".")
			} else if r, ok := strings.CutPrefix(v, module+"/"); ok {
				f.imps = append(f.imps, r)
			}
		}
		out = append(out, f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// pathDir is the folder of a slash path, "." at the top.
func pathDir(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return "."
}

// pathBase is the last element of a slash path.
func pathBase(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// violation is one broken rule: rule name, path and the measured value (0 when none applies).
type violation struct {
	rule, path string
	value      int
}

// key is how debt.txt names a violation.
func (v violation) key() string { return v.rule + " " + v.path }

// check measures every rule and returns the violations with a fix hint per rule.
func check(t *testing.T, files []file) []violation {
	var vs []violation
	add := func(rule, path string, value int) { vs = append(vs, violation{rule, path, value}) }
	pkgLines := map[string]int{}
	pkgFiles := map[string][]file{}
	unprefixed := map[string]int{}
	pkgDoc := map[string]bool{}
	for _, f := range files {
		pkgFiles[f.dir] = append(pkgFiles[f.dir], f)
		if !f.test {
			pkgLines[f.dir] += f.lines
			if f.doc != "" && strings.Contains(f.doc, "API: ") {
				pkgDoc[f.dir] = true
			}
		}
	}
	for _, f := range files {
		// imports only go down (code only; tests may reach up)
		if !f.test && !f.main {
			me := layerOf(f.dir)
			if me == 0 {
				add("layer-missing", f.dir, 0)
			}
			for _, im := range f.imps {
				if l := layerOf(im); l > me && me != 0 {
					add("import-up", f.rel+" -> "+im, 0)
				}
			}
		}
		if f.lines > fileMax && !f.forwards() {
			add("file-max", f.rel, f.lines)
		}
		exempt := f.test || f.gen || f.build || f.main || f.base == "doc" || f.base == "inside" ||
			strings.HasPrefix(f.dir, "command/vanilla") || len(pkgFiles[f.dir]) == 1
		if !exempt && f.lines < fileMin {
			add("file-min", f.rel, f.lines)
		}
		if bannedNames[f.base] {
			add("name-banned", f.rel, 0)
		}
		if n := strings.TrimRight(f.base, "0123456789"); n != f.base && n != "" {
			for _, g := range pkgFiles[f.dir] {
				if g.base == n || g.base == strings.TrimSuffix(n, "_") {
					add("name-numbered", f.rel, 0)
					break
				}
			}
		}
		if list, ok := areas[f.dir]; ok && !f.build && f.base != "inside" {
			okArea := false
			for _, a := range list {
				if f.base == a || strings.HasPrefix(f.base, a+"_") {
					okArea = true
				}
			}
			if !okArea {
				add("name-area", f.rel, 0)
			}
		}
		if !f.test && !f.build && !strings.Contains(f.base, "_") {
			unprefixed[f.dir]++
		}
		// tests written from outside the package live under test/, mirroring the code
		if f.test && f.ext && f.dir != "test" && !strings.HasPrefix(f.dir, "test/") {
			add("test-outside", f.rel, 0)
		}
	}
	for dir, n := range pkgLines {
		if n == 0 {
			continue // tests only
		}
		if n > pkgMax {
			add("pkg-max", dir, n)
		}
		if n < pkgMin && !strings.HasPrefix(dir, mobFamilies) && !pkgFiles[dir][0].forwards() && layerOf(dir) != 9 && !strings.HasPrefix(dir, "internal/") && !strings.Contains(dir, "/internal/") {
			add("pkg-min", dir, n)
		}
		if !pkgDoc[dir] && layerOf(dir) != 9 {
			add("api-line", dir, 0)
		}
	}
	for dir, n := range unprefixed {
		if n > unprefixedMax && dir != "command/vanilla" {
			add("unprefixed", dir, n)
		}
	}
	// test/<path> mirrors a package <path>, but for the tests of the repo's own rules
	for dir := range pkgFiles {
		if mirror, ok := strings.CutPrefix(dir, "test/"); ok && !repoTests[dir] {
			if _, ok := pkgLines[mirror]; !ok {
				add("test-mirror", dir, 0)
			}
		}
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].key() < vs[j].key() })
	return vs
}

// repoTests are the tests that check the whole repo and no package.
var repoTests = map[string]bool{"test/layout": true, "test/names": true}

// fixes says how to fix each rule.
var fixes = map[string]string{
	"layer-missing": "add the package to the layers table in test/layout/layout_test.go and AGENTS.md",
	"import-up":     "a package may only import its own layer or a lower one: move the shared code down",
	"file-max":      fmt.Sprintf("split the file by topic (at most %d lines)", fileMax),
	"file-min":      fmt.Sprintf("merge the file into the file of the same area and topic (at least %d lines)", fileMin),
	"name-banned":   "name the file after its topic: area_topic.go",
	"name-numbered": "split by topic, never x2.go",
	"name-area":     "start the file name with one of the package's areas (AGENTS.md)",
	"unprefixed":    fmt.Sprintf("group the files by area prefix (at most %d without one)", unprefixedMax),
	"test-outside":  "a test written from outside its package goes to test/<package path>/",
	"test-mirror":   "a folder under test/ must have the path of the package it tests",
	"pkg-max":       fmt.Sprintf("move rules down into smaller packages (at most %d lines)", pkgMax),
	"pkg-min":       fmt.Sprintf("merge the package into its neighbour (at least %d lines), or say in its doc comment why it must be alone", pkgMin),
	"api-line":      "add 'API: stable', 'API: advanced' or 'API: internal (reason)' to the package doc comment",
}

// TestLayout fails on every violation that is not in debt.txt, on debt that grew, and on debt
// entries that are no longer needed.
func TestLayout(t *testing.T) {
	root := repoRoot(t)
	vs := check(t, load(t, root))
	if *printDebt {
		for _, v := range vs {
			fmt.Printf("%s %d\n", v.key(), v.value)
		}
		return
	}
	debt := readDebt(t)
	seen := map[string]bool{}
	for _, v := range vs {
		seen[v.key()] = true
		d, ok := debt[v.key()]
		switch {
		case !ok:
			t.Errorf("%s: %s: %s", v.rule, v.path, fixes[v.rule])
		case v.value > d && v.rule != "file-min" && v.rule != "pkg-min":
			t.Errorf("%s: %s grew from %d to %d; old debt may only shrink: %s", v.rule, v.path, d, v.value, fixes[v.rule])
		}
	}
	for k := range debt {
		if !seen[k] {
			t.Errorf("debt.txt: %q is fixed or gone: remove the line", k)
		}
	}
}

// readDebt reads debt.txt: "rule path value" per line, # comments.
func readDebt(t *testing.T) map[string]int {
	_, self, _, _ := runtime.Caller(0)
	fh, err := os.Open(filepath.Join(filepath.Dir(self), "debt.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fh.Close() }()
	m := map[string]int{}
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		i := strings.LastIndexByte(line, ' ')
		n, err := strconv.Atoi(line[i+1:])
		if i < 0 || err != nil {
			t.Fatalf("debt.txt: bad line %q", line)
		}
		m[line[:i]] = n
	}
	return m
}
