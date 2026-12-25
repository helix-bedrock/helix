package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"

	"github.com/helix-bedrock/helix/world"
)

// The panda's roll (behavior.Roller), sneeze (behavior.Sneezer) and the item parts of
// snacking (behavior.Snacker).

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
func (m *Mob) RollCounter() (int32, bool) { return m.panda.Rolled, m.class.rolls }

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
