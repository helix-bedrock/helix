package village_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/world/mcdb"
)

// failingStore counts deletes, and fails them while full is set.
type failingStore struct {
	village.Store
	full    bool
	deleted int
}

// DeleteLevel counts a delete, or fails while the disk is full.
func (f *failingStore) DeleteLevel(string) error {
	if f.full {
		return errors.New("disk full")
	}
	f.deleted++
	return nil
}

// TestRemovedVillageDeletedAfterFullDisk checks the keys of a village that is gone are deleted
// by the next save when the disk refused the first, so it does not come back.
func TestRemovedVillageDeletedAfterFullDisk(t *testing.T) {
	st := &failingStore{full: true}
	m := village.NewManager(nil, nil, nil)
	*m.Inside(inside.Open()).Removed = []uuid.UUID{uuid.New()}
	if m.Save(st, mcdb.Overworld) == nil {
		t.Fatal("a full disk was not reported")
	}
	st.full = false
	for range 2 {
		if err := m.Save(st, mcdb.Overworld); err != nil {
			t.Fatal(err)
		}
	}
	if st.deleted != 5 {
		t.Fatalf("deleted %d keys, want the village's 5 once", st.deleted)
	}
}
