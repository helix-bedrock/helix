package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/state"
)

// Hurt takes damage from the attacker (NoID for none) with a cause. It applies BDS's hurt
// time: within it only damage above the last hurt counts. It reports the damage dealt.
func (m *Mob) Hurt(amount float32, by behavior.ID, cause int, tick uint64) float32 {
	return m.hurt(amount, by, cause, tick, hurtPlain)
}

// HurtHarmless is a hit that does no damage, as a snowball's or a fishing hook's: the mob is hurt
// all the same, with its hurt time, its triggers and who did it. It reports whether the hit landed.
func (m *Mob) HurtHarmless(by behavior.ID, cause int, tick uint64) bool {
	if m.hurtTime > 0 {
		return false
	}
	m.hurt(0, by, cause, tick, hurtHarmless)
	return m.hurtTime > 0
}

// hurtMode is what a hurt leaves out of BDS's order.
type hurtMode uint8

const (
	// hurtPlain is a hurt with everything.
	hurtPlain hurtMode = iota
	// hurtNoCooldown skips the hurt time.
	hurtNoCooldown
	// hurtHarmless lands with no damage.
	hurtHarmless
)

// HurtIgnoringCooldown is Hurt with the hurt time skipped, as BDS's hurt cooldown bypass
// does for the guardian's magic hit: the damage counts in full and a new hurt
// time starts.
func (m *Mob) HurtIgnoringCooldown(amount float32, by behavior.ID, cause int, tick uint64) float32 {
	return m.hurt(amount, by, cause, tick, hurtNoCooldown)
}

func (m *Mob) hurt(amount float32, by behavior.ID, cause int, tick uint64, mode hurtMode) float32 {
	ignoreCooldown, harmless := mode == hurtNoCooldown, mode == hurtHarmless
	m.hurtSwallowed = false
	if m.Dead() || amount <= 0 && !harmless || m.parrotShielded(cause) || m.inGround(cause) {
		return 0
	}
	if m.class.voidTakes && (cause == CauseVoid || cause == CauseSelfDestruct && amount < m.hp.Value()) {
		m.Remove()
		return 0
	}
	attacker := m.actor(by)
	if m.isDragon() {
		var ok bool
		if amount, ok = m.dragonHurt(amount, cause, attacker); !ok {
			return 0
		}
	}
	amount, ok := m.damageSensed(amount, cause, attacker)
	if !ok || amount <= 0 && !harmless {
		m.traceHurt("hurt stopped by damage sensor", amount, cause)
		return 0
	}
	if h, ok := m.hooks.(HurtingHooks); ok && (m.hurtTime <= 0 || ignoreCooldown || amount > m.lastHurtAmount) {
		if amount, ok = h.Hurting(m, amount, cause, by); !ok || amount <= 0 && !harmless {
			m.traceHurt("hurt refused by the engine", amount, cause)
			return 0
		}
	}
	if own := m.class.hurt; own != nil && own(m, cause, amount, attacker) {
		m.traceHurt("hurt stopped by the mob's own rules", amount, cause)
		return 0
	}
	dealt := amount
	if m.hurtTime > 0 && !ignoreCooldown {
		if amount <= m.lastHurtAmount {
			m.traceHurt("hurt ignored in hurt time", amount, cause)
			m.postGameEvent(gameEventDamage, m.body.Pos)
			m.hurtSwallowed = true
			return 0
		}
		dealt = amount - m.lastHurtAmount
	} else {
		m.hurtTime = hurtTicks
	}
	m.hurtThisTick, m.hurtAt = true, tick
	m.lastHurtAmount = amount
	if h, ok := m.hooks.(ArmorHooks); ok {
		dealt = h.AfterArmor(m, dealt, cause, by)
	}
	m.traceHurt("hurt", dealt, cause)
	before := m.hp.Value()
	m.hp.SetValue(max(m.hp.Value()-dealt, 0))
	m.damageDealt(cause, attacker)
	if own := m.class.hurtEffects; own != nil {
		own(m, dealt)
	}
	m.lastCause = cause
	if by != behavior.NoID {
		m.rememberHurtBy(by, tick)
	}
	m.noActionTime = 0
	m.fire(componentname.OnHurt, attacker)
	if attacker != nil && attacker.IsPlayer() || by != behavior.NoID && by == m.farPlayer {
		m.lastHurtByPlayer = by
		m.playerHitTime = playerHitTicks
		m.fire(componentname.OnHurtByPlayer, attacker)
	}
	if m.dragonDies(attacker, cause) {
		// The dragon's death goal takes over: it keeps 1 health until it reaches the podium.
	} else if m.Dead() {
		m.horseDied()
		m.fire(componentname.OnDeath, attacker)
	}
	m.dragonSatHurt(before)
	if own := m.class.hurtDone; own != nil {
		own(m, attacker, dealt, dealt > 0 || harmless)
	}
	m.postGameEvent(gameEventDamage, m.body.Pos)
	m.snapshot()
	return dealt
}

// rememberHurtBy sets what last hurt the mob, at the tick.
func (m *Mob) rememberHurtBy(by behavior.ID, tick uint64) {
	m.lastHurtBy, m.lastHurtTick = by, tick
	m.lastHurtByTime = lastHurtByTicks
}

// lastHurtByTicks is how long a mob remembers what hurt it: Mob's setLastHurtByMob sets
// mLastHurtByMobTime to 60.
const lastHurtByTicks = 60

// forgetHurtBy matches BDS's last hurt by step: the record goes once its
// time ran out or the attacker is gone or dead, and the time counts down. Hurt by target
// goals read the record, so a mob stops coming back for an attacker it lost. Runs: think.
func (m *Mob) forgetHurtBy() {
	if m.lastHurtBy != behavior.NoID {
		a := m.actor(m.lastHurtBy)
		if m.lastHurtByTime <= 0 || a == nil || !a.Alive() {
			m.lastHurtBy, m.lastHurtByTime = behavior.NoID, 0
		}
	}
	if m.lastHurtByTime > 0 {
		m.lastHurtByTime--
	}
}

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
