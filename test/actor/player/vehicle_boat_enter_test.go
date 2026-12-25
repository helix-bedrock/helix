package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSummonedBoatLeavesBlocks summons boats in and over a floor and beside a wall, and compares where
// they come to rest with BDS 1.26.70, which pushes them out of the blocks.
func TestSummonedBoatLeavesBlocks(t *testing.T) {
	t.Parallel()
	const floor, slack = 100, 1e-3
	for _, c := range []struct {
		name string
		// up is where it is put over the floor, x and z where in its block it ends.
		up, x, z float32
		wall     bool
	}{
		{"deep", -0.3, 5.7, 5.7, false}, {"half", 0, 5.7, 5.7, false},
		{"shallow", 0.2, 5.5, 5.5, false}, {"on it", 0.375, 5.5, 5.5, false}, {"wall", 0, 5.3, 5.7, true},
	} {
		w := playertest.Open(t, player.Start{Owned: true})
		*w.In.Flush = func() {}
		t.Cleanup(w.Dim.KeepLoaded(world.Radius(0, 0, 3), true).Release)
		stone, _ := w.Blocks.Block(blockname.Obsidian)
		w.Run(func(r *world.Region) {
			for x := range 12 {
				for z := range 12 {
					r.SetBlock(cube.Pos{x, floor - 1, z}, 0, stone)
				}
			}
			for z := 3; c.wall && z <= 7; z++ {
				r.SetBlock(cube.Pos{6, floor, z}, 0, stone)
				r.SetBlock(cube.Pos{6, floor + 1, z}, 0, stone)
			}
			w.Host.Summon(r, entityname.Boat, mgl32.Vec3{5.5, floor + c.up, 5.5}, 0, "", "")
		})
		w.WaitTicks(t, 10)
		w.Run(func(r *world.Region) {
			found := false
			for _, e := range r.AppendEntitiesIn(nil, 0, 0, 12, 12) {
				if _, ok := e.Owner().(*player.Boat); !ok {
					continue
				}
				found = true
				if at, want := e.Position(), (mgl32.Vec3{c.x, floor + vehicle.BoatOffset, c.z}); at.Sub(want).Len() > slack {
					t.Errorf("%s: the boat is at %v, want %v", c.name, at, want)
				}
			}
			if !found {
				t.Errorf("%s: no boat", c.name)
			}
		})
	}
}
