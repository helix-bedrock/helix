package portal

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Ticker is a world.BlockTicker that lights nether portals from fire placed in a frame
// (the fire block's onPlace) and breaks portals whose frame broke (the portal block's
// neighborChanged), and hands every other call to next.
type Ticker struct {
	// p are the server's portals.
	p *Portals
	// next gets every call this ticker does not take.
	next world.BlockTicker
	// dim says which dimension a region's dimension is.
	dim func(*world.Dimension) mcdb.Dimension
	// spawn is a portal block's random tick, nil for none.
	spawn func(r *world.Region, pos cube.Pos, block uint32)
}

var _ world.BlockTicker = (*Ticker)(nil)

// NewTicker wraps next; dim says which dimension a region's dimension is.
func NewTicker(p *Portals, dim func(*world.Dimension) mcdb.Dimension, next world.BlockTicker) *Ticker {
	return &Ticker{p: p, next: next, dim: dim}
}

// SetSpawn sets what a nether portal block's random tick runs: BDS's chance of a
// zombified piglin coming out of it. Nil, the default, does nothing. Set it before ticking.
func (t *Ticker) SetSpawn(fn func(r *world.Region, pos cube.Pos, block uint32)) { t.spawn = fn }

// RandomTicks reports nether portal blocks, when a spawn is set, and hands the rest on to
// next.
func (t *Ticker) RandomTicks(block uint32, layer uint8) bool {
	if layer == 0 && t.spawn != nil && t.p.IsPortal(block) {
		return true
	}
	return t.next.RandomTicks(block, layer)
}

// RandomTick runs a nether portal block's spawn, and hands the rest on to next.
func (t *Ticker) RandomTick(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.spawn != nil && t.p.IsPortal(block) {
		t.spawn(r, pos, block)
		return
	}
	t.next.RandomTick(r, pos, block, layer)
}

// QueuedTick hands on to next.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	t.next.QueuedTick(r, pos, block)
}

// Placed is the fire block's onPlace: fire placed in the overworld or the
// Nether, by a player or by spreading, first tries to light a nether portal there; when
// it does, the fire is gone and next is not told. Everything else goes to next.
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.p.IsFire(block) {
		if d := t.dim(r.Dimension()); (d == mcdb.Overworld || d == mcdb.Nether) && t.p.Light(r, d, pos) {
			return
		}
	}
	t.next.Placed(r, pos, block, layer)
}

// NeighbourChanged checks a portal block's frame, else hands on to next.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.p.IsPortal(block) {
		t.p.Check(r, t.dim(r.Dimension()), pos, block)
		return
	}
	t.next.NeighbourChanged(r, pos, from, block, layer)
}

// Next is the ticker this one hands every call it does not take to.
func (t *Ticker) Next() world.BlockTicker { return t.next }

// PassesNeighbour reports whether block on layer is not a portal block, so
// NeighbourChanged only hands it on.
func (t *Ticker) PassesNeighbour(block uint32, layer uint8) bool {
	return layer != 0 || !t.p.IsPortal(block)
}

// PassesPlaced reports whether block on layer is not fire, the only block whose Placed may
// light a portal, so Placed only hands it on.
func (t *Ticker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || !t.p.IsFire(block)
}

// PassesQueued implements world.ChainLink: portals and fire have no queued tick here.
func (*Ticker) PassesQueued(uint32) bool { return true }
