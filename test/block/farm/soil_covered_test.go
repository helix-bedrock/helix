package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSoilUnderBlocks puts blocks on a dirt path and on farmland and compares which of the two turns
// to dirt with BDS 1.26.70, recorded under every block.
func TestSoilUnderBlocks(t *testing.T) {
	reg := regtest.Vanilla(t)
	plants := farm.NewTicker(reg, nil, &regiontest.TickLog{})
	d := regiontest.OpenFlat(t, reg, nil)
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	pos := cube.Pos{8, 0, 8}
	regiontest.Wait(t, d, mcdb.ChunkPos{0, 0}, func(r *world.Region) bool {
		_, ok := r.Block(pos, 0)
		return ok
	})
	id := func(name string) uint32 {
		b, ok := reg.Blocks.Block(name)
		if !ok {
			t.Fatal("no block", name)
		}
		return b
	}
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		n := 0
		for _, c := range []struct {
			above          string
			path, farmland bool // whether each stays
		}{
			{blockname.Air, true, true},
			{blockname.Stone, false, false},
			{blockname.HoneyBlock, false, false},
			{blockname.GrassPath, false, true},
			{blockname.OakSlab, false, true},
			{blockname.OakStairs, false, true},
			{blockname.OakFence, false, true},
			{blockname.FenceGate, true, true},
			{blockname.WoodenDoor, true, true},
			{blockname.Trapdoor, false, true},
			{blockname.Glass, false, true},
			{blockname.OakLeaves, false, true},
			{blockname.Piston, false, true},
			{blockname.Chest, false, true},
			{blockname.StandingSign, false, true},
			{blockname.WhiteCarpet, true, true},
			{blockname.Web, true, true},
			{blockname.Water, true, true},
			{blockname.Dandelion, true, true},
		} {
			for soil, stays := range map[string]bool{blockname.GrassPath: c.path, blockname.Farmland: c.farmland} {
				pos := cube.Pos{n % 16, 0, n / 16} // a tick asked for stays with its place
				up, ground := pos.Side(cube.FaceUp), id(soil)
				n++
				r.SetBlock(pos, 0, ground)
				r.SetBlock(up, 0, id(c.above))
				plants.NeighbourChanged(r, pos, up, ground, 0)
				if asked := r.HasScheduledTick(pos, ground); asked == stays {
					t.Errorf("%s under %s asked for a tick: %v", soil, c.above, asked)
				}
				plants.QueuedTick(r, pos, ground)
				want := soil
				if !stays {
					want = blockname.Dirt
				}
				if now, _ := r.Block(pos, 0); reg.Blocks.Name(now) != want {
					t.Errorf("%s under %s is %s, want %s", soil, c.above, reg.Blocks.Name(now), want)
				}
			}
		}
	})
}
