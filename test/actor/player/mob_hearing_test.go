package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestWardenHears hurts a cow near a warden: the noise takes a tick a block to the warden, makes it
// angry at the cow, and sends it to look where the cow stood.
func TestWardenHears(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	var warden, cow *player.Mob
	w.Run(func(r *world.Region) {
		warden, _ = w.Host.SpawnMob(r, entityname.Warden, mgl32.Vec3{2.5, 0, 2.5}, 0)
		cow, _ = w.Host.SpawnMob(r, entityname.Cow, mgl32.Vec3{8.5, 0, 2.5}, 0)
	})
	if warden == nil || cow == nil {
		t.Fatal("no warden or no cow")
	}
	w.WaitTicks(t, 2)
	w.Run(func(*world.Region) {
		cow.TakeDamage(1, player.DamageSource{Cause: player.DamageFire})
	})
	var angry []state.Nuisance
	w.Wait(t, func(*world.Region) bool {
		angry, _ = playertest.Mob(warden).Brain.AngerNuisances()
		return len(angry) > 0
	})
	w.Run(func(*world.Region) {
		m := playertest.Mob(warden).Brain
		if angry[0].ID != playertest.Mob(cow).Brain.ID() {
			t.Errorf("angry at %d, want the cow", angry[0].ID)
		}
		if at, ok := m.Suspicion(); !ok || at == (behavior.Pos{}) {
			t.Errorf("looks nowhere for the noise: %v, %v", at, ok)
		}
	})
}
