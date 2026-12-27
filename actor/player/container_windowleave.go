package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// Screens of blocks with no items of their own (anvil, crafting table, loom...) and trades
// keep what is put in them in the player's UI slots.
//
// BDS 1.26.70, measured: it never closes such a screen itself, however far the player goes
// and even when its block is gone; the client does, and puts the items back first. Items
// still in the slots when the client's close arrives stay there, out of reach until that
// screen is opened again or the player rejoins.
//
// Helix's own rules, beyond BDS: the server closes a screen whose block or trader is gone or
// farther away than an open chest may be (chestViewRange), and when any window has closed,
// what is left in the UI slots goes back to the player, or on the ground when the inventory
// is full.

const (
	// clientReturnTicks is how long a client told to close a screen has to put its items back
	// itself, as it does when it closes one, before the server does it.
	clientReturnTicks = 40
	// closedReturnTicks is the wait after the client itself closed: its requests came before.
	closedReturnTicks = 1
)

// tickStation closes an open station or trade the player may no longer use. Runs: the
// player's region, once a tick.
func (p *Player) tickStation() {
	w := &p.window
	if !w.open || w.station == "" && w.trader == nil {
		return
	}
	r := p.entity.Region()
	if r == nil || p.stationLive(r) {
		return
	}
	p.leaveWindow(r, true)
	p.flush()
}

// stationLive reports whether the open station's block is still there, or its trader alive and unhurt,
// and near enough. A block in a chunk the region does not have counts as there.
func (p *Player) stationLive(r *world.Region) bool {
	w := &p.window
	if o := w.trader; o != nil {
		if o.entity == nil || o.entity.Region() != r || o.m.Dead() || o.m.TradeInterrupted() {
			return false
		}
		return p.within(o.entity.Position(), chestViewRange)
	}
	if w.dim != nil && w.dim != r.Dimension() {
		return false
	}
	if !p.within(blockVec(w.pos).Add(mgl32.Vec3{0.5, 0.5, 0.5}), chestViewRange) {
		return false
	}
	b, ok := r.Block(w.pos, 0)
	return !ok || stationOf(p.s.reg.Blocks.Name(b)) == w.station
}

// within reports whether the player is at most dist blocks from at.
func (p *Player) within(at mgl32.Vec3, dist float32) bool {
	d := p.entity.Position().Sub(at)
	return d.Dot(d) <= dist*dist
}

// stationOf is a block's name with an anvil's damage left out: an anvil wearing while it is
// used stays the same screen's block.
func stationOf(name string) string {
	switch name {
	case blockname.ChippedAnvil, blockname.DamagedAnvil, blockname.DeprecatedAnvil:
		return blockname.Anvil
	}
	return name
}

// stationAt is the station at pos, "" if the region does not have it.
func (p *Player) stationAt(r *world.Region, pos cube.Pos) string {
	if r == nil {
		return ""
	}
	b, ok := r.Block(pos, 0)
	if !ok {
		return ""
	}
	return stationOf(p.s.reg.Blocks.Name(b))
}

// uiKind is the kind of window whose UI slots a request may name: the open one's, or the one
// the server just closed, while its client puts the items back.
func (w *windowState) uiKind() ContainerKind {
	if w.open {
		return w.kind
	}
	return w.closing
}

// returnUISoon has the UI slots emptied once the window just closed is done with: its client
// first gets the time to do it when the server closed it.
func (p *Player) returnUISoon(kind ContainerKind, serverSide bool) {
	if serverSide {
		p.window.closing, p.uiReturnIn = kind, clientReturnTicks
		return
	}
	p.window.closing, p.uiReturnIn = ContainerNone, closedReturnTicks
}

// tickUIReturn empties the UI slots when their time has come. A dead player keeps them until
// it respawns, as in BDS. Runs: the player's region, once a tick.
func (p *Player) tickUIReturn() {
	if p.uiReturnIn == 0 || p.dead() || p.entity == nil || p.entity.Region() == nil {
		return
	}
	if p.uiReturnIn--; p.uiReturnIn == 0 {
		p.returnUIItems()
	}
}

// returnUIItems gives the player what is left in the UI slots of closed windows. The cursor
// is not among them: every window has it, so its item is never out of reach.
func (p *Player) returnUIItems() {
	p.window.closing, p.uiReturnIn = ContainerNone, 0
	moved := false
	for i := range p.inventory.ui {
		s := p.inventory.ui[i]
		if s.Empty() || i == cursorSlot || i == createdOutputSlot {
			continue
		}
		p.inventory.ui[i] = ItemStack{}
		p.keepItem(s)
		moved = true
	}
	if moved {
		p.refreshItems()
		p.flush()
	}
}
