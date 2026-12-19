package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// endPortalReach is how far above and below an end portal block its touch reaches, in
// blocks, as BDS grows the block's shape for the check of who is in it.
const endPortalReach = 0.05

// inEndPortal reports whether the box of a dropped item or experience orb at pos meets an
// end portal block, grown by endPortalReach up and down. Runs: the region's owner.
func (s *Host) inEndPortal(r *world.Region, pos mgl32.Vec3) bool {
	if s.portals == nil {
		return false
	}
	lo, hi := smallBox(pos)
	from := world.BlockAt(lo.Sub(mgl32.Vec3{0, endPortalReach, 0}))
	to := world.BlockAt(hi.Add(mgl32.Vec3{0, endPortalReach, 0}))
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				if b, ok := r.Block(cube.Pos{x, y, z}, 0); ok && s.portals.IsEndPortal(b) {
					return true
				}
			}
		}
	}
	return false
}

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
	arrival := portal.EndArrival
	return s.end, mgl32.Vec3{float32(arrival[0]), float32(arrival[1]), float32(arrival[2])}, true
}

// itemEndPortal sends a dropped item that touches an end portal through it, as BDS sends
// any actor that may change dimension: on the first tick it touches one, with no cooldown,
// keeping its stack, age, motion and pick-up delays. True if it went. Runs: the item's
// region.
func (i *ItemActor) itemEndPortal(r *world.Region, e *world.Entity) bool {
	if !i.s.inEndPortal(r, e.Position()) {
		return false
	}
	to, feet, ok := i.s.endPortalTarget(r.Dimension())
	if !ok {
		return false
	}
	saved, ok := i.saveEntity(e)
	if !ok {
		return false
	}
	s, pickupDelay, throwTime, thrower := i.s, i.pickupDelay, i.throwTime, i.thrower
	at := s.leaveForDimension(e, &saved, feet)
	i.taken = true
	to.RunAt(at, func(r *world.Region) {
		if o, ok := s.restoreItem(r, at, saved); ok {
			o.pickupDelay, o.throwTime, o.thrower = pickupDelay, throwTime, thrower
		}
	})
	return true
}

// orbEndPortal sends an experience orb that touches an end portal through it, as
// itemEndPortal does a dropped item. True if it went. Runs: the orb's region.
func (o *XPOrb) orbEndPortal(r *world.Region, e *world.Entity) bool {
	if !o.s.inEndPortal(r, e.Position()) {
		return false
	}
	to, feet, ok := o.s.endPortalTarget(r.Dimension())
	if !ok {
		return false
	}
	saved, ok := o.saveEntity(e)
	if !ok {
		return false
	}
	s := o.s
	at := s.leaveForDimension(e, &saved, feet)
	o.taken = true
	to.RunAt(at, func(r *world.Region) { s.loadOrb(r, at, saved) })
	return true
}

// leaveForDimension takes e out of its region on its way to feet in another dimension:
// its save is moved to feet, the removal is told and the entity removed. It returns the
// chunk it will be brought back in.
func (s *Host) leaveForDimension(e *world.Entity, saved *chunk.Entity, feet mgl32.Vec3) mcdb.ChunkPos {
	saved.Data[nbtkey.Pos] = []float32{feet[0], feet[1], feet[2]}
	s.entityRemoved(e, RemoveChangedDimension)
	e.Remove()
	block := world.BlockAt(feet)
	return mcdb.ChunkPos{int32(block[0] >> 4), int32(block[2] >> 4)} //nolint:gosec // chunk coordinates fit int32
}
