package shape

import (
	"math"
	"slices"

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

// Slime and honey slow what stands on them, by the same rule BDS runs for every actor (and entity
// physics runs for mobs): it keeps standOnKeep plus standOnKeepPerVY of its vertical speed, unless
// it goes up by standOnMaxVY or more.
const (
	standOnKeep      = 0.4
	standOnKeepPerVY = 0.2
	standOnMaxVY     = 0.1
)

// StandOnKeep is the share of its horizontal speed an item or boat resting at feet with the
// vertical speed vy keeps a tick: 1 on any block but slime and honey.
func (s Shapes) StandOnKeep(r *world.Region, feet mgl32.Vec3, vy float32) float32 {
	if vy >= standOnMaxVY {
		return 1
	}
	b, ok := r.Block(StandingOn(feet), 0)
	if !ok {
		return 1
	}
	if name := s.Blocks.Name(b); name != blockname.Slime && name != blockname.HoneyBlock {
		return 1
	}
	return float32(math.Abs(float64(vy)))*standOnKeepPerVY + standOnKeep
}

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

// CellsIn is the lowest and the highest block the box lo..hi is in, shrunk by [InsideShrink] so
// that a box only touching a block is not in it. The blocks' own shapes are not looked at.
func CellsIn(lo, hi mgl32.Vec3) (from, to cube.Pos) {
	shrink := mgl32.Vec3{InsideShrink, InsideShrink, InsideShrink}
	return world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
}

// TagOneWayCollidable is the block tag of the blocks with one-way collision (doors and trapdoors, in helix-data's
// block tags): an actor inside one is not pushed out of blocks until it leaves it.
const TagOneWayCollidable = "one_way_collidable"

// OneWayIn is BDS's entity inside step for one-way blocks: each block with TagOneWayCollidable the box lo..hi is in
// (see [CellsIn]) gives d the box around its collision shape, in world space, unless that is flat. Runs: r's region.
func (s Shapes) OneWayIn(r *world.Region, lo, hi mgl32.Vec3, d *physics.Depenetration) {
	from, to := CellsIn(lo, hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				at := cube.Pos{x, y, z}
				b, ok := r.Block(at, 0)
				if !ok || !slices.Contains(s.Blocks.Tags(b), TagOneWayCollidable) {
					continue
				}
				bLo, bHi, ok := s.Bounds(r, at, b)
				if !ok || bLo[0] >= bHi[0] || bLo[1] >= bHi[1] || bLo[2] >= bHi[2] {
					continue
				}
				corner := mgl32.Vec3{float32(x), float32(y), float32(z)}
				d.InOneWay(PhysicsBox(bLo.Add(corner), bHi.Add(corner)))
			}
		}
	}
}

// HoldsFeet reports whether BDS counts moving with the feet in the block called name as moving on
// the ground (its movement vibrations): scaffolding, powder snow and cobwebs.
func HoldsFeet(name string) bool {
	return name == blockname.Scaffolding || name == blockname.PowderSnow || name == blockname.Web
}

// Inside reports whether any block the box lo..hi is in (see [CellsIn]) is called name.
func (s Shapes) Inside(r *world.Region, lo, hi mgl32.Vec3, name string) bool {
	from, to := CellsIn(lo, hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				if b, ok := r.Block(cube.Pos{x, y, z}, 0); ok && s.Blocks.Name(b) == name {
					return true
				}
			}
		}
	}
	return false
}

// The slowdowns of the blocks that hold back whatever is inside them: what is left of a move on
// each axis (x, y, z), a share. The mover stops after it.
var (
	// SlowWeb is a cobweb's.
	SlowWeb = mgl32.Vec3{0.25, 0.05, 0.25}
	// SlowBerryBush is a sweet berry bush's, on mobs only: BDS slows nothing else in it.
	SlowBerryBush = mgl32.Vec3{0.8, 0.75, 0.8}
	// SlowPowderSnow is powder snow's.
	SlowPowderSnow = mgl32.Vec3{0.9, 1.5, 0.9}
)

// slowdowns is what each block that holds back everything inside it leaves of a move.
var slowdowns = map[string]mgl32.Vec3{blockname.Web: SlowWeb, blockname.PowderSnow: SlowPowderSnow}

// Slowdown is what a cobweb or powder snow does to the next move of something that is not a
// mob: the share left on each axis, after which it stands still. The zero value slows nothing.
type Slowdown mgl32.Vec3

// Add takes the slowdowns of the blocks the box lo..hi is in, as BDS's entity inside step does:
// on each axis the smallest share counts. One already there stays until Take.
func (d *Slowdown) Add(s Shapes, r *world.Region, lo, hi mgl32.Vec3) {
	from, to := CellsIn(lo, hi)
	air := s.Blocks.Air()
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok || b == air {
					continue
				}
				by, ok := slowdowns[s.Blocks.Name(b)]
				if !ok {
					continue
				}
				if *d == (Slowdown{}) {
					*d = Slowdown(by)
					continue
				}
				*d = Slowdown{min(d[0], by[0]), min(d[1], by[1]), min(d[2], by[2])}
			}
		}
	}
}

// Take is what is left of the move by, and whether the mover stops after it. It uses the
// slowdown up.
func (d *Slowdown) Take(by mgl32.Vec3) (left mgl32.Vec3, stops bool) {
	if *d == (Slowdown{}) {
		return by, false
	}
	left = mgl32.Vec3{by[0] * d[0], by[1] * d[1], by[2] * d[2]}
	*d = Slowdown{}
	return left, true
}

const (
	// honeyKeep is the share of its sideways speed something keeps for each honey block it is in.
	honeyKeep = 0.4
	// HoneyMaxFall is the fastest fall inside honey, in blocks a tick.
	HoneyMaxFall = -0.12
)

// InHoney is the speed vel of something with the box lo..hi after the honey blocks it is in slowed
// it, once each, as BDS does for every actor out of water. Honey's own narrower shape is not
// looked at, so a pearl flying through the rim its shape leaves free is slowed too.
func (s Shapes) InHoney(r *world.Region, lo, hi, vel mgl32.Vec3) mgl32.Vec3 {
	from, to := CellsIn(lo, hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				if b, ok := r.Block(cube.Pos{x, y, z}, 0); ok && s.Blocks.Name(b) == blockname.HoneyBlock {
					vel = mgl32.Vec3{vel[0] * honeyKeep, max(HoneyMaxFall, vel[1]), vel[2] * honeyKeep}
				}
			}
		}
	}
	return vel
}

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

// BubblePushCells is BubblePush; with deep the cells at a column's top push as the ones under
// them do, as measured on BDS for a boat.
func (s Shapes) BubblePushCells(r *world.Region, lo, hi mgl32.Vec3, vy float32, deep bool) (float32, bool) {
	from, to := CellsIn(lo, hi)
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
				vy = physics.BubblePush(vy, down, !deep && above == air)
				in = true
			}
		}
	}
	return vy, in
}
