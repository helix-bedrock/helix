// Package fish is a water animal out of water, as BDS has it: on land it throws itself about, and with
// no water just above its feet it is pulled down whatever its gravity. The fish, the dolphin and the
// tadpole are water animals; squids and guardians are not, though a guardian throws itself about too,
// with its own numbers.
//
// API: internal (one mob's own numbers; actor/mob is the way to a fish).
package fish

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
)

const (
	// upShare and side are how a fish and a dolphin flop.
	upShare = 0.5
	side    = 0.2
	// tadpoleUp and tadpoleSide are how a tadpole flops: higher, and less far.
	tadpoleUp   = 0.8
	tadpoleSide = 0.1

	// anyWay is the turn, in degrees, a flop faces a random part of.
	anyWay = 360
	// pull is the fall speed gained each tick with no water above the feet.
	pull = 0.1
	// above is how far above the feet that water is looked for.
	above = 1
)

// Flop is how a mob throws itself about on dry land.
type Flop struct {
	// Up is the share of its jump it goes up by.
	Up float32
	// Side is how far it goes to a side at most, in blocks a tick.
	Side float32
}

// Usual is the flop of a fish and of a dolphin.
func Usual() Flop { return Flop{Up: upShare, Side: side} }

// Tadpole is the flop of a tadpole.
func Tadpole() Flop { return Flop{Up: tadpoleUp, Side: tadpoleSide} }

// Throw is the speed of a mob with speed vel and the given jump once it has flopped up and to a side
// drawn from rnd, and the way, in degrees, it then faces.
func (f Flop) Throw(vel behavior.Vec3, jump float32, rnd behavior.Random) (thrown behavior.Vec3, yaw float32) {
	vel.Y += jump * f.Up
	vel.X += (rnd.NextFloat()*2 - 1) * f.Side
	vel.Z += (rnd.NextFloat()*2 - 1) * f.Side
	return vel, rnd.NextFloat() * anyWay
}

// Ashore reports whether a mob flops: it stands on the ground and was not in water.
func Ashore(onGround, wasInWater bool) bool { return onGround && !wasInWater }

// Surface is the block, for a water animal with its feet at p, that must hold water for it not to be
// pulled down.
func Surface(p behavior.Vec3) behavior.Pos {
	floor := func(v float32) int32 { return int32(math.Floor(float64(v))) }
	return behavior.Pos{X: floor(p.X), Y: floor(p.Y + above), Z: floor(p.Z)}
}

// Sink is the vertical speed of a water animal with no water at its [Surface], unless it levitates.
func Sink(vy float32, water, levitates bool) float32 {
	if water || levitates {
		return vy
	}
	return vy - pull
}
