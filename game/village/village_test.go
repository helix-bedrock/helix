package village

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// emptyEnv is an engine without mobs, whose blocks are loaded or not.
type emptyEnv struct {
	Env
	// loaded says whether every block is loaded.
	loaded bool
}

// POIAt finds no POI.
func (e *emptyEnv) POIAt(*world.Region, cube.Pos) (*Def, bool) { return nil, e.loaded }

// Dweller finds no mob.
func (e *emptyEnv) Dweller(*world.Region, behavior.ID) (Dweller, bool) { return nil, false }

// TestUnloadedDwellerStays checks a dweller in a chunk that is not loaded keeps its village and
// its bed however long that takes, and one that is gone from its loaded chunk loses them.
func TestUnloadedDwellerStays(t *testing.T) {
	t.Parallel()
	env := &emptyEnv{}
	m := NewManager(env, nil, func(int32) int32 { return 0 })
	bed := &POI{Def: &Def{Kind: Bed}, owners: []behavior.ID{1}}
	mem := &member{id: 1}
	mem.pois[Bed] = bed
	v := &Village{members: []*member{mem}}
	v.pois[Bed] = []*POI{bed}
	m.byDweller[mem.id] = v
	now := int64(0)
	for range 5 {
		now += 2 * inactiveTicks
		if m.dropInactive(nil, v, now) || len(v.members) != 1 || mem.pois[Bed] == nil {
			t.Fatal("an unloaded dweller lost its village")
		}
	}
	env.loaded = true
	now += 2 * inactiveTicks
	if m.dropInactive(nil, v, now) {
		t.Error("the dweller had no time to load")
	}
	if !m.dropInactive(nil, v, now+claimEvery) || len(v.members) != 0 || len(bed.owners) != 0 {
		t.Error("a dweller that is gone kept its village")
	}
}
