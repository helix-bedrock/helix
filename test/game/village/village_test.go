package village_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// emptyEnv is an engine without mobs, whose blocks are loaded or not.
type emptyEnv struct {
	village.Env
	// loaded says whether every block is loaded.
	loaded bool
}

// POIAt finds no POI.
func (e *emptyEnv) POIAt(*world.Region, cube.Pos) (*village.Def, bool) { return nil, e.loaded }

// Dweller finds no mob.
func (e *emptyEnv) Dweller(*world.Region, behavior.ID) (village.Dweller, bool) { return nil, false }

// TestUnloadedDwellerStays checks a dweller in a chunk that is not loaded keeps its village and
// its bed however long that takes, and one that is gone from its loaded chunk loses them.
func TestUnloadedDwellerStays(t *testing.T) {
	t.Parallel()
	env := &emptyEnv{}
	m := village.NewManager(env, nil, func(int32) int32 { return 0 })
	in := m.Inside(inside.Open())
	v := in.Settle(1, &village.Def{Kind: village.Bed})
	now := int64(0)
	for range 5 {
		now += 2 * village.InactiveTicks
		if in.DropInactive(nil, v, now) {
			t.Fatal("an unloaded dweller was dropped")
		}
		if dwellers, beds := in.Claims(v); dwellers != 1 || beds != 1 {
			t.Fatal("an unloaded dweller lost its village")
		}
	}
	env.loaded = true
	now += 2 * village.InactiveTicks
	if in.DropInactive(nil, v, now) {
		t.Error("the dweller had no time to load")
	}
	dropped := in.DropInactive(nil, v, now+village.ClaimEvery)
	if dwellers, beds := in.Claims(v); !dropped || dwellers != 0 || beds != 0 {
		t.Error("a dweller that is gone kept its village")
	}
}
