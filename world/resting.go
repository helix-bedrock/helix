package world

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// Entities a command finds in chunks Helix let go of. BDS keeps every chunk of a player's view,
// of a declared area (AreaHold) and around a ticking area in memory with the entities that are
// awake there (edge.go), and a selector finds them. Helix saves and releases most of those
// chunks, and only writes down what a selector asks of each entity: an index, never the entity.
// The saved chunk stays the one truth, so nothing can be there twice or be lost: a change loads
// the chunk, looks the entity up by its unique ID and works on the live one, or on nothing.
//
// The entities of a chunk are written down as it is released and struck out as it loads again.
// Once BDS would have unloaded the chunk they are forgotten, and so is that the chunk ticked:
// its saved entities wait for its next tick, as on BDS. All of it costs nothing while the index
// is empty.

const (
	// restSweep is how often chunks BDS would have unloaded are looked for.
	restSweep = time.Second
	// restKeep is how long a chunk stays loaded after commands changed entities in it more than
	// once, so one that runs every tick does not load and save it every tick.
	restKeep = 10 * time.Second
	// areaReach is how many chunks around a ticking area BDS 1.26.70 keeps loaded (measured).
	areaReach = 8
	// findTries is how many ticks a change looks for an entity that is nowhere: one that moves
	// between chunks is in neither until the next one has loaded.
	findTries = 10
)

// Resting is an entity of a released chunk as it was when the chunk was saved.
type Resting struct {
	d *Dimension
	// id is its unique ID, chunk where it is saved. tags are its tags, as Entity.tags.
	id    int64
	chunk mcdb.ChunkPos
	tags  atomic.Pointer[[]string]
	// orders is what commands asked of it and has not run. They are the same as those of the live
	// entity it was and of the one made of it, so whichever a command has, all keep one order and all
	// are hidden by a command that ends it.
	orders *orders
	seen   Seen
}

// restIndex is a dimension's released entities. Guarded by the roll's lock, but for count.
type restIndex struct {
	chunks map[mcdb.ChunkPos]*restChunk
	// asked are the chunks commands changed entities in lately.
	asked map[mcdb.ChunkPos]*restHold
	// count is how many entities chunks has.
	count atomic.Int32
	// sweeping is set while a sweep is to come.
	sweeping bool
}

// restChunk is the entities of one chunk.
type restChunk struct {
	list []Resting
	// turning is set while the chunk is being released or loaded: its entities may be on the
	// roll too.
	turning bool
}

// find is the entity with the unique ID id, nil for none.
func (c *restChunk) find(id int64) *Resting {
	for i := range c.list {
		if c.list[i].id == id {
			return &c.list[i]
		}
	}
	return nil
}

// restHold is a chunk commands changed entities in: ticket holds it, nil while it was asked for
// once, until the time.
type restHold struct {
	ticket *Ticket
	taking bool
	until  time.Time
}

// restEntities writes down the entities of the chunk at pos, which is about to be released, and
// reports whether there are any; restDone must follow. Runs: owner.
func (r *Region) restEntities(pos mcdb.ChunkPos) bool {
	look := r.d.entityLook.Load()
	if look == nil {
		return false
	}
	var c *restChunk
	// One allocation for the orders of all.
	var fresh []orders
	for _, e := range r.byChunk[pos] {
		if e.conf.Viewer != nil || e.conf.Save == nil || e.Removed() {
			continue
		}
		s := Seen{Pos: e.pos, Rot: e.rot}
		// Alike entities share what is known of them.
		if c != nil {
			s.Detail = c.list[len(c.list)-1].seen.Detail
		}
		(*look)(e, &s, true)
		if s.Dead {
			continue
		}
		if c == nil {
			c = &restChunk{turning: true, list: make([]Resting, 0, len(r.byChunk[pos]))}
			fresh = make([]orders, len(r.byChunk[pos]))
		}
		c.list = c.list[:len(c.list)+1]
		n := &c.list[len(c.list)-1]
		n.d, n.id, n.chunk, n.seen = r.d, e.conf.UniqueID, pos, s
		n.tags.Store(e.tags.Load())
		n.orders = e.writtenOrders(&fresh[len(c.list)-1])
	}
	if c == nil {
		return false
	}
	r.d.ticked.add(pos)
	r.d.roll.mu.Lock()
	defer r.d.roll.mu.Unlock()
	x := &r.d.rest
	if x.chunks == nil {
		x.chunks = map[mcdb.ChunkPos]*restChunk{}
	}
	x.drop(pos)
	x.chunks[pos] = c
	x.count.Add(int32(len(c.list))) //nolint:gosec // entities of a chunk
	r.d.sweepLater()
	return true
}

// restDone ends restEntities once the live entities are gone. Runs: owner.
func (r *Region) restDone(pos mcdb.ChunkPos) {
	r.d.roll.mu.Lock()
	defer r.d.roll.mu.Unlock()
	if c := r.d.rest.chunks[pos]; c != nil {
		c.turning = false
	}
}

// restWaking tells the index the chunk at pos is about to load, and returns its entities there;
// restWoke must follow when there are any. Runs: owner.
func (r *Region) restWaking(pos mcdb.ChunkPos) *restChunk {
	if r.d.rest.count.Load() == 0 {
		return nil
	}
	r.d.roll.mu.Lock()
	defer r.d.roll.mu.Unlock()
	c := r.d.rest.chunks[pos]
	if c != nil {
		c.turning = true
	}
	return c
}

// restWoke strikes out c, the entities of the chunk at pos, now that they are live: from here on
// other regions see those. Runs: owner.
func (r *Region) restWoke(pos mcdb.ChunkPos, c *restChunk) {
	if look := r.d.entityLook.Load(); look != nil {
		for _, e := range r.byChunk[pos] {
			if e.conf.Viewer != nil {
				continue
			}
			if s := c.find(e.conf.UniqueID); s != nil {
				e.inMu.Lock()
				e.orders = s.orders
				e.inMu.Unlock()
			}
			r.publishEntity(e, *look)
		}
	}
	r.d.roll.mu.Lock()
	defer r.d.roll.mu.Unlock()
	r.d.rest.drop(pos)
}

// drop strikes out the chunk at pos. Runs: under the roll's lock.
func (x *restIndex) drop(pos mcdb.ChunkPos) {
	if c := x.chunks[pos]; c != nil {
		delete(x.chunks, pos)
		x.count.Add(-int32(len(c.list))) //nolint:gosec // entities of a chunk
	}
}

// RestingCount is how many entities of released chunks a command can find. Runs: anywhere.
func (d *Dimension) RestingCount() int { return int(d.rest.count.Load()) }

// loadedZones are the chunks BDS has loaded for players, declared areas and ticking areas.
type loadedZones struct {
	views           []View
	declared, areas [][4]int32
}

// loadedZones is what BDS has loaded now. Runs: as Views.
func (d *Dimension) loadedZones() loadedZones {
	z := loadedZones{views: d.Views(nil), declared: d.DeclaredBoxes(nil)}
	if list := d.tickingAreas.list.Load(); list != nil {
		z.areas = *list
	}
	return z
}

// has reports whether the chunk at pos is loaded on BDS.
func (z *loadedZones) has(pos mcdb.ChunkPos) bool {
	in := func(by int32) func(b [4]int32) bool {
		return func(b [4]int32) bool {
			return pos[0] >= b[0]-by && pos[0] <= b[2]+by && pos[1] >= b[1]-by && pos[1] <= b[3]+by
		}
	}
	return slices.ContainsFunc(z.views, func(v View) bool { return v.Contains(pos) }) ||
		slices.ContainsFunc(z.declared, in(0)) || slices.ContainsFunc(z.areas, in(areaReach))
}

// SeenWithin bounds AppendSeen: the corners to look between, when Bounded.
type SeenWithin struct {
	Lo, Hi  mgl32.Vec3
	Bounded bool
}

// has reports whether part of the chunk at pos lies within.
func (w *SeenWithin) has(pos mcdb.ChunkPos) bool {
	if !w.Bounded {
		return true
	}
	lo, hi := chunkOf(w.Lo), chunkOf(w.Hi)
	return pos[0] >= lo[0] && pos[0] <= hi[0] && pos[1] >= lo[1] && pos[1] <= hi[1]
}

// appendResting appends the entities of chunks BDS has loaded within w, but those of a chunk on
// its way that are in dst already. Runs: under the roll's lock.
func (x *restIndex) appendResting(dst []SeenEntity, z *loadedZones, w *SeenWithin) []SeenEntity {
	live := len(dst)
	for pos, c := range x.chunks {
		if !w.has(pos) || !z.has(pos) {
			continue
		}
		for i := range c.list {
			s := &c.list[i]
			if s.orders.ending.Load() > 0 || c.turning && slices.ContainsFunc(dst[:live], func(o SeenEntity) bool { return o.Entity.UniqueID() == s.id }) {
				continue
			}
			dst = append(dst, SeenEntity{Rest: s, Seen: s.seen})
		}
	}
	return dst
}

// UniqueID is the entity's unique ID. Runs: anywhere.
func (s *Resting) UniqueID() int64 { return s.id }

// Dimension is the dimension the entity is in. Runs: anywhere.
func (s *Resting) Dimension() *Dimension { return s.d }

// Tags are its tags; read only. Runs: anywhere.
func (s *Resting) Tags() []string {
	if t := s.tags.Load(); t != nil {
		return *t
	}
	return nil
}

// AddTag puts a tag on it, here at once and on the entity as Do does, and reports whether it
// was without. Runs: anywhere.
func (s *Resting) AddTag(tag string) bool {
	if !addTag(&s.tags, tag) {
		return false
	}
	s.Do(func(_ *Region, e *Entity) { e.AddTag(tag) })
	return true
}

// RemoveTag takes a tag off it, as AddTag puts one on, and reports whether it had it. Runs:
// anywhere.
func (s *Resting) RemoveTag(tag string) bool {
	if !removeTag(&s.tags, tag) {
		return false
	}
	s.Do(func(_ *Region, e *Entity) { e.RemoveTag(tag) })
	return true
}

// End runs fn, which ends the entity, as Do does, and has no selector find it from now on, as
// Entity.End. Runs: anywhere.
func (s *Resting) End(fn func(r *Region, e *Entity)) {
	s.orders.ending.Add(1)
	s.Do(endWith(fn))
}

// Do runs fn on the entity once its chunk is loaded again, in the order asked, on the region it
// is in then. Nothing runs when it is gone by then. Runs: anywhere.
func (s *Resting) Do(fn func(r *Region, e *Entity)) {
	s.d.askAgain(s.chunk, true)
	s.orders.put(fn)
	s.d.runOrdersAt(s.chunk, s.id, s.orders, findTries)
}

// runOrdersAt runs o on the entity with the unique ID id, last known in the chunk at pos, wherever it
// is by then in the dimension. Runs: anywhere.
func (d *Dimension) runOrdersAt(pos mcdb.ChunkPos, id int64, o *orders, tries int) {
	if !o.waiting() {
		return
	}
	d.RunAt(pos, func(r *Region) {
		for _, e := range r.byChunk[pos] {
			if e.conf.UniqueID == id && e.conf.Viewer == nil && !e.Removed() {
				e.runOrders(r, e.adopt(o))
				return
			}
		}
		e, at, ok := d.whereIs(id)
		switch {
		case e != nil:
			e.tellOrders(e.adopt(o))
		case tries > 0 && ok:
			d.runOrdersAt(at, id, o, tries-1)
		case tries > 0:
			d.runOrdersAt(pos, id, o, tries-1)
		}
	})
}

// LiveEntity is the entity with the unique ID id, whichever region has it, nil for one that is not
// loaded. Runs: anywhere.
func (d *Dimension) LiveEntity(id int64) *Entity {
	e, _, _ := d.whereIs(id)
	return e
}

// whereIs is the live entity with the unique ID id, or the released chunk it is saved in.
func (d *Dimension) whereIs(id int64) (e *Entity, pos mcdb.ChunkPos, ok bool) {
	d.roll.mu.Lock()
	defer d.roll.mu.Unlock()
	for _, e := range d.roll.list {
		if e.conf.UniqueID == id && !e.Removed() {
			return e, pos, true
		}
	}
	for pos, c := range d.rest.chunks {
		if c.find(id) != nil {
			return nil, pos, true
		}
	}
	return nil, pos, false
}

// askAgain notes that a command changes an entity in the chunk at pos: asked for more than once
// within restKeep, the chunk stays loaded, unticked, until restKeep after the last time. With
// first unset only a chunk asked for before counts. Runs: anywhere.
func (d *Dimension) askAgain(pos mcdb.ChunkPos, first bool) {
	d.roll.mu.Lock()
	x := &d.rest
	h := x.asked[pos]
	if h == nil {
		if first {
			if x.asked == nil {
				x.asked = map[mcdb.ChunkPos]*restHold{}
			}
			x.asked[pos] = &restHold{until: time.Now().Add(restKeep)}
			d.sweepLater()
		}
		d.roll.mu.Unlock()
		return
	}
	h.until = time.Now().Add(restKeep)
	if h.taking {
		d.roll.mu.Unlock()
		return
	}
	h.taking = true
	d.roll.mu.Unlock()
	t := d.KeepLoaded(Chunks(pos), false)
	d.roll.mu.Lock()
	h.ticket = t
	d.roll.mu.Unlock()
}

// sweepLater has the index swept if it is not going to be. Runs: under the roll's lock.
func (d *Dimension) sweepLater() {
	if !d.rest.sweeping {
		d.rest.sweeping = true
		time.AfterFunc(restSweep, d.sweepResting)
	}
}

// sweepResting forgets the entities of chunks BDS would have unloaded, lets go of the chunks no
// command changed lately, and comes back while there are any.
func (d *Dimension) sweepResting() {
	d.mu.Lock()
	closing := d.closing
	d.mu.Unlock()
	if closing {
		return
	}
	z := d.loadedZones()
	now := time.Now()
	var done []*Ticket
	d.roll.mu.Lock()
	x := &d.rest
	for pos, c := range x.chunks {
		if !c.turning && !z.has(pos) {
			x.drop(pos)
			d.ticked.remove(pos)
		}
	}
	for pos, h := range x.asked {
		if (now.After(h.until) || !z.has(pos)) && h.taking == (h.ticket != nil) {
			delete(x.asked, pos)
			if h.ticket != nil {
				done = append(done, h.ticket)
			}
		}
	}
	x.sweeping = false
	if len(x.chunks)+len(x.asked) > 0 {
		d.sweepLater()
	}
	d.roll.mu.Unlock()
	for _, t := range done {
		t.Release()
	}
}

// Settler queues the ticks a chunk needs to settle: generation places blocks without
// ticking them, so liquid left beside open space would stand still until a neighbour
// changed. It runs on every chunk that loads, generated or saved, so chunks saved before
// it existed (or saved before their edges were decided) settle too. This is Helix's own
// step, not BDS's.
type Settler interface {
	// Settle runs on a loading worker, many at once, on the column just generated or
	// loaded at pos of dimension dim, before its saved queue is taken. It adds to col.ScheduledBlocks (due after col.Tick) the ticks the chunk
	// alone shows are needed, and returns, appended to edge, the blocks on the chunk's
	// side that need one only if the next chunk lets them move, with Tick holding the
	// delay.
	Settle(dim mcdb.Dimension, pos mcdb.ChunkPos, col *chunk.Column, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate
	// SettleEdges runs on the chunk's ticks with the edge blocks Settle returned. It
	// returns, in edge's array, those it cannot decide yet because the next chunk is not
	// loaded; they are passed again once a chunk beside it loaded or changed, for up to
	// settleTicks ticks.
	// Runs: owner of the region.
	SettleEdges(r *Region, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate
}

// settleChunk runs the Settler on a generated or loaded column, recovering a panic in it as
// generate does. It returns the edge blocks for the chunk's first tick.
func (d *Dimension) settleChunk(pos mcdb.ChunkPos, col *chunk.Column) (edge []chunk.ScheduledBlockUpdate) {
	if d.conf.Settler == nil {
		return nil
	}
	buf := settleBufs.Get().(*[]chunk.ScheduledBlockUpdate)
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("settle chunk", "pos", pos, "panic", r)
			edge = nil
		}
		settleBufs.Put(buf)
	}()
	*buf = d.conf.Settler.Settle(d.conf.Dim, pos, col, (*buf)[:0])
	if len(*buf) == 0 {
		return nil
	}
	// The chunk keeps its edge for up to settleTicks ticks: an exact copy, not the
	// doubled array the scratch grew to.
	return slices.Clone(*buf)
}

// settleBufs holds the scratch slices Settle appends a chunk's edge to on the loading
// workers. One holds at most a chunk's side blocks (4 × 16 × height).
var settleBufs = sync.Pool{New: func() any { return new([]chunk.ScheduledBlockUpdate) }}

// settleTicks is how many of its ticks a chunk keeps asking about edge blocks whose next
// chunk is not loaded; after that they are dropped (the next chunk is most likely in
// another region, and a block change there still wakes the liquid).
const settleTicks = 200

// settleSides is a chunk's four side chunks as an answer of the Settler saw them: for each, its
// version plus 1, or 0 while it is not loaded.
type settleSides [4]uint64

// settleSides returns the chunks beside pos as they are now. Runs: owner.
func (r *Region) settleSides(pos mcdb.ChunkPos) (s settleSides) {
	for i, side := range [len(s)]mcdb.ChunkPos{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		if c, ok := r.chunks[mcdb.ChunkPos{pos[0] + side[0], pos[1] + side[1]}]; ok {
			s[i] = c.version + 1
		}
	}
	return s
}

// settleEdges passes a chunk's waiting edge blocks to the Settler. The answer depends only on
// the chunks beside it, so while those stay as they were nothing is asked again.
func (r *Region) settleEdges(c *Chunk) {
	st := r.d.conf.Settler
	if st == nil || c.settleTries >= settleTicks {
		c.settle = nil
		return
	}
	c.settleTries++
	sides := r.settleSides(c.pos)
	if c.settleTries > 1 && sides == c.settleSeen {
		return
	}
	c.settleSeen = sides
	c.settle = st.SettleEdges(r, c.settle)
	if len(c.settle) == 0 {
		c.settle = nil
	}
}
