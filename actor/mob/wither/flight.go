package wither

import (
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/game/direction"
)

// How it flies and turns.
const (
	// keepUp is how much of its vertical speed it keeps each tick.
	keepUp = 0.6
	// above is how far over its target it flies in its flying half.
	above = 5
	// climb is the vertical speed it climbs toward, climbShare how much of the way there it gets each
	// tick.
	climb, climbShare = 0.5, 0.6
	// chargeSpeed is how fast a charge runs, in blocks a tick.
	chargeSpeed = 2
	// headTurn is how far its head turns to a target each tick and bodyTurn how far head and body get
	// from each other, in degrees.
	headTurn, bodyTurn = 10, 45
)

// Course is what a wither flies to.
type Course struct {
	// Target says it has a target, Y is the height of that.
	Target bool
	Y      float32
	// Dashing says its goal runs a dash, Wanted is the height that aims at.
	Dashing bool
	Wanted  float32
}

// Fly is its speed this tick at the height y, from last tick's: up to its target, above it in its flying
// half, straight down once armoured until it lands, and the run of a charge.
func (b *Boss) Fly(v behavior.Vec3, y float32, to Course) behavior.Vec3 {
	v.Y *= keepUp
	switch {
	case !to.Target:
	case to.Dashing:
		v.Y = to.Wanted - y
	case (to.Y <= y || b.Landing) && (!b.Aerial || to.Y+above <= y):
		if b.Landing {
			v.Y--
		}
	default:
		up := max(v.Y, 0)
		v.Y = (climb-up)*climbShare + up
	}
	if b.charge <= 0 {
		return v
	}
	v.X, v.Z = b.dir.X*chargeSpeed, b.dir.Z*chargeSpeed
	if b.charge--; b.charge == 0 {
		b.Charging, b.dir, b.Cooldown = false, behavior.Vec3{}, chargeTicks*2
		v.X, v.Z = 0, 0
	}
	return v
}

// toward turns an angle to another by at most the degrees.
func toward(from, to, most float32) float32 {
	return direction.WrapDegrees(from + max(-most, min(most, direction.WrapDegrees(to-from))))
}

// Settle is the yaw of its head without a target: back in line with its body.
func Settle(yaw, head float32) float32 {
	return toward(direction.WrapDegrees(head), direction.WrapDegrees(yaw), bodyTurn)
}

// Face turns its head to a target that bears so many degrees, and its body after the head.
func Face(yaw, head, bearing float32) (body, turned float32) {
	turned = toward(direction.WrapDegrees(head), bearing, headTurn)
	return toward(direction.WrapDegrees(yaw), turned, bodyTurn), turned
}

// Spin turns the body of a wither that charges up, faster each tick, and reports whether it came round.
func (b *Boss) Spin(yaw float32) (turned float32, round bool) {
	b.spin += spinMore
	turned = direction.WrapDegrees(yaw - b.spin)
	return turned, yaw < 0 && turned >= 0
}
