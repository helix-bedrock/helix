// Package creeper is how a creeper swells, as BDS 1.26.70 writes it in the creeper's own class: the
// swell follows the ignited flag and stays between 0 and 30. The explosion itself is
// minecraft:explode, the definition's component.
//
// API: internal (one mob's own numbers; actor/mob is the way to a creeper).
package creeper

// full is the most a creeper swells.
const full = 30

// Swell is how far a creeper has swollen and which way it goes.
type Swell struct {
	// Dir is what the swell moves by each tick: 1 while lit, -1 while not.
	Dir int32
	// size is the swell, 0 to full.
	size int32
}

// Tick moves the swell by one tick and reports whether the fuse is heard: a lit creeper hisses
// when its swell was 0.
func (s *Swell) Tick(ignited bool) (fuse bool) {
	old := s.size
	s.Dir = -1
	if ignited {
		s.Dir = 1
	}
	s.size = min(max(s.size+s.Dir, 0), full)
	return s.Dir > 0 && old == 0
}
