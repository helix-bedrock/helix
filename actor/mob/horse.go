package mob

import (
	"encoding/json"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/eventname"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/entityname"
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

// containerSize is the number of slots minecraft:inventory gives: its inventory_size, also for a horse
// container no window shows whole (WindowSlots).
func (m *Mob) containerSize() int {
	size := int(max(m.states.Inventory.Size, 0))
	if m.HorseInventory() {
		size = max(size, m.WindowSlots())
	}
	return size
}

// ChestSlots is how many slots the chest of a horse container has, 0 while the mob carries none.
func (m *Mob) ChestSlots() int {
	if !m.HorseInventory() || !m.flags.Has(flagChested) {
		return 0
	}
	inv := m.states.Inventory
	chest := horse.Chest{Size: inv.Size, Strength: m.intData(dataStrength), PerStrength: inv.AdditionalSlotsPerStrength}
	return chest.Slots(len(m.EquipSlots()))
}

// WindowSlots is how many of a horse container's slots its window shows: what it wears and its chest.
func (m *Mob) WindowSlots() int { return len(m.EquipSlots()) + m.ChestSlots() }

// NamedSlots are the slots of a mob's container that a word of /replaceitem names.
type NamedSlots struct {
	// First is the container's slot that slot 0 is, Count how many the command takes, and Last the number it
	// calls the last one: as on BDS a chest's last slot is refused.
	First, Count, Last int
	// Worn is one slot for a piece the mob wears: whatever number comes with it, and only for items it takes.
	Worn bool
}

// The numbers minecraft:equippable gives a saddle's slot and an armour's.
const (
	saddleSlot = 0
	armorSlot  = 1
)

// NamedSlots are the slots a word of /replaceitem names; ok is false for a mob without them.
func (m *Mob) NamedSlots(word string) (s NamedSlots, ok bool) {
	if !m.HasInventory() {
		return s, false
	}
	switch word {
	case commandword.SlotInventory:
		n := len(m.inv.slots)
		return NamedSlots{Count: n, Last: n - 1}, true
	case commandword.SlotChest:
		n := m.ChestSlots()
		return NamedSlots{First: len(m.EquipSlots()), Count: n - 1, Last: n - 1}, m.class.chests
	case commandword.SlotSaddle:
		return m.wornSlot(saddleSlot)
	case commandword.SlotArmor:
		return m.wornSlot(armorSlot)
	}
	return s, false
}

// NamesTack reports that commands know the mob's saddle and armour by slot names of their own. A nautilus wears
// both, but there only its inventory slots name them, as on BDS.
func (m *Mob) NamesTack() bool { return m.class.tack }

// wornSlot is the equip slot with a number.
func (m *Mob) wornSlot(number byte) (NamedSlots, bool) {
	k, ok := horse.Slot(m.EquipSlots(), protocol.ContainerHorseEquip, number)
	return NamedSlots{First: k, Count: 1, Worn: true}, ok && m.class.tack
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

// The skeleton horse trap (behavior.HorseTrapper), as BDS 1.26.70.
const (
	trapHorses = 4
	// trapHurtTime is how long the horses and riders of a trap keep a hurt from pushing them, in ticks.
	trapHurtTime = 60
	// trapPush scales the random push that parts the horses.
	trapPush = 0.5
	// The riders' gear is enchanted at a level from trapLevel plus the special multiplier up to
	// trapLevels.
	trapLevel  = 5
	trapLevels = 17
)

// HorseTrapHooks is what an engine with lightning and enchanted gear implements on its Hooks.
type HorseTrapHooks interface {
	// StrikeHarmless makes lightning at the mob, or at the lightning rod that draws it, which hurts
	// nothing and sets no fire. Runs: Apply.
	StrikeHarmless(m *Mob)
	// TrapGear gives the mob, a rider of a trap, an enchanted iron helmet, if it wears nothing there, and
	// enchants what it holds. level gives the level of each. Runs: Apply.
	TrapGear(level func() int32)
}

// SpringTrap implements behavior.HorseTrapper.
func (m *Mob) SpringTrap(player behavior.ID) { m.do(op{kind: opSpringTrap, id: player}) }

// springTrap is SpringTrap at Apply.
func (m *Mob) springTrap(player behavior.ID) {
	h, ok := m.hooks.(HorseTrapHooks)
	r, rides := m.hooks.(RideHooks)
	if !ok || !rides || m.v.r == nil {
		return
	}
	h.StrikeHarmless(m)
	for range trapHorses {
		horse := r.SpawnRider(m, entityname.SkeletonHorse, eventname.SpringTrap)
		if horse == nil {
			continue
		}
		horse.fromTrap()
		horse.body.Vel.X += m.rnd.NextGaussian() * trapPush
		horse.body.Vel.Z += m.rnd.NextGaussian() * trapPush
		if player != behavior.NoID {
			horse.SetOwner(player)
			horse.SetFlag(behavior.FlagTamed, true)
		}
		if (goalWorld{&m.v}).Peaceful() {
			continue
		}
		if rider := r.SpawnRider(horse, entityname.Skeleton, eventname.SpringTrap); rider != nil {
			rider.fromTrap()
			if g, ok := rider.hooks.(HorseTrapHooks); ok {
				g.TrapGear(m.trapLevel)
			}
			rider.startRiding(horse)
		}
	}
}

// fromTrap marks a mob that came out of a trap: it stays, and is not pushed by its first hurts.
func (m *Mob) fromTrap() {
	m.SetPersistent()
	m.hurtTime = trapHurtTime
}

// trapLevel draws a level for the gear of a trap's rider.
func (m *Mob) trapLevel() int32 {
	level := int32(trapLevel)
	if e, ok := m.rt.Env.(ItemEnv); ok {
		level = int32(e.SpecialMultiplier(m.v.r) + trapLevel)
	}
	if level <= trapLevels {
		level += m.rnd.NextInt(trapLevels + 1 - level)
	}
	return level
}

var _ behavior.HorseTrapper = (*Mob)(nil)
