package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
)

// KnockbackPreset is the knockback the mob's hit gives target, from its
// minecraft:apply_knockback_rules: the first preset whose filter passes, with the mob as
// subject and target as other, as BDS picks it. False when the mob has no rules or no preset
// passes; the hit then gives BDS's default knockback. Runs: the mob's region, in its think.
func (m *Mob) KnockbackPreset(target behavior.ID) (state.KnockbackPreset, bool) {
	if m.states == nil || m.states.KnockbackRules == nil || m.stateEnv.Self == nil || m.v.r == nil {
		return state.KnockbackPreset{}, false
	}
	other := m.rt.Env.Actor(m.v.r, target)
	if other == nil {
		return state.KnockbackPreset{}, false
	}
	return m.states.KnockbackRules.Preset(&m.stateEnv, other)
}
