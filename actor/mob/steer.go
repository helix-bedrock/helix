package mob

import (
	"math"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/protocol/packet"
)

// Steering a ridden mob with an item, as BDS 1.26.60: controlled_by_player (entity's goal)
// turns and moves a pig or strider where its rider looks while the rider holds one of
// item_controllable's control items, and minecraft:boostable speeds it up for a while when
// the rider uses one of its boost items (a carrot or warped fungus on a stick).

// The mob runs controlled_by_player.
var _ behavior.PlayerControlled = (*Mob)(nil)

// rideAirFriction is the friction controlled_by_player takes for an air block (BDS 1.26.60
// qword).
const rideAirFriction = 0.6

// The facings BDS 1.26.60 compares: the side of the stairs the mob is on, and a
// stairs' facing, 5 minus its weirdo_direction.
const (
	facingNorth      = 2
	facingSouth      = 3
	facingWest       = 4
	facingEast       = 5
	stairsDirections = 4
)

// boostModifier is minecraft:boostable's movement modifier, "Boosting speed boost", on the
// base value, with BDS's UUID; never saved (see Rebuilt).
func boostModifier(amount float32) attribute.Modifier {
	return attribute.Modifier{ID: boostID, Name: "Boosting speed boost", Amount: amount, Operation: attribute.OperationMultiplyBase, Operand: attribute.OperandValue}
}

// boosting is BoostableComponent's state: on while boosted, the ticks so far and in all.
type boosting struct {
	on          bool
	time, total int32
}

// ControlItems implements behavior.PlayerControlled: item_controllable's control_items.
func (m *Mob) ControlItems() ([]string, bool) {
	if m.states == nil || m.states.ItemControllable == nil {
		return nil, false
	}
	return m.states.ItemControllable.ControlItems, true
}

// YawOf implements behavior.PlayerControlled: another actor's yaw.
func (m *Mob) YawOf(id behavior.ID) float32 {
	if m.v.r == nil {
		return 0
	}
	a := m.rt.Env.Actor(m.v.r, id)
	if a == nil {
		return 0
	}
	if y, ok := a.(interface{ Yaw() float32 }); ok {
		return y.Yaw()
	}
	_, yaw := a.HeadRotation()
	return yaw
}

// SetSpeed implements behavior.PlayerControlled: the mob's speed setting, which the travel
// reads.
func (m *Mob) SetSpeed(s float32) { m.speedSetting = s }

// ResetMovement implements behavior.PlayerControlled: the movement attribute is worked out
// again from its base value and modifiers. The attribute already does that whenever either
// changes, so there is nothing left to do.
func (m *Mob) ResetMovement() {}

// RideFriction implements behavior.PlayerControlled: 0.6 for air, else the block's
// friction.
func (m *Mob) RideFriction(p behavior.Pos) float32 {
	b := physWorld{&m.v}.Block(p)
	if b.Air {
		return rideAirFriction
	}
	return b.Friction
}

// MaxAutoStep implements behavior.PlayerControlled: every Helix mob has an auto step.
func (m *Mob) MaxAutoStep() (float32, bool) { return m.body.MaxAutoStep, true }

// MoveRelativeSpeed implements behavior.PlayerControlled.
func (m *Mob) MoveRelativeSpeed() float32 { return m.body.RelativeSpeed(physWorld{&m.v}) }

// WalkThrough implements behavior.PlayerControlled: the block at p
// is stairs, not upside down, that the mob comes at from its low side, so it walks up
// without jumping.
func (m *Mob) WalkThrough(p behavior.Pos) bool {
	st := m.rt.Blocks.reg.States(m.v.block(p, 0))
	dir, ok := st[statename.WeirdoDirection].(int32)
	if !ok || stateSet(st[statename.UpsideDownBit]) || dir < 0 || dir >= stairsDirections {
		return false
	}
	dx := m.body.Pos.X - (float32(p.X) + 0.5)
	dz := m.body.Pos.Z - (float32(p.Z) + 0.5)
	side := facingSouth
	switch {
	case math.Abs(float64(dx)) > math.Abs(float64(dz)) && dx > 0:
		side = facingWest
	case math.Abs(float64(dx)) > math.Abs(float64(dz)):
		side = facingEast
	case dz > 0:
		side = facingNorth
	}
	return facingEast-int(dir) == side
}

// stateSet reports a true bool block state, whichever type the registry keeps it as.
func stateSet(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case uint8:
		return b != 0
	case int32:
		return b != 0
	}
	return false
}

// Boost is a rider using it on the mob, as BDS 1.26.60's boost item use: a mob
// with minecraft:boostable that is not boosting yet, and one of its boost_items matching,
// starts boosting: the boost sound, and the speed modifier until the duration
// runs out. It returns the boost item, whose damage and replace_item the engine applies to
// the used stack. Runs: the region's goroutine, outside the think phase.
func (m *Mob) Boost(it behavior.Item) (state.BoostItem, bool) {
	if m.states == nil || m.states.Boostable == nil || m.boost.on || m.Dead() {
		return state.BoostItem{}, false
	}
	b := m.states.Boostable
	for _, bi := range b.Items {
		if !m.ItemMatches(bi.Item, it) {
			continue
		}
		m.boost = boosting{on: true, total: b.Duration}
		m.PlaySound(soundBoost)
		// BDS adds speed_multiplier times the base on top of the base: 1.35 makes 2.35 times
		// the speed, and sprinting comes on top.
		m.speedAttr.AddModifier(boostModifier(b.SpeedMultiplier))
		return bi, true
	}
	return state.BoostItem{}, false
}

// boostTick matches BDS: once the boost has run its
// duration it ends and the modifier goes; the mob sprints while it lasts. It runs after the goals, so the
// tick after the stick was used moves the mob by the boost alone and the next one sprints.
func (m *Mob) boostTick() {
	if !m.boost.on {
		return
	}
	t := m.boost.time
	if t >= m.boost.total {
		m.boost.on = false
		m.speedAttr.RemoveModifier(boostID)
	}
	m.boost.time = t + 1
	m.SetSprinting(t < m.boost.total)
}

// The level sound events played here, by number.
var (
	// soundBoost is the boost sound.
	soundBoost = soundNumber(packet.SoundEventBoost)
)
