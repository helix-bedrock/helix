package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestEntityTargetEffects gives, reads, removes and clears effects on a cow picked as a
// selector target, as /effect does on a mob.
func TestEntityTargetEffects(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	cow := w.Settled(t, entityname.Cow)
	w.Run(func(*world.Region) {
		target := player.TargetEntity(cow.Entity())
		if !target.IsMob() {
			t.Fatal("a cow is not a mob")
		}
		target.GiveEffect(player.ActiveEffect{ID: player.EffectSpeed, Amplifier: 2, Duration: 200})
		if amp, ok := target.Effect(player.EffectSpeed); !ok || amp != 2 {
			t.Errorf("speed after give: %d %v", amp, ok)
		}
		target.GiveEffect(player.ActiveEffect{ID: player.EffectWeakness, Duration: 200})
		target.RemoveEffect(player.EffectSpeed)
		if _, ok := target.Effect(player.EffectSpeed); ok {
			t.Error("speed still active after remove")
		}
		target.ClearEffects()
		if n := len(target.Effects()); n != 0 {
			t.Errorf("%d effects after clear", n)
		}
	})
}
