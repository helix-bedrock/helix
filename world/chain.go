package world

import "github.com/helix-bedrock/world/cube"

// ChainLink is a BlockTicker that wraps the next ticker of a chain, as vanilla's block
// systems do (redstone wraps falling blocks, which wrap attached blocks, ... down to
// liquids). It says, per block state, when its NeighbourChanged does nothing of its own, so
// a NeighbourDispatch can skip it.
type ChainLink interface {
	BlockTicker
	// Next is the ticker this link hands calls on to, or nil at the end of the chain.
	Next() BlockTicker
	// PassesNeighbour reports whether NeighbourChanged for block on layer only hands the
	// same call, with the same arguments, to Next (or, at the end, does nothing). It must
	// depend on the state alone, never on the world; false is always safe.
	PassesNeighbour(block uint32, layer uint8) bool
}

// noLink marks a state whose NeighbourChanged no link of the chain acts on.
const noLink = 0xFF

// NeighbourDispatch is a chain of ChainLinks seen from its first link, with
// NeighbourChanged sent straight to the first link that acts on the block's state, instead
// of walking every link that would only hand it on. Every other method goes to the first
// link unchanged. Links that act still hand the call on as they always do, so the links
// that run, their order and their arguments are the same as the walk's. Helix's own
// plumbing; it changes no behaviour.
type NeighbourDispatch struct {
	BlockTicker
	// links are the chain's links in order, from the first; the last may be a ticker that is
	// not a ChainLink, which ends the walk and is always called.
	links []BlockTicker
	// first holds, per layer (0 and 1) and block state, the index in links of the first link
	// whose NeighbourChanged acts on that state, or noLink when none does. States past its
	// end go to the first link.
	first [2][]uint8
}

// NewNeighbourDispatch builds the dispatch for the chain starting at first, for block
// states 0 to states-1. It asks each link's PassesNeighbour once per state and layer, so
// the links' tables must be ready. Runs: at boot.
func NewNeighbourDispatch(first BlockTicker, states int) *NeighbourDispatch {
	d := &NeighbourDispatch{BlockTicker: first}
	for t := first; t != nil && len(d.links) < noLink; {
		d.links = append(d.links, t)
		l, ok := t.(ChainLink)
		if !ok {
			break
		}
		t = l.Next()
	}
	for layer := range d.first {
		table := make([]uint8, states)
		for block := range table {
			table[block] = d.firstActing(uint32(block), uint8(layer)) //nolint:gosec // states and layers are small
		}
		d.first[layer] = table
	}
	return d
}

// firstActing is the index of the first link that acts on block on layer, or noLink.
func (d *NeighbourDispatch) firstActing(block uint32, layer uint8) uint8 {
	for i, t := range d.links {
		l, ok := t.(ChainLink)
		if !ok || !l.PassesNeighbour(block, layer) {
			return uint8(i) //nolint:gosec // links holds fewer than noLink tickers
		}
	}
	return noLink
}

// NeighbourChanged runs NeighbourChanged of the first link that acts on block, which hands
// it on down the chain as usual. Runs: owner of the region.
func (d *NeighbourDispatch) NeighbourChanged(r *Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer > 1 || int(block) >= len(d.first[layer]) {
		if d.BlockTicker != nil {
			d.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
		}
		return
	}
	if i := d.first[layer][block]; i != noLink {
		d.links[i].NeighbourChanged(r, pos, from, block, layer)
	}
}
