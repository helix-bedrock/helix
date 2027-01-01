package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A dropped item floats in a water source at the height BDS 1.26.70 keeps it, and sinks to the floor of
// flowing and falling water of any depth, as measured there: flowing water never lifts it.
func TestItemFloatsOnlyInSource(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	fy := float32(y)
	for i, c := range []struct {
		depth           int32
		lowest, highest float32
	}{
		// BDS bobs the bottom of the item between 0.429 and 0.637 above the floor in a source.
		{depth: 0, lowest: 0.42, highest: 0.65},
		{depth: 1}, {depth: 4}, {depth: 7}, {depth: 8},
	} {
		at := cube.Pos{2 + 3*i, y, 2}
		var it *player.ItemActor
		w.Run(func(r *world.Region) {
			for x := at[0] - 1; x <= at[0]+1; x++ {
				for z := at[2] - 1; z <= at[2]+1; z++ {
					for dy := range 3 {
						regiontest.SetNamed(t, w.Blocks, r, cube.Pos{x, y + dy, z}, blockname.Stone, nil)
					}
				}
			}
			regiontest.SetNamed(t, w.Blocks, r, at, blockname.Water, map[string]any{statename.LiquidDepth: c.depth})
			r.SetBlock(cube.Pos{at[0], y + 1, at[2]}, 0, w.Blocks.Air())
			it = w.Host.SpawnItem(r.Dimension(), player.ItemStack{Name: itemname.Emerald, Count: 1},
				mgl32.Vec3{float32(at[0]) + 0.5, fy + 0.5, float32(at[2]) + 0.5}, mgl32.Vec3{})
		})
		lo, hi, ticks := float32(2), float32(-1), 0
		w.Wait(t, func(*world.Region) bool {
			if ticks++; ticks > 100 {
				b := it.Entity().Position()[1] - player.ItemHalfSize - fy
				lo, hi = min(lo, b), max(hi, b)
			}
			return ticks >= 200
		})
		w.Run(func(r *world.Region) {
			if m, _ := liquid.MaterialAt(w.Blocks, r, at); m != registry.MaterialWater {
				t.Fatalf("depth %d: the water is gone", c.depth)
			}
		})
		if c.highest == 0 {
			if hi > 0.001 {
				t.Errorf("depth %d: item rose to %v above the floor, want it lying on the floor", c.depth, hi)
			}
			continue
		}
		if lo < c.lowest || hi > c.highest {
			t.Errorf("depth %d: item bobbed between %v and %v above the floor, want within %v and %v", c.depth, lo, hi, c.lowest, c.highest)
		}
	}
}
