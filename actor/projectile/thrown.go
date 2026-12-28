package projectile

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Firework rockets, as BDS 1.26.60 flies them: their flight, the hurt of their
// explosion and the keys they are saved with.
const (
	// RocketHalf is half of a rocket's 0.25 box.
	RocketHalf = 0.125
	// RocketRise is the direction, straight up, of a rocket launched from a block or read
	// from a save (BDS saves no direction).
	RocketRise = 1
	// RocketReach is how far its explosion hurts.
	RocketReach = 5
	// It starts with a gaussian push of rocketJitter and rocketThrust along its direction;
	// flying free its speed grows by rocketSpeedUp and rocketThrust along its direction each
	// tick.
	rocketJitter  = 0.001
	rocketThrust  = 0.03
	rocketSpeedUp = 1.05
	// Its explosion hurts rocketDamageBase plus rocketDamagePerStar per explosion in it.
	rocketDamageBase    = 5
	rocketDamagePerStar = 2
	// RocketKeyLife and RocketKeyLifetime are its age and lifetime as BDS saves them, the only
	// keys of its own (TAG_Int each).
	RocketKeyLife     = "Life"
	RocketKeyLifetime = "LifeTime"
)

// RocketLaunch is a rocket's speed when it starts along dir, given a gaussian on each axis.
func RocketLaunch(dir, gauss mgl32.Vec3) mgl32.Vec3 {
	return gauss.Mul(rocketJitter).Add(dir.Mul(rocketThrust))
}

// RocketStep is a free rocket's speed one tick after vel.
func RocketStep(vel, dir mgl32.Vec3) mgl32.Vec3 {
	return vel.Mul(rocketSpeedUp).Add(dir.Mul(rocketThrust))
}

// RocketDamage is the hurt of an explosion with stars explosions in it: none for none.
func RocketDamage(stars int) float32 {
	if stars <= 0 {
		return 0
	}
	return rocketDamageBase + rocketDamagePerStar*float32(stars)
}

// RocketFalloff is what damage comes to at dist from the explosion: in full where it is,
// by sqrt((reach - distance) / reach) out to RocketReach.
func RocketFalloff(damage, dist float32) float32 {
	return damage * float32(math.Sqrt(float64((RocketReach-dist)/RocketReach)))
}

// RocketAge is the age of a rocket read from a save, as BDS reads it: an age out of
// 0..lifetime is its lifetime, so it explodes at once.
func RocketAge(life, lifetime int32) int32 {
	if life < 0 || life > lifetime {
		return lifetime
	}
	return life
}

// Tridents: the Loyalty return and the Riptide spin attack.
const (
	// TridentReturnAfter is how long a loyal trident stays stuck before it flies back.
	TridentReturnAfter = 5
	// Each tick of the return: the height closes by dy * tridentClimb * level; the speed
	// keeps tridentKeep and gains tridentPull * level toward the owner.
	tridentClimb = 0.015
	tridentKeep  = 0.95
	tridentPull  = 0.05

	// The Riptide spin attack, as BDS 1.26.60: the release marks the player as spinning (the
	// launch is its client's movement). While it spins, every other mob or player whose box
	// touches the spinner's grown by SpinReach takes the player's own attack with the held
	// trident's damage and enchantments. A hit ends the spin, as does a tick past
	// SpinMaxTicks, or any from SpinGroundFrom on with a condition BDS reads from a component
	// not named here: Helix takes it as being on the ground. The bounce back after a hit (the
	// speed times -0.2 for each mob hit) runs on the client too, which moves the player, so
	// the server sends none.
	SpinReach      = 1
	SpinMaxTicks   = 18
	SpinGroundFrom = 5
)

// TridentReturn is one tick of a loyal trident flying back toward target at Loyalty level:
// where it is before it moves, and its new speed. A target closer than minDist gives no pull.
func TridentReturn(pos, target, vel mgl32.Vec3, level, minDist float32) (mgl32.Vec3, mgl32.Vec3) {
	d := target.Sub(pos)
	pos[1] += d[1] * tridentClimb * level
	var dir mgl32.Vec3
	if dist := d.Len(); dist >= minDist {
		dir = d.Mul(1 / dist)
	}
	return pos, vel.Mul(tridentKeep).Add(dir.Mul(tridentPull * level))
}

// RocketDispensed is where a dispenser's rocket starts: at the side of the dispenser's front
// block it is shot out of (at is in that block), along dir; one shot up or down a box's half
// lower.
func RocketDispensed(at, dir mgl32.Vec3) mgl32.Vec3 {
	var start mgl32.Vec3
	for n := range 3 {
		start[n] = float32(math.Floor(float64(at[n]-dir[n]))) + 0.5 + dir[n]*0.5 + dir[n]*RocketHalf
	}
	if dir[1] != 0 {
		start[1] -= RocketHalf
	}
	return start
}
