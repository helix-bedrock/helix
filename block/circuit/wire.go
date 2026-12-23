package circuit

import (
	"maps"

	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
)

// tickWireAround has the wire on the levels above and below pos look at its
// connections next tick: it is not next to pos, so it hears nothing else. When
// wire went away every one does; when wire came only those that would change.
func (t *Ticker) tickWireAround(c *regionCircuit, pos cube.Pos, removed bool) {
	for _, f := range wireSides {
		n := fromPos(toPos(pos).Side(f.face))
		for _, dy := range [...]int{1, -1} {
			at := cube.Pos{n[0], n[1] + dy, n[2]}
			b, ok := c.r.Block(at, 0)
			if ok && t.kind(b) == kindWire && (removed || t.wireState(c.r, at, b) != b) {
				c.r.ScheduleTick(at, b, 1, 0)
			}
		}
	}
}

// wireSides are the four sides of wire with their states, in the order BDS reads
// them.
var wireSides = [...]struct {
	state string
	face  redstone.Face
}{
	{statename.RedstoneNorth, redstone.North},
	{statename.RedstoneEast, redstone.East},
	{statename.RedstoneSouth, redstone.South},
	{statename.RedstoneWest, redstone.West},
}

// Wire connection values.
const (
	// WireNone is a side of wire that joins nothing.
	WireNone = iota
	// WireSide is a side of wire that joins the block beside it.
	WireSide
	// WireUp is a side of wire that joins wire one level up.
	WireUp
)

// wireNames are the state values of a connection.
var wireNames = [...]string{statename.ValueNone, statename.ValueSide, statename.ValueUp}

// wireState is the state wire at pos should have. With one side joined the wire
// runs on straight through; with none it joins all four.
func (t *Ticker) wireState(r *world.Region, pos cube.Pos, block uint32) uint32 {
	var v [4]int
	var cc world.ChunkCache
	// The block above is the same for all four sides: read it once.
	above, _ := r.CachedBlock(&cc, cube.Pos{pos[0], pos[1] + 1, pos[2]}, 0)
	upOpen := !t.stopsWire(above)
	for i, f := range wireSides {
		v[i] = t.wireConnection(r, &cc, pos, f.face, upOpen)
	}
	n, e, s, w := v[0], v[1], v[2], v[3]
	if n|s|v[3] == 0 {
		w = WireSide
	}
	if v[1]|n|s == 0 {
		e = WireSide
	}
	if n|v[1]|v[3] == 0 {
		n = WireSide
	}
	if s|v[1]|v[3] == 0 {
		s = WireSide
	}
	return t.WireStateOf(block, n, e, s, w)
}

// WireCombos is how many sets of connections wire has: three values on each of four sides.
const WireCombos = 81

// WireStateOf is block with its connection states set to n, e, s and w, each one of
// WireNone, WireSide and WireUp, or block if it has no such state. The registry never changes, so the answer is looked up once per
// state and set of connections; filling a table twice at once is harmless, as both fill
// it the same.
func (t *Ticker) WireStateOf(block uint32, n, e, s, w int) uint32 {
	if int(block) >= len(t.wireStates) {
		return t.LookupWireState(block, n, e, s, w)
	}
	tab := t.wireStates[block].Load()
	if tab == nil {
		tab = new([WireCombos]uint32)
		for i := range tab {
			tab[i] = t.LookupWireState(block, i/27, i/9%3, i/3%3, i%3)
		}
		t.wireStates[block].Store(tab)
	}
	return tab[n*27+e*9+s*3+w]
}

// LookupWireState is WireStateOf through the registry.
func (t *Ticker) LookupWireState(block uint32, n, e, s, w int) uint32 {
	next := maps.Clone(t.blocks.States(block))
	for i, val := range [...]int{n, e, s, w} {
		next[wireSides[i].state] = wireNames[val]
	}
	if id, ok := t.blocks.StateID(t.blocks.Name(block), next); ok {
		return id
	}
	return block
}

// refreshWire gives the wire at pos the connections it should have.
func (t *Ticker) refreshWire(c *regionCircuit, pos cube.Pos) {
	block, ok := c.r.Block(pos, 0)
	if !ok || t.kind(block) != kindWire {
		return
	}
	if id := t.wireState(c.r, pos, block); id != block {
		t.setByCircuit(c, pos, id)
	}
}

// wireConnection is how wire at pos joins the block on side f. Wire one level up
// comes first, unless a conductor above stops it, then what is on the side, then
// wire one level down, unless a conductor on the side stops it. upOpen is whether the block
// above pos lets wire run up (stopsWire is false for it).
func (t *Ticker) wireConnection(r *world.Region, cc *world.ChunkCache, pos cube.Pos, f redstone.Face, upOpen bool) int {
	side := fromPos(toPos(pos).Side(f))
	aboveSide := cube.Pos{side[0], side[1] + 1, side[2]}
	if upOpen {
		if b, ok := r.CachedBlock(cc, aboveSide, 0); ok && t.kind(b) == kindWire && t.attach.WireSurvives(r, aboveSide) {
			if s, ok := r.CachedBlock(cc, side, 0); ok && t.attach.Supports(s, cube.Face(f.Opposite())) {
				return WireUp
			}
			return WireSide
		}
	}
	b, ok := r.CachedBlock(cc, side, 0)
	if !ok {
		return WireNone
	}
	if t.joinsWire(b, f) {
		return WireSide
	}
	if t.stopsWire(b) {
		return WireNone
	}
	if under, ok := r.CachedBlock(cc, cube.Pos{side[0], side[1] - 1, side[2]}, 0); ok && t.kind(under) == kindWire {
		return WireSide
	}
	return WireNone
}

// stopsWire is whether a state keeps wire from running up or down past it.
func (t *Ticker) stopsWire(block uint32) bool {
	return int(block) < len(t.stops) && t.stops[block]
}

// joinsWire is whether wire connects to a state on its side f.
func (t *Ticker) joinsWire(block uint32, f redstone.Face) bool {
	if int(block) >= len(t.joins) {
		return false
	}
	switch t.joins[block] {
	case joinAll:
		return true
	case joinLine:
		d := cardinalFace(t.blocks.States(block))
		return f == d || f == d.Opposite()
	case joinFacing:
		states := t.blocks.States(block)
		if v, ok := states[statename.FacingDirection].(int32); ok {
			return faceFromIndex(v) == f
		}
		return observerFace(states) == f
	case joinNotFront:
		return t.pistonFront(block) != f.Opposite()
	}
	return false
}
