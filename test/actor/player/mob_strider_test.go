package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestStriderLeavesLava walks a strider out of a lava pool whose bank is level with the lava block. The
// pool is well above y -1, which rise_to_liquid_level takes for the surface of a mob it finds none for.
func TestStriderLeavesLava(t *testing.T) {
	const bank, far, middle, level = 8, 15, 6, playertest.FloorY + 10
	w := playertest.OpenFloor(t)
	o := w.Settled(t, entityname.Strider)
	b := playertest.Mob(o).Brain
	w.Run(func(r *world.Region) {
		for x := bank - 6; x <= far; x++ {
			for z := middle - 4; z < middle+6; z++ {
				top := blockname.Stone
				if x >= bank && x < far && z > middle-4 && z < middle+5 {
					top = blockname.Lava
				}
				w.Set(t, r, cube.Pos{x, level - 1, z}, blockname.Stone, nil)
				w.Set(t, r, cube.Pos{x, level, z}, top, nil)
			}
		}
		o.Teleport(mgl32.Vec3{bank + 2.5, level + 0.5, middle + 0.5})
	})
	w.Wait(t, func(*world.Region) bool {
		b.Nav().MoveTo(behavior.Vec3{X: bank - 2.5, Y: level + 1, Z: middle + 0.5}, 1.2)
		body := b.Body()
		return body.Pos.X < bank-1 && body.OnGround
	})
}
