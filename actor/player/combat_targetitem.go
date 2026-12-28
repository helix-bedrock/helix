package player

import (
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/command"
)

// TargetHeld is the item a command's target has in its main hand, empty for one that holds
// nothing. Runs: the target's region.
func TargetHeld(t command.Target) ItemStack {
	switch t := t.(type) {
	case *Player:
		return t.Held()
	case EntityTarget:
		if m, ok := t.e.Owner().(*Mob); ok {
			return m.items.stacks[mob.EquipMainhand]
		}
	}
	return ItemStack{}
}

// SetTargetHeld puts an item in the main hand of a command's target and shows it; false for
// one with no hand. Runs: the target's region.
func SetTargetHeld(t command.Target, it ItemStack) bool {
	switch t := t.(type) {
	case *Player:
		return t.Inventory().SetItem(int(t.inventory.held), it)
	case EntityTarget:
		if m, ok := t.e.Owner().(*Mob); ok {
			m.setItem(mob.EquipMainhand, it)
			m.sendEquipment()
			return true
		}
	}
	return false
}

// TargetSlot is an equipment slot any command target has, in the order mobs keep them.
type TargetSlot int

// The equipment slots of a command target.
const (
	TargetMainhand TargetSlot = mob.EquipMainhand
	TargetOffhand  TargetSlot = mob.EquipOffhand
	TargetHead     TargetSlot = mob.EquipHead
	TargetChest    TargetSlot = mob.EquipChest
	TargetLegs     TargetSlot = mob.EquipLegs
	TargetFeet     TargetSlot = mob.EquipFeet
	TargetBody     TargetSlot = mob.EquipBody
)

// TargetEquipment is what a command's target has in an equipment slot, empty for one that
// wears nothing. Runs: the target's region.
func TargetEquipment(t command.Target, slot TargetSlot) ItemStack {
	switch t := t.(type) {
	case *Player:
		inv, i := t.equipmentSlot(slot)
		return inv.Item(i)
	case EntityTarget:
		if m, ok := t.e.Owner().(*Mob); ok {
			return m.items.stacks[slot]
		}
	}
	return ItemStack{}
}

// SetTargetEquipment puts an item in an equipment slot of a command's target and shows it, any
// item in any slot. An entity that wears nothing is left alone. Runs: the target's region.
func SetTargetEquipment(t command.Target, slot TargetSlot, it ItemStack) {
	switch t := t.(type) {
	case *Player:
		inv, i := t.equipmentSlot(slot)
		inv.SetItem(i, it)
	case EntityTarget:
		if m, ok := t.e.Owner().(*Mob); ok {
			m.wearItem(int(slot), it)
			m.sendEquipment()
		}
	}
}

// MobSlots are the slots of its own container a word of /replaceitem names on a mob; ok is false for a mob
// without them and for anything else. Runs: the target's region.
func (t EntityTarget) MobSlots(word string) (s mob.NamedSlots, ok bool) {
	if m, is := t.e.Owner().(*Mob); is {
		return m.m.NamedSlots(word)
	}
	return s, false
}

// MobItem is what a mob has in slot k of its own container. Runs: the target's region.
func (t EntityTarget) MobItem(k int) ItemStack {
	return realStack(t.e.Owner().(*Mob).m.Inventory()[k])
}

// SetMobItem puts an item in slot k of a mob's own container; one it wears must be an item the mob takes
// there, else nothing changes. Runs: the target's region.
func (t EntityTarget) SetMobItem(k int, it ItemStack, worn bool) {
	m := t.e.Owner().(*Mob)
	if worn && !it.Empty() && !m.m.EquipSlotTakes(k, it.Name) {
		return
	}
	m.setInventorySlot(k, mobItem(it))
}

// equipmentSlot is where a player keeps an equipment slot: which of its inventories, and the
// slot there.
func (p *Player) equipmentSlot(slot TargetSlot) (*Inventory, int) {
	switch slot {
	case TargetMainhand:
		return p.Inventory(), int(p.inventory.held)
	case TargetOffhand:
		return p.Offhand(), 0
	}
	return p.Armour(), int(slot - TargetHead)
}
