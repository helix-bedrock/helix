package tickingarea_test

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSaveAndLoad checks areas come back from their level keys, and a removed one is deleted.
func TestSaveAndLoad(t *testing.T) {
	keys := map[string][]byte{}
	store := func(k string, v []byte) error { keys[k] = v; return nil }
	del := func(k string) error { delete(keys, k); return nil }
	read := func(prefix string, fn func(string, []byte) bool) error {
		for k, v := range keys {
			if strings.HasPrefix(k, prefix) && !fn(k, v) {
				break
			}
		}
		return nil
	}
	s, err := tickingarea.Load(read)
	if err != nil || s.Len() != 0 || s.Dirty() {
		t.Fatal("a new world has areas", err)
	}
	box := tickingarea.Box(40, -3, -20, 30)
	box.Name, box.Dimension = "farm", mcdb.Nether
	box = s.Add(box)
	circle := tickingarea.Circle(100, 100, 2)
	circle.Name, circle.Preload = s.FreeName(mcdb.Overworld), true
	circle = s.Add(circle)
	if circle.Name != "Area0" || circle.ChunkCount() != 25 || box.ChunkCount() != 5*3 {
		t.Fatalf("circle %q of %d chunks, box of %d", circle.Name, circle.ChunkCount(), box.ChunkCount())
	}
	if err := s.Save(store, del); err != nil || len(keys) != 2 || s.Dirty() {
		t.Fatalf("saved %d keys, dirty %v: %v", len(keys), s.Dirty(), err)
	}
	got, err := tickingarea.Load(read)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []tickingarea.Area{box, circle} {
		found := false
		for _, a := range got.All() {
			found = found || a == want
		}
		if !found {
			t.Errorf("%+v did not come back: %+v", want, got.All())
		}
	}
	s.Remove(func(a tickingarea.Area) bool { return a.Name == "farm" })
	if err := s.Save(store, del); err != nil || len(keys) != 1 {
		t.Fatalf("after a remove %d keys: %v", len(keys), err)
	}
	if !s.Named(mcdb.Overworld, "AREA0") || s.FreeName(mcdb.Overworld) != "Area1" || s.FreeName(mcdb.Nether) != "Area0" {
		t.Error("names are not matched without case")
	}
}
