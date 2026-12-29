package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/itemname"
)

// Equipment: what a mob holds and wears, as the goals and filter tests see it. The engine
// owns the real stacks (enchantments, damage) and tells the mob their names with
// SetEquipment; the mob rolls nothing itself. BDS rolls the definition's
// minecraft:equipment table once, when the mob is created and not when it is loaded

// The equipment slots, BDS's EquipmentSlot order: hands, then armour
// head to feet, then the body slot (horse and wolf armour).
const (
	EquipMainhand = iota
	EquipOffhand
	EquipHead
	EquipChest
	EquipLegs
	EquipFeet
	EquipBody
	EquipSlots
)

// equipSlotNames are the slot names minecraft:equipment's slot_drop_chance uses.
var equipSlotNames = map[string]int{
	"slot.weapon.mainhand": EquipMainhand, "slot.weapon.offhand": EquipOffhand,
	"slot.armor.head": EquipHead, "slot.armor.chest": EquipChest, "slot.armor.legs": EquipLegs,
	"slot.armor.feet": EquipFeet, "slot.armor.body": EquipBody,
}

// EquipSlotByName returns the slot of a slot_drop_chance name.
func EquipSlotByName(name string) (int, bool) {
	s, ok := equipSlotNames[name]
	return s, ok
}

// Equipment is the item in a slot; empty for none or a slot out of range.
func (m *Mob) Equipment(slot int) behavior.Item {
	if slot < 0 || slot >= EquipSlots {
		return behavior.Item{}
	}
	return m.equip[slot]
}

// SetEquipment sets the item in a slot. The engine shows it to players. Runs: Apply or the
// engine's tick of the mob.
func (m *Mob) SetEquipment(slot int, it behavior.Item) {
	if slot >= 0 && slot < EquipSlots {
		m.putEquip(slot, it)
	}
}

// putEquip is every change of what the mob holds or wears: it puts the item in the slot and fires
// the mob's minecraft:on_equipment_changed events when it is another one.
func (m *Mob) putEquip(slot int, it behavior.Item) {
	had := m.equip[slot]
	m.equip[slot] = it
	if slot == EquipMainhand && it.Name != itemname.Crossbow {
		m.charged = false
	}
	if m.states == nil || m.states.EquipmentChanged == nil || m.stateEnv.Self == nil || had.Name == it.Name || had.Empty() && it.Empty() {
		return
	}
	for name, s := range equipSlotNames {
		if s == slot {
			m.states.EquipmentChanged.Changed(&m.stateEnv, name, !it.Empty())
		}
	}
}

// Slot is the item in a hand slot, for the item goals.
func (m *Mob) Slot(slot int) behavior.Item { return m.Equipment(slot) }

// Armor is the item in an armour slot, 0 head to 3 feet and 4 body.
func (m *Mob) Armor(slot int) behavior.Item { return m.Equipment(EquipHead + slot) }

// equipmentCount is how many of the four armour slots hold something, Molang's
// query.equipment_count: what a mob holds in its hands does not count.
func (m *Mob) equipmentCount() int32 {
	n := int32(0)
	for _, it := range m.equip[EquipHead:EquipBody] {
		if !it.Empty() {
			n++
		}
	}
	return n
}

// equipmentNames appends the names of the items in the slots a filter domain names
// (has_equipment, all_slots_empty).
func equipmentNames(equip *[EquipSlots]behavior.Item, domain string, dst []string) []string {
	var buf [EquipSlots]int
	for _, k := range equipmentSlots(domain, buf[:0]) {
		if it := equip[k]; !it.Empty() {
			dst = append(dst, it.Name)
		}
	}
	return dst
}

// equipmentSlots are the equipment slots a filter domain names.
func equipmentSlots(domain string, dst []int) []int {
	switch domain {
	case filtername.DomainHand:
		return append(dst, EquipMainhand, EquipOffhand)
	case filtername.DomainMainHand, filtername.DomainInteractionHand:
		return append(dst, EquipMainhand)
	case filtername.DomainOffhand:
		return append(dst, EquipOffhand)
	case filtername.DomainHead:
		return append(dst, EquipHead)
	case filtername.DomainTorso:
		return append(dst, EquipChest)
	case filtername.DomainLeg:
		return append(dst, EquipLegs)
	case filtername.DomainFeet:
		return append(dst, EquipFeet)
	case filtername.DomainBody:
		return append(dst, EquipBody)
	case filtername.DomainInventory:
		// The minecraft:inventory slots, which callers read on their own.
		return dst
	case filtername.DomainArmor:
		// The body slot counts as armour: wolf.json's interactions test wolf armour with
		// the armor domain.
		return append(dst, EquipHead, EquipChest, EquipLegs, EquipFeet, EquipBody)
	}
	return append(dst, EquipMainhand, EquipOffhand, EquipHead, EquipChest, EquipLegs, EquipFeet, EquipBody)
}

// EquipmentTable is the definition's minecraft:equipment, for the engine to roll when the
// mob is created. ready is false until the mob has read its components (its first tick).
func (m *Mob) EquipmentTable() (cfg *state.EquipmentConfig, ready bool) {
	if m.states == nil {
		return nil, false
	}
	return m.states.Equipment, true
}

// LootTable is the definition's minecraft:loot table, empty for none.
func (m *Mob) LootTable() string {
	if m.states == nil || m.states.Loot == nil {
		return ""
	}
	return m.states.Loot.Table
}

// DeathExperience is experience_reward's on_death; 0 without one.
func (m *Mob) DeathExperience() int32 {
	if m.states == nil || m.states.ExperienceReward == nil {
		return 0
	}
	return m.rewardSum(m.states.ExperienceReward.OnDeath)
}

// DeathExperienceAsPlayerKill is DeathExperience worked out as if a player had just hurt the
// mob, whatever killed it: a sculk catalyst's charge, as BDS (the last-hit-by-player time started
// anew for the reckoning, then put back).
func (m *Mob) DeathExperienceAsPlayerKill() int32 {
	saved := m.playerHitTime
	m.playerHitTime = playerHitTicks
	xp := m.DeathExperience()
	m.playerHitTime = saved
	return xp
}

// LastHitByPlayer reports a player hurt the mob in the last playerHitTicks (BDS's
// last-hurt-by-player time), which death loot and experience ask.
func (m *Mob) LastHitByPlayer() bool { return m.playerHitTime > 0 }

// SetFarPlayer says that the next hurts by id are a player's, though the mob's world finds no actor of that ID: its
// arrow landed after it went to another region. The player gets the credit as one nearby. NoID ends it.
func (m *Mob) SetFarPlayer(id behavior.ID) { m.farPlayer = id }

// Rand is the mob's own random, which its loot and equipment rolls draw from.
func (m *Mob) Rand() *Random { return m.v.rnd }

// --- behavior.Ranged ---

// Crossbow reports a crossbow in the main hand and whether it is charged.
func (m *Mob) Crossbow() (held, charged bool) {
	return m.equip[EquipMainhand].Name == itemname.Crossbow, m.charged
}

// UnchargeCrossbow empties the crossbow.
func (m *Mob) UnchargeCrossbow() { m.charged = false }

// ChargeAmount and SetChargeAmount are the charge actor data (item 22). The crossbow is
// loaded by charge_held_item's LoadCharge, not by the amount. Not sent to clients yet.
func (m *Mob) ChargeAmount() int8 { return m.chargeAmount }

// SetChargeAmount sets the charge amount actor data (item 22), 0 to 127.
func (m *Mob) SetChargeAmount(v int8) { m.chargeAmount = v }

// Shoot matches BDS: the projectile its minecraft:shooter picks for the
// target, fired at Apply by the engine; an entry with lose_target drops the target after
// (a witch healing a raider). Nothing without the component or a target.
func (m *Mob) Shoot() {
	if m.states == nil || m.states.Shooter == nil || m.target == behavior.NoID {
		return
	}
	t := m.actor(m.target)
	if t == nil {
		return
	}
	cfg := m.states.Shooter
	var rnd behavior.Random
	if m.v.rnd != nil {
		rnd = m.v.rnd
	}
	def, aux, loseTarget := cfg.Pick(&m.stateEnv, t, rnd)
	if def == "" {
		return
	}
	m.do(op{kind: opShoot, id: m.target, name: def, n: aux, amount: cfg.Power, other: behavior.ID(cfg.Sound)})
	if loseTarget {
		m.SetTarget(behavior.NoID)
	}
}

// RestartAngry restarts minecraft:angry's timer.
func (m *Mob) RestartAngry() {
	if m.states != nil && m.states.Angry != nil && m.v.rnd != nil {
		m.states.Angry.Restart(m.v.rnd)
	}
}

// RangedAttack matches BDS, which in BDS only sends a gameplay event: the
// shot itself is Shoot's.
func (m *Mob) RangedAttack(behavior.Actor, float32) {}

var _ behavior.Ranged = (*Mob)(nil)

// Variant is the mob's variant: the actor data, as BDS keeps it (an inherited coat), else
// the minecraft:variant component's value, 0 without it.
func (m *Mob) Variant() int32 { return m.intValue(state.DataVariant, componentname.Variant) }

// MarkVariant is the mob's mark variant, found as Variant is.
func (m *Mob) MarkVariant() int32 {
	return m.intValue(state.DataMarkVariant, componentname.MarkVariant)
}

// Color is the mob's colour, found as Variant is.
func (m *Mob) Color() int32 { return m.intValue(state.DataColor, componentname.Color) }

func (m *Mob) intValue(key int, component string) int32 {
	if v, ok := m.lookupInt(key); ok {
		return v
	}
	v := intComponent(m.inst.Components(), component)
	return v
}

// Dyeable reports that the mob has minecraft:is_dyeable.
func (m *Mob) Dyeable() bool { return m.states != nil && m.states.Dyeable != nil }

// SetColor sets the mob's colour (actor data 3), as a dye does. Runs: the mob's region,
// outside its think.
func (m *Mob) SetColor(c int32) { m.setData(state.DataColor, c) }

// RestoreColor is the colour a save holds: it wins over minecraft:color's value when the
// loaded mob's components are first read, as BDS loads the saved actor data.
func (m *Mob) RestoreColor(c int32) { m.RestoreIntData(state.DataColor, c) }

// BoolProperty is a bool property's value; ok is false without the property.
func (m *Mob) BoolProperty(name string) (v, ok bool) {
	p, ok := m.inst.Property(name)
	return ok && !p.IsString && p.Number != 0, ok
}
