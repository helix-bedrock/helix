package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/world"
)

// The panda's roll (behavior.Roller), sneeze (behavior.Sneezer) and the item parts of
// snacking (behavior.Snacker). BDS 1.26.60's Panda
// constructor is the only one that adds RollCounterComponent; the panda's tick
// counts it up while it rolls (actor flag 67) and resets it otherwise.

// The panda's synched sit and lie amounts: how far into sitting down (or lying down) the
// client draws it, 0 to 1, and last tick's value.
const (
	dataSitAmount     = protocol.EntityDataKeySittingAmount
	dataSitAmountPrev = protocol.EntityDataKeySittingAmountPrevious
	dataLayAmount     = protocol.EntityDataKeyLayingAmount
	dataLayAmountPrev = protocol.EntityDataKeyLayingAmountPrevious
)

// The panda's sit and lie steps per tick: it goes down by sitStepDown and up by sitStepUp,
// matching BDS.
const (
	sitStepUp   = 0.15
	sitStepDown = 0.19
)

// rollTick is the panda's own tick, matching BDS: it moves the sitting transition along,
// moves the lie amount and keeps the roll counter.
func (m *Mob) rollTick() {
	m.sitTick()
	m.layTick()
	if m.flags.Has(behavior.FlagRolling) {
		m.rollCount++
	} else {
		m.rollCount = 0
	}
}

// sitTick moves the sit amount while the sitting transition flag is set. A sitting panda
// gets up (and stops sitting at 0); one that is not sits down (and sits at 1). The flag
// clears once the amount reaches either end, and the tick after, last tick's amount
// catches up.
func (m *Mob) sitTick() {
	if !m.flags.Has(behavior.FlagTransitionSitting) {
		if m.sitSettled {
			m.sitSettled = false
			m.setData(dataSitAmountPrev, m.floatData(dataSitAmount))
		}
		return
	}
	prev := m.floatData(dataSitAmount)
	m.setData(dataSitAmountPrev, prev)
	var amount float32
	if m.flags.Has(behavior.FlagSitting) {
		amount = min(1, prev-sitStepDown)
		if amount <= 0 {
			m.SetSitting(false)
		}
	} else {
		amount = max(0, prev+sitStepUp)
		if amount >= 1 {
			m.SetSitting(true)
		}
	}
	m.setData(dataSitAmount, amount)
	if c := min(max(amount, 0), 1); c >= 1 || c <= 0 {
		m.SetFlag(behavior.FlagTransitionSitting, false)
		m.sitSettled = true
	}
}

// layTick moves the lie amount towards 1 while the panda lies down and towards 0 otherwise.
func (m *Mob) layTick() {
	prev := m.floatData(dataLayAmount)
	m.setData(dataLayAmountPrev, prev)
	if m.flags.Has(behavior.FlagLayingDown) {
		m.setData(dataLayAmount, min(1, prev+sitStepUp))
	} else {
		m.setData(dataLayAmount, max(0, prev-sitStepDown))
	}
}

// floatData is a float actor data value, 0 while unset.
func (m *Mob) floatData(key int) float32 {
	for _, d := range m.data {
		if d.Key == key {
			v, _ := d.Value.(float32)
			return v
		}
	}
	return 0
}

// RollCounter implements behavior.Roller.
func (m *Mob) RollCounter() (int32, bool) { return m.rollCount, m.class.rolls }

// WalkDirectly implements behavior.Roller: the walker's straight line test with the loose
// block checks.
func (m *Mob) WalkDirectly(from, to behavior.Vec3, sx, sy, sz int32) bool {
	nm := m.navMob()
	return nav.WalkDirectly(pathWorld{&m.v}, &nm, from, to, sx, sy, sz, true)
}

// MakeJump implements behavior.Sneezer: the other mob's jump control jumps, at Apply.
func (m *Mob) MakeJump(a behavior.Actor) { m.do(op{kind: opMakeJump, id: a.ID()}) }

// LevelEventData implements behavior.Sneezer: the level event goes out at Apply.
func (m *Mob) LevelEventData(id int32, p behavior.Vec3, data int32) {
	m.do(op{kind: opLevelEventData, n: id, at: p, other: behavior.ID(data)})
}

// DropOwnLoot implements behavior.Sneezer: the table is rolled and dropped at the mob, at
// Apply.
func (m *Mob) DropOwnLoot(table string) {
	m.do(op{kind: opDropLoot, name: table, at: m.Pos(), id: behavior.NoID, n: -1})
}

// HasInventory implements behavior.Snacker: the mob has minecraft:inventory.
func (m *Mob) HasInventory() bool { return m.hasItems && m.items.Inventory != nil }

// SnackInventory implements behavior.Snacker: minecraft:inventory, where giveable puts what
// a player gives the mob.
func (m *Mob) SnackInventory() behavior.Container {
	if !m.HasInventory() {
		return nil
	}
	return &m.inv
}

// TakeOne implements behavior.Snacker: one item comes off the item entity's stack, at Apply,
// where the item entity is read again.
func (m *Mob) TakeOne(a behavior.Actor) {
	if a != nil {
		m.do(op{kind: opTakeOne, id: a.ID()})
	}
}

// takeOne runs a queued TakeOne: the stack loses one, and the item entity goes with its last.
func (m *Mob) takeOne(r *world.Region, id behavior.ID) {
	h, ok := m.hooks.(ItemHooks)
	if !ok {
		return
	}
	a := m.rt.Env.Actor(r, id)
	if it, ok := m.ItemOf(a); ok && !it.Empty() {
		h.SetItemCount(m, id, it.Count-1)
	}
}

// DropInventory implements behavior.Snacker: every stack in minecraft:inventory drops at the
// mob and the slots empty.
func (m *Mob) DropInventory() {
	if !m.HasInventory() {
		return
	}
	for i, it := range m.inv.slots {
		m.DropItem(it)
		m.inv.slots[i] = behavior.Item{}
	}
}

var _ behavior.Snacker = (*Mob)(nil)
