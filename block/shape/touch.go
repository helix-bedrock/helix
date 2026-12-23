package shape

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// minBounceFall is the slowest fall that bounces, as entity physics has it for mobs.
const minBounceFall = 0.08000012

// Bounce is the speed upward an item, boat or minecart gets for landing at feet with
// the vertical speed vy: the block's share of its fall, all of it off slime and three
// quarters off a bed, and 0 when it does not bounce. Mobs get a little more (entity physics);
// experience orbs, primed TNT and projectiles do not bounce at all on BDS.
func (s Shapes) Bounce(r *world.Region, feet mgl32.Vec3, vy float32) float32 {
	if vy > -minBounceFall {
		return 0
	}
	b, ok := r.Block(StandingOn(feet), 0)
	if !ok {
		return 0
	}
	return -vy * max(0, restitution[s.Blocks.Name(b)])
}

// restitution is how bouncy each block that has a say in it is; see [Restitution]. Measured on
// BDS 1.26.70, where a straw bed bounces nothing.
var restitution = map[string]float32{blockname.Slime: 1, blockname.Bed: 0.75, blockname.HoneyBlock: -1}

// Restitution is how bouncy the block called name (without its namespace) is: the share of its
// falling speed what lands on it gets back upward, 0 for none, -1 for one that stops any bounce.
func Restitution(name string) float32 { return restitution[identifier.Full(name)] }

// StandingOn is the block under feet, as BDS finds it for a
// player standing on top of a block or on a lower one (a sensor, a slab): the block 0.2 under
// the feet.
func StandingOn(feet mgl32.Vec3) cube.Pos {
	return world.BlockAt(feet.Sub(mgl32.Vec3{0, standProbe, 0}))
}

// standProbe is how far under the feet the block stood on is looked for.
const standProbe = 0.2

// InsideShrink is how far a box is shrunk before looking at the blocks inside it.
const InsideShrink = 0.001

// The slowdowns of the blocks that hold back whatever is inside them: what is left of a move on
// each axis (x, y, z), a share. The mover stops after it.
var (
	// SlowWeb is a cobweb's.
	SlowWeb = mgl32.Vec3{0.25, 0.05, 0.25}
	// SlowBerryBush is a sweet berry bush's.
	SlowBerryBush = mgl32.Vec3{0.8, 0.75, 0.8}
	// SlowPowderSnow is powder snow's.
	SlowPowderSnow = mgl32.Vec3{0.9, 1.5, 0.9}
)

// Bubble columns on players, items and boats, as BDS 1.26.70's entity inside system: each
// column cell an entity's box is in pushes its vertical speed (entity physics' BubblePush,
// the numbers mobs use too) and clears its fall distance. A player's push is its client's
// movement: BDS's client predicts it and its server replays the same code, so Helix takes
// the move as sent and only clears the fall distance. The columns themselves are
// block/bubble's; their bubbles and sounds are the client's.

// BubbleColumn reports whether block is a bubble column and whether it pulls down.
func (s Shapes) BubbleColumn(block uint32) (down, ok bool) {
	if s.Blocks.Properties(block).Material != registry.MaterialBubbleColumn {
		return false, false
	}
	v, _ := s.Blocks.States(block)[statename.DragDown].(uint8)
	return v != 0, true
}

// BubblePush runs the bubble columns in the box from lo to hi on vertical speed vy: one push
// per column cell, stronger at a column's top (air right above it). It returns the new speed
// and whether the box was in any column.
func (s Shapes) BubblePush(r *world.Region, lo, hi mgl32.Vec3, vy float32) (float32, bool) {
	return s.BubblePushCells(r, lo, hi, vy, false)
}

// BubblePushCells is BubblePush; insideOnly skips the cells at a column's top, as BDS does
// for a boat, whose top is its buoyancy's business.
func (s Shapes) BubblePushCells(r *world.Region, lo, hi mgl32.Vec3, vy float32, insideOnly bool) (float32, bool) {
	shrink := mgl32.Vec3{InsideShrink, InsideShrink, InsideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	in := false
	air := s.Blocks.Air()
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				down, ok := s.BubbleColumn(b)
				if !ok {
					continue
				}
				above, _ := r.Block(cube.Pos{x, y + 1, z}, 0)
				if insideOnly && above == air {
					continue
				}
				vy = physics.BubblePush(vy, down, above == air)
				in = true
			}
		}
	}
	return vy, in
}
