package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// ContainerTransferEvent fires when a block or cart is about to move one item from a
// container into another: a hopper or hopper minecart pushing or pulling, a dropper facing a
// container, a crafter putting its result in one. The item fits: a full container fires
// nothing. A composter is no container, so what a hopper gives or takes there fires nothing.
//
// Cancelled, the item stays where it is, and nothing else happens in its place: a dropper does
// not throw it out. A hopper goes on with its next slot and asks again on its next try, which
// may be the next tick. A crafter's result comes from its grid, so it is thrown out instead.
//
// A listener must not change either container's slots. Runs: the region that owns both
// containers.
type ContainerTransferEvent struct {
	Cancellable
	Region *world.Region
	// From and To are the containers, nil for a block with slots of its own: then FromPot or
	// ToPot is set for a decorated pot, and [BookshelfAt] or [ShelfAt] give a bookshelf or shelf
	// at FromPos or ToPos. The one left is a jukebox.
	From, To       *Chest
	FromPot, ToPot *DecoratedPot
	// FromPos and ToPos are their blocks; for a cart or boat, the block it is in.
	FromPos, ToPos cube.Pos
	// Item is the one item moved. Its Tag is shared: do not change it.
	Item ItemStack
}

// OnContainerTransfer listens to hoppers, droppers and crafters moving items between
// containers.
func OnContainerTransfer(s *Setup, fn func(e *ContainerTransferEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.containerTransferEv, fn, p, opts...)
}

// ContainerPickupEvent fires when a hopper or hopper minecart is about to take in an item
// lying above it, all of it or as much as it has room for. Cancelled, the item stays where it
// is, and the event fires again on the hopper's next try, which may be the next tick.
//
// Runs: the region that owns both.
type ContainerPickupEvent struct {
	Cancellable
	Region *world.Region
	// Container is the hopper, or the hopper minecart's slots.
	Container *Chest
	// Pos is its block; for a cart, the block it is in.
	Pos cube.Pos
	// Item is the item entity.
	Item *ItemActor
}

// OnContainerPickup listens to hoppers taking in items from the world.
func OnContainerPickup(s *Setup, fn func(e *ContainerPickupEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.containerPickupEv, fn, p, opts...)
}

// itemHolder is one end of a transfer: a container, or a block with slots of its own at pos.
type itemHolder struct {
	chest *Chest
	slots slotBlock
	pos   cube.Pos
}

// holder is the container as one end of a transfer.
func (c *Chest) holder() itemHolder { return itemHolder{chest: c} }

// block is the block the end is at.
func (h itemHolder) block() cube.Pos {
	if h.chest != nil {
		return h.chest.block()
	}
	return h.pos
}

// block is the block the container is at; for a cart or boat, the one it is in.
func (c *Chest) block() cube.Pos {
	switch {
	case c.cart != nil && c.cart.entity != nil:
		return world.BlockAt(c.cart.entity.Position())
	case c.boat != nil && c.boat.entity != nil:
		return world.BlockAt(c.boat.entity.Position())
	}
	return c.pos
}

// mayTransfer fires the ContainerTransferEvent of one of item about to move between two
// ends, and reports whether it may. A move from nowhere (a composter's bone meal) fires none.
func (s *Host) mayTransfer(r *world.Region, from, to itemHolder, item ItemStack) bool {
	if from == (itemHolder{}) || s.game == nil || !s.game.containerTransferEv.Has() {
		return true
	}
	item.Count = 1
	fromPot, _ := from.slots.(*DecoratedPot)
	toPot, _ := to.slots.(*DecoratedPot)
	e := ContainerTransferEvent{
		Region: r, From: from.chest, To: to.chest, FromPot: fromPot, ToPot: toPot,
		FromPos: from.block(), ToPos: to.block(), Item: item,
	}
	s.game.containerTransferEv.fire(&e)
	if e.Cancelled() && from.chest != nil {
		from.chest.transferRefused = true
	}
	return !e.Cancelled()
}

// mayPickUp fires the ContainerPickupEvent of the container about to take in an item, and
// reports whether it may.
func (c *Chest) mayPickUp(r *world.Region, i *ItemActor) bool {
	if c.s.game == nil || !c.s.game.containerPickupEv.Has() {
		return true
	}
	if !c.Inventory(r).hasRoomForOne(i.stack) {
		return false
	}
	e := ContainerPickupEvent{Region: r, Container: c, Pos: c.block(), Item: i}
	c.s.game.containerPickupEv.fire(&e)
	return !e.Cancelled() && !i.taken
}
