package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestDamageRoll checks each hit of a zoglin takes another amount, within the damage its file gives.
func TestDamageRoll(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	hoglin := w.Settled(t, entityname.Hoglin)
	zoglin := playertest.Mob(w.Settled(t, entityname.Zoglin)).Brain
	hit := playertest.Mob(hoglin).Brain
	var lo, hi, before float32
	w.Run(func(*world.Region) { lo, hi, _ = zoglin.AttackDamage(); before = hit.HealthValue() })
	taken := map[float32]bool{}
	w.Wait(t, func(*world.Region) bool {
		now := hit.HealthValue()
		if d := before - now; d > 0 && hit.LastHurtByMob() == zoglin.ID() && now > 0 {
			taken[d] = true
			if d < lo-0.001 || d > hi+0.001 {
				t.Errorf("a hit of %v, want %v to %v", d, lo, hi)
			}
		}
		before = now
		return len(taken) > 1 || hit.Dead() || zoglin.Dead()
	})
	if len(taken) < 2 {
		t.Errorf("hits of %v only", taken)
	}
}
