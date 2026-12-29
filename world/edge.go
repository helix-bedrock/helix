package world

import (
	"slices"
	"sync"
	"sync/atomic"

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
// close enough once. From then on they are awake until BDS unloads the chunk, that is until it
// is in no view, declared area or reach of a ticking area; after that they wait for its next
// tick again (measured on 1.26.70). Dimension.ticked remembers which chunks are awake, as Helix
// lets go of them in between, and resting.go what a command finds there meanwhile.
//
// A ticking area has the same ring: the chunks beside it that are in a player's view are held
// for that view, loaded, not ticked, so a blast or a flow at the area's edge changes them at once
// (measured on 1.26.70). One in no view is not loaded on BDS either: what reaches there does
// nothing.

// holdEdge holds the ring of chunks around v's simulation zone (v.scratch) and around each
// ticking area that are in its view as false in v.held, and releases every other chunk held as
// false. Runs on every rezone, not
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
	v.areasSeen = r.d.tickingAreas.turn.Load()
	if list := r.d.tickingAreas.list.Load(); list != nil {
		for _, box := range *list {
			v.edge = edgeAround(v, box, far, v.edge)
		}
	}
	for _, pos := range v.edge {
		if _, ok := v.held[pos]; !ok {
			v.held[pos] = false
			r.holdAs(pos, v.nextZoned(pos))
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
			r.holdAs(pos, v.nextZoned(pos))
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

// remove takes the chunk at pos out of the set.
func (t *tickedChunks) remove(pos mcdb.ChunkPos) {
	square, row, bit := t.at(pos)
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.squares[square]; s != nil {
		s[row] &^= bit
	}
}

// has reports whether the chunk at pos is in the set.
func (t *tickedChunks) has(pos mcdb.ChunkPos) bool {
	square, row, bit := t.at(pos)
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.squares[square]
	return s != nil && s[row]&bit != 0
}

// edgeAround appends to dst the chunks around the chunk box (min X, min Z, max X, max Z) that
// are in v's view, out of its simulation zone and not in dst yet. far is the view radius
// squared. Runs: owner.
func edgeAround(v *Viewer, box [4]int32, far int64, dst []mcdb.ChunkPos) []mcdb.ChunkPos {
	add := func(pos mcdb.ChunkPos) {
		if !v.held[pos] && dist2(pos, v.lastCentre) <= far && !slices.Contains(dst, pos) {
			dst = append(dst, pos)
		}
	}
	for x := box[0] - 1; x <= box[2]+1; x++ {
		add(mcdb.ChunkPos{x, box[1] - 1})
		add(mcdb.ChunkPos{x, box[3] + 1})
	}
	for z := box[1]; z <= box[3]; z++ {
		add(mcdb.ChunkPos{box[0] - 1, z})
		add(mcdb.ChunkPos{box[2] + 1, z})
	}
	return dst
}

// tickingBoxes are a dimension's ticking areas, chunk boxes (min X, min Z, max X, max Z), each
// counted once however many holds have it. Lookups read a copy made on each change, so they
// take no lock. Its methods are safe for use by many goroutines at once.
type tickingBoxes struct {
	// mu guards counts and the making of list.
	mu     sync.Mutex
	counts map[[4]int32]int32
	// list is the boxes of counts, remade on each change.
	list atomic.Pointer[[][4]int32]
	// turn counts the changes, so the views work their edges out again.
	turn atomic.Uint64
}

// add counts the box once more.
func (b *tickingBoxes) add(box [4]int32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.counts == nil {
		b.counts = map[[4]int32]int32{}
	}
	b.counts[box]++
	if b.counts[box] == 1 {
		b.remake()
	}
}

// remove counts the box once less.
func (b *tickingBoxes) remove(box [4]int32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.counts[box]--; b.counts[box] <= 0 {
		delete(b.counts, box)
		b.remake()
	}
}

// remake makes list again from counts and starts a new turn. Runs: under mu.
func (b *tickingBoxes) remake() {
	list := make([][4]int32, 0, len(b.counts))
	for box := range b.counts {
		list = append(list, box)
	}
	b.list.Store(&list)
	b.turn.Add(1)
}
