package helix

import (
	"reflect"
	"strings"

	"github.com/helix-bedrock/helix/server/plugin"
)

// enginePackage is the engine's module: a plugin inside it is told from the engine by its type.
const enginePackage = "github.com/helix-bedrock/helix"

// Allocs is what each plugin's code allocated since the server started, by plugin name. It is
// estimated from Go's heap profile, which is always on, so asking is the only cost. Plugins
// that share a package are told apart by their struct's methods, so what other functions of
// that package allocate is nobody's.
func (ps *Plugins) Allocs() map[string]plugin.Allocs {
	sources := make([]plugin.Source, len(ps.entries))
	packages := map[string]int{}
	for i, e := range ps.entries {
		sources[i] = sourceOf(e.plugin)
		packages[sources[i].Package]++
	}
	for i, s := range sources {
		if packages[s.Package] > 1 || s.Package == enginePackage || strings.HasPrefix(s.Package, enginePackage+"/") {
			sources[i].Package = ""
		}
	}
	out := make(map[string]plugin.Allocs, len(sources))
	for i, a := range plugin.MeasureAllocs(sources) {
		out[ps.entries[i].info.Name] = a
	}
	return out
}

// sourceOf is where a plugin's code is, with names as Go's profiles have them.
func sourceOf(pl AnyPlugin) plugin.Source {
	t := reflect.TypeOf(pl)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	path := t.PkgPath()
	// Profiles write the dots of a path's last part as %2e.
	dir, last := "", path
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		dir, last = path[:i+1], path[i+1:]
	}
	path = dir + strings.ReplaceAll(last, ".", "%2e")
	if t.Name() == "" {
		return plugin.Source{Package: path}
	}
	return plugin.Source{Package: path, Type: path + ".(*" + t.Name() + ")"}
}
