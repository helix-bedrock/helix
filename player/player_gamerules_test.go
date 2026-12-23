package player

import "testing"

// TestSpares checks which damage each game rule keeps off players.
func TestSpares(t *testing.T) {
	s := testPlayer(t).s
	r := s.ruleSet.Load()
	for _, c := range []struct {
		rule  *bool
		cause DamageCause
	}{
		{&r.DrowningDamage, DamageDrowning}, {&r.DrowningDamage, DamageSuffocation},
		{&r.FallDamage, DamageFall}, {&r.FallDamage, causeStalagmite},
		{&r.FireDamage, DamageFire}, {&r.FireDamage, DamageLava}, {&r.FireDamage, DamageMagma},
		{&r.FreezeDamage, DamageFreezing},
	} {
		if s.spares(c.cause) {
			t.Errorf("cause %d spared with every rule on", c.cause)
		}
		*c.rule = false
		if !s.spares(c.cause) || s.spares(DamageEntityAttack) {
			t.Errorf("cause %d not spared alone with its rule off", c.cause)
		}
		*c.rule = true
	}
}
