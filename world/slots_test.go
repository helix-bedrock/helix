package world

import "testing"

// TestSlotListReuse checks that a list never gets shorter and hands out the place given
// back last first.
func TestSlotListReuse(t *testing.T) {
	var l slotList
	a, b, c := l.take(), l.take(), l.take()
	if a != 1 || b != 2 || c != 3 {
		t.Fatalf("places %d %d %d, want 1 2 3", a, b, c)
	}
	l.give(a)
	l.give(c)
	if n := l.length(); n != 3 {
		t.Fatalf("length %d after giving back, want 3", n)
	}
	if s := l.take(); s != c {
		t.Fatalf("took %d, want %d (given back last)", s, c)
	}
	if s := l.take(); s != a {
		t.Fatalf("took %d, want %d", s, a)
	}
	if s := l.take(); s != 4 {
		t.Fatalf("took %d, want 4 (no empty place left)", s)
	}
}

// TestSlotListMakeRoom checks that an entity made and dropped leaves one empty place, which
// the next ones share.
func TestSlotListMakeRoom(t *testing.T) {
	var l slotList
	l.take()
	l.makeRoom()
	l.makeRoom()
	if n := l.length(); n != 2 {
		t.Fatalf("length %d after two dropped, want 2", n)
	}
	if s := l.take(); s != 2 {
		t.Fatalf("took %d, want the empty place 2", s)
	}
}

// TestFlightOrderLead checks which list decides the projectiles' order, with the counts
// measured on BDS 1.26.70 (helix-bedrock/helix#63).
func TestFlightOrderLead(t *testing.T) {
	newRegion := func(owners, flyers, ticked int32) (*Region, []*Entity) {
		s := &Scheduler{}
		s.owners.size, s.flyers.size = owners, flyers
		s.ticked.Store(int64(ticked))
		r := &Region{d: &Dimension{sched: s}}
		// Marked (ticked order): charge first; the snowball holds the later places.
		charge := &Entity{ownerSlot: 4, flightSlot: 1}
		snow := &Entity{ownerSlot: 5, flightSlot: 2}
		r.flying = []*Entity{charge, snow}
		return r, []*Entity{charge, snow}
	}
	for _, c := range []struct {
		name                   string
		owners, flyers, ticked int32
		snowFirst              bool
	}{
		{"projectiles shortest", 7, 2, 3, true},
		{"projectiles tie ticked", 7, 3, 3, true},
		{"ticked shortest", 7, 4, 3, false},
		{"all equal: every entity", 2, 2, 2, true},
	} {
		r, es := newRegion(c.owners, c.flyers, c.ticked)
		r.flightOrder()
		if got := r.flying[0] == es[1]; got != c.snowFirst {
			t.Errorf("%s: snowball first %v, want %v", c.name, got, c.snowFirst)
		}
	}
	// A snowball a player threw ticks with the global entities, so in the ticked order it is
	// after the summoned charge whichever is older; the other two lists only go by places.
	// Counts and results measured on BDS 1.26.70 with a bot player throwing it.
	for _, c := range []struct {
		name                   string
		owners, flyers, ticked int32
		thrownFirst, snowFirst bool
	}{
		{"projectiles shortest, charge older", 4, 2, 3, false, true},
		{"projectiles shortest, snowball older", 4, 3, 3, true, false},
		{"ticked shortest, charge older", 15, 14, 3, false, false},
		{"ticked shortest, snowball older", 15, 14, 3, true, false},
		{"many ticked, charge older", 27, 14, 21, false, true},
		{"many ticked, snowball older", 27, 14, 21, true, false},
	} {
		r, es := newRegion(c.owners, c.flyers, c.ticked)
		if c.thrownFirst {
			es[0].ownerSlot, es[1].ownerSlot = es[1].ownerSlot, es[0].ownerSlot
			es[0].flightSlot, es[1].flightSlot = es[1].flightSlot, es[0].flightSlot
		}
		r.flightOrder()
		if got := r.flying[0] == es[1]; got != c.snowFirst {
			t.Errorf("thrown, %s: snowball first %v, want %v", c.name, got, c.snowFirst)
		}
	}
}

// TestProjectileListMembers checks that only entities BDS keeps in its list of projectiles
// get a place in it: TNT burns in a pass of its own and is not one (measured on BDS 1.26.70).
func TestProjectileListMembers(t *testing.T) {
	s := &Scheduler{}
	snow := &Entity{conf: EntityConfig{Flight: func(*Entity) {}, Projectile: true}}
	tnt := &Entity{conf: EntityConfig{Fuse: func(*Entity) {}, Primed: true}}
	s.takeSlots(snow)
	s.takeSlots(tnt)
	if snow.flightSlot != 1 || tnt.flightSlot != 0 {
		t.Fatalf("projectile places: snowball %d, TNT %d; want 1, 0", snow.flightSlot, tnt.flightSlot)
	}
	if n := s.flyers.length(); n != 1 {
		t.Fatalf("projectile list length %d, want 1", n)
	}
	if tnt.fuseSlot != 1 {
		t.Fatalf("TNT's place in the list of fuses %d, want 1", tnt.fuseSlot)
	}
	if tnt.ownerSlot == 0 {
		t.Fatal("TNT has no place in the list of every entity")
	}
}

// TestRemovedGiveBackOrder checks the order places go back in when several entities leave in
// one tick: the reverse of the order they ticked in, chunk by chunk, as measured on BDS
// 1.26.70 with three snowballs hitting the ground in three chunks (helix-bedrock/helix#63):
// the one in the chunk that ticked last first, then back, so the first to tick gets its
// place again first.
func TestRemovedGiveBackOrder(t *testing.T) {
	s := &Scheduler{}
	r := &Region{d: &Dimension{sched: s}}
	// Added in this order, ticked in another: chunk (0,0) first, then (1,0), then (1,1).
	a, b, c := newSlotTestEntity(r), newSlotTestEntity(r), newSlotTestEntity(r)
	for _, e := range []*Entity{b, c, a} {
		r.act(e)
	}
	slots := map[*Entity]int32{a: a.ownerSlot, b: b.ownerSlot, c: c.ownerSlot}
	// sweepRemoved lists them newest first.
	s.giveBack([]*Entity{c, b, a})
	for i, want := range []*Entity{b, c, a} {
		if got := s.owners.take(); got != slots[want] {
			t.Fatalf("place %d taken again: %d, want %d", i, got, slots[want])
		}
	}
}

// newSlotTestEntity is an entity of r with its places in the lists.
func newSlotTestEntity(r *Region) *Entity {
	e := &Entity{}
	r.d.sched.takeSlots(e)
	return e
}

// TestFuseOrder checks that fuses burn back to front along the list of fuses, so a TNT that
// took the place of one gone burns after an older one with a later place: measured on BDS
// 1.26.70 with three TNT, the third primed after the first went off (helix-bedrock/helix#63).
func TestFuseOrder(t *testing.T) {
	s := &Scheduler{}
	r := &Region{d: &Dimension{sched: s}}
	var burnt []string
	tnt := func(name string) *Entity {
		e := &Entity{conf: EntityConfig{Fuse: func(*Entity) { burnt = append(burnt, name) }, Primed: true}}
		s.takeSlots(e)
		return e
	}
	a, b := tnt("a"), tnt("b")
	s.giveSlots(a)
	c := tnt("c")
	r.fusing = []*Entity{c, b}
	r.burnFuses()
	if len(burnt) != 2 || burnt[0] != "b" || burnt[1] != "c" {
		t.Fatalf("burnt %v, want [b c]: c has a's first place", burnt)
	}
}
