// Package squid is how a squid moves, as the server half of BDS 1.26.70's squid movement: in water
// its velocity eases towards the way it swims, out of it the squid stops and sinks, and its body
// turns towards the movement. The tentacles are the client's.
//
// API: internal (one mob's own numbers; actor/mob is the way to a squid).
package squid

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/game/direction"
)

const (
	// steer is the share of the way to the swim direction the velocity moves each tick.
	steer = 0.22
	// turn is the share of the way to the movement the body turns each tick.
	turn = 0.1
	// gravity and airDrag are its fall out of water.
	gravity = 0.08
	airDrag = 0.98
	// particleDraws is how many random floats the move particle draws after its chance.
	particleDraws = 3
)

// Move is the velocity and the swim direction after a tick. Levitation should count as out of
// water here; that is not built.
func Move(vel, swim behavior.Vec3, inWater bool) (newVel, newSwim behavior.Vec3) {
	if inWater {
		vel.X += (swim.X - vel.X) * steer
		vel.Y += (swim.Y - vel.Y) * steer
		vel.Z += (swim.Z - vel.Z) * steer
		return vel, swim
	}
	swim.Y = 0
	return behavior.Vec3{Y: (vel.Y - gravity) * airDrag}, swim
}

// Turn is the yaw and pitch of the body after a tick of moving in the direction, and the level
// part of that movement.
func Turn(yaw, pitch float32, dir behavior.Vec3) (newYaw, newPitch, level float32) {
	level = float32(math.Sqrt(float64(dir.X*dir.X + dir.Z*dir.Z)))
	yaw += (float32(-math.Atan2(float64(dir.X), float64(dir.Z)))*direction.RadToDeg - yaw) * turn
	pitch += (float32(-math.Atan2(float64(level), float64(dir.Y)))*direction.RadToDeg - pitch) * turn
	return yaw, pitch, level
}

// Particle makes the move particle's draws on the level's random: its chance is the level speed.
// The particle itself (minecraft:squid_move_particle) is not sent.
func Particle(speed float32, rnd behavior.Random) {
	if speed <= rnd.NextFloat() {
		return
	}
	for range particleDraws {
		rnd.NextFloat()
	}
}
