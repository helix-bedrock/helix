package player

import (
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/mob"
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
