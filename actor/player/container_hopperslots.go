package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// slotBlock is a block entity other than a [Chest] whose slots hoppers, droppers and crafters
// fill and empty: a decorated pot, chiseled bookshelf, jukebox or shelf. Matches BDS 1.26.70,
// where a lectern is none. Runs: owner of the block.
type slotBlock interface {
	// slotCount is how many slots it has.
	slotCount() int
	// slotItem is what is in a slot.
	slotItem(slot int) ItemStack
	// slotLimit is the most a slot holds of anything.
	slotLimit() uint8
	// mayPush reports whether a machine may put the item in a slot, if there is room for it.
	mayPush(slot int, s ItemStack) bool
	// mayPull reports whether a hopper may take what is in a slot.
	mayPull(slot int) bool
	// setSlot puts the item, empty for none, in a slot of the block at pos and shows it.
	setSlot(r *world.Region, pos cube.Pos, slot int, s ItemStack)
}

// slotBlockAt is the block with slots of its own at pos, nil if there is none in this region.
func slotBlockAt(r *world.Region, pos cube.Pos) slotBlock {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil
	}
	b, _ := be.(slotBlock)
	return b
}

// unpackSlots rolls the loot of a generated block a hopper is about to fill or empty.
func unpackSlots(b slotBlock) {
	if l, ok := b.(interface{ unpackLoot(opener *Player) }); ok {
		l.unpackLoot(nil)
	}
}

// slotHolder is a block with slots of its own as one end of a transfer.
func slotHolder(b slotBlock, pos cube.Pos) itemHolder { return itemHolder{slots: b, pos: pos} }

// putInSlots puts one of s, which comes from from, in the first slot of the block at pos that
// takes it: an empty one, or one with the same item and room.
func (s *Host) putInSlots(r *world.Region, pos cube.Pos, b slotBlock, from itemHolder, it ItemStack) bool {
	if it.Empty() {
		return false
	}
	limit := min(it.MaxStack(s.reg), b.slotLimit())
	for i := range b.slotCount() {
		next := b.slotItem(i)
		switch {
		case !b.mayPush(i, it):
			continue
		case next.Empty():
			next = it
			next.Count = 1
		case next.StacksWith(it) && next.Count < limit:
			next.Count++
		default:
			continue
		}
		if !s.mayTransfer(r, from, slotHolder(b, pos), it) {
			return false
		}
		b.setSlot(r, pos, i, next)
		return true
	}
	return false
}

// pushIntoSlots moves one item into the block with slots at at, from the first filled slot it
// takes an item of.
func (c *Chest) pushIntoSlots(r *world.Region, at cube.Pos, b slotBlock) bool {
	unpackSlots(b)
	for i := range c.halfSize() {
		it := c.items[i]
		if !c.s.putInSlots(r, at, b, c.holder(), it) {
			continue
		}
		it.Count--
		c.Inventory(r).SetItem(i, it)
		return true
	}
	return false
}

// pullFromSlots takes one item from the block with slots at at, from its first slot it gives
// one of that this container has room for.
func (c *Chest) pullFromSlots(r *world.Region, at cube.Pos, b slotBlock) bool {
	unpackSlots(b)
	for i := range b.slotCount() {
		rest := b.slotItem(i)
		if rest.Empty() || !b.mayPull(i) {
			continue
		}
		one := rest
		one.Count = 1
		if !c.takeOne(r, slotHolder(b, at), one) {
			continue
		}
		if rest.Count--; rest.Count == 0 {
			rest = ItemStack{}
		}
		b.setSlot(r, at, i, rest)
		return true
	}
	return false
}

func (dp *DecoratedPot) slotCount() int              { return 1 }
func (dp *DecoratedPot) slotItem(int) ItemStack      { return dp.item }
func (dp *DecoratedPot) slotLimit() uint8            { return potContainerMax }
func (dp *DecoratedPot) mayPush(int, ItemStack) bool { return true }
func (dp *DecoratedPot) mayPull(int) bool            { return true }

// setSlot plays no animation or sound, as BDS for a machine.
func (dp *DecoratedPot) setSlot(r *world.Region, pos cube.Pos, _ int, s ItemStack) {
	dp.SetItem(r, pos, s)
}

func (b *Bookshelf) slotCount() int              { return bookshelfSlots }
func (b *Bookshelf) slotItem(slot int) ItemStack { return b.items[slot] }
func (b *Bookshelf) slotLimit() uint8            { return 1 }

// mayPush takes only books, and only in an empty slot.
func (b *Bookshelf) mayPush(slot int, s ItemStack) bool {
	return b.items[slot].Empty() && b.s.isShelfBook(s)
}
func (b *Bookshelf) mayPull(int) bool { return true }

func (b *Bookshelf) setSlot(r *world.Region, pos cube.Pos, slot int, s ItemStack) {
	b.SetItem(r, pos, slot, s)
}

func (sh *Shelf) slotCount() int              { return shelfSlots }
func (sh *Shelf) slotItem(slot int) ItemStack { return sh.items[slot] }
func (sh *Shelf) slotLimit() uint8            { return shelfSlotMax }
func (sh *Shelf) mayPush(int, ItemStack) bool { return true }
func (sh *Shelf) mayPull(int) bool            { return true }

func (sh *Shelf) setSlot(r *world.Region, pos cube.Pos, slot int, s ItemStack) {
	sh.SetItem(r, pos, slot, s)
}

func (e *jukeboxEntity) slotCount() int         { return 1 }
func (e *jukeboxEntity) slotItem(int) ItemStack { return e.record }
func (e *jukeboxEntity) slotLimit() uint8       { return 1 }

// mayPush takes only discs.
func (e *jukeboxEntity) mayPush(_ int, s ItemStack) bool { return e.isDisc(s) }

// mayPull gives the disc only once its song is over.
func (e *jukeboxEntity) mayPull(int) bool { return e.finished }

// setSlot starts the song of a disc put in, as when a player does it.
func (e *jukeboxEntity) setSlot(r *world.Region, pos cube.Pos, _ int, s ItemStack) {
	if s.Empty() {
		e.takeOut(r, pos)
		return
	}
	e.insert(r, pos, s)
}
