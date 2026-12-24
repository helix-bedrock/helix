// Package function holds the functions of a world's behaviour packs, the .mcfunction files /function
// runs: reading them, the ones that run every tick, and the ones /schedule set to run later.
//
// API: advanced. It follows the game's own files and rules.
package function

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Where functions are in a pack.
const (
	// folder holds a pack's functions.
	folder = "functions"
	// suffix ends the name of a function's file.
	suffix = ".mcfunction"
	// tickFile names, in the folder, the functions that run every tick.
	tickFile = "tick.json"
	// comment starts a line that is no command.
	comment = "#"
)

// byteOrderMark may stand at the start of a file and is no part of its first line.
var byteOrderMark = []byte("\xEF\xBB\xBF")

// Function is one function.
type Function struct {
	// Name is what it is run by: its file's path below the functions folder, without the ending.
	Name string
	// Lines are its commands, in order.
	Lines []string
}

// Library is the functions of a world. It does not change once loaded, so it may be read anywhere.
type Library struct {
	// byName are the functions by name; upper and lower case are different names.
	byName map[string]*Function
	// names are their names in alphabetical order.
	names []string
	// tick are those that run every tick, in the order they run.
	tick []*Function
}

// Find is the function of a name.
func (l *Library) Find(name string) (*Function, bool) {
	if l == nil {
		return nil, false
	}
	f, ok := l.byName[name]
	return f, ok
}

// Names are the names of all functions, in alphabetical order.
func (l *Library) Names() []string {
	if l == nil {
		return nil
	}
	return slices.Clone(l.names)
}

// Tick are the functions that run every tick, in order. The caller must not change the list.
func (l *Library) Tick() []*Function {
	if l == nil {
		return nil
	}
	return l.tick
}

// Load reads the functions of packs, the topmost first: of two functions of one name the topmost pack's
// counts, while every pack's tick.json does. check tells what is wrong with a command; one bad line and
// the whole function is left out, as on BDS. It returns what loaded together with what was wrong with the
// rest.
func Load(packs []fs.FS, check func(line string) error) (*Library, []error) {
	l := &Library{byName: map[string]*Function{}}
	var problems []error
	seen := map[string]bool{}
	for _, files := range packs {
		err := fs.WalkDir(files, folder, func(file string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || path.Ext(file) != suffix {
				return err
			}
			name := strings.TrimSuffix(strings.TrimPrefix(file, folder+"/"), suffix)
			if seen[name] {
				return nil
			}
			seen[name] = true
			f, err := read(files, file, name, check)
			if err != nil {
				problems = append(problems, err)
				return nil
			}
			l.byName[name] = f
			l.names = append(l.names, name)
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, fmt.Errorf("function: %w", err))
		}
	}
	slices.Sort(l.names)
	for _, files := range packs {
		problems = append(problems, l.readTick(files)...)
	}
	return l, problems
}

// read reads one function.
func read(files fs.FS, file, name string, check func(line string) error) (*Function, error) {
	raw, err := fs.ReadFile(files, file)
	if err != nil {
		return nil, fmt.Errorf("function: %w", err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("couldn't load file %s in %s directory", file, folder)
	}
	f := &Function{Name: name}
	var bad []error
	number := 0
	for line := range strings.Lines(string(bytes.TrimPrefix(raw, byteOrderMark))) {
		number++
		// Only what stands before a command is dropped: "say a " says the space too.
		line = strings.TrimLeft(strings.TrimRight(line, "\r\n"), " \t")
		if line == "" || strings.HasPrefix(line, comment) {
			continue
		}
		if err := check(line); err != nil {
			bad = append(bad, fmt.Errorf("error on line %d: %w", number, err))
			continue
		}
		f.Lines = append(f.Lines, line)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("function %s failed to load correctly with error(s): %w", name, errors.Join(bad...))
	}
	return f, nil
}

// readTick adds the functions a pack's tick.json names.
func (l *Library) readTick(files fs.FS) (problems []error) {
	raw, err := fs.ReadFile(files, path.Join(folder, tickFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var list struct {
		// Values are the functions' names.
		Values []string `json:"values"`
	}
	if err == nil {
		err = json.Unmarshal(bytes.TrimPrefix(raw, byteOrderMark), &list)
	}
	if err != nil {
		return []error{fmt.Errorf("function: %s: %w", tickFile, err)}
	}
	for _, name := range list.Values {
		if f, ok := l.byName[name]; ok {
			l.tick = append(l.tick, f)
			continue
		}
		problems = append(problems, fmt.Errorf("function listed in %s with name %s not found", tickFile, name))
	}
	return problems
}
