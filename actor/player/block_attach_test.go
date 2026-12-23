package player

import "testing"

// TestPlayerHeadPoint puts the player's head point 0.1 under its eyes in every pose, as BDS
// does (1.52 above the feet standing, 1.17 sneaking): the attach point, the helmet's sound
// and the ominous item drop all read it from one place.
func TestPlayerHeadPoint(t *testing.T) {
	t.Parallel()
	p, _ := meleeScene(t)
	for _, c := range []struct {
		flags uint8
		want  float32
	}{{0, 1.52}, {1 << MoveSneaking, 1.17}} {
		p.move.flags = c.flags
		if got := p.headHeight(); !near(got, c.want) {
			t.Errorf("flags %b: head %v above the feet, want %v", c.flags, got, c.want)
		}
		if got := p.AttachPos(AttachHead)[1] - p.feet()[1]; !near(got, c.want) {
			t.Errorf("flags %b: head attach point %v above the feet, want %v", c.flags, got, c.want)
		}
	}
}
