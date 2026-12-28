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
}

// giveSlots empties e's places in the world's lists once it is gone for good or unloaded.
func (s *Scheduler) giveSlots(e *Entity) {
	s.owners.give(e.ownerSlot)
	s.flyers.give(e.flightSlot)
	e.ownerSlot, e.flightSlot = 0, 0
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
