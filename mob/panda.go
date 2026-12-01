package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/helix/world"
)

// The panda's roll (behavior.Roller), sneeze (behavior.Sneezer) and the item parts of
// snacking (behavior.Snacker). BDS 1.26.60's Panda
// constructor is the only one that adds RollCounterComponent; the panda's tick
// counts it up while it rolls (actor flag 67) and resets it otherwise.

// typePanda is the type that has a roll counter.
const typePanda = "minecraft:panda"

// rollTick keeps the roll counter.
func (m *Mob) rollTick() {
	if m.typ != typePanda {
		return
	}
	if m.flags.Has(behavior.FlagRolling) {
		m.rollCount++
	} else {
		m.rollCount = 0
	}
}

// RollCounter implements behavior.Roller.
func (m *Mob) RollCounter() (int32, bool) { return m.rollCount, m.typ == typePanda }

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
