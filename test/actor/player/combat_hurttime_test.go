package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestStrongerHitStartsHurtTimeAnew hits a villager three times: the second hit is stronger and counts by what it is
// above the first, and starts the hurt time again, so the third, as strong, does nothing though the first hit's
// time is over by then.
func TestStrongerHitStartsHurtTimeAnew(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	villager := w.Settled(t, entityname.Villager)
	src := player.DamageSource{Cause: player.DamageEntityAttack}
	hits := map[int]float32{0: 4, 5: 6, 12: 6}
	var took []float32
	tick, last := 0, int64(-1)
	w.Wait(t, func(r *world.Region) bool {
		if now := r.CurrentTick(); now == last {
			return false
		} else {
			last = now
		}
		if amount, ok := hits[tick]; ok {
			before := villager.Health()
			villager.TakeDamage(amount, src)
			took = append(took, before-villager.Health())
		}
		tick++
		return tick > 12
	})
	if len(took) != 3 || took[0] != 4 || took[1] != 2 || took[2] != 0 {
		t.Errorf("took %v, want [4 2 0]", took)
	}
}
