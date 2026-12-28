package player_test

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestEvokerSeesDye has an evoker cast its spell on a sheep dyed blue, whatever colour it was before, and on no other.
func TestEvokerSeesDye(t *testing.T) {
	t.Parallel()
	const blue, red = 11, 14
	for name, c := range map[string]struct {
		color int32
		casts bool
	}{"blue": {blue, true}, "red": {red, false}} {
		t.Run(name, func(t *testing.T) {
			s := newShearScene(t)
			s.Freeze()
			sheep := s.spawn(t, entityname.Sheep, "spawn_adult", mgl32.Vec3{})
			s.Run(func(*world.Region) { playertest.Mob(sheep).Brain.SetColor(c.color) })
			evoker := s.spawn(t, entityname.EvocationIllager, "", mgl32.Vec3{2, 0, 0})
			s.WaitTicks(t, 3)
			s.Run(func(*world.Region) {
				if casts := slices.Contains(playertest.Mob(evoker).Brain.RunningGoals(nil), componentname.BehaviorSendEvent); casts != c.casts {
					t.Errorf("the evoker casts: %v, want %v", casts, c.casts)
				}
			})
		})
	}
}
