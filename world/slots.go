package world

import (
	"cmp"
	"slices"
	"sync"
)

// slotList hands out places in a list that never gets shorter: a place given back is
// kept, empty, and handed out again before the list grows, the place given back last
// first. BDS 1.26.70 keeps its entity lists so (helix-bedrock/helix#63): a list's length is
// the most entries it ever held at once, and an entry's place is not when it was added.
type slotList struct {
	mu sync.Mutex
	// size is the list's length, empty places included.
	size int32
	// free are the empty places, the one given back last at the end.
	free []int32
}

// take returns a place for a new entry, counted from 1.
func (l *slotList) take() int32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.free); n > 0 {
		s := l.free[n-1]
		l.free = l.free[:n-1]
		return s
	}
	l.size++
	return l.size
}

// give empties place s (from take); 0 is no place and is ignored.
func (l *slotList) give(s int32) {
	if s == 0 {
		return
	}
	l.mu.Lock()
	l.free = append(l.free, s)
	l.mu.Unlock()
}

// makeRoom has the list hold an empty place, growing it by one when it has none.
func (l *slotList) makeRoom() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.free) == 0 {
		l.size++
		l.free = append(l.free, l.size)
	}
}

// length returns the list's length, empty places included.
func (l *slotList) length() int32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.size
}

// takeSlots gives e its places in the world's lists of entities and of projectiles
// (EntityConfig.Projectile), unless it has them: an entity that moves to another region keeps them.
func (s *Scheduler) takeSlots(e *Entity) {
	if e.ownerSlot != 0 {
		return
	}
	e.ownerSlot = s.owners.take()
	if e.conf.Projectile {
		e.flightSlot = s.flyers.take()
	}
	if e.conf.Primed {
		s.prime(e)
	}
}

// MakeRoom records that an entity was made that may never be added: BDS 1.26.70 gives one the
// natural spawner makes its place in the list of entities at once, and dropping it in the same
// tick leaves that place empty (helix-bedrock/helix#63). An entity added next takes the place.
// Runs: anywhere.
func (r *Region) MakeRoom() { r.d.sched.owners.makeRoom() }

// prime gives e a place in the world's list of fuses, unless it has one.
func (s *Scheduler) prime(e *Entity) {
	if e.fuseSlot == 0 {
		e.fuseSlot = s.fuses.take()
	}
}

// Prime has the entity's Fuse burn from the next pass of fuses on, in the order of the list
// of fuses it takes its place in now: for one lit after it was added, as a TNT cart. Runs:
// owner.
func (e *Entity) Prime() {
	if r := e.region; r != nil {
		r.d.sched.prime(e)
	}
}

// giveSlots empties e's places in the world's lists once it is gone for good or unloaded.
func (s *Scheduler) giveSlots(e *Entity) {
	s.owners.give(e.ownerSlot)
	s.flyers.give(e.flightSlot)
	s.fuses.give(e.fuseSlot)
	e.ownerSlot, e.flightSlot, e.fuseSlot = 0, 0, 0
}

// giveBack empties the places of the entities in gone, which left in one tick, newest
// first. Places go back in the reverse of the order the entities last ticked in: chunk by
// chunk backwards, and in a chunk the last to come into it first, so the one that ticked first
// gets its place again first. Measured on BDS 1.26.70 with gdb, for /kill and for hits of three
// projectiles in one chunk and in three (helix-bedrock/helix#63). Those that never ticked go
// last, the newest first. It sorts gone.
func (s *Scheduler) giveBack(gone []*Entity) {
	slices.SortStableFunc(gone, func(a, b *Entity) int { return cmp.Compare(b.actTurn, a.actTurn) })
	for _, e := range gone {
		s.giveSlots(e)
	}
}

// burnFuses runs the Fuse of the primed entities that tick this tick, in a pass of their
// own before the projectiles fly: back to front along the world's list of fuses, as BDS
// 1.26.70 walks its own, measured with gdb (helix-bedrock/helix#63).
func (r *Region) burnFuses() {
	if len(r.fusing) == 0 {
		return
	}
	slices.SortFunc(r.fusing, func(a, b *Entity) int { return cmp.Compare(b.fuseSlot, a.fuseSlot) })
	for _, e := range r.fusing {
		if !e.gone && e.fuseSlot != 0 {
			r.source.e = e
			e.conf.Fuse(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
	clear(r.fusing)
	r.fusing = r.fusing[:0]
}

// countTicked records how many entities of r ticked this tick, players included, in the
// world's count of them over every region.
func (r *Region) countTicked(n int64) {
	if old := r.ticked.Swap(n); old != n {
		r.d.sched.ticked.Add(n - old)
	}
}

// flightOrder puts r.flying in the order BDS 1.26.70 moves its projectiles in. Its
// projectile pass walks one of three lists, back to front: every entity, every projectile,
// or the entities that ticked this tick, whichever is shortest, ties in that order. Lists
// keep the places of entries that left (slotList), so the first two are as long as the most
// entities and projectiles there ever were at once; the third is as long as this tick's
// count, over every dimension. r.flying is already in the third's order (markActors).
func (r *Region) flightOrder() {
	if len(r.flying) < 2 {
		return
	}
	s := r.d.sched
	owners, flyers, ticked := int64(s.owners.length()), int64(s.flyers.length()), s.ticked.Load()
	switch {
	case ticked < owners && ticked < flyers:
	case flyers < owners:
		slices.SortStableFunc(r.flying, func(a, b *Entity) int { return int(b.flightSlot) - int(a.flightSlot) })
	default:
		slices.SortStableFunc(r.flying, func(a, b *Entity) int { return int(b.ownerSlot) - int(a.ownerSlot) })
	}
}
