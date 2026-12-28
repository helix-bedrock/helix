package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestBornInBlockMiddle checks that a calf starts in the middle of its parent's block.
func TestBornInBlockMiddle(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	cow := w.Settled(t, entityname.Cow)
	w.Run(func(*world.Region) {
		calf := cow.Born(playertest.Mob(cow).Brain, state.Birth{Baby: entityname.Cow, Partner: behavior.NoID, Owner: behavior.NoID, LoveCause: behavior.NoID})
		at := world.BlockAt(cow.Position())
		want := mgl32.Vec3{float32(at[0]), float32(at[1]), float32(at[2])}.Add(mgl32.Vec3{0.5, 0.5, 0.5})
		if calf == nil || calf.Pos() != (behavior.Vec3{X: want[0], Y: want[1], Z: want[2]}) {
			t.Errorf("calf %v of a cow at %v, want one at %v", calf, cow.Position(), want)
		}
	})
}
