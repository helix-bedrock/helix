package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestVineMayPlace checks BDS's VineBlock mayPlace: a vine goes on a side face of a cube-shaped
// block of a motion-blocking material (stone, leaves, glass), not into air, water, invisible
// bedrock or an existing vine, and never on a top or bottom face.
func TestVineMayPlace(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	table, err := attach.New(blocks)
	if err != nil {
		t.Fatal(err)
	}
	plants := farm.NewTicker(reg, nil, nil)
	plants.SetSupport(table.Supports)
	vine := func(bits int32) uint32 {
		id, ok := blocks.StateID(blockname.Vine, map[string]any{statename.VineDirectionBits: bits})
		if !ok {
			t.Fatal("no vine state", bits)
		}
		return id
	}
	d := regiontest.OpenFlat(t, reg, nil)
	ticket := d.KeepLoaded(world.Radius(8, 8, 8), false)
	t.Cleanup(ticket.Release)
	at := cube.Pos{8, 100, 8}
	face := cube.FaceEast
	card, _ := direction.Of(face)
	placed := vine(card.VineBit())
	regiontest.Wait(t, d, mcdb.ChunkPos{0, 0}, func(r *world.Region) bool {
		_, ok := r.Block(at, 0)
		return ok
	})
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		holder := at.Side(face)
		for _, c := range []struct {
			name   string
			states map[string]any
			want   bool
		}{
			{blockname.Stone, nil, true},
			{blockname.OakLeaves, nil, true},
			{blockname.Glass, nil, true},
			{blockname.Ice, nil, true},
			{blockname.OakLog, nil, true},
			{blockname.Air, nil, false},
			{blockname.Water, nil, false},
			{blockname.InvisibleBedrock, nil, false},
			{blockname.OakFence, nil, false},
			{blockname.ShortGrass, nil, false},
		} {
			r.SetBlock(holder, 0, blocks.Air())
			r.SetBlock(at, 0, blocks.Air())
			if c.name != blockname.Air {
				regiontest.SetNamed(t, blocks, r, holder, c.name, c.states)
			}
			// A state placed against the east face hangs on that side only, so the vine bit
			// is the east one; a state with no bit was placed on a top or bottom face.
			if got := plants.MayPlace(r, at, placed); got != c.want {
				t.Errorf("vine on %s: got %v, want %v", c.name, got, c.want)
			}
		}
		// A top face places a vine with no side bit, which BDS refuses.
		r.SetBlock(holder, 0, blocks.Air())
		regiontest.SetNamed(t, blocks, r, holder, blockname.Stone, nil)
		if plants.MayPlace(r, at, vine(0)) {
			t.Error("vine placed on a top face")
		}
		// A vine never replaces an existing vine.
		r.SetBlock(at, 0, vine(1))
		if plants.MayPlace(r, at, placed) {
			t.Error("vine replaced an existing vine")
		}
	})
}
