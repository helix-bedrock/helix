package wither

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/game/direction"
)

// Where its heads are and how it aims a skull, in blocks.
const (
	// middleUp is how high the middle head is over its feet, sideUp the side heads and sideOut how
	// far those are from its middle.
	middleUp, sideUp, sideOut = 3, 2.2, 1.3
	// aimDrop is how far below a target's position it aims.
	aimDrop = 0.5
	// leastWay is the least distance to the sides it can shoot over.
	leastWay = 1e-7
)

// How far from it the blue skull goes that a side head shoots without a target.
const (
	// StraySide is how far to the sides.
	StraySide = 10
	// StrayUp is how far up and down.
	StrayUp = 5
)

// Head is where one of its heads is, 0 the middle one and 1 and 2 the side heads, of a wither at p whose
// body looks along the yaw.
func Head(p behavior.Vec3, yaw float32, head int) behavior.Vec3 {
	if head <= 0 {
		p.Y += middleUp
		return p
	}
	a := direction.Radians(float64(yaw + float32(180*(head-1))))
	return behavior.Vec3{X: p.X + float32(math.Cos(a))*sideOut, Y: p.Y + sideUp, Z: p.Z + float32(math.Sin(a))*sideOut}
}

// Shot is the way of a skull from a head at a point, and where it starts: a block ahead of the head.
// ok is false right over or under the head, where it does not shoot.
func Shot(from, at behavior.Vec3) (start, way behavior.Vec3, ok bool) {
	at.Y -= aimDrop
	way = behavior.Vec3{X: at.X - from.X, Y: at.Y - from.Y, Z: at.Z - from.Z}
	flat := float32(math.Hypot(float64(way.X), float64(way.Z)))
	if flat < leastWay {
		return from, way, false
	}
	from.X += way.X / flat
	from.Z += way.Z / flat
	return from, way, true
}

// InSideRange reports whether a player that far from it is one a side head may pick.
func InSideRange(d behavior.Vec3) bool {
	return within(d.X, Range) && within(d.Z, Range) && within(d.Y, rangeUp)
}

// within reports whether v is at most far from 0.
func within(v, far float32) bool { return v <= far && v >= -far }

// CanShoot reports that nothing keeps its heads from shooting; dashing says it asks for a dash.
func (b *Boss) CanShoot(dashing bool) bool {
	return b.reach == 0 && !dashing && !b.Charging && b.windup == 0 && b.Cooldown <= 0
}

// MiddleDue counts down to the middle head's next shot and reports the tick it is due.
func (b *Boss) MiddleDue() bool {
	if b.shot--; b.shot > 0 {
		return false
	}
	b.shot = b.interval
	return true
}

// Volley counts a shot of the middle head and reports whether its skull is the blue one that ends a
// volley. After it comes a dash or charge, or a pause every second armoured volley.
func (b *Boss) Volley() (blue bool) {
	if b.shots++; b.shots < volley {
		return false
	}
	b.shots = 0
	b.reach = volleyReach
	if !b.Aerial {
		if b.rests = !b.rests; !b.rests {
			b.reach, b.Cooldown = 0, volleyRest
		}
	}
	return true
}

// SideDue reports whether side head i acts in the tick.
func (b *Boss) SideDue(i int, tick int64) bool { return tick >= b.next[i] }

// Looks sets when side head i acts again after a look, roll a random number below [LookSpread]. Of the
// looks without a target that counts, every so many make the first head shoot a blue skull anywhere,
// which it reports.
func (b *Boss) Looks(i int, tick, roll int64, counts bool) (blue bool) {
	b.next[i] = tick + lookTicks + roll
	if !counts {
		return false
	}
	if b.idle[i]++; b.idle[i] <= idleLooks+1 {
		return false
	}
	b.idle[i] = 0
	return i == 0
}

// Hurting counts a hurt it does not refuse as looks without a target for each side head, which brings
// the blue skull of a side head nearer.
func (b *Boss) Hurting() {
	for i := range b.idle {
		b.idle[i] += hurtLooks
	}
}

// Shoots sets when side head i acts again after a shot, roll a random number below [ShotSpread].
func (b *Boss) Shoots(i int, tick, roll int64) {
	b.next[i] = tick + sideShotTicks + roll
	b.idle[i] = 0
}

// TargetPos is where the wither flies and aims at an actor: a player's eyes, as BDS stores a
// player's position at eye height, and any other actor's feet.
func TargetPos(a behavior.Actor) behavior.Vec3 {
	if a.IsPlayer() {
		return a.Eyes()
	}
	return a.Pos()
}
