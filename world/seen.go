package world

import (
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
)

// What a command sees of the entities outside its own region. BDS ticks a whole level on one
// thread, so a selector looks through every entity of it. Helix's regions tick apart: each
// writes down at the end of its tick what a selector asks of its entities (Seen), a copy others
// read without waiting for it, and what a command does to one of them is queued on the entity
// (Entity.Do) and runs in its region's next tick.

// Seen is an entity as its region left it at the end of its last tick.
type Seen struct {
	// Pos and Rot are its position and rotation, Lo and Hi the corners of its box.
	Pos    mgl32.Vec3
	Rot    Rotation
	Lo, Hi mgl32.Vec3
	// Dead is set for one that has no health left.
	Dead bool
	// Detail is what else the EntityLook keeps, never changed once it is here, only swapped.
	Detail any
}

// EntityLook fills in what other regions see of an entity: its box, Dead and Detail. s holds
// what was there before; Pos and Rot are set already. all is set once a second, for what is too
// slow to compare every tick. It must not allocate when nothing changed. Runs: the entity's
// region.
type EntityLook func(e *Entity, s *Seen, all bool)

// SetEntityLook sets who describes entities to the other regions. Runs: anywhere.
func (d *Dimension) SetEntityLook(fn EntityLook) { d.entityLook.Store(&fn) }

// seenEvery is how many ticks apart an EntityLook looks at everything.
const seenEvery = 20

// seenState is what an entity keeps for the other regions. Guarded by Entity.inMu.
type seenState struct {
	Seen
	// set is whether a region wrote Seen yet.
	set bool
	// stale is set when a command changed the entity, so everything is looked at again. Owned by
	// the entity's region.
	stale bool
}

// entityRoll lists the entities of a dimension that are not players', in whichever region.
type entityRoll struct {
	mu   sync.Mutex
	list []*Entity
}

// add puts e on the roll; again does nothing.
func (l *entityRoll) add(e *Entity) {
	if e.conf.Viewer != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if e.rollAt == 0 {
		l.list = append(l.list, e)
		e.rollAt = len(l.list)
	}
}

// drop takes e off the roll.
func (l *entityRoll) drop(e *Entity) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e.rollAt == 0 {
		return
	}
	last := len(l.list) - 1
	moved := l.list[last]
	l.list[e.rollAt-1], moved.rollAt = moved, e.rollAt
	l.list[last] = nil
	l.list = l.list[:last]
	e.rollAt = 0
}

// publishSeen writes down the region's entities for the others, when there are others. Runs at
// the end of the tick.
func (r *Region) publishSeen() {
	look := r.d.entityLook.Load()
	if look == nil || r.d.sched.regions.Load() < 2 && !r.d.sched.seenOutside.Load() {
		return
	}
	for _, e := range r.entities {
		if e.conf.Viewer == nil {
			r.publishEntity(e, *look)
		}
	}
}

// publishEntity writes down one entity. Runs: owner.
func (r *Region) publishEntity(e *Entity, look EntityLook) {
	s := e.seen
	if s == nil {
		s = &seenState{}
	}
	all := !s.set || s.stale || (r.ticks+e.conf.RuntimeID)%seenEvery == 0
	// Only its region writes it, so it is worked out without the lock.
	next := &r.seenNext
	*next = s.Seen
	next.Pos, next.Rot = e.pos, e.rot
	look(e, next, all)
	e.inMu.Lock()
	s.Seen, s.set, s.stale = *next, true, false
	e.seen = s
	e.settleEnded()
	e.inMu.Unlock()
}

// AppendSeen appends to dst the dimension's entities as they were last written down: with
// others those outside region r, which may be nil, as their regions left them, and always those
// of released chunks that BDS has loaded (resting.go), of the chunks within w. None is removed,
// dead or about to be ended by a command. Runs: anywhere.
func (d *Dimension) AppendSeen(dst []SeenEntity, r *Region, others bool, w SeenWithin) []SeenEntity {
	if others && r == nil && !d.sched.seenOutside.Load() {
		// From here on a lone region writes its entities down too.
		d.sched.seenOutside.Store(true)
	}
	others = others && (r == nil || d.sched.regions.Load() >= 2)
	resting := d.rest.count.Load() > 0
	if !others && !resting {
		return dst
	}
	var zones loadedZones
	if resting {
		zones = d.loadedZones()
	}
	// Both under one lock, so an entity whose chunk is released or loaded meanwhile is in one.
	d.roll.mu.Lock()
	if !resting && d.rest.count.Load() > 0 {
		// A chunk was released since: the zones, which are not read under the lock, are needed.
		d.roll.mu.Unlock()
		zones, resting = d.loadedZones(), true
		d.roll.mu.Lock()
	}
	defer d.roll.mu.Unlock()
	from := len(dst)
	if others {
		dst = d.appendLive(dst, r)
	}
	if resting {
		dst = append(dst[:from], d.rest.appendResting(dst[from:], &zones, &w)...)
	}
	return dst
}

// appendLive appends the entities on the roll outside region r. Runs: under the roll's lock.
func (d *Dimension) appendLive(dst []SeenEntity, r *Region) []SeenEntity {
	for _, e := range d.roll.list {
		if r != nil && e.Region() == r {
			continue
		}
		e.inMu.Lock()
		if s := e.seen; s != nil && s.set && !s.Dead && !e.removed && (e.orders == nil || e.orders.ending.Load() == 0) {
			dst = append(dst, SeenEntity{Entity: e, Seen: s.Seen})
		}
		e.inMu.Unlock()
	}
	return dst
}

// SeenEntity is an entity of another region, Entity, or of a released chunk, Rest, with what is
// seen of it.
type SeenEntity struct {
	Entity *Entity
	Rest   *Resting
	Seen   Seen
}

// CoversAround reports whether no other region has a section within the corners lo and hi, so
// nothing between them is in one. A large area is not looked through: false. Runs: anywhere.
func (r *Region) CoversAround(lo, hi mgl32.Vec3) bool {
	const most = 8
	a, b := r.d.sectionOf(chunkOf(lo)), r.d.sectionOf(chunkOf(hi))
	if int64(b[0])-int64(a[0]) >= most || int64(b[1])-int64(a[1]) >= most {
		return false
	}
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for x := a[0]; x <= b[0]; x++ {
		for z := a[1]; z <= b[1]; z++ {
			if o, ok := r.d.sections[sectionPos{x, z}]; ok && o != r {
				return false
			}
		}
	}
	return true
}

// Do queues fn for the entity's next tick, on the region it is in then: before the players'
// input, in the order asked. It goes with the entity from region to region, and to the one made
// of its save, which fn is then given, when its chunk unloads or a command moves it away. It is
// dropped when the entity is gone. Runs: anywhere.
func (e *Entity) Do(fn func(r *Region, e *Entity)) {
	o := e.shareOrders(nil)
	o.put(fn)
	e.tellOrders(o)
}

// tellOrders has o, the entity's orders, run: on its next tick, or by whatever it is once its chunk
// unloaded. Runs: anywhere.
func (e *Entity) tellOrders(o *orders) {
	e.inMu.Lock()
	unloaded := e.unloaded
	e.inMu.Unlock()
	if unloaded {
		e.d.runOrdersAt(e.chunk, e.conf.UniqueID, o, findTries)
		return
	}
	e.d.asked.Store(true)
}

// orders is what commands of other regions asked of an entity. The live entity and the one written down when
// its chunk is released have the same, so it is done in the order asked, whichever of them each command
// had. Safe from any goroutine.
type orders struct {
	// ending counts the commands that end it and have not run (End): it is hidden from selectors meanwhile.
	ending atomic.Int32
	mu     sync.Mutex
	// fns are the changes that have not run, the oldest first. Guarded by mu.
	fns []func(*Region, *Entity)
}

// put adds a change after the others.
func (o *orders) put(fns ...func(*Region, *Entity)) {
	o.mu.Lock()
	o.fns = append(o.fns, fns...)
	o.mu.Unlock()
}

// take takes all changes out.
func (o *orders) take() []func(*Region, *Entity) {
	o.mu.Lock()
	defer o.mu.Unlock()
	fns := o.fns
	o.fns = nil
	return fns
}

// giveBack puts changes that take gave and that did not run ahead of those asked since.
func (o *orders) giveBack(fns []func(*Region, *Entity)) {
	o.mu.Lock()
	o.fns = append(fns, o.fns...)
	o.mu.Unlock()
}

// waiting reports whether a change has not run.
func (o *orders) waiting() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.fns) > 0
}

// adopt makes o, the orders of what the entity was before, its own, and returns those it has then: when it
// has other ones, as after a teleport, it takes over what waits in o. Runs: owner of the entity's region, or anywhere.
func (e *Entity) adopt(o *orders) *orders {
	own := e.shareOrders(o)
	if own != o {
		own.ending.Add(o.ending.Swap(0))
		own.put(o.take()...)
	}
	return own
}

// runOrders runs what was asked of the entity until now. What is left when the entity goes from r meanwhile
// is run where it is then. Runs: owner.
func (e *Entity) runOrders(r *Region, o *orders) {
	fns := o.take()
	for i, fn := range fns {
		if e.gone || e.region != r || e.Removed() {
			o.giveBack(fns[i:])
			r.d.runOrdersAt(e.chunk, e.conf.UniqueID, o, findTries)
			return
		}
		e.runAsked(r, fn)
	}
}

// runAsked runs what a command of another region asked of the entity. Runs: owner.
func (e *Entity) runAsked(r *Region, fn func(r *Region, e *Entity)) {
	fn(r, e)
	if e.seen != nil {
		e.seen.stale = true
	}
}

// End queues fn, which ends the entity, as Do does, and has no selector of another region find the
// entity from now on. Should fn leave it alive, it is found again once fn ran and that is written
// down. Runs: anywhere.
func (e *Entity) End(fn func(r *Region, e *Entity)) {
	e.shareOrders(nil).ending.Add(1)
	e.Do(endWith(fn))
}

// endWith is fn for a command counted in orders.ending, which it leaves only once what fn did is
// written down.
func endWith(fn func(r *Region, e *Entity)) func(r *Region, e *Entity) {
	return func(r *Region, e *Entity) {
		fn(r, e)
		e.ended++
	}
}

// shareOrders returns the entity's orders. One without gets fresh, or new ones if that is nil. Runs: anywhere.
func (e *Entity) shareOrders(fresh *orders) *orders {
	e.inMu.Lock()
	defer e.inMu.Unlock()
	if e.orders == nil {
		if fresh == nil {
			fresh = new(orders)
		}
		e.orders = fresh
	}
	return e.orders
}

// writtenOrders is shareOrders for an entity being written down as its chunk is released, which was looked
// at and is not dead: what a command that ends it left alive counts no more. Runs: owner.
func (e *Entity) writtenOrders(fresh *orders) *orders {
	o := e.shareOrders(fresh)
	e.inMu.Lock()
	e.settleEnded()
	e.inMu.Unlock()
	return o
}

// settleEnded takes the commands that ran off orders.ending. Runs: owner, under inMu.
func (e *Entity) settleEnded() {
	if e.ended > 0 {
		e.orders.ending.Add(-e.ended)
		e.ended = 0
	}
}

// Dimension returns the dimension the entity was made in. Runs: anywhere.
func (e *Entity) Dimension() *Dimension { return e.d }

// runTodo runs what other regions' commands queued on the region's entities. Runs at the start
// of the tick.
func (r *Region) runTodo() {
	if !r.d.asked.Load() {
		return
	}
	var due []*Entity
	for _, e := range r.entities {
		e.inMu.Lock()
		o := e.orders
		e.inMu.Unlock()
		if o != nil && o.waiting() {
			due = append(due, e)
		}
	}
	for _, e := range due {
		r.d.askAgain(e.chunk, false)
		e.runOrders(r, e.shareOrders(nil))
	}
}
