package world

import (
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/world/mcdb"
)

// Holder names what keeps an area of chunks loaded when no player stands in it. BDS gives each
// such source its own area; Helix keeps them apart the same way, so one source moving or ending
// never drops another's chunks.
type Holder uint8

// The holders, each with the rule it follows.
const (
	// HolderSpawn is a player's own spawn point: a square around it, loaded but not ticked,
	// while the player is online. Declared (see AreaHold).
	HolderSpawn Holder = iota + 1
	// HolderMap is a player a map follows: a square around it, loaded but not ticked, moved
	// when the map updates. Declared (see AreaHold).
	HolderMap
	// HolderCommand is the area a command acts on, for as long as it runs.
	HolderCommand
	// HolderTickingArea is a ticking area: loaded and ticked until it is removed.
	HolderTickingArea
	// HolderGateway is an End gateway placing its pair.
	HolderGateway
)

// String is the holder's name, as debug views show it.
func (h Holder) String() string {
	switch h {
	case HolderSpawn:
		return "spawn"
	case HolderMap:
		return "map"
	case HolderCommand:
		return "command"
	case HolderTickingArea:
		return "ticking area"
	case HolderGateway:
		return "gateway"
	}
	return "unknown"
}

// declared reports whether the holder's areas are declared rather than loaded: loaded, not
// ticked on BDS, which a chunk only shows when something acts on it.
func (h Holder) declared() bool { return h == HolderSpawn || h == HolderMap }

// AreaHold is one holder's box of chunks, kept until Release, and moved as the holder moves: a
// move to the same chunks does nothing and allocates nothing, so a holder may move it each
// tick. Its methods are safe for use by many goroutines at once.
//
// What the box does depends on the holder. A ticking area's box is loaded and ticked; a
// command's or a gateway's is loaded. The boxes BDS keeps loaded but never ticks (spawn points,
// maps) are only declared: a loaded chunk that does not tick changes nothing until something
// acts on it, so Helix records the box, a few bytes, and loads a chunk of it only when
// something reaches for it (a block write, an entity on its way, a redstone line running in),
// as it does for the chunks of a player's view. To the world the chunk is then there, as on
// BDS; until then it costs no memory. Boxes declared twice, as by two players with one bed,
// are kept once.
type AreaHold struct {
	d       *Dimension
	holder  Holder
	ticking bool

	// mu guards the fields below.
	mu sync.Mutex
	// t is the ticket holding a loaded box; nil while nothing is held or the box is declared.
	t *Ticket
	// box is the chunk box held: min X, min Z, max X, max Z, chunk coordinates.
	box [4]int32
	// holding is set while a box is held or declared.
	holding bool
	// released is set by Release; the hold then holds nothing again.
	released bool
}

// NewAreaHold makes an empty hold for holder in the dimension. A ticking area's chunks are
// ticked each tick, as in a player's simulation zone. Runs: anywhere.
func (d *Dimension) NewAreaHold(holder Holder) *AreaHold {
	return &AreaHold{d: d, holder: holder, ticking: holder == HolderTickingArea}
}

// Holder is what the hold is for.
func (h *AreaHold) Holder() Holder { return h.holder }

// Ticking reports whether the hold ticks its chunks.
func (h *AreaHold) Ticking() bool { return h.ticking }

// Declared reports whether the hold only declares its box (see AreaHold).
func (h *AreaHold) Declared() bool { return h.holder.declared() }

// Dimension is the dimension the hold is in.
func (h *AreaHold) Dimension() *Dimension { return h.d }

// MoveAround holds every chunk holding a block within r blocks of the block (x, z) in X and Z,
// a square, as BDS's holders use. Runs: anywhere.
func (h *AreaHold) MoveAround(x, z, r int32) {
	h.MoveBox(x-r, z-r, x+r, z+r)
}

// MoveBox holds every chunk holding a block between the corners (x0, z0) and (x1, z1), block
// coordinates, both included. The new chunks are held before the old ones are let go, so a chunk
// in both never unloads. After Release it does nothing. Runs: anywhere.
func (h *AreaHold) MoveBox(x0, z0, x1, z1 int32) {
	box := [4]int32{min(x0, x1) >> 4, min(z0, z1) >> 4, max(x0, x1) >> 4, max(z0, z1) >> 4}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.released || (h.holding && h.box == box) {
		return
	}
	if h.holder.declared() {
		h.d.areas.add(declaredArea{h.holder, box})
		if h.holding {
			h.d.areas.remove(declaredArea{h.holder, h.box})
		}
	} else {
		old := h.t
		h.t = h.d.KeepLoaded(Box(box[0]<<4, box[1]<<4, box[2]<<4, box[3]<<4), h.ticking)
		if old != nil {
			old.Release()
		}
		if h.ticking {
			h.d.tickingAreas.add(box)
			if h.holding {
				h.d.tickingAreas.remove(h.box)
			}
		}
	}
	h.box, h.holding = box, true
	if h.ticking || h.holder.declared() {
		h.d.loadDeclaredRings()
	}
}

// loadDeclaredRings loads the chunks beside each ticking area that a declared area covers, as
// those areas are loaded on BDS: a blast or a mob at the edge of the ticking area reaches into
// them at once. The ones in a player's view are held for the view (edge.go). Runs: anywhere,
// when a ticking or declared area moves.
func (d *Dimension) loadDeclaredRings() {
	list := d.tickingAreas.list.Load()
	if list == nil || d.areas.count() == 0 {
		return
	}
	for _, b := range *list {
		for x := b[0] - 1; x <= b[2]+1; x++ {
			d.areas.reached(d, mcdb.ChunkPos{x, b[1] - 1})
			d.areas.reached(d, mcdb.ChunkPos{x, b[3] + 1})
		}
		for z := b[1]; z <= b[3]; z++ {
			d.areas.reached(d, mcdb.ChunkPos{b[0] - 1, z})
			d.areas.reached(d, mcdb.ChunkPos{b[2] + 1, z})
		}
	}
}

// Box is the chunk box held, chunk coordinates: min X, min Z, max X, max Z; false while nothing
// is held. Runs: anywhere.
func (h *AreaHold) Box() ([4]int32, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.box, h.holding
}

// Release lets the chunks go once nothing else holds them; the hold then holds nothing and
// moves nowhere. Releasing twice does nothing. Runs: anywhere.
func (h *AreaHold) Release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.released = true
	if !h.holding {
		return
	}
	if h.holder.declared() {
		h.d.areas.remove(declaredArea{h.holder, h.box})
	} else {
		h.t.Release()
		h.t = nil
		if h.ticking {
			h.d.tickingAreas.remove(h.box)
		}
	}
	h.holding = false
}

// declaredArea is one declared box: its holder and chunk box (min X, min Z, max X, max Z).
type declaredArea struct {
	holder Holder
	box    [4]int32
}

// contains reports whether the chunk at pos is in the area.
func (a declaredArea) contains(pos mcdb.ChunkPos) bool {
	return pos[0] >= a.box[0] && pos[0] <= a.box[2] && pos[1] >= a.box[1] && pos[1] <= a.box[3]
}

// declaredAreas is a dimension's declared boxes, each counted once however many holds declare
// it. Lookups read a copy made on each change, so they take no lock and allocate nothing.
type declaredAreas struct {
	// mu guards counts and the making of list.
	mu     sync.Mutex
	counts map[declaredArea]int32
	// list is the areas of counts, remade on each change.
	list atomic.Pointer[[]declaredArea]
	// loaded are the chunks of the areas something reached, each held loaded by its own ticket
	// while an area covers it.
	loaded map[mcdb.ChunkPos]*Ticket
}

// add counts one more hold of a.
func (s *declaredAreas) add(a declaredArea) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts == nil {
		s.counts = map[declaredArea]int32{}
	}
	s.counts[a]++
	if s.counts[a] == 1 {
		s.publish()
	}
}

// remove counts one hold of a less, forgetting it at none.
func (s *declaredAreas) remove(a declaredArea) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.counts[a]
	if !ok {
		return
	}
	if n > 1 {
		s.counts[a] = n - 1
		return
	}
	delete(s.counts, a)
	s.publish()
	for pos, t := range s.loaded {
		if a.contains(pos) && !s.coversLocked(pos) {
			t.Release()
			delete(s.loaded, pos)
		}
	}
}

// reached loads the chunk at pos, which something acts on, if a declared area covers it and it
// is not loaded for one already; it stays loaded, unticked, while an area covers it. Runs:
// anywhere.
func (s *declaredAreas) reached(d *Dimension, pos mcdb.ChunkPos) {
	if !s.covers(pos) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.loaded[pos]; ok || !s.coversLocked(pos) {
		return
	}
	if s.loaded == nil {
		s.loaded = map[mcdb.ChunkPos]*Ticket{}
	}
	s.loaded[pos] = d.KeepLoaded(Chunks(pos), false)
}

// keep holds the chunk at pos, which r is about to unload, for the declared areas if one covers
// it and none holds it yet: loaded, unticked, while an area covers it, as BDS's map and spawn
// areas load their chunks. The hold is taken at once, so the chunk never unloads in between.
// Reports whether it took one. Runs: owner of the chunk's section.
func (s *declaredAreas) keep(r *Region, pos mcdb.ChunkPos) bool {
	if !s.covers(pos) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.loaded[pos]; ok || !s.coversLocked(pos) {
		return false
	}
	d := r.d
	d.mu.Lock()
	d.ticketSeq++
	t := &Ticket{d: d, id: d.ticketSeq}
	closing := d.closing
	d.mu.Unlock()
	if closing {
		return false
	}
	if s.loaded == nil {
		s.loaded = map[mcdb.ChunkPos]*Ticket{}
	}
	s.loaded[pos] = t
	r.holdTicket(t, []mcdb.ChunkPos{pos})
	return true
}

// loadedCount is the number of chunks loaded for declared areas. Runs: anywhere.
func (s *declaredAreas) loadedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.loaded)
}

// coversLocked is covers read from counts. Runs: under mu.
func (s *declaredAreas) coversLocked(pos mcdb.ChunkPos) bool {
	for a := range s.counts {
		if a.contains(pos) {
			return true
		}
	}
	return false
}

// publish remakes list from counts. Runs: under mu.
func (s *declaredAreas) publish() {
	list := make([]declaredArea, 0, len(s.counts))
	for a := range s.counts {
		list = append(list, a)
	}
	s.list.Store(&list)
}

// covers reports whether the chunk at pos is in a declared area. Runs: anywhere.
func (s *declaredAreas) covers(pos mcdb.ChunkPos) bool {
	list := s.list.Load()
	if list == nil {
		return false
	}
	for _, a := range *list {
		if a.contains(pos) {
			return true
		}
	}
	return false
}

// count is the number of distinct declared areas. Runs: anywhere.
func (s *declaredAreas) count() int {
	if list := s.list.Load(); list != nil {
		return len(*list)
	}
	return 0
}

// Declared reports whether the chunk at pos is in an area declared loaded (a player's spawn
// point, what a map follows): a chunk the world treats as there, loaded the moment something
// acts on it. Runs: anywhere.
func (d *Dimension) Declared(pos mcdb.ChunkPos) bool { return d.areas.covers(pos) }
