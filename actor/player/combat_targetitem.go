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
