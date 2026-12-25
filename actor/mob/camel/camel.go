// Package camel is when a camel's sitting events run, as BDS 1.26.70's camel class: when it sits
// down, gets up or grows up. How its rider steers it and its dash belong to every mob with those
// components and are in actor/mob.
//
// API: internal (one mob's own state; actor/mob is the way to a camel).
package camel

// Seat is how a camel was seen last; the zero value is a standing adult.
type Seat struct {
	// sitting and baby are its two flags.
	sitting, baby bool
}

// Changed notes the camel's flags and reports whether one of them is another than last time.
func (s *Seat) Changed(sitting, baby bool) bool {
	now := Seat{sitting: sitting, baby: baby}
	if now == *s {
		return false
	}
	*s = now
	return true
}
