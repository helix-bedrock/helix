package world

import (
	"slices"
	"sync"

	"github.com/helix-bedrock/world/mcdb"
)

// The edge of a simulation zone. BDS keeps every chunk of a player's view loaded and ticks only
// those of the simulation distance, so a dispenser at the zone's edge still shears the sheep in
// the next chunk. That sheep does not tick, and a mob takes on the component groups its events
// added only as it ticks, so it can be sheared again and again until its chunk ticks.
//
// Helix releases most of the view (stage.go), as keeping it costs memory for every player. Only
// where a block of the zone acts on what stands beside it (BlockEntityReacher) are the chunks
// around that block kept loaded, not ticked, as far as its queued tick asks for
// (tickNeighbourhood).
//
// The saved entities of a chunk that loads there are not in the world until it first ticks, as
// on BDS: after a restart a dispenser finds no sheep across the edge until a player has come
// close enough once. From then on BDS has them there whenever the chunk is loaded, also after the
// player was far away for minutes. Dimension.ticked remembers which chunks those are, as Helix
// lets go of them in between.

// BlockEntityReacher is a block entity whose block acts on the entities in front of it, so
// while it ticks the chunks within tickNeighbourhood of it stay loaded even where they do not
// tick. ReachesBeside must always answer the same for one block entity.
type BlockEntityReacher interface {
	ReachesBeside() bool
}

// holdEdge holds the chunks of v's view outside its simulation zone (v.scratch) that a block in
// the zone reaches, as false in v.held, and releases every other chunk held as false.
func (r *Region) holdEdge(v *Viewer) {
	v.edgeSeen = r.d.reachers.Load()
	v.edge = v.edge[:0]
	far := int64(v.lastRadius) * int64(v.lastRadius)
	for _, in := range v.scratch {
		c, ok := r.chunks[in]
		if !ok {
			continue // Its arrival counts in reachers.
		}
		for _, b := range c.reachers {
			for x := (b[0] - tickNeighbourhood) >> 4; x <= (b[0]+tickNeighbourhood)>>4; x++ {
				for z := (b[2] - tickNeighbourhood) >> 4; z <= (b[2]+tickNeighbourhood)>>4; z++ {
					pos := mcdb.ChunkPos{int32(x), int32(z)} //nolint:gosec // chunk coordinates fit int32
					if v.held[pos] || dist2(pos, v.lastCentre) > far || slices.Contains(v.edge, pos) {
						continue
					}
					v.edge = append(v.edge, pos)
				}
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
		if !sim && !slices.Contains(v.edge, pos) {
			delete(v.held, pos)
			r.release(pos)
		}
	}
}

// arrivesAsleep reports whether the saved entities of the chunk at pos, which just loaded, wait
// until it ticks: only the edges of simulation zones hold it, and it has not ticked since the
// dimension opened.
func (r *Region) arrivesAsleep(pos mcdb.ChunkPos) bool {
	edges := 0
	for _, v := range r.viewers {
		if sim, ok := v.held[pos]; ok && !sim {
			edges++
		}
	}
	return edges > 0 && edges == r.holds[pos] && !r.d.ticked.has(pos)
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
