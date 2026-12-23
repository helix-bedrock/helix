package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A falling box that is in a trapdoor stands on it at its next move, also with a block right
// above, as BDS: a sticky piston that pulls a trapdoor up through TNT leaves the TNT on it.
func TestFallingBoxLiftsOutOfTrapdoor(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	onRegion(d, func(r *world.Region) {
		y := surface(r, p.s.reg.Blocks.Air(), 3, 8) + 3
		setNamed(t, p, r, cube.Pos{3, y, 8}, "minecraft:trapdoor", nil)
		setNamed(t, p, r, cube.Pos{3, y + 1, 8}, "minecraft:stone", nil)
		const half = 0.4
		vel := mgl32.Vec3{0, -looseGravity, 0}
		pos, hitY := p.s.shapes().Steps(r, mgl32.Vec3{3.5, float32(y) + 0.02 + half, 8.5}, half, &vel)
		if feet := pos[1] - half - float32(y); !hitY || feet < 0.18 || feet > 0.19 {
			t.Errorf("feet %v above the trapdoor's block, on ground %v; want on its top at 0.1825", feet, hitY)
		}
		// Resting on it, it stays.
		vel = mgl32.Vec3{0, -looseGravity, 0}
		again, hitY := p.s.shapes().Steps(r, pos, half, &vel)
		if !hitY || again[1] < pos[1]-0.002 || again[1] > pos[1]+0.002 {
			t.Errorf("resting moved it from %v to %v, on ground %v", pos[1], again[1], hitY)
		}
	})
}
