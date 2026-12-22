package world

import (
	"slices"
	"sync"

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
	// doomed is set while a queued command that ends the entity has not run (Entity.Doom).
	doomed bool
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
	if look == nil || r.d.sched.regions.Load() < 2 {
		return
	}
	for _, e := range r.entities {
		if e.conf.Viewer != nil {
			continue
		}
		s := e.seen
		if s == nil {
			s = &seenState{}
		}
		all := !s.set || (r.ticks+e.conf.RuntimeID)%seenEvery == 0
		e.inMu.Lock()
		s.Pos, s.Rot, s.set = e.pos, e.rot, true
		s.doomed = s.doomed && len(e.todo) > 0
		(*look)(e, &s.Seen, all)
		e.seen = s
		e.inMu.Unlock()
	}
}

// AppendSeen appends to dst the dimension's entities outside region r, which may be nil, as
// their regions last left them: none removed, dead or about to be ended by a command. Runs:
// anywhere.
func (d *Dimension) AppendSeen(dst []SeenEntity, r *Region) []SeenEntity {
	if r != nil && d.sched.regions.Load() < 2 {
		return dst
	}
	d.roll.mu.Lock()
	list := slices.Clone(d.roll.list)
	d.roll.mu.Unlock()
	for _, e := range list {
		if r != nil && e.Region() == r {
			continue
		}
		e.inMu.Lock()
		if s := e.seen; s != nil && s.set && !s.Dead && !s.doomed && !e.removed {
			dst = append(dst, SeenEntity{Entity: e, Seen: s.Seen})
		}
		e.inMu.Unlock()
	}
	return dst
}

// SeenEntity is an entity of another region with what is seen of it.
type SeenEntity struct {
	Entity *Entity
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
// input, in the order asked. It goes with the entity from region to region and is dropped with
// it when it is gone. Runs: anywhere.
func (e *Entity) Do(fn func(r *Region)) {
	e.inMu.Lock()
	e.todo = append(e.todo, fn)
	e.inMu.Unlock()
	e.d.asked.Store(true)
}

// Doom has no selector of another region find the entity any more: for a command that ends it,
// queued with Do. Runs: anywhere.
func (e *Entity) Doom() {
	e.inMu.Lock()
	if e.seen != nil {
		e.seen.doomed = true
	}
	e.inMu.Unlock()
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
		if len(e.todo) > 0 {
			due = append(due, e)
		}
		e.inMu.Unlock()
	}
	for _, e := range due {
		e.inMu.Lock()
		fns := e.todo
		e.todo = nil
		e.inMu.Unlock()
		for _, fn := range fns {
			if e.gone || e.region != r || e.Removed() {
				break
			}
			fn(r)
		}
	}
}
