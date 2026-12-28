// Package horse is the container of a horse, donkey, mule, llama or camel, as BDS 1.26.60 lays it out
// for a mob whose minecraft:inventory has the container type "horse". The slots of
// minecraft:equippable come first, in its list's order, then the chest, which is there only while the
// mob is chested. The window shows the first as the container HorseEquip, by each slot's own number,
// and the chest as LevelEntity, by its place in the whole.
//
// API: internal (one mob's own container; actor/mob is the way to a horse).
package horse

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix/game/item"
)

const (
	// Container is the container type minecraft:inventory names for one.
	Container = "horse"
	// Window is that container's type on the wire.
	Window = byte(protocol.ContainerTypeHorse)
	// ChestDropUp is how far above a dead chested mob its chest drops, in blocks.
	ChestDropUp = 1
)

// The keys of the compound that tells a client the equip slots, and of the item descriptors in it.
const (
	keySlots    = "slots"
	keyNumber   = "slotNumber"
	keyItem     = "item"
	keyAccepted = "acceptedItems"
	keySlotItem = "slotItem"
	keyAux      = "Aux"
)

// Chest is what the size of a mob's chest follows from.
type Chest struct {
	// Size is inventory_size, which counts the equip slots too.
	Size int32
	// Strength is the mob's strength, 0 for a mob without one, and PerStrength the slots each point
	// of it gives.
	Strength, PerStrength int32
}

// Slots is how many slots the chest of a chested mob with equip equip slots has: by its strength when
// it has one (a llama), else what the inventory's size leaves (a donkey's 15).
func (c Chest) Slots(equip int) int {
	if c.Strength > 0 {
		return int(max(c.PerStrength*c.Strength, 0))
	}
	return max(int(c.Size)-equip, 0)
}

// Slot is the place in the container of a slot the client names; false for one the mob has not. A
// slot of HorseEquip goes by its number (a llama's carpet is 1), one of LevelEntity is a place already:
// the client adds the equip slots itself.
func Slot(equip []state.EquipSlot, container, slot byte) (int, bool) {
	switch container {
	case protocol.ContainerHorseEquip:
		for i := range equip {
			if equip[i].Slot == int32(slot) {
				return i, true
			}
		}
	case protocol.ContainerLevelEntity:
		if int(slot) >= len(equip) {
			return int(slot), true
		}
	}
	return 0, false
}

// Equipment is the compound that tells a client each equip slot's number, the item it shows and the
// items it takes. named gives the full name of the item a descriptor is for.
func Equipment(equip []state.EquipSlot, named func(d string) string) map[string]any {
	descriptor := func(d string) map[string]any {
		return map[string]any{nbtkey.Name: named(d), keyAux: item.AnyAux}
	}
	slots := make([]any, 0, len(equip))
	for _, s := range equip {
		accepted := make([]any, 0, len(s.AcceptedItems))
		for _, d := range s.AcceptedItems {
			accepted = append(accepted, map[string]any{keySlotItem: descriptor(d)})
		}
		e := map[string]any{keyNumber: s.Slot, keyAccepted: accepted}
		if s.Item != "" {
			e[keyItem] = descriptor(s.Item)
		}
		slots = append(slots, e)
	}
	return map[string]any{keySlots: slots}
}

// The odds a tick of a horse starting to graze and of one healing by Heal, and the longest graze in
// ticks.
const (
	grazeOdds = 300
	healOdds  = 900
	grazeLong = 50
	// Heal is the health a horse gets back at a time.
	Heal = 1
)

// Graze is a horse's own grazing: now and then it lowers its head to the grass it stands on. It eats
// nothing.
type Graze struct{ ticks uint8 }

// Tick runs one tick of a horse that may start to graze, being on grass with no rider, or that walks
// somewhere, which ends it. It reports whether the horse grazes now.
func (g *Graze) Tick(rnd behavior.Random, may, walks bool) bool {
	if g.ticks == 0 {
		if !may || rnd.NextInt(grazeOdds) != 0 {
			return false
		}
	}
	g.ticks++
	if walks || g.ticks > grazeLong {
		g.ticks = 0
	}
	return g.ticks > 0
}

// Heals draws whether a horse heals this tick.
func Heals(rnd behavior.Random) bool { return rnd.NextInt(healOdds) == 0 }
