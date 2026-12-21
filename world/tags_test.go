package world

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/world/chunk"
)

// TestTagsSave saves an entity's tags beside its own data and reads them back.
func TestTagsSave(t *testing.T) {
	own := map[string]any{"Tags": []string{"old"}}
	e := &Entity{conf: EntityConfig{Save: func(*Entity) (chunk.Entity, bool) { return chunk.Entity{Data: own}, true }}}
	if s, _ := e.Saved(); len(LoadTags(s.Data)) != 0 {
		t.Fatalf("no tags saved as %v", s.Data)
	}
	if !e.AddTag("a") || !e.AddTag("b") || e.AddTag("a") || !e.RemoveTag("a") || e.RemoveTag("a") {
		t.Fatal("adding and removing")
	}
	e.AddTag("c")
	s, _ := e.Saved()
	if got := LoadTags(s.Data); !slices.Equal(got, []string{"c", "b"}) {
		t.Fatalf("saved %v", got)
	}
	if !slices.Equal(own["Tags"].([]string), []string{"old"}) {
		t.Fatal("the owner's data was changed")
	}
}
