package mob

import (
	"github.com/helix-bedrock/entity/behavior"
)

// Hurt takes damage from the attacker (NoID for none) with a cause. It applies BDS's hurt
// time: within it only damage above the last hurt counts. It reports the damage dealt.
func (m *Mob) Hurt(amount float32, by behavior.ID, cause int, tick uint64) float32 {
	return m.hurt(amount, by, cause, tick, false)
}

// HurtIgnoringCooldown is Hurt with the hurt time skipped, as BDS's hurt cooldown bypass
// does for the guardian's magic hit: the damage counts in full and a new hurt
// time starts.
func (m *Mob) HurtIgnoringCooldown(amount float32, by behavior.ID, cause int, tick uint64) float32 {
	return m.hurt(amount, by, cause, tick, true)
}

func (m *Mob) hurt(amount float32, by behavior.ID, cause int, tick uint64, ignoreCooldown bool) float32 {
	if m.Dead() || amount <= 0 || m.parrotShielded(cause) {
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
	if !ok || amount <= 0 {
		m.traceHurt("hurt stopped by damage sensor", amount, cause)
		return 0
	}
	if h, ok := m.hooks.(HurtingHooks); ok && (m.hurtTime <= 0 || ignoreCooldown || amount > m.lastHurtAmount) {
		if amount, ok = h.Hurting(m, amount, cause, by); !ok || amount <= 0 {
			m.traceHurt("hurt refused by the engine", amount, cause)
			return 0
		}
	}
	if m.shulkerHurt(cause) {
		m.traceHurt("hurt stopped by the shulker", amount, cause)
		return 0
	}
	m.endermanHurt(amount, attacker)
	m.batHurt()
	dealt := amount
	if m.hurtTime > 0 && !ignoreCooldown {
		if amount <= m.lastHurtAmount {
			m.traceHurt("hurt ignored in hurt time", amount, cause)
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
	m.endermanHurtEffects(dealt)
	m.shulkerHurtEffects()
	m.lastCause = cause
	if by != behavior.NoID {
		m.lastHurtBy, m.lastHurtTick = by, tick
		m.lastHurtByTime = lastHurtByTicks
	}
	m.noActionTime = 0
	m.fire(onHurt, attacker)
	if attacker != nil && attacker.IsPlayer() {
		m.lastHurtByPlayer = attacker.ID()
		m.playerHitTime = playerHitTicks
		m.fire(onHurtByPlayer, attacker)
	}
	if m.dragonDies(attacker, cause) {
		// The dragon's death goal takes over: it keeps 1 health until it reaches the podium.
	} else if m.Dead() {
		m.horseDied()
		m.fire(onDeath, attacker)
	}
	m.dragonSatHurt(before)
	m.wolfHurt(attacker, dealt)
	m.snapshot()
	return dealt
}
