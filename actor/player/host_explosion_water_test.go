package player

import "testing"

// TestProjectileBlastUnderWater: as on BDS, the blast of a projectile (a ghast fireball) that
// blows up in water hurts nobody unless its explode allows it, as lit TNT's does not either;
// out of water it hurts.
func TestProjectileBlastUnderWater(t *testing.T) {
	for _, c := range []struct {
		e          Explosion
		underwater bool
		hurts      bool
	}{
		{Explosion{byProjectile: true, DamageScale: 1}, true, false},
		{Explosion{byProjectile: true, DamageScale: 1, AllowUnderwater: true}, true, true},
		{Explosion{byProjectile: true, DamageScale: 1}, false, true},
		{Explosion{DamageScale: 1}, true, true}, // nothing blew up: a bed, a command's
	} {
		if _, damage := c.e.damageAt(1, 2, c.underwater); (damage > 0) != c.hurts {
			t.Errorf("%+v under water %v: damage %v", c.e, c.underwater, damage)
		}
	}
}
