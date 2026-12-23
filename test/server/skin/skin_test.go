package skin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
)

func with(patch, geometry string) protocol.Skin {
	s := skin.Plain()
	s.SkinResourcePatch = []byte(`{"geometry":{"default":"` + patch + `"}}`)
	s.SkinGeometry = []byte(geometry)
	return s
}

func bones(b string) string {
	return `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.a","texture_width":64,"texture_height":64},"bones":[` + b + `]}]}`
}

func TestGood(t *testing.T) {
	p := skin.DefaultPolicy()
	for name, s := range map[string]protocol.Skin{
		"plain": skin.Plain(), "built in null": with("geometry.humanoid.customSlim", "null"), "humanoid": with("geometry.humanoid", ""),
		"own":    with("geometry.a", bones(`{"name":"x","parent":"root","pivot":[0,0,0],"cubes":[{"origin":[0,0,0],"size":[1,1,1],"uv":[0,0]}]}`)),
		"legacy": with("geometry.a", `{"format_version":"1.8.0","geometry.a:geometry.humanoid":{"bones":[{"name":"x"}]}}`),
		"mesh":   with("geometry.a", bones(`{"name":"x","poly_mesh":{"positions":[[0,0,0]],"normals":[[0,0,1]],"uvs":[[0,0]],"polys":[[[0,0,0],[0,0,0],[0,0,0]]]}}`)),
	} {
		if err := p.Check(&s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCaptures checks real skins, when HELIX_SKIN_CAPTURES names a folder of them.
func TestCaptures(t *testing.T) {
	dir := os.Getenv("HELIX_SKIN_CAPTURES")
	if dir == "" {
		t.Skip("no captures")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "geometry.json"))
	p := skin.DefaultPolicy()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := p.Models(raw)
		if err != nil || len(m) == 0 {
			t.Errorf("%s: %d models, %v", f, len(m), err)
		}
	}
	t.Logf("%d captures", len(files))
}

func TestBad(t *testing.T) {
	cases := map[string]protocol.Skin{
		"unknown model":  with("geometry.nope", ""),
		"own parent":     with("geometry.a", bones(`{"name":"x","parent":"X"}`)),
		"cycle":          with("geometry.a", bones(`{"name":"x","parent":"y"},{"name":"y","parent":"x"}`)),
		"mesh index":     with("geometry.a", bones(`{"name":"x","poly_mesh":{"positions":[[0,0,0]],"normals":[],"uvs":[[0,0]],"polys":[[[9,0,0],[0,0,0],[0,0,0]]]}}`)),
		"short vector":   with("geometry.a", bones(`{"name":"x","pivot":[0]}`)),
		"huge number":    with("geometry.a", bones(`{"name":"x","pivot":[0,1e300,0]}`)),
		"two spellings":  with("geometry.a", strings.Replace(bones(`{"name":"x"}`), `"bones"`, `"Bones":[],"bones"`, 1)),
		"key twice":      with("geometry.a", strings.Replace(bones(`{"name":"x"}`), `"bones"`, `"bones":[],"bones"`, 1)),
		"hidden type":    with("geometry.humanoid.custom", `{"minecraft:geometry":[{"bones":[{"name":7}]}]}`),
		"deep":           with("geometry.a", strings.Repeat("[", 5000)+strings.Repeat("]", 5000)),
		"inherits self":  with("geometry.a", `{"geometry.a:geometry.a":{"bones":[]}}`),
		"no name":        with("geometry.a", bones(`{"cubes":[]}`)),
		"negative sides": with("geometry.a", strings.Replace(bones(""), `"texture_width":64`, `"texture_width":0`, 1)),
	}
	many := make([]string, 2000)
	for i := range many {
		many[i] = fmt.Sprintf(`{"name":"b%d"}`, i)
	}
	cases["many bones"] = with("geometry.a", bones(strings.Join(many, ",")))
	over := skin.Plain()
	over.SkinImageWidth, over.SkinImageHeight, over.SkinData = 1<<31, 1<<31, nil
	cases["overflow"] = over
	empty := skin.Plain()
	empty.SkinImageWidth, empty.SkinImageHeight, empty.SkinData = 0, 0, nil
	cases["no image"] = empty
	p := skin.DefaultPolicy()
	for name, s := range cases {
		if err := p.Check(&s); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if out, refuse, _ := p.Apply(s); refuse || p.Check(&out) != nil {
			t.Errorf("%s: no good replacement", name)
		}
	}
}

func FuzzModels(f *testing.F) {
	f.Add([]byte(bones(`{"name":"x"}`)))
	f.Fuzz(func(_ *testing.T, raw []byte) {
		p := skin.DefaultPolicy()
		s := with("geometry.a", string(raw))
		_ = p.Check(&s)
	})
}
