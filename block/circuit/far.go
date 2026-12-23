package circuit

import (
	"cmp"
	"math/bits"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Circuits past the ticking chunks. BDS keeps every chunk of a view loaded and evaluates the
// circuits in all of them, ticking or not, so a clock or counter made of repeaters, comparators
// and torches runs on anywhere in the view (measured on 1.26.70: it stays in step with one in a
// ticking area up to the last ring but one, whatever its distance). Only the look of its blocks
// waits for their chunk to tick. Out of every view it stands still, and it goes on where it
// stopped once it is back.
//
// Helix lets go of most of a view (world/edge.go). What can run with nothing acting on it needs
// a torch, repeater or comparator, so the chunks with one of those, and the chunks a line at
// their border runs on into, are held loaded, not ticked, while a view or a declared area has
// them: a chunk per redstone build in sight, not the whole view. Which chunks those are is noted
// as each is read to be sent to a player or loads, a bit for each (farDim), so nothing is read
// twice for it.

// isCapacitor reports whether a state is a block whose circuit part works on its own memory
// from one evaluation to the next: what a clock is made of.
func (t *Ticker) isCapacitor(block uint32) bool {
	switch t.kind(block) {
	case kindTorch, kindRepeater, kindComparator:
		return true
	}
	return false
}

// isLine reports whether a state carries a signal on into the block beside it (reachAcross).
func (t *Ticker) isLine(block uint32) bool {
	switch t.kind(block) {
	case kindWire, kindRepeater, kindComparator, kindTorch, kindObserver, kindPoweredRail, kindTripWire:
		return true
	}
	return false
}

const (
	// farShift makes the squares of a chunkBits 32 chunks wide.
	farShift = 5
	// farEvery is how many ticks pass between two looks at what the views hold.
	farEvery = 10
	// farBurst is how many chunks one look starts to load; the next goes on with the rest.
	farBurst = 64
	// farReads is how many chunks of declared areas one look has read to see what is in them.
	farReads = 8
)

// chunkBits is a set of chunks, a bit each, in squares of 32 by 32.
type chunkBits map[mcdb.ChunkPos]*[1 << farShift]uint32

// at is the square, row and bit of the chunk at pos.
func (chunkBits) at(pos mcdb.ChunkPos) (square mcdb.ChunkPos, row int32, bit uint32) {
	const mask = 1<<farShift - 1
	return mcdb.ChunkPos{pos[0] >> farShift, pos[1] >> farShift}, pos[1] & mask, 1 << uint32(pos[0]&mask) //nolint:gosec // masked
}

// has reports whether pos is in the set.
func (b chunkBits) has(pos mcdb.ChunkPos) bool {
	square, row, bit := b.at(pos)
	s := b[square]
	return s != nil && s[row]&bit != 0
}

// add puts pos in the set and reports whether it was not there.
func (b chunkBits) add(pos mcdb.ChunkPos) bool {
	square, row, bit := b.at(pos)
	s := b[square]
	if s == nil {
		s = new([1 << farShift]uint32)
		b[square] = s
	}
	added := s[row]&bit == 0
	s[row] |= bit
	return added
}

// remove takes pos out of the set.
func (b chunkBits) remove(pos mcdb.ChunkPos) {
	square, row, bit := b.at(pos)
	if s := b[square]; s != nil {
		s[row] &^= bit
	}
}

// farDim is what a dimension's circuits past the ticking chunks need: which chunks have some,
// and the tickets that hold those in view. Its methods are safe for use by many goroutines at
// once.
type farDim struct {
	// next is the world tick of the next look (step), read without mu.
	next atomic.Int64

	// mu guards everything below.
	mu sync.Mutex
	// running are the chunks with a circuit that may run on its own, seen those looked at.
	running, seen chunkBits
	// changed asks for a look though no view moved: a chunk came in, or work was left over.
	changed bool
	// tickets hold the running chunks in a view or a declared area.
	tickets map[mcdb.ChunkPos]*world.Ticket
	// views and boxes are the areas of the last look; the others are where the next is made.
	views, nextViews []world.View
	boxes, nextBoxes [][4]int32
	// near are the areas that touch the square being looked at.
	near []world.View
}

// farOf returns the dimension's farDim. Runs: anywhere.
func (t *Ticker) farOf(d *world.Dimension) *farDim {
	if f, ok := t.far.Load(d); ok {
		return f.(*farDim) //nolint:forcetypeassert // only farDims are stored
	}
	f, _ := t.far.LoadOrStore(d, &farDim{running: chunkBits{}, seen: chunkBits{}, tickets: map[mcdb.ChunkPos]*world.Ticket{}})
	return f.(*farDim) //nolint:forcetypeassert // only farDims are stored
}

// mark notes that the chunk at pos has a circuit that may run on its own, and reports whether
// that is new.
func (f *farDim) mark(pos mcdb.ChunkPos) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	added := f.running.add(pos)
	f.changed = f.changed || added
	return added
}

// marked reports whether mark noted the chunk at pos.
func (f *farDim) marked(pos mcdb.ChunkPos) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running.has(pos)
}

// unmark forgets the chunk at pos, unless one beside it is marked: a line may run in from there.
func (f *farDim) unmark(pos mcdb.ChunkPos) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, by := range [...]mcdb.ChunkPos{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		if f.running.has(mcdb.ChunkPos{pos[0] + by[0], pos[1] + by[1]}) {
			return
		}
	}
	f.running.remove(pos)
}

// ChunkSeen notes whether a chunk read to be sent to a player has a circuit that may run on
// its own (world.SeenTicker). Runs: a worker.
func (t *Ticker) ChunkSeen(d *world.Dimension, pos mcdb.ChunkPos, c *chunk.Chunk) {
	found := false
	for _, sub := range c.Sub() {
		if sub == nil || len(sub.Layers()) == 0 {
			continue
		}
		palette := sub.Layers()[0].Palette()
		for i := range palette.Len() {
			if t.isCapacitor(palette.Value(uint16(i))) { //nolint:gosec // palettes are small
				found = true
				break
			}
		}
	}
	f := t.farOf(d)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen.add(pos)
	if found && f.running.add(pos) {
		f.changed = true
	}
}

// step holds the running chunks the views and declared areas of d cover, and lets go of the
// others, every farEvery ticks when something changed. Any region of the dimension may take the
// turn. Allocates nothing while nothing changes.
func (f *farDim) step(d *world.Dimension, tick int64) {
	next := f.next.Load()
	// A next far ahead is of a clock that was set back.
	if tick < next && next-tick <= farEvery || !f.next.CompareAndSwap(next, tick+farEvery) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextViews, f.nextBoxes = d.Views(f.nextViews[:0]), d.DeclaredBoxes(f.nextBoxes[:0])
	slices.SortFunc(f.nextViews, func(a, b world.View) int {
		return cmp.Or(cmp.Compare(a.Centre[0], b.Centre[0]), cmp.Compare(a.Centre[1], b.Centre[1]), cmp.Compare(a.Radius, b.Radius))
	})
	slices.SortFunc(f.nextBoxes, func(a, b [4]int32) int { return slices.Compare(a[:], b[:]) })
	if !f.changed && slices.Equal(f.views, f.nextViews) && slices.Equal(f.boxes, f.nextBoxes) {
		return
	}
	f.changed = false
	f.views, f.nextViews = f.nextViews, f.views
	f.boxes, f.nextBoxes = f.nextBoxes, f.boxes
	for pos, t := range f.tickets {
		if !f.running.has(pos) || !covered(f.views, f.boxes, pos) {
			t.Release()
			delete(f.tickets, pos)
		}
	}
	f.holdCovered(d)
	f.lookAround(d)
}

// covered reports whether one of the areas has the chunk at pos.
func covered(views []world.View, boxes [][4]int32, pos mcdb.ChunkPos) bool {
	for _, v := range views {
		if v.Contains(pos) {
			return true
		}
	}
	for _, b := range boxes {
		if pos[0] >= b[0] && pos[0] <= b[2] && pos[1] >= b[1] && pos[1] <= b[3] {
			return true
		}
	}
	return false
}

// holdCovered takes a ticket for each running chunk an area has and none holds yet, at most
// farBurst. Runs: under mu.
func (f *farDim) holdCovered(d *world.Dimension) {
	const side = 1 << farShift
	left := farBurst
	for square, rows := range f.running {
		x0, z0 := square[0]<<farShift, square[1]<<farShift
		f.near = f.near[:0]
		for _, v := range f.views {
			if v.Centre[0]+v.Radius >= x0 && v.Centre[0]-v.Radius < x0+side && v.Centre[1]+v.Radius >= z0 && v.Centre[1]-v.Radius < z0+side {
				f.near = append(f.near, v)
			}
		}
		if len(f.near) == 0 && len(f.boxes) == 0 {
			continue
		}
		for row, word := range rows {
			for ; word != 0; word &= word - 1 {
				pos := mcdb.ChunkPos{x0 + int32(bits.TrailingZeros32(word)), z0 + int32(row)} //nolint:gosec // below 32
				if _, ok := f.tickets[pos]; ok || !covered(f.near, f.boxes, pos) {
					continue
				}
				if left == 0 {
					f.changed = true
					return
				}
				left--
				f.tickets[pos] = d.KeepLoaded(world.Chunks(pos), false)
			}
		}
	}
}

// lookAround has the chunks of the declared areas nobody was sent yet read once, a few at a
// time, to learn which have a circuit. Runs: under mu.
func (f *farDim) lookAround(d *world.Dimension) {
	left := farReads
	for _, b := range f.boxes {
		for x := b[0]; x <= b[2]; x++ {
			for z := b[1]; z <= b[3]; z++ {
				pos := mcdb.ChunkPos{x, z}
				if f.seen.has(pos) {
					continue
				}
				if left == 0 {
					f.changed = true
					return
				}
				left--
				f.seen.add(pos)
				d.LookAt(pos)
			}
		}
	}
}

// markChunk notes the chunk at pos of c's region if it has a torch, repeater or comparator,
// and if it is noted, the chunks its lines run on into.
func (t *Ticker) markChunk(c *regionCircuit, pos mcdb.ChunkPos) {
	found := false
	c.r.FindBlocks(pos, t.isCapacitor, func(cube.Pos, uint32) { found = true })
	if found {
		c.far.mark(pos)
	}
}

// markAcross notes the chunks the lines at the border of the chunk at pos run on into.
func (t *Ticker) markAcross(c *regionCircuit, pos mcdb.ChunkPos) {
	c.r.FindBlocks(pos, t.isLine, func(p cube.Pos, block uint32) { t.reachAcross(c, p, block) })
}

// parkedParts is how many circuit parts parking keeps at most, about 48 bytes each: 12 MB. The
// chunks that left longest ago go first; their circuits start from what their blocks show, as
// after a restart. BDS keeps all of them for as long as it runs.
const parkedParts = 1 << 18

// parkedKey is one chunk of one dimension.
type parkedKey struct {
	d   *world.Dimension
	pos mcdb.ChunkPos
}

// parkedChunk is what the circuit parts of an unloaded chunk remember, and its turn to go.
type parkedChunk struct {
	states []redstone.State
	turn   uint64
}

// parking keeps what circuits remember while their chunks are not loaded, so they go on where
// they stopped, as on BDS, where they stay in the graph and stand still. Its methods are safe
// for use by many goroutines at once.
type parking struct {
	mu     sync.Mutex
	chunks map[parkedKey]parkedChunk
	// order is the keys by turn, first in first out; one whose turn is not its chunk's was
	// taken out since.
	order []parkedTurn
	// parts counts the states kept, turn the chunks ever kept.
	parts int
	turn  uint64
}

// parkedTurn is a chunk's place in parking.order.
type parkedTurn struct {
	key  parkedKey
	turn uint64
}

// put keeps the states of a chunk, and forgets the oldest chunks past limit parts.
func (p *parking) put(key parkedKey, states []redstone.State, limit int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.chunks == nil {
		p.chunks = map[parkedKey]parkedChunk{}
	}
	p.parts += len(states) - len(p.chunks[key].states)
	p.turn++
	p.chunks[key] = parkedChunk{states: states, turn: p.turn}
	p.order = append(p.order, parkedTurn{key, p.turn})
	for p.parts > limit && len(p.order) > 0 {
		o := p.order[0]
		p.order = p.order[1:]
		if c, ok := p.chunks[o.key]; ok && c.turn == o.turn {
			p.parts -= len(c.states)
			delete(p.chunks, o.key)
		}
	}
	if len(p.order) > 2*len(p.chunks)+64 {
		p.order = slices.DeleteFunc(p.order, func(o parkedTurn) bool { return p.chunks[o.key].turn != o.turn })
	}
}

// take gives the states kept for a chunk back, nil for none.
func (p *parking) take(key parkedKey) []redstone.State {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.chunks[key]
	if !ok {
		return nil
	}
	delete(p.chunks, key)
	p.parts -= len(c.states)
	return c.states
}

// parkUnloaded takes the circuits of the chunks that left the region out of its graph and keeps
// what they remember. Runs: owner of the region.
func (t *Ticker) parkUnloaded(c *regionCircuit) {
	gone := map[redstone.Pos]bool{}
	c.sys.EachChunk(func(origin redstone.Pos, _ int) {
		pos := mcdb.ChunkPos{origin.X >> 4, origin.Z >> 4}
		if c.r.ChunkLoaded(pos) {
			return
		}
		gone[origin] = true
		states := c.sys.ChunkStates(origin, nil)
		if !slices.ContainsFunc(states, func(s redstone.State) bool {
			return s.Kind == redstone.KindTorch || s.Kind == redstone.KindRepeater || s.Kind == redstone.KindComparator
		}) {
			c.far.unmark(pos)
		}
		if len(states) > 0 {
			t.parked.put(parkedKey{c.r.Dimension(), pos}, slices.Clip(states), parkedParts)
		}
	})
	if len(gone) > 0 {
		c.sys.DropChunks(func(origin redstone.Pos) bool { return gone[origin] })
	}
}
