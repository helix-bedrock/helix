package mob

import (
	"encoding/json"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/actor/mob/horse"
)

// The inventory of a mob whose minecraft:inventory has container_type "horse"; actor/mob/horse says
// how it is laid out. Changing an equip slot runs the slot's on_equip when the new stack is one of its
// accepted_items and on_unequip otherwise, so a saddle saddles a horse.

// The container actor data: type, base size and slots per strength (InventoryComponent),
// and minecraft:strength's value and maximum.
const (
	dataContainerType   = protocol.EntityDataKeyContainerType
	dataContainerSize   = protocol.EntityDataKeyContainerSize
	dataContainerStride = protocol.EntityDataKeyContainerStrengthModifier
	dataStrength        = protocol.EntityDataKeyStrength
	dataStrengthMax     = protocol.EntityDataKeyStrengthMax
)

// flagChested is the chested actor flag (minecraft:is_chested).
const flagChested = protocol.EntityDataFlagChested

// readStrength reads minecraft:strength: its value and maximum go to actor data 75 and 76
// when the component is added (or changed), as BDS sets them then. The actor data is the
// strength from then on: a bred llama has no component, only the strength it inherited,
// and losing the component keeps it. A saved value wins (SetIntData). Runs: rebuild.
func (m *Mob) readStrength(comps definition.Group) {
	raw, ok := comps[attribute.Strength]
	if !ok {
		m.strengthDef = nil
		return
	}
	if string(raw) == string(m.strengthDef) {
		return
	}
	m.strengthDef = raw
	var s struct {
		Value int32 `json:"value"`
		Max   int32 `json:"max"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return
	}
	stateMob{m}.SetIntData(dataStrength, s.Value)
	stateMob{m}.SetIntData(dataStrengthMax, s.Max)
}

// HorseInventory reports a horse container: minecraft:inventory with container_type horse.
func (m *Mob) HorseInventory() bool {
	return m.states != nil && m.states.Inventory != nil && m.states.Inventory.ContainerType == horse.Container
}

// InventoryPrivate reports minecraft:inventory's private: BDS keeps a private inventory
// on death unless the mob is chested.
func (m *Mob) InventoryPrivate() bool {
	return m.states != nil && m.states.Inventory != nil && m.states.Inventory.Private
}

// EquipSlots are minecraft:equippable's slots, nil without it.
func (m *Mob) EquipSlots() []state.EquipSlot {
	if m.states == nil || m.states.Equippable == nil {
		return nil
	}
	return m.states.Equippable.Config().Slots
}

// containerSize is the number of slots minecraft:inventory gives: a horse container's
// equip slots and chest, any other its inventory_size.
func (m *Mob) containerSize() int {
	inv := m.states.Inventory
	if !m.HorseInventory() {
		return int(max(inv.Size, 0))
	}
	equip := len(m.EquipSlots())
	if !m.flags.Has(flagChested) {
		return equip
	}
	chest := horse.Chest{Size: inv.Size, Strength: m.intData(dataStrength), PerStrength: inv.AdditionalSlotsPerStrength}
	return equip + chest.Slots(equip)
}

// showContainer writes the container actor data. Runs: rebuild.
func (m *Mob) showContainer() {
	inv, window := m.states.Inventory, containerTypeNone
	if m.HorseInventory() {
		window = horse.Window
	}
	m.SetFlag(protocol.EntityDataFlagContainerPrivate, inv.Private)
	m.setData(dataContainerType, window)
	m.setData(dataContainerSize, inv.Size)
	m.setData(dataContainerStride, inv.AdditionalSlotsPerStrength)
}

// SetInventorySlot puts a stack in an inventory slot, running the equip slot's events when
// the slot is one. Runs: the mob's region, outside its think.
func (m *Mob) SetInventorySlot(k int, it behavior.Item) {
	if m.items.Inventory == nil || k < 0 || k >= len(m.inv.slots) {
		return
	}
	m.inv.SetSlot(k, it)
	m.equipChanged(k, it)
}

// equipChanged runs an equip slot's on_equip or on_unequip for the stack now in it.
func (m *Mob) equipChanged(k int, it behavior.Item) {
	if k >= len(m.EquipSlots()) || m.stateEnv.Self == nil {
		return
	}
	m.states.Equippable.Equipped(&m.stateEnv, k, !it.Empty() && m.EquipSlotTakes(k, it.Name))
}

// EquipSlotTakes reports that equip slot k takes the item, by its accepted_items.
func (m *Mob) EquipSlotTakes(k int, name string) bool {
	slots := m.EquipSlots()
	if k < 0 || k >= len(slots) {
		return false
	}
	h := HeldItem{Name: name}
	for _, d := range slots[k].AcceptedItems {
		if h.Matches(d) {
			return true
		}
	}
	return false
}
