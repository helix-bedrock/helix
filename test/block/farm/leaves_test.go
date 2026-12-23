package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// wood is a region with farming's ticker, told of the blocks that go, for the leaves' tests.
type wood struct {
	r      *world.Region
	plants *farm.Ticker
	blocks *registry.Blocks
}

// inWood runs fn on a loaded chunk of a flat world.
func inWood(t testing.TB, fn func(w wood)) {
	t.Helper()
	reg := regtest.Vanilla(t)
	plants := farm.NewTicker(reg, func(r *world.Region, pos cube.Pos, _ uint32) { r.SetBlock(pos, 0, reg.Blocks.Air()) }, lastTicker{})
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.BlockRemoved = plants.BlockRemoved })
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
		_, ok := r.Block(cube.Pos{8, 0, 8}, 0)
		return ok
	})
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { fn(wood{r, plants, reg.Blocks}) })
}

// leaves puts the named leaves at pos.
func (w wood) leaves(t testing.TB, pos cube.Pos, name string, update, persistent uint8) {
	t.Helper()
	regiontest.SetNamed(t, w.blocks, w.r, pos, name, map[string]any{statename.UpdateBit: update, statename.PersistentBit: persistent})
}

// marked reports whether the block at pos has update_bit set.
func (w wood) marked(pos cube.Pos) bool {
	b, _ := w.r.Block(pos, 0)
	bit, _ := w.blocks.States(b)[statename.UpdateBit].(uint8)
	return bit != 0
}

// tick gives the block at pos a random tick if it takes them, and returns its name afterwards.
func (w wood) tick(pos cube.Pos) string {
	if b, _ := w.r.Block(pos, 0); w.plants.RandomTicks(b, 0) {
		w.plants.RandomTick(w.r, pos, b, 0)
	}
	b, _ := w.r.Block(pos, 0)
	return w.blocks.Name(b)
}

// TestLeavesAreMarked checks which blocks mark leaves when they go and how far, as measured on BDS.
func TestLeavesAreMarked(t *testing.T) {
	inWood(t, func(w wood) {
		log := cube.Pos{8, 30, 8}
		for _, c := range []struct {
			from, to string
			reach    int
		}{
			{blockname.OakLog, blockname.Air, 4}, {blockname.OakLog, blockname.StrippedOakLog, 4}, {blockname.OakLog, blockname.BirchLog, 4},
			{blockname.PoplarWood, blockname.Air, 4}, {blockname.CrimsonHyphae, blockname.Air, 4},
			{blockname.StrippedOakLog, blockname.Air, 0}, {blockname.OakPlanks, blockname.Air, 0}, {blockname.CherryLeaves, blockname.Air, 1},
		} {
			regiontest.SetNamed(t, w.blocks, w.r, log, c.from, nil)
			for d := 1; d <= 5; d++ {
				w.leaves(t, log.Add(cube.Pos{d, 0, 0}), blockname.AzaleaLeavesFlowered, 0, 0)
				w.leaves(t, log.Add(cube.Pos{-d, d, d}), blockname.PaleOakLeaves, 0, 1)
			}
			regiontest.SetNamed(t, w.blocks, w.r, log, c.to, nil)
			for d := 1; d <= 5; d++ {
				if got := w.marked(log.Add(cube.Pos{d, 0, 0})); got != (d <= c.reach) {
					t.Errorf("%s to %s: leaves %d away marked: %v", c.from, c.to, d, got)
				}
				if got := w.marked(log.Add(cube.Pos{-d, d, d})); got != (d <= c.reach) {
					t.Errorf("%s to %s: leaves %d away on every axis marked: %v", c.from, c.to, d, got)
				}
			}
		}
	})
}

// TestLeavesDecay checks that marked leaves stay with a log at most 4 steps of leaves away, that a
// player's stay always, and that leaves no one marked take no random ticks.
func TestLeavesDecay(t *testing.T) {
	inWood(t, func(w wood) {
		for d := 1; d <= 5; d++ {
			log := cube.Pos{4, 40, 8}
			regiontest.SetNamed(t, w.blocks, w.r, log, blockname.StrippedCherryWood, nil)
			for i := 1; i < d; i++ {
				w.leaves(t, log.Add(cube.Pos{i, 0, 0}), blockname.RedPoplarLeaves, 0, 0)
			}
			last := log.Add(cube.Pos{d, 0, 0})
			w.leaves(t, last, blockname.OakLeaves, 1, 0)
			if name, want := w.tick(last), map[bool]string{true: blockname.OakLeaves, false: blockname.Air}[d <= 4]; name != want || w.marked(last) {
				t.Errorf("leaves %d from a log became %s, marked %v", d, name, w.marked(last))
			}
		}
		alone := cube.Pos{8, 60, 8}
		w.leaves(t, alone, blockname.OakLeaves, 1, 1)
		if name := w.tick(alone); name != blockname.OakLeaves || !w.marked(alone) {
			t.Errorf("a player's leaves became %s", name)
		}
		for id := range uint32(w.blocks.Count()) { //nolint:gosec // block counts fit
			states := w.blocks.States(id)
			if bit, ok := states[statename.UpdateBit].(uint8); ok && bit == 0 && states[statename.PersistentBit] != nil && w.plants.RandomTicks(id, 0) {
				t.Errorf("%s takes random ticks at rest", w.blocks.Name(id))
			}
		}
		// Edge of the loaded chunks: taken as held.
		edge := cube.Pos{1, 60, 8}
		w.leaves(t, edge, blockname.OakLeaves, 1, 0)
		if name := w.tick(edge); name != blockname.OakLeaves || w.marked(edge) {
			t.Errorf("leaves by chunks that are not loaded became %s", name)
		}
	})
}

// BenchmarkLeavesTick is a look for a log from the middle of leaves without one in reach: the most a
// random tick of leaves can cost short of breaking them.
func BenchmarkLeavesTick(b *testing.B) {
	inWood(b, func(w wood) {
		pos := cube.Pos{8, 40, 8}
		for dx := -4; dx <= 4; dx++ {
			for dy := -4; dy <= 4; dy++ {
				for dz := -4; dz <= 4; dz++ {
					w.leaves(b, pos.Add(cube.Pos{dx, dy, dz}), blockname.OakLeaves, 0, 0)
				}
			}
		}
		b.Run("rest", func(b *testing.B) {
			b.ReportAllocs()
			id, _ := w.r.Block(pos, 0)
			for b.Loop() {
				if w.plants.RandomTicks(id, 0) {
					b.Fatal("ticks")
				}
			}
		})
		regiontest.SetNamed(b, w.blocks, w.r, pos.Add(cube.Pos{4, 0, 0}), blockname.OakLog, nil)
		b.Run("search", func(b *testing.B) {
			b.ReportAllocs()
			w.leaves(b, pos, blockname.OakLeaves, 1, 0)
			id, _ := w.r.Block(pos, 0)
			for b.Loop() {
				w.plants.RandomTick(w.r, pos, id, 0)
			}
		})
	})
}
