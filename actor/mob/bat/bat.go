// Package bat is when a bat rests and flies, as BDS 1.26.70's bat class: it spawns resting, hangs
// under a solid block, wakes for a player near it, a hit or the block going, and flies with its
// rise and fall slowed. Its flight itself is the float_wander goal and navigation.float.
//
// API: internal (one mob's own numbers; actor/mob is the way to a bat).
package bat

import "github.com/helix-bedrock/entity/behavior"

const (
	// AmbientInterval is the ambient sound interval of the small fliers: bats, bees and parrots.
	AmbientInterval = 6
	// WakeSq is how near a player wakes it, squared.
	WakeSq = 16

	// restOdds is the one in how many ticks a flying bat under a block starts to rest.
	restOdds = 100
	// turnOdds is the one in how many ticks a resting bat turns its head.
	turnOdds = 200
	// riseKept is the share of its vertical speed a flying bat keeps each tick.
	riseKept = 0.6
	// fullTurn is how far it may turn its head.
	fullTurn = 360
)

// Rest is a bat's resting.
type Rest struct {
	// was is the resting flag of the tick before.
	was bool
}

// Start puts a new bat to rest.
func (r *Rest) Start() { r.was = true }

// Tick notes whether the bat rests now and reports whether it just took off.
func (r *Rest) Tick(resting bool) (takeoff bool) {
	takeoff = r.was && !resting
	r.was = resting
	return takeoff
}

// Slow is a flying bat's vertical speed after a tick.
func Slow(speed float32) float32 { return speed * riseKept }

// Settles draws whether a flying bat starts to rest this tick, if there is a block to hang from.
func Settles(rnd behavior.Random) bool { return rnd.NextInt(restOdds) == 0 }

// Turn draws whether a resting bat turns its head this tick, and where to.
func Turn(rnd behavior.Random) (yaw float32, ok bool) {
	if rnd.NextInt(turnOdds) != 0 {
		return 0, false
	}
	return rnd.NextFloat() * fullTurn, true
}
