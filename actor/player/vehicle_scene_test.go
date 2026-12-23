package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// cartWorld is a world with a straight run of rails along z at x=10, on the ground, out of reach of the
// test's player (regiontest.LayLine), and the rails' height.
func cartWorld(t testing.TB, name string, states map[string]any) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d := machineWorld(t)
	p.s.ruleSet.Load().TNTExplodes = true
	return p, d, regiontest.LayLine(t, d, p.s.reg.Blocks, name, states)
}

// railStates is a rail along z.
func railStates(dir int32) map[string]any {
	return map[string]any{statename.RailDirection: dir}
}

// poolWorld is a world with a pool of still water (regiontest.DigPool), and the height of its floor.
func poolWorld(t testing.TB) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d := machineWorld(t)
	return p, d, regiontest.DigPool(t, d, p.s.reg.Blocks)
}

// loadSavedBoat loads a boat from saved data on the region, at feet, as a world or
// structure load brings it back.
func loadSavedBoat(t testing.TB, p *Player, d *world.Dimension, feet mgl32.Vec3, extra map[string]any) *Boat {
	t.Helper()
	pos := feet.Add(mgl32.Vec3{0, vehicle.BoatOffset, 0})
	data := map[string]any{
		nbtkey.Identifier: entityname.Boat,
		nbtkey.Pos:        []any{pos[0], pos[1], pos[2]},
		nbtkey.Rotation:   []any{float32(0), float32(0)},
		nbtkey.Variant:    int32(0),
	}
	for k, v := range extra {
		data[k] = v
	}
	var b *Boat
	onRegion(d, func(r *world.Region) {
		if !p.s.loadBoat(r, mcdb.ChunkPos{}, chunk.Entity{ID: p.s.newUniqueID(), Data: data}, entityname.Boat) {
			t.Fatal("boat not loaded")
		}
		for _, e := range r.AppendEntitiesIn(nil, feet[0]-1, feet[2]-1, feet[0]+1, feet[2]+1) {
			if o, ok := e.Owner().(*Boat); ok {
				b = o
			}
		}
	})
	if b == nil {
		t.Fatal("loaded boat not found")
	}
	return b
}
