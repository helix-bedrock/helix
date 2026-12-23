package circuit

import (
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/mcdb"
)

// Inside is the private work of a Ticker that the tests in test/ start themselves.
type Inside struct {
	// FarStep is the look at which circuits past the ticking chunks of d the views hold, at the
	// world tick given. Runs: anywhere.
	FarStep func(d *world.Dimension, tick int64)
}

// Inside gives the engine's own tests the Ticker's private work. A Key that is not valid gets an
// empty Inside.
func (t *Ticker) Inside(k inside.Key) Inside {
	if !k.Valid() {
		return Inside{}
	}
	return Inside{FarStep: func(d *world.Dimension, tick int64) { t.farOf(d).step(d, tick) }}
}

// ParkingInside is an empty store of its own for what the circuits of unloaded chunks remember,
// apart from any Ticker's.
type ParkingInside struct {
	// Put keeps the states of a chunk, and forgets the oldest chunks past limit parts.
	Put func(pos mcdb.ChunkPos, states []redstone.State, limit int)
	// Take gives the states kept for a chunk back, nil for none.
	Take func(pos mcdb.ChunkPos) []redstone.State
	// Kept is how many parts and chunks are kept, and how many turns are noted for them.
	Kept func() (parts, chunks, turns int)
}

// InsideParking gives the engine's own tests a new store. A Key that is not valid gets an empty
// ParkingInside.
func InsideParking(k inside.Key) ParkingInside {
	if !k.Valid() {
		return ParkingInside{}
	}
	p := &parking{}
	return ParkingInside{
		Put: func(pos mcdb.ChunkPos, states []redstone.State, limit int) {
			p.put(parkedKey{pos: pos}, states, limit)
		},
		Take: func(pos mcdb.ChunkPos) []redstone.State { return p.take(parkedKey{pos: pos}) },
		Kept: func() (parts, chunks, turns int) {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.parts, len(p.chunks), len(p.order)
		},
	}
}

// FarInside is an empty record of its own of the chunks with circuits that may run on their own,
// apart from any dimension's.
type FarInside struct {
	// Mark notes a chunk, and reports whether that is new.
	Mark func(pos mcdb.ChunkPos) bool
	// Marked reports whether a chunk is noted.
	Marked func(pos mcdb.ChunkPos) bool
	// Unmark forgets a chunk without circuits of its own, unless a line may run into it.
	Unmark func(pos mcdb.ChunkPos)
	// Remove forgets a chunk whatever is beside it.
	Remove func(pos mcdb.ChunkPos)
}

// InsideFar gives the engine's own tests a new record. A Key that is not valid gets an empty
// FarInside.
func InsideFar(k inside.Key) FarInside {
	if !k.Valid() {
		return FarInside{}
	}
	f := &farDim{running: chunkBits{}, seen: chunkBits{}}
	return FarInside{Mark: f.mark, Marked: f.marked, Unmark: f.unmark, Remove: func(pos mcdb.ChunkPos) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.running.remove(pos)
	}}
}
