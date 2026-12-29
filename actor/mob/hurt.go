package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/state"
)

// Hurt takes damage from the attacker (NoID for none) with a cause. It applies BDS's hurt
// time: within it only damage above the last hurt counts, both after the armour, and every hit that counts starts it
// anew. It reports the damage dealt,
// what absorption took of it included, and whether the hit landed: one whose damage is taken away whole still does, but for a fall.
func (m *Mob) Hurt(amount float32, by behavior.ID, cause int, tick uint64) (dealt float32, landed bool) {
	return m.hurt(amount, by, cause, tick, false)
}

// HurtHarmless is a hit that does no damage, as a snowball's or a fishing hook's: the mob is hurt
// all the same, with its hurt time, its triggers and who did it. It reports whether the hit landed.
func (m *Mob) HurtHarmless(by behavior.ID, cause int, tick uint64) bool {
	_, landed := m.hurt(0, by, cause, tick, false)
	return landed
}

// FallDamage reports the damage causes of a landing: BDS shows nothing of one that does no damage.
func FallDamage(cause int) bool { return cause == CauseFall || cause == CauseStalagmite }

// breathesThrough reports suffocation of a mob that can breathe where it is, which does nothing.
func (m *Mob) breathesThrough(cause int) bool {
	return cause == CauseSuffocation && m.states != nil && m.states.Breathable != nil && m.stateEnv.Self != nil &&
		m.states.Breathable.CanBreathe(m.stateEnv.Self)
}

// HurtIgnoringCooldown is Hurt with the hurt time skipped, as BDS's hurt cooldown bypass
// does for the guardian's magic hit: the damage counts in full and a new hurt
// time starts.
func (m *Mob) HurtIgnoringCooldown(amount float32, by behavior.ID, cause int, tick uint64) (dealt float32, landed bool) {
	return m.hurt(amount, by, cause, tick, true)
}

func (m *Mob) hurt(amount float32, by behavior.ID, cause int, tick uint64, ignoreCooldown bool) (dealt float32, landed bool) {
	m.hurtSwallowed = false
	if m.Dead() || amount < 0 || m.breathesThrough(cause) || m.parrotShielded(cause) || m.inGround(cause) {
		return 0, false
	}
	if m.class.voidTakes && (cause == CauseVoid || cause == CauseSelfDestruct && amount < m.hp.Value()) {
		m.Remove()
		return 0, false
	}
	attacker := m.actor(by)
	if m.isDragon() {
		var ok bool
		if amount, ok = m.dragonHurt(amount, cause, attacker); !ok {
			return 0, false
		}
	}
	amount, ok := m.damageSensed(amount, cause, attacker)
	if !ok {
		m.traceHurt("hurt stopped by damage sensor", amount, cause)
		return 0, false
	}
	if h, ok := m.hooks.(HurtingHooks); ok && (m.hurtTime <= 0 || ignoreCooldown || amount > m.lastHurtAmount) {
		if amount, ok = h.Hurting(m, amount, cause, by); !ok {
			m.traceHurt("hurt refused by the engine", amount, cause)
			return 0, false
		}
	}
	if own := m.class.hurt; own != nil && own(m, cause, amount, attacker) {
		m.traceHurt("hurt stopped by the mob's own rules", amount, cause)
		return 0, false
	}
	armour, _ := m.hooks.(ArmorHooks)
	// hurtTotal is what counts against the next hits in the hurt time: this one with what came before it.
	waits, hurtTotal := m.hurtTime > 0 && !ignoreCooldown, amount
	if waits && amount <= m.lastHurtAmount {
		return m.swallow(amount, cause)
	}
	var absorbed float32
	if armour != nil && armour.TakesWhole(m, amount, cause) {
		absorbed = amount
	} else {
		if armour != nil {
			hurtTotal = armour.Reduced(m, amount, cause, by)
		}
		if hurtTotal <= 0 && FallDamage(cause) {
			m.traceHurt("fall taken away whole", amount, cause)
			return 0, false
		}
		dealt = hurtTotal
		if waits {
			if hurtTotal <= m.lastHurtAmount {
				return m.swallow(amount, cause)
			}
			dealt -= m.lastHurtAmount
		}
		if armour != nil {
			dealt, absorbed = armour.Took(m, amount, dealt, cause)
		}
	}
	m.hurtTime = hurtTicks
	m.hurtThisTick, m.hurtAt = true, tick
	m.lastHurtAmount = hurtTotal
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
		own(m, attacker, dealt)
	}
	m.postGameEvent(gameEventDamage, m.body.Pos)
	m.snapshot()
	return dealt + absorbed, true
}

// swallow ends a hit that does no more than the last one did, in its hurt time: it is only heard.
func (m *Mob) swallow(amount float32, cause int) (dealt float32, landed bool) {
	m.traceHurt("hurt ignored in hurt time", amount, cause)
	m.postGameEvent(gameEventDamage, m.body.Pos)
	m.hurtSwallowed = true
	return 0, false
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

// WallTime counts the ticks a mob or player has had its breathing point in a block that suffocates.
type WallTime uint8

const (
	// wallGrace is how many ticks in a row pass before it hurts.
	wallGrace = 5
	// WallDamage is what each hurt then takes; the hurt time spaces them.
	WallDamage = 2
)

// Tick counts one more tick in a wall, or starts over outside of one. It reports whether being in
// the wall hurts now.
func (w *WallTime) Tick(in bool) bool {
	if !in {
		*w = 0
		return false
	}
	*w = min(*w+1, wallGrace+1)
	return *w > wallGrace
}

// wallTick hurts a mob whose breathing point is in a block.
func (m *Mob) wallTick() {
	if m.v.r == nil || m.Dead() {
		return
	}
	id := m.v.block(blockOf(m.breathing()), 0)
	if m.inWall.Tick(m.rt.Blocks.reg.Properties(id).Suffocates) {
		stateMob{m}.Hurt(CauseSuffocation, WallDamage)
	}
}
