package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
)

// The mob's side of aquatic_charge_attack (behavior.AquaticCharger).

// DefaultMovementAttribute is the speed of a mob with neither movement attribute.
const DefaultMovementAttribute = 0.1

// InBoat implements behavior.AquaticCharger: a rides a boat.
func (m *Mob) InBoat(a behavior.Actor) bool {
	if a == nil {
		return false
	}
	v := a.Vehicle()
	if v == behavior.NoID || m.v.r == nil {
		return false
	}
	b := m.rt.Env.Actor(m.v.r, v)
	if b == nil {
		return false
	}
	return IsBoat(b.Type())
}

// IsBoat reports whether the entity type is a boat, with a chest or without.
func IsBoat(typ string) bool { return typ == entityname.Boat || typ == entityname.ChestBoat }

// WasInWater implements behavior.AquaticCharger: a is in water.
func (m *Mob) WasInWater(a behavior.Actor) bool {
	w, ok := a.(interface{ InWater() bool })
	return ok && w.InWater()
}

// MovementAttribute implements behavior.AquaticCharger: the mob's speed in water, its speed
// on land when it has none, and the default with neither.
func (m *Mob) MovementAttribute() float32 {
	switch {
	case m.underwaterSpeed > 0:
		return m.underwaterSpeed
	case m.speedAttr.Value() > 0:
		return m.speedAttr.Value()
	}
	return DefaultMovementAttribute
}

// markerMountBreathing is minecraft:underwater_mount_breathing.
const markerMountBreathing = "minecraft:underwater_mount_breathing"

// UnderwaterMountBreathing reports minecraft:underwater_mount_breathing: the mob's riders
// lose no air under water.
func (m *Mob) UnderwaterMountBreathing() bool { return m.marker(markerMountBreathing) }

// guardian_attack's hooks (behavior.GuardianAttacker). BDS 1.26.60's elder guardian factory
// makes a Guardian and turns on actor flag 33 (elder); Guardian's save writes it
// as Elder and its load reads it back.

// GuardianHooks is what an engine that runs guardian_attack implements on its Hooks.
type GuardianHooks interface {
	// HurtBy hurts the entity with the cause from the mob, its hurt time skipped when
	// ignoreCooldown is set. It runs in the mob's Apply.
	HurtBy(m *Mob, target behavior.ID, cause int, damage float32, ignoreCooldown bool)
}

// markElder sets the elder flag on a mob BDS's factory makes elder.
func (m *Mob) markElder(definition.InitMethod) { m.flags.Set(behavior.FlagElder, true) }

// AttackDamage implements behavior.GuardianAttacker: the attack component's damage range.
func (m *Mob) AttackDamage() (lo, hi float32, ok bool) {
	return m.attackMin, m.attack.Value(), m.hasAttack
}

// MeleeDamage is the damage a melee hit deals: the top of the attack range.
func (m *Mob) MeleeDamage() float32 { return m.attack.Value() }

// HurtBy implements behavior.GuardianAttacker: the hit lands at Apply.
func (m *Mob) HurtBy(a behavior.Actor, cause int, damage float32, ignoreCooldown bool) {
	var skip behavior.ID
	if ignoreCooldown {
		skip = 1
	}
	m.do(op{kind: opHurtBy, id: a.ID(), n: int32(cause), amount: damage, other: skip}) //nolint:gosec // causes are small
}

// EntityEvent implements behavior.GuardianAttacker.
func (m *Mob) EntityEvent(id int) { m.do(op{kind: opActorEvent, n: int32(id)}) } //nolint:gosec // event IDs are small

// ResetAttack implements behavior.GuardianAttacker. Helix keeps no attack timer of its own;
// the beam the client draws follows the target, which the goal clears.
func (m *Mob) ResetAttack() {}

// A guardian out of water, as BDS's guardian step before its AI.
const (
	// guardianFlopUp is the share of its jump a guardian on dry ground throws itself up by,
	// guardianFlopSide how far sideways at most.
	guardianFlopUp   = 0.5
	guardianFlopSide = 0.4
)

// IsGuardian reports whether the entity type is a guardian or an elder guardian.
func IsGuardian(typ string) bool { return classOf(typ).guardian }

// isGuardian reports a guardian or an elder guardian.
func (m *Mob) isGuardian() bool { return m.class.guardian }

// guardianPreStep is a guardian's step before its AI: with a target its body turns to where
// its head looks; with none, on the ground and out of water, it flops up and to a random
// side, facing a random way.
func (m *Mob) guardianPreStep() {
	if m.v.r == nil || m.Dead() {
		return
	}
	if m.target != behavior.NoID {
		m.yaw = m.headYaw
		return
	}
	b := &m.body
	if !b.OnGround || b.WasInWater {
		return
	}
	m.flopAbout()
}
