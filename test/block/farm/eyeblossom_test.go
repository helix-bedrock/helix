package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/featurename"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// lastTicker ends a chain of tickers: it takes no random ticks.
type lastTicker struct{ world.BlockTicker }

func (lastTicker) RandomTicks(uint32, uint8) bool { return false }

// grower stands in for worldgen: it keeps the last feature it was asked for.
type grower struct{ feature string }

func (g *grower) GrowFeature(_ *world.Region, feature string, _ cube.Pos, _ uint32) bool {
	g.feature = feature
	return true
}

// growing runs fn on a region of a flat world with farming's ticker; it is noon in the world.
func growing(t *testing.T, fn func(r *world.Region, plants *farm.Ticker, b *registry.Blocks, setTime func(int32))) {
	t.Helper()
	reg := regtest.Vanilla(t)
	plants := farm.NewTicker(reg, nil, lastTicker{})
	setTime := func(at int32) { plants.SetClock(daytime.NewClock(func() int64 { return 0 }, at, false)) }
	setTime(6000)
	d := regiontest.OpenFlat(t, reg, nil)
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
		_, ok := r.Block(cube.Pos{8, 0, 8}, 0)
		return ok
	})
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { fn(r, plants, reg.Blocks, setTime) })
}

// TestEyeblossomsFollowTheTime turns eyeblossoms at the ticks BDS 1.26.70 does, measured, and checks
// that one that turns wakes those of its old kind near it and no others.
func TestEyeblossomsFollowTheTime(t *testing.T) {
	growing(t, func(r *world.Region, plants *farm.Ticker, b *registry.Blocks, setTime func(int32)) {
		grass, _ := b.Block(blockname.GrassBlock)
		open, _ := b.Block(blockname.OpenEyeblossom)
		closed, _ := b.Block(blockname.ClosedEyeblossom)
		pos := cube.Pos{8, 20, 8}
		r.SetBlock(pos.Side(cube.FaceDown), 0, grass)
		for _, c := range []struct {
			time int32
			want uint32
		}{{6000, closed}, {12600, closed}, {12601, open}, {23400, open}, {23401, closed}, {daytime.DayLength + 12601, open}} {
			setTime(c.time)
			for _, was := range []uint32{open, closed} {
				r.SetBlock(pos, 0, was)
				if !plants.RandomTicks(was, 0) {
					t.Fatal("an eyeblossom takes no random ticks")
				}
				plants.RandomTick(r, pos, was, 0)
				if now, _ := r.Block(pos, 0); now != c.want {
					t.Errorf("at %d %s became %s", c.time, b.Name(was), b.Name(now))
				}
			}
		}
		near, far, same := pos.Add(cube.Pos{3, 2, -3}), pos.Add(cube.Pos{4, 0, 0}), pos.Add(cube.Pos{1, 0, 0})
		setTime(6000)
		r.SetBlock(pos, 0, open)
		r.SetBlock(near, 0, open)
		r.SetBlock(far, 0, open)
		r.SetBlock(same, 0, closed)
		plants.RandomTick(r, pos, open, 0)
		if !r.HasScheduledTick(near, open) || r.HasScheduledTick(far, open) || r.HasScheduledTick(same, closed) {
			t.Error("the wave must reach those of the old kind within 3 blocks, 2 up or down")
		}
	})
}

// TestPropagulesAndPoplarsGrow counts random ticks and bone meal on them, as measured on BDS 1.26.70.
func TestPropagulesAndPoplarsGrow(t *testing.T) {
	growing(t, func(r *world.Region, plants *farm.Ticker, b *registry.Blocks, _ func(int32)) {
		trees := &grower{}
		plants.SetTrees(trees)
		grass, _ := b.Block(blockname.GrassBlock)
		leaves, _ := b.Block(blockname.MangroveLeaves)
		pos := cube.Pos{8, 200, 8}
		propagule := func(stage int32, hanging uint8) uint32 {
			id, ok := b.StateID(blockname.MangrovePropagule, map[string]any{statename.PropaguleStage: stage, statename.Hanging: hanging})
			if !ok {
				t.Fatal("no propagule", stage, hanging)
			}
			return id
		}
		r.SetBlock(pos.Side(cube.FaceUp), 0, leaves)
		r.SetBlock(pos, 0, propagule(0, 1))
		for stage := int32(1); stage <= 4; stage++ {
			now, _ := r.Block(pos, 0)
			if stage%2 == 0 {
				plants.RandomTick(r, pos, now, 0)
			} else if !plants.Fertilize(r, pos, false, false) {
				t.Error("bone meal was not used on a hanging propagule")
			}
			if now, _ = r.Block(pos, 0); now != propagule(stage, 1) {
				t.Fatalf("stage %d: %v", stage, b.States(now))
			}
		}
		if plants.Fertilize(r, pos, false, false) {
			t.Error("a ripe propagule took bone meal")
		}
		r.SetBlock(pos.Side(cube.FaceUp), 0, b.Air())
		r.SetBlock(pos.Side(cube.FaceDown), 0, grass)

		poplar, _ := b.Block(blockname.PoplarSapling)
		for _, c := range []struct {
			sapling uint32
			feature string
		}{{propagule(0, 0), featurename.RandomMangroveTreeFeature}, {poplar, featurename.SelectPoplarTreeFeature}} {
			trees.feature = ""
			r.SetBlock(pos, 0, c.sapling)
			if !plants.RandomTicks(c.sapling, 0) || !plants.Fertilize(r, pos, true, false) || trees.feature != c.feature {
				t.Errorf("%s grew into %q", b.Name(c.sapling), trees.feature)
			}
		}
	})
}
