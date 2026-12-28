package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/move"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/actor/mob/fish"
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

// UnderwaterMountBreathing reports minecraft:underwater_mount_breathing: the mob's riders
// lose no air under water.
func (m *Mob) UnderwaterMountBreathing() bool {
	return m.marker(componentname.UnderwaterMountBreathing)
}

// guardian_attack's hooks (behavior.GuardianAttacker). BDS 1.26.60's elder guardian factory
// makes a Guardian and turns on actor flag 33 (elder); Guardian's save writes it
// as Elder and its load reads it back.

// GuardianHooks is what an engine that runs guardian_attack implements on its Hooks.
type GuardianHooks interface {
	// HurtBy hurts the entity with the cause from the mob. It runs in the mob's Apply.
	HurtBy(m *Mob, target behavior.ID, cause int, damage float32)
}

// markElder sets the elder flag on a mob BDS's factory makes elder.
func (m *Mob) markElder(definition.InitMethod) { m.flags.Set(behavior.FlagElder, true) }

// AttackDamage implements behavior.GuardianAttacker: the attack component's damage range.
func (m *Mob) AttackDamage() (lo, hi float32, ok bool) {
	return m.attack.DefaultMin(), m.attack.DefaultMax(), m.hasAttack
}

// MeleeDamage is the damage a melee hit deals, what the last swing rolled.
func (m *Mob) MeleeDamage() float32 { return m.attack.Value() }

// rollDamage rolls a swing's damage in the attack component's range: any number, or a whole one for a
// mob whose class says so.
func (m *Mob) rollDamage() {
	lo, hi, ok := m.AttackDamage()
	switch {
	case !ok:
	case m.class.wholeDamage:
		m.attack.SetBase(lo + float32(m.rnd.NextInt(int32(hi-lo)+1)))
	default:
		m.attack.SetBase(lo + m.rnd.NextFloat()*(hi-lo))
	}
}

// HurtBy implements behavior.GuardianAttacker: the hit lands at Apply.
func (m *Mob) HurtBy(a behavior.Actor, cause int, damage float32) {
	m.do(op{kind: opHurtBy, id: a.ID(), n: int32(cause), amount: damage}) //nolint:gosec // causes are small
}

// EntityEvent implements behavior.GuardianAttacker.
func (m *Mob) EntityEvent(id int) { m.do(op{kind: opActorEvent, n: int32(id)}) } //nolint:gosec // event IDs are small

// ResetAttack implements behavior.GuardianAttacker. Helix keeps no attack timer of its own;
// the beam the client draws follows the target, which the goal clears.
func (m *Mob) ResetAttack() {}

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
	if fish.Ashore(b.OnGround, b.WasInWater) {
		m.flopAbout()
	}
}

// flopAbout throws the mob up and to a random side, facing a random way.
func (m *Mob) flopAbout() {
	b := &m.body
	b.Vel, m.yaw = m.class.flop.Throw(b.Vel, b.JumpMultiplier(physWorld{&m.v}), m.v.rnd)
	m.PlaySoundAt(flopSound, m.Pos())
	b.OnGround = false
}

// fishPreStep is a water animal's step before its AI, matching BDS: on land it flops about,
// and with no water a block above its feet it is pulled down, whatever its gravity. BDS counts
// neither squids nor guardians among the water animals.
func (m *Mob) fishPreStep() {
	if m.v.r == nil {
		return
	}
	b := &m.body
	if fish.Ashore(b.OnGround, b.WasInWater) {
		m.flopAbout()
		return
	}
	w := pathWorld{&m.v}
	water := w.Info(w.Liquid(fish.Surface(b.Pos))).Material == path.MaterialWater
	b.Vel.Y = fish.Sink(b.Vel.Y, water, m.HasEffect(behavior.EffectLevitation))
}

// The level sound events played here, by number.
var (
	// flopSound is the flop sound.
	flopSound = soundNumber(packet.SoundEventFlop)
)

const (
	// defaultMaxTurn is max_turn of a control that no definition sets.
	defaultMaxTurn = 30
)

// dolphinControl is the move control navigation sees on a dolphin: one it can ask to leap
// out of the water.
type dolphinControl struct{ m *Mob }

func (c dolphinControl) SetWantedPosition(p path.Vec3, speed float32) {
	c.m.ctl.SetWantedPosition(p, speed)
}

func (c dolphinControl) ClearWanted() { c.m.ctl.ClearWanted() }

// RequestBreach implements nav.Breacher.
func (c dolphinControl) RequestBreach() { c.m.dolphin.Breach = true }

// dolphinWorld is the dolphin control's world.
type dolphinWorld struct{ pathWorld }

func (w dolphinWorld) MaxHeight() int32 { return goalWorld{w.view}.MaxHeight() }

// SteerFloor implements move.WaterWorld.
func (w dolphinWorld) SteerFloor(p path.Pos) bool {
	return w.blocks.Goal(uint32(w.Block(p))).Ground
}

// dolphinMove is movement.dolphin.
func (m *Mob) dolphinMove(b *move.Body) {
	var stop func()
	if m.nv != nil && m.dolphin.Breaching {
		stop = m.stopNav
	}
	move.DolphinMove(dolphinWorld{pathWorld{&m.v}}, b, &m.ctl, &m.dolphin, m.underwaterSpeed, stop)
}

// stopNav stops the mob's navigation.
func (m *Mob) stopNav() {
	nm := m.navMob()
	m.nv.Stop(&nm)
}
