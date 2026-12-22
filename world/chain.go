package world

import "github.com/helix-bedrock/world/cube"

// ChainLink is a BlockTicker that wraps the next ticker of a chain, as vanilla's block
// systems do (redstone wraps falling blocks, which wrap attached blocks, ... down to
// liquids). It says, per block state, when its NeighbourChanged, Placed or QueuedTick does
// nothing of its own, so a ChainDispatch can skip it.
type ChainLink interface {
	BlockTicker
	// Next is the ticker this link hands calls on to, or nil at the end of the chain.
	Next() BlockTicker
	// PassesNeighbour reports whether NeighbourChanged for block on layer only hands the
	// same call, with the same arguments, to Next (or, at the end, does nothing). It must
	// depend on the state alone, never on the world; false is always safe.
	PassesNeighbour(block uint32, layer uint8) bool
	// PassesPlaced is PassesNeighbour for Placed.
	PassesPlaced(block uint32, layer uint8) bool
	// PassesQueued is PassesNeighbour for QueuedTick, which has no layer.
	PassesQueued(block uint32) bool
}

// noLink marks a state whose call no link of the chain acts on.
const noLink = 0xFF

// ChainDispatch is a chain of ChainLinks seen from its first link, with NeighbourChanged,
// Placed and QueuedTick sent straight to the first link that acts on the block's state, instead of
// walking every link that would only hand them on. Every other method goes to the first
// link unchanged. Links that act still hand the call on as they always do, so the links that
// run, their order and their arguments are the same as the walk's. Helix's own plumbing; it
// changes no behaviour.
type ChainDispatch struct {
	BlockTicker
	// links are the chain's links in order, from the first; the last may be a ticker that is
	// not a ChainLink, which ends the walk and is always called.
	links []BlockTicker
	// neighbour holds, per layer (0 and 1) and block state, the index in links of the first
	// link whose NeighbourChanged acts on that state, or noLink when none does. States past
	// its end go to the first link.
	neighbour [2][]uint8
	// placed is neighbour for Placed.
	placed [2][]uint8
	// queued is neighbour for QueuedTick, the same for both layers.
	queued []uint8
}

// NewChainDispatch builds the dispatch for the chain starting at first, for block states 0
// to states-1. It asks each link's Passes methods once per state and
// layer, so the links' tables must be ready. Runs: at boot.
func NewChainDispatch(first BlockTicker, states int) *ChainDispatch {
	d := &ChainDispatch{BlockTicker: first}
	for t := first; t != nil && len(d.links) < noLink; {
		d.links = append(d.links, t)
		l, ok := t.(ChainLink)
		if !ok {
			break
		}
		t = l.Next()
	}
	for layer := range uint8(2) {
		d.neighbour[layer] = d.table(states, layer, ChainLink.PassesNeighbour)
		d.placed[layer] = d.table(states, layer, ChainLink.PassesPlaced)
	}
	d.queued = d.table(states, 0, func(l ChainLink, block uint32, _ uint8) bool { return l.PassesQueued(block) })
	return d
}

// table holds, per block state on layer, the index of the first link that passes reports
// acts, or noLink.
func (d *ChainDispatch) table(states int, layer uint8, passes func(ChainLink, uint32, uint8) bool) []uint8 {
	out := make([]uint8, states)
	for block := range out {
		out[block] = noLink
		for i, t := range d.links {
			if l, ok := t.(ChainLink); !ok || !passes(l, uint32(block), layer) { //nolint:gosec // states fit uint32
				out[block] = uint8(i) //nolint:gosec // links holds fewer than noLink tickers
				break
			}
		}
	}
	return out
}

// target is the link to call for block on layer through table, or nil when none acts. ok is
// false when the tables do not cover the state, for the first link to take it.
func (d *ChainDispatch) target(table *[2][]uint8, block uint32, layer uint8) (t BlockTicker, ok bool) {
	if layer > 1 {
		return d.BlockTicker, d.BlockTicker != nil
	}
	return d.link(table[layer], block)
}

// link is target for one layer's table.
func (d *ChainDispatch) link(table []uint8, block uint32) (t BlockTicker, ok bool) {
	if int(block) >= len(table) {
		return d.BlockTicker, d.BlockTicker != nil
	}
	if i := table[block]; i != noLink {
		return d.links[i], true
	}
	return nil, false
}

// NeighbourChanged runs NeighbourChanged of the first link that acts on block, which hands
// it on down the chain as usual. Runs: owner of the region.
func (d *ChainDispatch) NeighbourChanged(r *Region, pos, from cube.Pos, block uint32, layer uint8) {
	if t, ok := d.target(&d.neighbour, block, layer); ok {
		t.NeighbourChanged(r, pos, from, block, layer)
	}
}

// Placed runs Placed of the first link that acts on block, which hands it on down the chain
// as usual. Runs: owner of the region.
func (d *ChainDispatch) Placed(r *Region, pos cube.Pos, block uint32, layer uint8) {
	if t, ok := d.target(&d.placed, block, layer); ok {
		t.Placed(r, pos, block, layer)
	}
}

// QueuedTick runs QueuedTick of the first link that acts on block, which hands it on down the
// chain as usual. Runs: owner of the region.
func (d *ChainDispatch) QueuedTick(r *Region, pos cube.Pos, block uint32) {
	if t, ok := d.link(d.queued, block); ok {
		t.QueuedTick(r, pos, block)
	}
}
