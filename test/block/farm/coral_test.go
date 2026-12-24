package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestCoralDriesOut ticks coral with air, water or stone around it and compares what is left with
// BDS 1.26.70, measured: a coral plant lives with water on a side, a
// block of coral also with no air on any.
func TestCoralDriesOut(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	table, err := attach.New(blocks)
	if err != nil {
		t.Fatal(err)
	}
	plants := farm.NewTicker(reg, nil, nil)
	plants.SetSupport(table.Supports)
	id := func(name string) uint32 {
		b, ok := blocks.Block(name)
		if !ok {
			t.Fatal("no block", name)
		}
		return b
	}
	d := regiontest.OpenFlat(t, reg, nil)
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	pos := cube.Pos{8, 0, 8}
	regiontest.Wait(t, d, mcdb.ChunkPos{0, 0}, func(r *world.Region) bool {
		_, ok := r.Block(pos, 0)
		return ok
	})
	const (
		stone, water, air = blockname.Stone, blockname.Water, blockname.Air
	)
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		for _, c := range []struct {
			name string
			// east is the block on one side and around what is on the others; inside is what is in the
			// coral's own second layer.
			east, around, inside string
			want                 string
		}{
			{blockname.TubeCoralBlock, air, air, air, blockname.DeadTubeCoralBlock},
			{blockname.TubeCoralBlock, water, air, air, blockname.TubeCoralBlock},
			{blockname.TubeCoralBlock, stone, stone, air, blockname.TubeCoralBlock},
			{blockname.HornCoral, air, air, air, blockname.DeadHornCoral},
			{blockname.HornCoral, water, air, air, blockname.HornCoral},
			{blockname.HornCoral, stone, stone, air, blockname.DeadHornCoral},
			{blockname.FireCoralFan, air, air, water, blockname.FireCoralFan},
			{blockname.FireCoralFan, air, air, air, blockname.DeadFireCoralFan},
			{blockname.DeadTubeCoral, air, air, air, blockname.DeadTubeCoral},
		} {
			for f := cube.FaceDown; f <= cube.FaceEast; f++ {
				r.SetBlock(pos.Side(f), 0, id(c.around))
			}
			r.SetBlock(pos.Side(cube.FaceDown), 0, id(stone))
			r.SetBlock(pos.Side(cube.FaceEast), 0, id(c.east))
			r.SetBlock(pos, 1, id(c.inside))
			coral := id(c.name)
			r.SetBlock(pos, 0, coral)
			plants.QueuedTick(r, pos, coral)
			if now, _ := r.Block(pos, 0); blocks.Name(now) != c.want {
				t.Errorf("%s with %s beside it and %s around: %s, want %s", c.name, c.east, c.around, blocks.Name(now), c.want)
			}
		}
	})
}

// TestDryCoralPutDown puts coral down out of water: a fan is dead at once, as BDS 1.26.70, measured,
// a plant waits on the random ticking queue, so it never dies at random tick speed 0, and a block of
// coral waits on the other.
func TestDryCoralPutDown(t *testing.T) {
	reg := regtest.Vanilla(t)
	plants := farm.NewTicker(reg, nil, &regiontest.TickLog{})
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker = plants })
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	pos := cube.Pos{8, 0, 8}
	regiontest.Wait(t, d, mcdb.ChunkPos{0, 0}, func(r *world.Region) bool {
		_, ok := r.Block(pos, 0)
		return ok
	})
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		for _, c := range []struct {
			name, left      string
			waits, ordinary bool
		}{
			{blockname.HornCoral, blockname.HornCoral, true, false},
			{blockname.DeadHornCoral, blockname.DeadHornCoral, false, false},
			{blockname.HornCoralFan, blockname.DeadHornCoralFan, false, false},
			{blockname.HornCoralBlock, blockname.HornCoralBlock, true, true},
		} {
			coral, ok := reg.Blocks.Block(c.name)
			if !ok {
				t.Fatal("no block", c.name)
			}
			r.SetBlock(pos, 0, coral)
			now, _ := r.Block(pos, 0)
			if got := reg.Blocks.Name(now); got != c.left {
				t.Errorf("%s put down dry is %s, want %s", c.name, got, c.left)
			}
			waits, ordinary := r.HasScheduledTick(pos, now), len(r.AppendTickDelays(nil, pos)) != 0
			if waits != c.waits || ordinary != c.ordinary {
				t.Errorf("%s put down dry: waits %v, on the ordinary queue %v, want %v and %v", c.name, waits, ordinary, c.waits, c.ordinary)
			}
		}
	})
}
