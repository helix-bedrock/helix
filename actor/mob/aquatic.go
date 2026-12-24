package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/move"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol/packet"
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

// The numbers of a water animal out of water.
const (
	surfacePull  = 0.1 // the fall speed gained a tick with no water a block above the feet
	flopTurn     = 360
	flopUp       = 0.5
	flopSide     = 0.2
	tadpoleUp    = 0.8
	tadpoleSide  = 0.1
	surfaceCheck = 1 // how far above the feet that water is looked for
)

// flop is how a mob throws itself about on dry land: up is its share of the mob's jump, side how
// far it goes sideways at most, in blocks a tick.
type flop struct{ up, side float32 }

// flopAbout throws the mob up and to a random side, facing a random way.
func (m *Mob) flopAbout() {
	b, r, f := &m.body, m.v.rnd, m.class.flop
	b.Vel.Y += b.JumpMultiplier(physWorld{&m.v}) * f.up
	b.Vel.X += (r.NextFloat()*2 - 1) * f.side
	b.Vel.Z += (r.NextFloat()*2 - 1) * f.side
	m.yaw = r.NextFloat() * flopTurn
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
	if !b.OnGround || b.WasInWater {
		above := path.Pos{X: floor32(b.Pos.X), Y: floor32(b.Pos.Y + surfaceCheck), Z: floor32(b.Pos.Z)}
		w := pathWorld{&m.v}
		if w.Info(w.Liquid(above)).Material != path.MaterialWater && !m.HasEffect(behavior.EffectLevitation) {
			b.Vel.Y -= surfacePull
		}
		return
	}
	m.flopAbout()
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
