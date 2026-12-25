package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A falling box that is in a trapdoor stands on it at its next move, also with a block right
// above, as BDS: a sticky piston that pulls a trapdoor up through TNT leaves the TNT on it.
func TestFallingBoxLiftsOutOfTrapdoor(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	w.Run(func(r *world.Region) {
		y := regiontest.Surface(r, w.Blocks.Air(), 3, 8) + 3
		w.Set(t, r, cube.Pos{3, y, 8}, blockname.Trapdoor, nil)
		w.Set(t, r, cube.Pos{3, y + 1, 8}, blockname.Stone, nil)
		const half = 0.4
		var m shape.Loose
		m.Loaded() // already in the world, as TNT a piston pulls the trapdoor into
		vel := mgl32.Vec3{0, -player.LooseGravity, 0}
		pos, hitY := w.HostIn.Shapes().Steps(r, mgl32.Vec3{3.5, float32(y) + 0.02 + half, 8.5}, half, &vel, &m)
		if feet := pos[1] - half - float32(y); !hitY || feet < 0.18 || feet > 0.19 {
			t.Errorf("feet %v above the trapdoor's block, on ground %v; want on its top at 0.1825", feet, hitY)
		}
		// Resting on it, it stays.
		vel = mgl32.Vec3{0, -player.LooseGravity, 0}
		again, hitY := w.HostIn.Shapes().Steps(r, pos, half, &vel, &m)
		if !hitY || again[1] < pos[1]-0.002 || again[1] > pos[1]+0.002 {
			t.Errorf("resting moved it from %v to %v, on ground %v", pos[1], again[1], hitY)
		}
	})
}
