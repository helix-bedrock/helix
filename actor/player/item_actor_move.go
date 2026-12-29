package player

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/actor/loose"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// endPortalReach is how far above and below an end portal block its touch reaches, in
// blocks, as BDS grows the block's shape for the check of who is in it.
const endPortalReach = 0.05

// smallBox is the box of a dropped item at pos, which is its middle.
func smallBox(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	return loose.Box(pos, ItemHalfSize)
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
	lo, hi := orbBox(e.Position())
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

// The ways out of a block, by the side something leaves through, in the order of [PushDirection]'s list.
const (
	// PushDown is loose.PushDown.
	PushDown = loose.PushDown
	// PushUp is loose.PushUp.
	PushUp = loose.PushUp
	// PushNorth is loose.PushNorth.
	PushNorth = loose.PushNorth
	// PushSouth is loose.PushSouth.
	PushSouth = loose.PushSouth
	// PushWest is loose.PushWest.
	PushWest = loose.PushWest
	// PushEast is loose.PushEast.
	PushEast = loose.PushEast
	// PushNowhere is loose.PushNowhere.
	PushNowhere = loose.PushNowhere
)

// PushDirection is loose.PushDirection.
func PushDirection(at cube.Pos, pos mgl32.Vec3, closed *[PushNowhere]bool) int {
	return loose.PushDirection(at, pos, closed)
}
