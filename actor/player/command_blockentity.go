package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// What becomes of a block's items when a command or a structure puts a block in its place, measured on BDS
// 1.26.70 for each block that keeps items: they are gone, but those of a campfire and a decorated pot drop.
// Setting the same block again, in whatever state, empties a container and leaves the others as they are.

// commandCleared is a block entity that a command setting its block again empties.
type commandCleared interface {
	// clearForCommand takes out everything it holds, dropping nothing. Runs: owner of the chunk.
	clearForCommand(r *world.Region, pos cube.Pos)
}

// replacedSpiller is a block entity whose items drop whenever its block goes, a command's doing or not.
type replacedSpiller interface {
	world.BlockEntityRemover
	// spillsReplaced marks the type.
	spillsReplaced()
}

// replaceBlockEntity readies pos for a command that sets block there in place of old. Runs: owner of the chunk.
func (h *Host) replaceBlockEntity(r *world.Region, pos cube.Pos, old, block uint32) {
	h.takeReplaced(r, pos, old, block)
	if be, ok := r.BlockEntity(pos); ok {
		if c, ok := be.(commandCleared); ok {
			c.clearForCommand(r, pos)
		}
	}
}

// takeReplaced takes out the block entity of old, about to become another kind of block, so that its items do
// not drop, unless it is one whose items do. Runs: owner of the chunk.
func (h *Host) takeReplaced(r *world.Region, pos cube.Pos, old, block uint32) {
	if h.reg.Blocks.Name(old) == h.reg.Blocks.Name(block) {
		return
	}
	be, ok := r.TakeBlockEntity(pos)
	if !ok {
		return
	}
	if s, ok := be.(replacedSpiller); ok {
		s.BlockEntityRemoved(r, pos)
	}
}

func (c *Campfire) spillsReplaced() {}

func (dp *DecoratedPot) spillsReplaced() {}

// clearForCommand empties this half of a double chest only.
func (c *Chest) clearForCommand(r *world.Region, _ cube.Pos) {
	inv := c.Inventory(r)
	if inv == nil {
		return
	}
	first := 0
	if lead, follower := c.halves(r); follower == c && lead != c {
		first = chestSize
	}
	for i := range c.halfSize() {
		if !inv.Item(first + i).Empty() {
			inv.SetItem(first+i, ItemStack{})
		}
	}
}

func (sh *Shelf) clearForCommand(r *world.Region, pos cube.Pos) {
	for i := range sh.items {
		sh.SetItem(r, pos, i, ItemStack{})
	}
}

func (b *Bookshelf) clearForCommand(r *world.Region, pos cube.Pos) {
	for i := range b.items {
		if !b.items[i].Empty() {
			b.SetItem(r, pos, i, ItemStack{})
		}
	}
}

func (l *Lectern) clearForCommand(r *world.Region, pos cube.Pos) {
	l.SetBook(r, pos, ItemStack{})
}

func (e *jukeboxEntity) clearForCommand(r *world.Region, pos cube.Pos) {
	if !e.record.Empty() {
		e.takeOut(r, pos)
	}
}
