package drip_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/drip"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestLightMelts checks at which block light ice and snow layers melt, and how many layers go, as
// measured on BDS with a light block beside them.
func TestLightMelts(t *testing.T) {
	reg := regtest.Vanilla(t)
	tk := drip.NewTicker(reg.Blocks, nil, nil, nil)
	d := regiontest.OpenFlat(t, reg, nil)
	ticket := d.KeepLoaded(world.Radius(0, 0, 0), false)
	t.Cleanup(ticket.Release)
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
		_, ok := r.Block(cube.Pos{8, 0, 8}, 0)
		return ok
	})
	pos := cube.Pos{8, 30, 8}
	for _, c := range []struct {
		block  string
		height int32
		top    string
		light  string
		want   string
		left   int32
	}{
		{blockname.Ice, 0, blockname.Air, blockname.LightBlock11, blockname.Ice, 0},
		{blockname.Ice, 0, blockname.Air, blockname.LightBlock12, blockname.Water, 0},
		{blockname.PackedIce, 0, blockname.Air, blockname.LightBlock15, blockname.PackedIce, 0},
		{blockname.SnowLayer, 7, blockname.Air, blockname.LightBlock12, blockname.SnowLayer, 7},
		{blockname.SnowLayer, 7, blockname.Air, blockname.LightBlock13, blockname.SnowLayer, 6},
		{blockname.SnowLayer, 7, blockname.Air, blockname.LightBlock15, blockname.SnowLayer, 4},
		{blockname.SnowLayer, 2, blockname.Air, blockname.LightBlock15, blockname.Air, 0},
		{blockname.SnowLayer, 7, blockname.Snow, blockname.LightBlock15, blockname.SnowLayer, 7},
		{blockname.SnowLayer, 7, blockname.Stone, blockname.LightBlock15, blockname.SnowLayer, 4},
	} {
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
			regiontest.SetNamed(t, reg.Blocks, r, pos.Side(cube.FaceEast), blockname.Air, nil)
			var states map[string]any
			if c.block == blockname.SnowLayer {
				states = map[string]any{statename.Height: c.height}
			}
			regiontest.SetNamed(t, reg.Blocks, r, pos, c.block, states)
			regiontest.SetNamed(t, reg.Blocks, r, pos.Side(cube.FaceUp), c.top, nil)
			regiontest.SetNamed(t, reg.Blocks, r, pos.Side(cube.FaceEast), c.light, nil)
		})
		regiontest.WaitTicks(t, d, mcdb.ChunkPos{}, 3)
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
			b, _ := r.Block(pos, 0)
			if tk.RandomTicks(b, 0) {
				tk.RandomTick(r, pos, b, 0)
			}
			b, _ = r.Block(pos, 0)
			left, _ := reg.Blocks.States(b)[statename.Height].(int32)
			if reg.Blocks.Name(b) != c.want || left != c.left {
				t.Errorf("%s %d by %s became %s %d (light %d)", c.block, c.height, c.light, reg.Blocks.Name(b), left, r.BlockLight(pos))
			}
		})
	}
}
