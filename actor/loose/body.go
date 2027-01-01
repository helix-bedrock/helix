// Package loose is how things that are no mob fall and lie: dropped items and experience orbs (Body: the
// current, floating, the push out of blocks, collision, sticky blocks and drag) and what lit TNT and
// falling blocks share with them. What each of them is, saves and does otherwise is in the player package.
//
// API: advanced (the rules follow Minecraft versions).
package loose

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// How loose things fall, from BDS 1.26.60.
const (
	// Gravity is taken from the upward speed each tick, in blocks per tick.
	Gravity = 0.04
	// Drag is the share of the speed kept each tick.
	Drag = 0.98
	// blockGroundDrag and blockBounce are what a block sized one (TNT, a falling block) keeps on
	// the ground of its speed along it, and what turns its fall back up.
	blockGroundDrag = 0.7
	blockBounce     = -0.5

	// HalfSize is half of the box of a Body.
	HalfSize = 0.125
	// groundDrag is what a Body keeps along the ground where there is no block to ask.
	groundDrag = 0.58800006
	// waterDrag and lavaDrag are what it keeps across in a liquid.
	waterDrag = 0.99
	lavaDrag  = 0.95
	// buoyancyTarget is the upward speed a liquid brings it to, buoyancyRate how much of the way each
	// tick, after buoyancyAdd.
	buoyancyTarget = 0.06
	buoyancyAdd    = 0.0005
	buoyancyRate   = 0.01
	// itemProbeAboveBottom is how far above the bottom of a dropped item's box the point is that must be in a
	// liquid for it to float, measured on BDS 1.26.70 (it turns at 0.372 to 0.378).
	itemProbeAboveBottom = 0.375
)

// ItemProbe is the point of a dropped item whose middle is at middle that must be in a liquid for it to float.
func ItemProbe(middle mgl32.Vec3) mgl32.Vec3 {
	return middle.Add(mgl32.Vec3{0, itemProbeAboveBottom - HalfSize, 0})
}

// Body is what blocks move of a dropped item or an experience orb. Runs: owner of its entity.
type Body struct {
	// Vel is its speed in blocks per tick.
	Vel mgl32.Vec3
	// OnGround is that its last move ended on something.
	OnGround bool
	// NoClip is its collision being off while it rises out of closed-in blocks.
	NoClip bool
}

// Box is the box of something half as wide and high as half whose middle is at.
func Box(at mgl32.Vec3, half float32) (lo, hi mgl32.Vec3) {
	h := mgl32.Vec3{half, half, half}
	return at.Sub(h), at.Add(h)
}

// Slowed is what the cobwebs and powder snow that something of half's size at pos is in leave
// of its move by vel, and whether it stops after it: dropped items, experience orbs, primed TNT
// and falling blocks alike, as measured on BDS 1.26.70. A sweet berry bush slows none of them.
func Slowed(s shape.Shapes, r *world.Region, pos mgl32.Vec3, half float32, vel mgl32.Vec3) (left mgl32.Vec3, stops bool) {
	var slow shape.Slowdown
	lo, hi := Box(pos, half)
	slow.Add(s, r, lo, hi)
	return slow.Take(vel)
}

// Rebound is what the ground leaves of the speed of something block sized that has just hit it.
func Rebound(vel mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{vel[0] * blockGroundDrag, vel[1] * blockBounce, vel[2] * blockGroundDrag}
}

// Flow pushes it along the current of the liquid blocks its box touches, as BDS's
// liquid physics does (liquid.Push): an item looks in its whole box for lava and water.
func (b *Body) Flow(blocks *registry.Blocks, r liquid.BlockReader, pos mgl32.Vec3) {
	lo, hi := Box(pos, HalfSize)
	box := liquid.Area{Min: world.BlockAt(lo), Max: world.BlockAt(hi)}
	b.Vel = b.Vel.Add(liquid.Push(blocks, r, box, box))
}

// Float applies water's and lava's pull to the velocity, for the liquid at probe. It returns
// whether gravity applies and whether probe is in water. Water pulls only from a source block:
// flowing water of any depth lets it sink, as measured on BDS 1.26.70; falling liquid never pulls.
func (b *Body) Float(s shape.Shapes, r *world.Region, probe mgl32.Vec3) (gravity, inWater bool) {
	k, depth := liquid.DepthAt(s.Blocks, r, world.BlockAt(probe))
	inWater = k == registry.MaterialWater
	if k == 0 || depth&liquid.FallingDepth != 0 || inWater && depth != liquid.SourceDepth {
		return true, inWater
	}
	drag := float32(waterDrag)
	if k == registry.MaterialLava {
		drag = lavaDrag
	}
	y := b.Vel[1] + buoyancyAdd
	b.Vel = mgl32.Vec3{b.Vel[0] * drag, (buoyancyTarget-y)*buoyancyRate + y, b.Vel[2] * drag}
	return false, inWater
}

// Collide returns where the body, its middle at pos, ends up, clipping y, then x, then z against
// the blocks, and stops the velocity on x and z where it hit. hitY reports a
// hit on the y axis; the caller still needs the velocity's sign.
func (b *Body) Collide(s shape.Shapes, r *world.Region, pos mgl32.Vec3) (out mgl32.Vec3, hitY bool) {
	if b.NoClip {
		return pos.Add(b.Vel), false
	}
	pos, pushed := s.Depenetrate(r, pos, HalfSize)
	hitY = pushed[1]
	for _, axis := range [...]int{0, 2} {
		if pushed[axis] {
			b.Vel[axis] = 0
		}
	}
	for _, axis := range [...]int{1, 0, 2} {
		d := s.SweepCube(r, pos, HalfSize, axis, b.Vel[axis])
		if d != b.Vel[axis] {
			if axis == 1 {
				hitY = true
			} else {
				b.Vel[axis] = 0
			}
		}
		pos[axis] += d
	}
	return pos, hitY
}

// Land is the end of a move with the middle of the body at pos: hitY is that it was stopped up or down. It
// bounces off what is below and OnGround follows.
func (b *Body) Land(s shape.Shapes, r *world.Region, pos mgl32.Vec3, hitY bool) {
	onGround := hitY && b.Vel[1] < 0
	if hitY {
		b.Vel[1] = s.Bounce(r, pos.Sub(mgl32.Vec3{0, HalfSize, 0}), b.Vel[1])
	}
	b.OnGround = onGround
}

// Slow applies the drag after a move: the air's, and along the ground, when grounded, that of the block at
// below.
func (b *Body) Slow(blocks *registry.Blocks, r *world.Region, below cube.Pos, grounded bool) {
	drag := float32(Drag)
	if grounded {
		drag = groundDrag
		if block, ok := r.Block(below, 0); ok && block != blocks.Air() {
			drag = blocks.Properties(block).Friction * Drag
		}
	}
	b.Vel = mgl32.Vec3{b.Vel[0] * drag, b.Vel[1] * Drag, b.Vel[2] * drag}
}

// Stick slows it by the slime or honey it rests on, then by the honey blocks
// its box is in, and lets the bubble columns it is in push it, after its move as BDS's
// stand-on and entity inside systems run: honey keeps 0.4 of its horizontal speed for each block and
// holds its fall at 0.12 a tick. Items never sneak, so nothing turns these off.
func (b *Body) Stick(s shape.Shapes, r *world.Region, pos mgl32.Vec3, inWater bool) {
	if b.OnGround {
		k := s.StandOnKeep(r, pos.Sub(mgl32.Vec3{0, HalfSize, 0}), b.Vel[1])
		b.Vel[0] *= k
		b.Vel[2] *= k
	}
	lo, hi := Box(pos, HalfSize)
	if !inWater {
		b.Vel = s.InHoney(r, lo, hi, b.Vel)
	}
	b.Vel[1], _ = s.BubblePush(r, lo, hi, b.Vel[1])
}
