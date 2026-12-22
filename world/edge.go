package world

import (
	"slices"
	"sync"

	"github.com/helix-bedrock/world/mcdb"
)

// The edge of a simulation zone. BDS keeps every chunk of a player's view loaded and ticks only
// those of the simulation distance, so whatever reaches past the zone (a dispenser shearing the
// sheep in the next chunk, redstone, a pressure plate, a projectile) still finds that chunk
// loaded there. It does not tick: a sheep sheared there takes on the change only as it ticks, so
// it can be sheared again and again until its chunk ticks.
//
// Helix releases most of the view (stage.go), as keeping it costs memory for every player. The
// ring of chunks around the zone, every chunk beside one of its chunks (diagonals too) that is
// in the view, is held loaded, not ticked. A chunk of the view further out is loaded when
// something acts there (Reach): a write, a redstone line running into it, an entity that ticks
// anywhere flying towards it. It is held as the ring is until it leaves the view. The tick does
// not wait for it, so what acts there loads it ahead where it can: a projectile the chunks on its
// way, a redstone line the chunk it runs into when its own chunk loads. Plain reads and scans
// (light, mob searches, area checks) load nothing, so a quiet border does not grow.
//
// The saved entities of a chunk that loads there are not in the world until it first ticks, as
// on BDS: after a restart a dispenser finds no sheep across the edge until a player has come
// close enough once. From then on BDS has them there whenever the chunk is loaded, also after the
// player was far away for minutes. Dimension.ticked remembers which chunks those are, as Helix
// lets go of them in between.

// holdEdge holds the ring of chunks around v's simulation zone (v.scratch) that are in its view
// as false in v.held, and releases every other chunk held as false. Runs on every rezone, not
// every tick.
func (r *Region) holdEdge(v *Viewer) {
	v.edge = v.edge[:0]
	far := int64(v.lastRadius) * int64(v.lastRadius)
	for _, in := range v.scratch {
		for x := in[0] - 1; x <= in[0]+1; x++ {
			for z := in[1] - 1; z <= in[1]+1; z++ {
				pos := mcdb.ChunkPos{x, z}
				if v.held[pos] || dist2(pos, v.lastCentre) > far || slices.Contains(v.edge, pos) {
					continue
				}
				v.edge = append(v.edge, pos)
			}
		}
	}
	for _, pos := range v.edge {
		if _, ok := v.held[pos]; !ok {
			v.held[pos] = false
			r.hold(pos)
		}
	}
	for pos, sim := range v.held {
		if sim || slices.Contains(v.edge, pos) || dist2(pos, v.lastCentre) <= far && slices.Contains(v.touched, pos) {
			continue
		}
		delete(v.held, pos)
		r.release(pos)
	}
	v.touched = slices.DeleteFunc(v.touched, func(pos mcdb.ChunkPos) bool {
		_, ok := v.held[pos]
		return !ok
	})
}

// maxMissed is how many chunks one tick notes for holdTouched: a burst is loaded over the
// next ticks, as what acts there reaches again.
const maxMissed = 16

// Reach tells the region something acts on the chunk at pos, or is about to: if it is not
// loaded or held and is in the view of one of the region's players, it is loaded at the end of
// the tick, without ticking, as BDS has every chunk of a view loaded. Nothing in parallel work.
// Runs: owner.
func (r *Region) Reach(pos mcdb.ChunkPos) {
	if r.parallel.Load() || len(r.missed) == maxMissed || r.holds[pos] > 0 {
		return
	}
	if n := len(r.missed); n > 0 && r.missed[n-1] == pos {
		return
	}
	r.missed = append(r.missed, pos)
}

// holdTouched holds each chunk the tick reached that is not held already and is in the view of
// one of the region's viewers, for the first such viewer, as its ring is held: loaded, not
// ticked, until it leaves that view (holdEdge). One in no view but in a declared area (a
// player's spawn point, what a map follows) is loaded for that area (AreaHold). Runs once a
// tick.
func (r *Region) holdTouched() {
	for _, pos := range r.missed {
		if r.holds[pos] > 0 {
			continue
		}
		viewed := false
		for _, v := range r.viewers {
			if v.lastRadius < 0 || dist2(pos, v.lastCentre) > int64(v.lastRadius)*int64(v.lastRadius) {
				continue
			}
			v.held[pos] = false
			v.touched = append(v.touched, pos)
			r.hold(pos)
			viewed = true
			break
		}
		if !viewed {
			r.d.areas.reached(r.d, pos)
		}
	}
	r.missed = r.missed[:0]
}

// arrivesAsleep reports whether the saved entities of the chunk at pos, which just loaded, wait
// until it ticks: only holds that do not tick it (the edges of simulation zones, tickets
// without ticking) keep it, and it has not ticked since the dimension opened.
func (r *Region) arrivesAsleep(pos mcdb.ChunkPos) bool {
	frozen := 0
	for _, v := range r.viewers {
		if sim, ok := v.held[pos]; ok && !sim {
			frozen++
		}
	}
	for _, h := range r.tickets {
		if !h.t.ticking {
			for _, c := range h.chunks {
				if c == pos {
					frozen++
				}
			}
		}
	}
	return frozen > 0 && frozen == r.holds[pos] && !r.d.ticked.has(pos)
}

// wakeEntities brings the saved entities of the chunk at pos into the world if they still wait
// for it to tick.
func (r *Region) wakeEntities(pos mcdb.ChunkPos) {
	if c, ok := r.chunks[pos]; ok && c.asleep {
		c.asleep = false
		c.savedLive = r.loadEntities(c)
	}
}

// tickedShift makes tickedChunks' squares 32 chunks wide: 128 bytes each.
const tickedShift = 5

// tickedChunks is a set of chunks, one bit each, so a server that runs for weeks keeps it
// small. Safe for use by many goroutines at once.
type tickedChunks struct {
	mu      sync.Mutex
	squares map[mcdb.ChunkPos]*[1 << tickedShift]uint32
}

// at is the square, row and bit of the chunk at pos.
func (*tickedChunks) at(pos mcdb.ChunkPos) (square mcdb.ChunkPos, row int32, bit uint32) {
	const mask = 1<<tickedShift - 1
	return mcdb.ChunkPos{pos[0] >> tickedShift, pos[1] >> tickedShift}, pos[1] & mask, 1 << uint32(pos[0]&mask) //nolint:gosec // masked
}

// add puts the chunk at pos in the set.
func (t *tickedChunks) add(pos mcdb.ChunkPos) {
	square, row, bit := t.at(pos)
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.squares[square]
	if s == nil {
		if t.squares == nil {
			t.squares = map[mcdb.ChunkPos]*[1 << tickedShift]uint32{}
		}
		s = new([1 << tickedShift]uint32)
		t.squares[square] = s
	}
	s[row] |= bit
}

// has reports whether the chunk at pos is in the set.
func (t *tickedChunks) has(pos mcdb.ChunkPos) bool {
	square, row, bit := t.at(pos)
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.squares[square]
	return s != nil && s[row]&bit != 0
}
