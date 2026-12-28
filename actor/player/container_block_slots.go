package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// BlockSlots are the item slots of the container at a position, whatever keeps them: a chest
// and its kin, a machine, a jukebox, a lectern or a chiseled bookshelf. Runs: the region that
// owns the position, and only while it was got.
type BlockSlots struct {
	// size is how many slots there are; item reads one and set puts an item in one.
	size int
	item func(slot int) ItemStack
	set  func(slot int, it ItemStack)
}

// Size is how many slots the container has.
func (b BlockSlots) Size() int { return b.size }

// Item is what a slot from 0 up to Size holds.
func (b BlockSlots) Item(slot int) ItemStack { return b.item(slot) }

// SetItem puts an item in a slot from 0 up to Size. A slot that takes only some items stays as
// it is for any other.
func (b BlockSlots) SetItem(slot int, it ItemStack) { b.set(slot, it) }

// Add puts a stack in the slots, on matching stacks first and then in empty ones, and returns
// what did not fit.
func (b BlockSlots) Add(h *Host, it ItemStack) ItemStack {
	limit := it.MaxStack(h.reg)
	for _, onto := range [...]bool{true, false} {
		for i := 0; i < b.size && !it.Empty(); i++ {
			cur := b.item(i)
			if cur.Empty() == onto || onto && (!cur.StacksWith(it) || cur.Count >= limit) {
				continue
			}
			put := it
			put.Count = min(limit-cur.Count, it.Count)
			it.Count -= put.Count
			put.Count += cur.Count
			b.set(i, put)
		}
	}
	if it.Count == 0 {
		return ItemStack{}
	}
	return it
}

// SlotsAt are the slots of the container at pos, false for a block that has none a command can
// reach: an ender chest, a decorated pot, no container at all. Runs: owner of r.
func (s *Host) SlotsAt(r *world.Region, pos cube.Pos) (BlockSlots, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return BlockSlots{}, false
	}
	switch be := be.(type) {
	case *Chest:
		inv := be.Inventory(r)
		if inv == nil {
			return BlockSlots{}, false
		}
		return BlockSlots{size: inv.Size(), item: inv.Item, set: func(slot int, it ItemStack) { inv.SetItem(slot, it) }}, true
	case *Bookshelf:
		return BlockSlots{size: bookshelfSlots, item: be.Item, set: func(slot int, it ItemStack) { be.SetItem(r, pos, slot, it) }}, true
	case *Lectern:
		return BlockSlots{size: 1, item: func(int) ItemStack { return be.Book() }, set: func(_ int, it ItemStack) {
			// BDS holds anything a command puts there, but only one of a book.
			if isLecternBook(it) {
				it.Count = 1
			}
			be.SetBook(r, pos, it)
		}}, true
	case *jukeboxEntity:
		return BlockSlots{size: 1, item: func(int) ItemStack { return be.record }, set: func(_ int, it ItemStack) { be.replace(r, pos, it) }}, true
	}
	return BlockSlots{}, false
}

// replace puts an item in place of the record: a disc plays, anything else is only kept.
func (e *jukeboxEntity) replace(r *world.Region, pos cube.Pos, it ItemStack) {
	e.stopSong(r, pos)
	if e.isDisc(it) {
		e.insert(r, pos, it)
		return
	}
	e.record, e.finished = it, true
	e.setPower(r, pos, 0)
	r.SendBlockEntity(pos)
}
