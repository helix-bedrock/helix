package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// TestInstantDamageSource checks that a thrown potion's instant damage is dealt by its thrower,
// so that a kill is the thrower's, and that nothing of the thrower is kept after it.
func TestInstantDamageSource(t *testing.T) {
	t.Parallel()
	p, d := chargeScene(t, func(*Setup) {})
	o := spawnSettled(t, p, d, "minecraft:cow")
	onRegion(d, func(*world.Region) {
		o.takeInstant(EffectInstantDamage, 0, 1, (&Projectile{owner: p}).source())
		if o.lastPlayer != p || o.effectBy != (DamageSource{}) {
			t.Errorf("hurt by %v, kept %+v", o.lastPlayer, o.effectBy)
		}
	})
	var got DamageSource
	hurt := p.s.game.sys.Hurt
	p.s.game.sys.Hurt = func(_ *Player, _ float32, src DamageSource) bool { got = src; return true }
	defer func() { p.s.game.sys.Hurt = hurt }()
	onRegion(d, func(*world.Region) {
		for _, by := range []*Player{p, nil} {
			p.takeInstant(EffectInstantDamage, 0, 1, (&Projectile{owner: by}).source())
			if got.Cause != DamageMagic || got.Attacker != by {
				t.Errorf("source %+v, want magic by %v", got, by)
			}
		}
	})
}
