package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Dropped items, experience orbs, primed TNT, boats and minecarts in portals. As measured on
// BDS 1.26.70, each goes on the tick after it is first in a nether portal, but only when there
// is a portal to come out of within reach: they never build one. They keep their motion.

// keyPortalCooldown is the saved portal cooldown of an entity, in ticks.
const keyPortalCooldown = "PortalCooldown"

// portalStay keeps an entity that came through a nether portal from going straight back: its
// cooldown runs out only out of the portal, as a mob's does.
type portalStay struct {
	cooldown int32
}

// save writes the cooldown to an entity's save, or takes out one saved before.
func (st *portalStay) save(data map[string]any) {
	if st.cooldown > 0 {
		data[keyPortalCooldown] = st.cooldown
	} else {
		delete(data, keyPortalCooldown)
	}
}

// load reads the cooldown save wrote.
func (st *portalStay) load(data map[string]any) {
	st.cooldown, _ = data[keyPortalCooldown].(int32)
}

// portalTrip is where an entity goes through a portal.
type portalTrip struct {
	to  *world.Dimension
	pos mgl32.Vec3
	rot world.Rotation
}

// stepPortal is one tick of an entity with the box lo to hi in or out of portals, and the trip
// it makes now, if any (see portalsAt). Runs: the entity's region.
func (s *Host) stepPortal(r *world.Region, e *world.Entity, lo, hi mgl32.Vec3, st *portalStay) (portalTrip, bool) {
	if s.portals == nil {
		return portalTrip{}, false
	}
	nether, end := s.portalsAt(r, lo, hi)
	offset := mgl32.Vec3{0, e.Position()[1] - lo[1], 0}
	if end {
		if to, feet, ok := s.endPortalTarget(r.Dimension()); ok {
			return portalTrip{to: to, pos: feet.Add(offset), rot: e.Rotation()}, true
		}
	}
	switch {
	case !nether:
		st.cooldown = max(st.cooldown-1, 0)
	case st.cooldown > 0:
		st.cooldown = mobPortalCooldown
	default:
		to, out, ok := s.netherExit(r.Dimension(), e.Position().Sub(offset))
		if !ok {
			return portalTrip{}, false
		}
		st.cooldown = mobPortalCooldown
		return portalTrip{to: to, pos: out.Pos.Add(offset), rot: turned(e.Rotation(), out.Turn)}, true
	}
	return portalTrip{}, false
}

// endPortalReach is how far above and below an end portal's collision shape its touch reaches,
// in blocks, as BDS grows that shape for the check of who is in it.
const endPortalReach = 0.05

// portalsAt reports whether the box lo to hi is in a nether portal and in an end portal, as BDS's
// entity inside step finds them for every kind of actor: among the blocks the box is in (see
// shape.CellsIn) a nether portal counts by its block alone, an end portal only when the box also
// overlaps its collision shape grown by endPortalReach up and down. Runs: r's region.
func (s *Host) portalsAt(r *world.Region, lo, hi mgl32.Vec3) (nether, end bool) {
	shapes := s.shapes()
	from, to := shape.CellsIn(lo, hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				at := cube.Pos{x, y, z}
				b, ok := r.Block(at, 0)
				switch {
				case !ok:
				case s.portals.IsPortal(b):
					nether = true
				case s.portals.IsEndPortal(b):
					end = end || touchesEndPortal(shapes, r, at, b, lo, hi)
				}
			}
		}
	}
	return nether, end
}

// touchesEndPortal reports whether the box lo to hi overlaps the end portal block b at at, its
// collision shape grown by endPortalReach up and down.
func touchesEndPortal(shapes shape.Shapes, r *world.Region, at cube.Pos, b uint32, lo, hi mgl32.Vec3) bool {
	bLo, bHi, ok := shapes.Bounds(r, at, b)
	if !ok {
		return false
	}
	corner := mgl32.Vec3{float32(at[0]), float32(at[1]), float32(at[2])}
	reach := mgl32.Vec3{0, endPortalReach, 0}
	return shape.Overlaps(lo, hi, bLo.Add(corner).Sub(reach), bHi.Add(corner).Add(reach))
}

// vehiclePortal sends an empty boat or minecart, or primed TNT, through the portal it is in.
// True if it went. Runs: its region.
func (s *Host) vehiclePortal(r *world.Region, e *world.Entity, lo, hi mgl32.Vec3, st *portalStay) bool {
	trip, ok := s.stepPortal(r, e, lo, hi, st)
	return ok && s.remake(e, trip.to, trip.pos, trip.rot)
}
