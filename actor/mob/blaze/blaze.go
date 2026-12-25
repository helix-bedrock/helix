// Package blaze is how a blaze hovers, as BDS 1.26.70 has it: towards a height above or below its
// target's head that it picks anew every 100 ticks, and slowly down with no target.
//
// API: internal (one mob's own numbers; actor/mob is the way to a blaze).
package blaze

import "github.com/helix-bedrock/entity/behavior"

const (
	// offsetTicks is how long a blaze keeps one height offset.
	offsetTicks = 100
	// offsetSpread and offsetBase make the offset: a normal draw times the spread, plus the
	// base.
	offsetSpread = 3
	offsetBase   = 0.5
	// level is how near the wanted height counts as there; rise is the speed it climbs or
	// sinks at each tick.
	level = 0.05
	rise  = 0.1
	// fall is what a falling blaze with no target keeps of its fall each tick.
	fall = 0.6
)

// Hover is a blaze's hovering. The zero value picks its first height at the first Tick.
type Hover struct {
	// offset is the height over its target's head it hovers at, ticks what is left until it
	// picks another.
	offset float32
	ticks  int32
}

// Tick counts one tick and picks a new height when it is time.
func (h *Hover) Tick(rnd behavior.Random) {
	if h.ticks--; h.ticks <= 0 {
		h.ticks = offsetTicks
		h.offset = rnd.NextGaussian()*offsetSpread + offsetBase
	}
}

// Speed is its vertical speed with a target: mine and theirs are the heights of the two heads.
func (h *Hover) Speed(mine, theirs float32) float32 {
	mine += h.offset
	switch d := theirs - mine; {
	case d <= level && d >= -level:
		return 0
	case theirs <= mine:
		return -rise
	}
	return rise
}

// Sink is its vertical speed without a target, from the one it has: a fall is slowed.
func Sink(speed float32, onGround bool) float32 {
	if !onGround && speed < 0 {
		return speed * fall
	}
	return speed
}
