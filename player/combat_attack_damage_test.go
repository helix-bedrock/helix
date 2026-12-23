package player

import (
	"math"
	"testing"

	"github.com/helix-bedrock/entity/attribute"
)

// Strength and Weakness on attack damage, before and after it became an attribute instance:
// the modifiers they put on the instance leave its value alone (its range is one value), and
// the Attack hooks then give BDS's numbers (research note attributes-modifiers, section 6.2)
// for base 7 and base 1 at amplifiers 0 to 2.
func TestAttackEffectDamage(t *testing.T) {
	defs := map[int32]*Effect{}
	for _, e := range vanillaEffects() {
		defs[e.ID] = &e
	}
	cases := []struct {
		effect int32
		base   float32
		want   [3]float32
	}{
		{EffectStrength, 7, [3]float32{10.1, 14.13, 19.369}},
		{EffectStrength, 1, [3]float32{2.3, 3.99, 6.187}},
		{EffectWeakness, 7, [3]float32{5.1, 3.58, 2.364}},
		{EffectWeakness, 1, [3]float32{0.3, 0, 0}},
	}
	for _, c := range cases {
		def := defs[c.effect]
		for amp := range int32(3) {
			before := def.Attack(amp, c.base)
			a := attribute.New(attrAttackDamageName, c.base, c.base, c.base, false)
			putAttackModifiers(&a, def, amp, true)
			if len(a.Modifiers()) != 1 || a.Value() != c.base {
				t.Fatalf("effect %d amp %d: instance %v with %v, want %v kept", c.effect, amp, a.Value(), a.Modifiers(), c.base)
			}
			after := def.Attack(amp, a.Value())
			if after != before || math.Abs(float64(after-c.want[amp])) > 1e-4 {
				t.Errorf("effect %d base %v amp %d: before %v, after %v, want %v", c.effect, c.base, amp, before, after, c.want[amp])
			}
			putAttackModifiers(&a, def, amp, false)
			if len(a.Modifiers()) != 0 {
				t.Errorf("effect %d: modifier left after removal", c.effect)
			}
		}
	}
	// BDS's amounts on the instance: Strength 1.3 per level (multiply total), Weakness -0.5
	// per level (add).
	a := attribute.New(attrAttackDamageName, 7, 7, 7, false)
	putAttackModifiers(&a, defs[EffectStrength], 1, true)
	putAttackModifiers(&a, defs[EffectWeakness], 2, true)
	if m, _ := a.Modifier(strengthModifierID); m.Amount != 2.6 || m.Operation != attribute.OperationMultiplyTotal || m.Name != "DamageBoost" || m.Saved {
		t.Errorf("strength modifier %+v", m)
	}
	if m, _ := a.Modifier(weaknessModifierID); m.Amount != -1.5 || m.Operation != attribute.OperationAdd || m.Name != "Weakness" || m.Saved {
		t.Errorf("weakness modifier %+v", m)
	}
}
