package mob

import "github.com/helix-bedrock/entity/behavior"

// Admiring and bartering: minecraft:admire_item and minecraft:barter as entity's
// behavior.Items runs them, for the admire_item and barter goals (piglins). An item reaches
// them by pickup_items or by minecraft:interact's admire and barter hand-overs.
//
// The barter goal throws its loot during the mob's think; the roll and the item entities
// wait for its Apply, where BarterHooks spawns them. The loot rolls with the mob's own
// random, as every mob loot roll in Helix, where BDS uses the level's thread random.

// BarterHooks are the Hooks of mobs that barter. They run in the mob's Apply.
type BarterHooks interface {
	// SpawnBarterLoot rolls the barter table and spawns each item at at, moving at vel,
	// with BDS's barter throw: no pick-up delay and a 5 tick throw time.
	SpawnBarterLoot(m *Mob, table string, at, vel behavior.Vec3)
	// BarterDone tells the player who handed over the item that the mob bartered it:
	// item is the item's name, and targeting reports that the mob's target was that
	// player.
	BarterDone(m *Mob, giver behavior.ID, item string, targeting bool)
}

// buildBarter puts admire_item and barter into the item components. A component the mob
// lost forgets what it held.
func (m *Mob) buildBarter() {
	s := m.states
	if s.Admire != nil {
		m.admireState.Config = *s.Admire
		m.items.Admire = &m.admireState
	} else {
		m.admireState = behavior.AdmireState{Giver: behavior.NoID}
	}
	if s.Barter != nil {
		m.barterState.Config = *s.Barter
		m.items.Barter = &m.barterState
	} else {
		m.barterState = behavior.BarterState{Giver: behavior.NoID}
	}
}

// StartAdmiring is minecraft:interact's admire hand-over: the mob admires one of the item,
// the player as its giver. Run it from the player's interaction.
func (m *Mob) StartAdmiring(it behavior.Item, giver behavior.ID) {
	if m.hasItems {
		m.items.StartAdmiring(it, giver)
	}
}

// StartBarter is minecraft:interact's barter hand-over of the named item. Run it from the
// player's interaction.
func (m *Mob) StartBarter(giver behavior.ID, item string) {
	if m.hasItems {
		m.items.StartBarter(giver, item)
	}
}

// --- behavior.Admirer ---

// AdmireCooldown is admire_item's cooldown_after_being_attacked in seconds.
func (m *Mob) AdmireCooldown() (int32, bool) {
	if !m.hasItems {
		return 0, false
	}
	return m.items.AdmireCooldown()
}

// AdmiredItem is the item being admired.
func (m *Mob) AdmiredItem() behavior.Item { return m.items.AdmiredItem() }

// AdmireEnd is the tick the admiring ends.
func (m *Mob) AdmireEnd() uint64 { return m.items.AdmireEnd() }

// EndAdmiring clears admire_item.
func (m *Mob) EndAdmiring() { m.items.EndAdmiring() }

// KeepAdmired puts the admired item in the inventory when the shareables store it.
func (m *Mob) KeepAdmired(it behavior.Item) {
	if m.hasItems {
		m.items.KeepAdmired(it)
	}
}

// --- behavior.Barterer ---

// BarterPending reports an item handed over to barter for.
func (m *Mob) BarterPending() bool { return m.hasItems && m.items.BarterPending() }

// ClearBarter clears the hand-over.
func (m *Mob) ClearBarter() { m.items.ClearBarter() }

// BarterCooldown is barter's cooldown_after_being_attacked in seconds.
func (m *Mob) BarterCooldown() int32 { return m.items.BarterCooldown() }

// barterRoll marks the item BarterLoot gives: its roll waits for Apply.
type barterRoll struct{ table string }

// BarterLoot is the barter table's roll, one item standing for the whole roll, which
// SpawnItem queues for Apply. Nil without a table.
func (m *Mob) BarterLoot() []behavior.Item {
	if m.items.Barter == nil || m.items.Barter.Config.Table == "" {
		return nil
	}
	m.barterLoot[0] = behavior.Item{Count: 1, Data: barterRoll{m.items.Barter.Config.Table}}
	return m.barterLoot[:]
}

// SpawnItem queues the barter roll's items at p, moving at vel.
func (m *Mob) SpawnItem(it behavior.Item, p, vel behavior.Vec3) {
	if r, ok := it.Data.(barterRoll); ok {
		m.do(op{kind: opBarterLoot, name: r.table, at: p, dir: vel})
	}
}

// BarterDone queues the barter event for the player who handed the item over.
func (m *Mob) BarterDone() {
	giver, item := m.items.BarterGiver()
	if giver == behavior.NoID {
		return
	}
	var targeting int32
	if m.Target() == giver {
		targeting = 1
	}
	m.do(op{kind: opBarterDone, id: giver, name: item, n: targeting})
}

// runBarterOp runs a barter op at Apply.
func (m *Mob) runBarterOp(o *op) {
	h, ok := m.hooks.(BarterHooks)
	if !ok {
		return
	}
	switch o.kind {
	case opBarterLoot:
		h.SpawnBarterLoot(m, o.name, o.at, o.dir)
	case opBarterDone:
		h.BarterDone(m, o.id, o.name, o.n != 0)
	}
}

var (
	_ behavior.Admirer  = (*Mob)(nil)
	_ behavior.Barterer = (*Mob)(nil)
)
