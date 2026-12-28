package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSpawnerRunsForCreative checks which players a monster spawner works for: one in creative as well as
// one in survival, measured on Bedrock 1.26.70, but no spectator.
func TestSpawnerRunsForCreative(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		mode int32
		runs bool
	}{{"survival", player.GameModeSurvival, true}, {"creative", player.GameModeCreative, true}, {"spectator", player.GameModeSpectator, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := playertest.OpenFloor(t)
			feet := w.Player.Entity().Position()
			pos := cube.Pos{int(feet[0]) + 3, int(feet[1]), int(feet[2]) + 3}
			w.Run(func(r *world.Region) {
				*w.In.GameMode = c.mode
				w.Set(t, r, pos, blockname.MobSpawner, nil)
				be, _ := r.BlockEntity(pos)
				sp, ok := be.(*player.MobSpawner)
				if !ok {
					t.Fatalf("a spawner has the block entity %T", be)
				}
				sp.SetEntity(r, pos, entityname.Minecart)
			})
			// Past the first delay of 20 ticks.
			w.WaitTicks(t, 60)
			made := 0
			w.Run(func(r *world.Region) {
				for _, e := range r.AppendEntities(nil) {
					if _, ok := e.Owner().(*player.Minecart); ok {
						made++
					}
				}
			})
			if made > 0 != c.runs {
				t.Errorf("%d minecarts made, want some: %v", made, c.runs)
			}
		})
	}
}
