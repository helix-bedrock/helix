package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// Dispensers putting things on the mobs and players in front, as BDS 1.26.70 does it.
//
// What an animal wears goes on with dispenseGear (block_dispense_mob.go). Anything else worn, a
// shield and what is held like a tool go on the first in the block in front whose slot for it is
// empty and that may wear it: a mob whose class has both the Monster and Humanoid categories, an
// armour stand, or, for armour, a player who is not spectating. A sulfur cube takes a block the
// same way. The click then plays at the front block's corner. With no one there to take it, the
// item is thrown out as usual.

// typeArmorStand is the armour stand's actor type (ActorType 0x13D).
const typeArmorStand = 61

// humanoidArmourSlots are the head, chest, legs and feet slots humanoid armour goes in.
const humanoidArmourSlots = 4

// humanoidMonsterType reports the actor types whose BDS class sets both the Monster and
// Humanoid categories (0xC): the Zombie class (zombie, husk, drowned,
// frostbite) and its subclasses PigZombie and ZombieVillager (both villager versions), the
// Skeleton class (skeleton, stray, wither skeleton, bogged, parched), witches,
// vindicators, evokers, pillagers and the Piglin class (piglin, piglin brute). Read from
// the class constructors and the actor factory.
func humanoidMonsterType(id int32) bool {
	switch id {
	case 32, 47, 110, 155, // Zombie
		36,                   // PigZombie
		44,                   // ZombieVillager; its version 2 takes nothing, as measured on BDS 1.26.70
		34, 46, 48, 144, 151, // Skeleton
		45, 57, 104, 114, // witch, vindicator, evoker, pillager
		123, 127: // Piglin
		return true
	}
	return false
}

// dispenseArmour puts the item fired on somebody in front. False if it is nothing to put on or
// nobody took it.
func (s *Host) dispenseArmour(d dispense) bool {
	if s.dispenseGear(d) {
		return true
	}
	slot, ok := s.dispensedSlot(d.c.items[d.slot].Name)
	return ok && s.dispenseWorn(d, slot)
}

// dispensedSlot is the equipment slot a dispenser puts an item in, false for one it puts in none.
func (s *Host) dispensedSlot(name string) (int, bool) {
	t, ok := s.reg.Items.ByName(name)
	switch {
	case !ok:
		return 0, false
	case t.Wearable && !t.BodyArmor && t.ArmorSlot < humanoidArmourSlots:
		return mob.EquipHead + int(t.ArmorSlot), true
	case name == itemname.Shield:
		return mob.EquipOffhand, true
	case s.heldByMobs(name) || cubeBlock(t.Tags):
		return mob.EquipMainhand, true
	}
	return 0, false
}

// frontEntities lists the entities standing in the chunks of the block in front, and that
// block's box (BDS floors the dispense point, which is the block in front). The caller
// checks boxes. A dispenser fires at most once per redstone pulse, so the list is made
// fresh rather than kept where regions running in parallel would share it.
func frontEntities(d dispense) (lo, hi mgl32.Vec3, found []*world.Entity) {
	lo = mgl32.Vec3{float32(d.front[0]), float32(d.front[1]), float32(d.front[2])}
	hi = lo.Add(mgl32.Vec3{1, 1, 1})
	return lo, hi, d.r.AppendEntitiesIn(nil, lo[0], lo[2], hi[0], hi[2])
}

// boxesTouch reports two boxes overlapping.
func boxesTouch(alo, ahi, blo, bhi mgl32.Vec3) bool {
	return alo[0] < bhi[0] && ahi[0] > blo[0] && alo[1] < bhi[1] && ahi[1] > blo[1] && alo[2] < bhi[2] && ahi[2] > blo[2]
}

// heldByMobs reports an item a dispenser puts in a mob's hand: one held like a tool that places no
// block, so a sword or a stick but no bamboo.
func (s *Host) heldByMobs(name string) bool {
	_, block := s.reg.Blocks.Block(name)
	return s.game.handEquipped[name] && !block
}

// dispenseWorn puts the item fired in equipment slot slot of the first in front that takes it there.
func (s *Host) dispenseWorn(d dispense, slot int) bool {
	lo, hi, found := frontEntities(d)
	for _, e := range found {
		if !s.equipDispensed(e, lo, hi, slot, d.one()) {
			continue
		}
		d.takeOne()
		playSound(d.r, d.front, soundEvent{name: packet.SoundEventBlockClick, pos: lo, extra: -1}, nil)
		return true
	}
	return false
}

// equipDispensed puts one dispensed item in equipment slot slot of the entity, if it may have it
// and the slot is empty.
func (s *Host) equipDispensed(e *world.Entity, lo, hi mgl32.Vec3, slot int, one ItemStack) bool {
	switch o := e.Owner().(type) {
	case *Player:
		return slot >= mob.EquipHead && o.wearDispensed(lo, hi, slot-mob.EquipHead, one)
	case *Mob:
		slot, may := s.dispensedSlotOf(o, one.Name, slot)
		if o.gone || !may {
			return false
		}
		blo, bhi, ok := o.mobBox()
		if !ok || !boxesTouch(lo, hi, blo, bhi) || !o.items.stacks[slot].Empty() {
			return false
		}
		o.wearItem(slot, one)
		o.sendEquipment()
		return true
	}
	return false
}

// dispensedSlotOf is the slot of the mob a dispenser puts the item in when it is meant for slot, false
// for a mob that may not have it. A sulfur cube takes a block in, whatever else the block is for.
func (s *Host) dispensedSlotOf(o *Mob, name string, slot int) (int, bool) {
	if o.m.Type() == entityname.SulfurCube {
		t, ok := s.reg.Items.ByName(name)
		return mob.EquipMainhand, ok && cubeBlock(t.Tags) && !o.m.Baby()
	}
	if slot == mob.EquipMainhand && (!s.heldByMobs(name) || o.m.Type() == entityname.Drowned) {
		return slot, false // a drowned wears what it is given but holds nothing, as measured on BDS 1.26.70
	}
	return slot, s.wearsDispensedArmour(o)
}

// wearsDispensedArmour is the filter for a mob: a humanoid monster or an armour
// stand.
func (s *Host) wearsDispensedArmour(o *Mob) bool {
	t, ok := s.reg.EntityTypes.ByName(o.m.Type())
	return ok && (humanoidMonsterType(t.RuntimeID) || t.RuntimeID == typeArmorStand)
}

// mobBox is the mob's box, dead or alive, as BDS's entity search finds it.
func (m *Mob) mobBox() (lo, hi mgl32.Vec3, ok bool) {
	if m.entity == nil {
		return lo, hi, false
	}
	b := m.m.Box()
	return mglVec(b.Min), mglVec(b.Max), true
}

// wearDispensed puts a dispensed armour piece on the player when the player is not
// spectating, its box touches the block in
// front and the armour slot is empty. Runs: the player's region.
func (p *Player) wearDispensed(lo, hi mgl32.Vec3, armour int, one ItemStack) bool {
	if p.entity == nil || p.spectating() {
		return false
	}
	blo, bhi := p.bodyBox()
	inv := &p.inventory
	if !boxesTouch(lo, hi, blo, bhi) || armour >= len(inv.armor) || !inv.armor[armour].Empty() {
		return false
	}
	inv.armor[armour] = p.s.freshStack(one)
	p.entity.ItemsMoved()
	p.playEquipSound(armour, ItemStack{})
	p.sendArmour()
	p.sendEquipment()
	p.flush()
	return true
}

// gearSlot is the first of the mob's equip slots whose accepted_items take the
// item, and that its inventory has.
func gearSlot(o *Mob, name string) (int, bool) {
	n := min(len(o.m.EquipSlots()), len(o.m.Inventory()))
	for k := range n {
		if o.m.EquipSlotTakes(k, name) {
			return k, true
		}
	}
	return 0, false
}
