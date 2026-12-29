package player

import (
	"slices"
	"strings"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// What a dispenser does with the items a player uses on a mob: it brushes armadillos, saddles and
// loads mounts, dresses them and gives sulfur cubes a block. Matches BDS 1.26.70: the mobs whose
// box reaches into the block in front are asked in the order they came, and the first that takes
// the item is the only one.

const (
	// eventOnSaddled is the event of a mob's file that saddles it, as a pig's.
	eventOnSaddled = "minecraft:on_saddled"
	// eventOnChest is the event of a mob's file that gives it a chest to carry, as a donkey's.
	eventOnChest = "minecraft:on_chest"
	// brushArmadilloWear is how much a brush wears on an armadillo.
	brushArmadilloWear = 16
	// harness is the end of every harness's name.
	harness blockfamily.Family = "_harness"
	// tagSulfurCubeBlock starts the item tags of the blocks a sulfur cube takes in, one tag for each
	// way such a cube moves.
	tagSulfurCubeBlock = "minecraft:sulfur_cube_archetype_"
)

// mobInFront gives the mobs in the block in front one by one to take, until it takes one, and
// reports whether it did.
func (s *Host) mobInFront(d dispense, take func(o *Mob) bool) bool {
	lo, hi, found := frontEntities(d)
	for _, e := range found {
		o, ok := e.Owner().(*Mob)
		if !ok || o.gone {
			continue
		}
		if blo, bhi, ok := o.mobBox(); ok && boxesTouch(lo, hi, blo, bhi) && take(o) {
			return true
		}
	}
	return false
}

// one is one of the item in the slot fired.
func (d dispense) one() ItemStack {
	it := d.c.items[d.slot]
	it.Count = 1
	return it
}

// dispenseBrush is a brush in a dispenser: it brushes the scute off the first grown armadillo in
// front, whether or not it is rolled up, and wears. A brush is never thrown out. False for any
// other item.
func (s *Host) dispenseBrush(d dispense) bool {
	it := d.c.items[d.slot]
	if it.Name != itemname.Brush {
		return false
	}
	brushed := s.mobInFront(d, func(o *Mob) bool {
		if o.m.Type() != entityname.Armadillo || o.m.Baby() {
			return false
		}
		s.throwInteractLoot(d.r, o, loot.TableArmadilloBrush, spawnItemsYOffset)
		return true
	})
	if !brushed {
		return true
	}
	if changed, _ := s.game.wearStack(&it, brushArmadilloWear, rolls{d.r.Rand()}); changed {
		d.c.Inventory(d.r).SetItem(d.slot, it)
	}
	d.sound(packet.SoundEventArmadilloBrush, -1)
	d.sound(packet.SoundEventBlockClick, -1)
	s.postBlockGameEvent(d.r, gameevent.EntityInteract, d.front, nil, 0, false)
	return true
}

// dispenseSaddle is a saddle in a dispenser: the first mob in front with an empty place for one
// wears it, tame or not. False if there is none, or for any other item.
func (s *Host) dispenseSaddle(d dispense) bool {
	if d.c.items[d.slot].Name != itemname.Saddle {
		return false
	}
	return s.mobInFront(d, func(o *Mob) bool {
		switch {
		case s.wearInSlot(d, o):
		case o.m.Baby() || o.m.Flag(protocol.EntityDataFlagSaddled) || !o.RunEvent(eventOnSaddled):
			return false
		default:
			d.sound(packet.SoundEventSaddle, -1)
		}
		d.sound(packet.SoundEventBlockClick, -1)
		d.takeOne()
		return true
	})
}

// wearInSlot puts the item fired into the first of the mob's equip slots that takes it, false if
// none does or it is full.
func (s *Host) wearInSlot(d dispense, o *Mob) bool {
	one := d.one()
	k, ok := gearSlot(o, one.Name)
	if !ok || !o.m.Inventory()[k].Empty() {
		return false
	}
	o.setInventorySlot(k, mobItem(s.freshStack(one)))
	return true
}

// dispenseMountChest is a chest in a dispenser: the first grown, tame mob in front that can carry
// one and does not yet gets it. False if there is none, or for any other item.
func (s *Host) dispenseMountChest(d dispense) bool {
	if d.c.items[d.slot].Name != blockname.Chest {
		return false
	}
	return s.mobInFront(d, func(o *Mob) bool {
		if o.m.Baby() || !o.m.Flag(protocol.EntityDataFlagTamed) || o.m.Flag(protocol.EntityDataFlagChested) || !o.RunEvent(eventOnChest) {
			return false
		}
		d.dressed()
		return true
	})
}

// dispenseGear is what a dispenser puts on an animal: what one of its equip slots takes (horse and
// nautilus armour, a llama's carpet) or a harness on a grown happy ghast. False if no mob in front
// takes it.
func (s *Host) dispenseGear(d dispense) bool {
	one := d.one()
	return s.mobInFront(d, func(o *Mob) bool {
		if !s.wearInSlot(d, o) {
			if !harness.Has(one.Name) || o.m.Type() != entityname.HappyGhast || o.m.Baby() || !o.items.stacks[mob.EquipBody].Empty() {
				return false
			}
			o.setItem(mob.EquipBody, one)
		}
		d.dressed()
		return true
	})
}

// dressed plays the sounds of a mob dressed or loaded by a dispenser and takes the item.
func (d dispense) dressed() {
	d.sound(packet.SoundEventEquipGeneric, -1)
	d.sound(packet.SoundEventBlockClick, -1)
	d.takeOne()
}

// cubeBlock reports the item tags of a block a sulfur cube takes in.
func cubeBlock(tags []string) bool {
	return slices.ContainsFunc(tags, func(tag string) bool { return strings.HasPrefix(tag, tagSulfurCubeBlock) })
}
