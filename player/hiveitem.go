package player

import (
	"maps"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Hive items that carry their bees, and dispensers harvesting hives, matching BDS 1.26.60.
// BDS makes the item one way for both a creative break and a Silk Touch break: HoneyLevel
// (only above 0) and the hive's Occupants, as it saves them, in the item's data. Placing such
// an item reads both back (inferred: BDS's reading side was not found).

// hiveHoneyTag is the item data's honey level.
const hiveHoneyTag = "HoneyLevel"

// hiveItemTag is the item data of the hive at pos: its honey and its bees.
func (s *Host) hiveItemTag(r *world.Region, pos cube.Pos, block uint32) map[string]any {
	tag := map[string]any{}
	if level, _ := s.reg.Blocks.States(block)[statename.HoneyLevel].(int32); level > 0 {
		tag[hiveHoneyTag] = level
	}
	if h, ok := BeehiveAt(r, pos); ok {
		tag[hiveOccupantsTag] = h.occupantList()
	}
	if len(tag) == 0 {
		return nil
	}
	return tag
}

// hiveItem is the hive at pos as an item with its data.
func (s *Host) hiveItem(r *world.Region, pos cube.Pos, block uint32) (ItemStack, bool) {
	it, ok := s.NewItem(s.reg.Blocks.Name(block), 1, 0)
	if !ok {
		return ItemStack{}, false
	}
	if tag := s.hiveItemTag(r, pos, block); tag != nil {
		it.Tag = tag
	}
	return it, true
}

// hiveSilkDrops gives a hive broken with Silk Touch its bees and honey in the dropped item.
func (p *Player) hiveSilkDrops(r *world.Region, pos cube.Pos, block uint32, items []ItemStack) []ItemStack {
	name := p.s.reg.Blocks.Name(block)
	if !isHiveName(name) || !hasEnchant(p.inventory.main[p.inventory.held], enchantSilkTouch) {
		return items
	}
	tag := p.s.hiveItemTag(r, pos, block)
	for i, it := range items {
		if it.Name == name {
			it.Tag = maps.Clone(tag)
			items[i] = it
		}
	}
	return items
}

// hiveCreativeDrop is BDS's creative break of a hive: the hive item with its bees and honey,
// when tile drops are on.
func (p *Player) hiveCreativeDrop(r *world.Region, pos cube.Pos, block uint32) (BlockDrop, bool) {
	if !p.creative() || !isHiveName(p.s.reg.Blocks.Name(block)) || !p.s.rules().DoTileDrops {
		return BlockDrop{}, false
	}
	it, ok := p.s.hiveItem(r, pos, block)
	if !ok {
		return BlockDrop{}, false
	}
	return NewBlockDrop(pos, it), true
}

// hiveFromItem puts a placed hive item's honey and bees in the new hive.
func (s *Host) hiveFromItem(r *world.Region, pos cube.Pos, tag map[string]any) {
	if tag == nil {
		return
	}
	if level, ok := tag[hiveHoneyTag].(int32); ok && level > 0 {
		s.setHoneyLevel(r, pos, min(level, hiveHoneyMax))
	}
	if h, ok := BeehiveAt(r, pos); ok {
		if list, ok := tag[hiveOccupantsTag].([]any); ok {
			h.bees = h.bees[:0]
			h.addOccupants(list)
			h.changed()
		}
	}
}

// dispenseHive is BDS's shears and glass bottle in a dispenser facing a full hive: shears
// drop its honeycomb, a bottle becomes a honey bottle, and the honey goes to 0. Unlike a
// player's harvest it never angers the bees and never wears the shears. False for anything
// else, so the item is dispensed as usual.
func (s *Host) dispenseHive(d dispense) bool {
	it := d.c.items[d.slot]
	if it.Name != itemname.Shears && it.Name != itemname.GlassBottle {
		return false
	}
	block, ok := d.r.Block(d.front, 0)
	if !ok || !isHiveName(s.reg.Blocks.Name(block)) {
		return false
	}
	if level, _ := s.reg.Blocks.States(block)[statename.HoneyLevel].(int32); level < hiveHoneyMax {
		return false
	}
	if it.Name == itemname.Shears {
		s.dropHoneycomb(d.r, d.front)
		s.setHoneyLevel(d.r, d.front, 0)
		playSound(d.r, d.front, soundEvent{name: packet.SoundEventBeehiveShear, pos: d.at, extra: -1}, nil)
		return true
	}
	d.takeOne()
	if honey, ok := s.NewItem(itemname.HoneyBottle, 1, 0); ok {
		if rest := d.c.Inventory(d.r).AddItem(honey); !rest.Empty() {
			s.eject(d.r, rest, d.pos, d.dir, d.at)
		}
	}
	s.setHoneyLevel(d.r, d.front, 0)
	s.postBlockGameEvent(d.r, gameEventFluidPickup, d.front, nil, 0, false)
	return true
}
