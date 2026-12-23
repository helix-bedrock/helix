package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// endPortalReach is how far above and below an end portal block its touch reaches, in
// blocks, as BDS grows the block's shape for the check of who is in it.
const endPortalReach = 0.05

// smallBox is the box of a dropped item or an experience orb at pos, which is its middle.
func smallBox(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	half := mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize}
	return pos.Sub(half), pos.Add(half)
}

// endPortalTarget is where something other than a player goes through an end portal in
// dimension d, as BDS: out of the End to the overworld's world spawn, from anywhere else
// onto the End's arrival spot. False when that dimension is not there.
func (s *Host) endPortalTarget(d *world.Dimension) (*world.Dimension, mgl32.Vec3, bool) {
	if d == s.end {
		if s.overworld == nil {
			return nil, mgl32.Vec3{}, false
		}
		return s.overworld, s.endExitFeet(), true
	}
	if s.end == nil {
		return nil, mgl32.Vec3{}, false
	}
	feet, _ := dimensionPos(mcdb.Overworld, mcdb.End, mgl32.Vec3{})
	return s.end, feet, true
}

// itemPortal sends a dropped item that touches a portal through it, as BDS sends any actor
// that may change dimension: an end portal on the first tick it touches one, with no
// cooldown, a nether portal as stepPortal says. It keeps its stack, age, motion and pick-up
// delays. True if it went. Runs: the item's region.
func (i *ItemActor) itemPortal(r *world.Region, e *world.Entity) bool {
	lo, hi := smallBox(e.Position())
	trip, ok := i.s.stepPortal(r, e, lo, hi, &i.stay)
	if !ok {
		return false
	}
	saved, ok := i.saveEntity(e)
	if !ok {
		return false
	}
	s, pickupDelay, throwTime, thrower := i.s, i.pickupDelay, i.throwTime, i.thrower
	at := s.leaveForDimension(e, &saved, trip)
	i.taken = true
	e.TravelTo(trip.to, at, func(r *world.Region) {
		if o, ok := s.restoreItem(r, at, saved); ok {
			o.pickupDelay, o.throwTime, o.thrower = pickupDelay, throwTime, thrower
		}
	})
	return true
}

// orbPortal sends an experience orb that touches a portal through it, as itemPortal does a
// dropped item. True if it went. Runs: the orb's region.
func (o *XPOrb) orbPortal(r *world.Region, e *world.Entity) bool {
	lo, hi := smallBox(e.Position())
	trip, ok := o.s.stepPortal(r, e, lo, hi, &o.stay)
	if !ok {
		return false
	}
	saved, ok := o.saveEntity(e)
	if !ok {
		return false
	}
	s := o.s
	at := s.leaveForDimension(e, &saved, trip)
	o.taken = true
	e.TravelTo(trip.to, at, func(r *world.Region) { s.loadOrb(r, at, saved) })
	return true
}

// leaveForDimension takes e out of its region on its trip to another dimension: its save is
// moved to where the trip ends, the removal is told and the entity removed. It returns the
// chunk it will be brought back in.
func (s *Host) leaveForDimension(e *world.Entity, saved *chunk.Entity, trip portalTrip) mcdb.ChunkPos {
	saved.Data[nbtkey.Pos] = []float32{trip.pos[0], trip.pos[1], trip.pos[2]}
	saved.Data[nbtkey.Rotation] = []float32{trip.rot.Yaw, trip.rot.Pitch}
	s.entityRemoved(e, RemoveChangedDimension)
	e.Remove()
	block := world.BlockAt(trip.pos)
	return mcdb.ChunkPos{int32(block[0] >> 4), int32(block[2] >> 4)} //nolint:gosec // chunk coordinates fit int32
}

// Slime and honey on items, by the same rules BDS runs for every actor (and entity physics
// runs for mobs): an item landing on slime or a bed bounces (see shape.Bounce),
// one resting on slime or honey keeps only 0.4 plus a fifth of its vertical speed of its
// horizontal speed, and each honey block its box is in keeps 0.4 of its horizontal speed and
// holds its fall at 0.12 a tick. Items never sneak, so nothing turns these off.
const (
	standOnKeep      = 0.4
	standOnKeepPerVY = 0.2
	standOnMaxVY     = 0.1

	honeyKeep    = 0.4
	honeyMaxFall = -0.12
)

// itemStickyBlocks slows an item by the slime or honey it rests on, then by the honey blocks
// its box is in, and lets the bubble columns it is in push it, after its move as BDS's
// stand-on and entity inside systems run.
func (i *ItemActor) itemStickyBlocks(r *world.Region, pos mgl32.Vec3, inWater bool) {
	if i.onGround {
		i.standOnSlow(r, pos)
	}
	if !inWater {
		i.insideHoney(r, pos)
	}
	half := mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize}
	i.vel[1], _ = i.s.shapes().BubblePush(r, pos.Sub(half), pos.Add(half), i.vel[1])
}

// standOnSlow is slime's and honey's stand-on slowdown for an item resting on one.
func (i *ItemActor) standOnSlow(r *world.Region, pos mgl32.Vec3) {
	if i.vel[1] >= standOnMaxVY {
		return
	}
	b, ok := r.Block(shape.StandingOn(pos.Sub(mgl32.Vec3{0, itemHalfSize, 0})), 0)
	if !ok {
		return
	}
	if name := i.s.reg.Blocks.Name(b); name != blockname.Slime && name != blockname.HoneyBlock {
		return
	}
	k := abs32(i.vel[1])*standOnKeepPerVY + standOnKeep
	i.vel[0] *= k
	i.vel[2] *= k
}

// insideHoney slows an item once for each honey block its box is in.
func (i *ItemActor) insideHoney(r *world.Region, pos mgl32.Vec3) {
	half := mgl32.Vec3{itemHalfSize - shape.InsideShrink, itemHalfSize - shape.InsideShrink, itemHalfSize - shape.InsideShrink}
	from, to := world.BlockAt(pos.Sub(half)), world.BlockAt(pos.Add(half))
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok || i.s.reg.Blocks.Name(b) != blockname.HoneyBlock {
					continue
				}
				i.vel[0] *= honeyKeep
				i.vel[2] *= honeyKeep
				i.vel[1] = max(honeyMaxFall, i.vel[1])
			}
		}
	}
}

// BDS 1.26.70's push out of blocks, which only items and experience orbs run.
const (
	// pushSpeed is how fast it leaves a block, pushSpeedStairs how fast it leaves stairs.
	pushSpeed       = 0.25
	pushSpeedStairs = 0.1

	pushDown = iota - 2
	pushUp
	pushNorth
	pushSouth
	pushWest
	pushEast
	pushNowhere
)

// pushDirs are BDS's directions, in the order of the push constants.
var pushDirs = [...]mgl32.Vec3{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

// pushDirection is BDS's choice of way out from a position in a block: the nearest open
// side, tried in the order west, east, down, up, north, south, each only when strictly
// nearer, so a tie goes to the side tried first. closed is in the order of the push
// constants.
func pushDirection(at cube.Pos, pos mgl32.Vec3, closed *[pushNowhere]bool) int {
	fx, fy, fz := pos[0]-float32(at[0]), pos[1]-float32(at[1]), pos[2]-float32(at[2])
	dist, dir := float32(math.MaxFloat32), pushNowhere
	if !closed[pushWest] && fx < dist {
		dist, dir = fx, pushWest
	}
	if !closed[pushEast] && dist > 1-fx {
		dist, dir = 1-fx, pushEast
	}
	if !closed[pushDown] && dist > fy {
		dist, dir = fy, pushDown
	}
	if !closed[pushUp] && dist > 1-fy {
		dist, dir = 1-fy, pushUp
	}
	if !closed[pushNorth] && dist > fz {
		dist, dir = fz, pushNorth
	}
	if !closed[pushSouth] && dist > 1-fz {
		dir = pushSouth
	}
	return dir
}

// closedSide reports whether the block at pos counts as a closed side. One not loaded does not.
func (s *Host) closedSide(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && s.reg.Blocks.Properties(b).PushesOut
}

// pushOut is the push out of blocks. pos is where the block is looked for, centre the middle
// of the box. It sets the speed outright, so what a moving item had is forgotten. With every
// side closed and a plain block, it rises through the blocks with its collision off until it
// is out.
func (i *ItemActor) pushOut(r *world.Region, e *world.Entity, pos, centre mgl32.Vec3) {
	at := world.BlockAt(pos)
	b, ok := r.Block(at, 0)
	if !ok {
		i.setNoClip(e, false)
		return
	}
	props := i.s.reg.Blocks.Properties(b)
	lo := centre.Sub(mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize})
	hi := centre.Add(mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize})
	origin := blockVec(at)
	if !props.PushesOut || !boxesHit(props.CollisionAt(at[0], at[2]), origin, lo, hi) {
		i.setNoClip(e, false)
		return
	}
	var closed [pushNowhere]bool
	allClosed := true
	for n, side := range [...]cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		closed[n] = i.s.closedSide(r, at.Side(side))
		allClosed = allClosed && closed[n]
	}
	i.setNoClip(e, allClosed && len(props.Collision) < 2)

	speed := float32(pushSpeed)
	if props.Stairs {
		speed = pushSpeedStairs
	}
	dir := pushDirection(at, pos, &closed)
	switch dir {
	case pushNowhere:
		dir = pushUp
	case pushUp:
		// Rising from a lower shape only needs to clear its top, so it goes slower near it.
		height, hit := topBoxHeight(props.CollisionAt(at[0], at[2]), origin, lo, hi)
		if !hit {
			if len(props.Collision) > 1 {
				return
			}
		} else {
			speed *= max(height+2*itemHalfSize+float32(at[1])-pos[1], 0)
		}
	}
	i.vel = pushDirs[dir].Mul(speed)
}

// setNoClip turns its collision off or on, telling those who see an item.
func (i *ItemActor) setNoClip(e *world.Entity, on bool) {
	if i.noClip == on {
		return
	}
	i.noClip = on
	if i.thinking {
		i.flagsDirty = true
		return
	}
	// An item with a view keeps its flags with its name; an orb never sent any.
	if i.entity != e || i.view != nil {
		return
	}
	i.sendFlags(e)
}

// boxesHit reports whether the box lo..hi overlaps the box around all of a block's collision
// boxes, which is the one shape BDS's first check looks at.
func boxesHit(boxes []registry.Box, origin, lo, hi mgl32.Vec3) bool {
	if len(boxes) == 0 {
		return false
	}
	all := boxes[0]
	for _, b := range boxes[1:] {
		for n := range 3 {
			all[n] = min(all[n], b[n])
			all[n+3] = max(all[n+3], b[n+3])
		}
	}
	return boxHits(all, origin, lo, hi)
}

// topBoxHeight is the height of the last of a block's boxes the box lo..hi overlaps.
func topBoxHeight(boxes []registry.Box, origin, lo, hi mgl32.Vec3) (float32, bool) {
	var height float32
	hit := false
	for _, b := range boxes {
		if boxHits(b, origin, lo, hi) {
			height, hit = b[4]-b[1], true
		}
	}
	return height, hit
}

func boxHits(b registry.Box, origin, lo, hi mgl32.Vec3) bool {
	for n := range 3 {
		if lo[n] >= origin[n]+b[n+3] || hi[n] <= origin[n]+b[n] {
			return false
		}
	}
	return true
}

// applyFlow pushes the item along the current of the liquid blocks its box touches, as BDS's
// liquid physics does (liquid.Push): an item looks in its whole box for lava and water.
func (i *ItemActor) applyFlow(r liquid.BlockReader, pos mgl32.Vec3) {
	const half = itemHalfSize
	box := liquid.Area{
		Min: cube.Pos{itemFloor(pos[0] - half), itemFloor(pos[1] - half), itemFloor(pos[2] - half)},
		Max: cube.Pos{itemFloor(pos[0] + half), itemFloor(pos[1] + half), itemFloor(pos[2] + half)},
	}
	i.vel = i.vel.Add(liquid.Push(i.s.reg.Blocks, r, box, box))
}
