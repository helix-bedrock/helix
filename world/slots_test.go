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
