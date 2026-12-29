package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Mobs in portals as BDS runs every actor in one: the same cooldown and time in the portal
// as a player's, with a mob's own figures. A mob goes the tick it is in a nether portal, and
// is not taken again for 300 ticks after it last stood in one. One riding, one ridden and one
// with minecraft:dimension_bound (a creaking, a boss) stay where they are.
const (
	// mobPortalCooldown is a mob's cooldown duration: it is set while the mob is in a
	// portal with a cooldown left, and by a trip.
	mobPortalCooldown = 300
	// mobPortalTime is how many ticks a mob stands in a nether portal before it goes.
	mobPortalTime = 0
)

// mobPortal is a mob's portal cooldown and its arrival.
type mobPortal struct {
	cooldown, time int32
	// arrival is the last step of a trip still to do, nil for none; waited counts the
	// ticks it has waited for the chunks around it.
	arrival *portalArrival
	waited  int
}

// portalArrival is what a mob that changed dimension still has to do: stand on the End's
// platform, or, saved by an older Helix, find or make the portal near target. It is saved with the mob, since the
// chunk it lands in unloads again when no player is near, and done when one loads it.
type portalArrival struct {
	end    bool
	target mgl32.Vec3
}

// mobKeyPortalArrival is the saved form of a portalArrival, Helix's own.
const mobKeyPortalArrival = "HelixPortalArrival"

// savePortalArrival writes the mob's arrival to data, or clears one saved before.
func (m *Mob) savePortalArrival(data map[string]any) {
	a := m.portal.arrival
	if a == nil {
		delete(data, mobKeyPortalArrival)
		return
	}
	var end uint8
	if a.end {
		end = 1
	}
	data[mobKeyPortalArrival] = map[string]any{arrivalKeyEnd: end, arrivalKeyX: a.target[0], arrivalKeyY: a.target[1], arrivalKeyZ: a.target[2]}
}

// The fields of a saved arrival: the End as its dimension, and where in it.
const (
	arrivalKeyEnd = "End"
	arrivalKeyX   = "X"
	arrivalKeyY   = "Y"
	arrivalKeyZ   = "Z"
)

// loadPortalArrival reads the arrival savePortalArrival wrote.
func (m *Mob) loadPortalArrival(data map[string]any) {
	j, ok := data[mobKeyPortalArrival].(map[string]any)
	if !ok {
		return
	}
	end, _ := j[arrivalKeyEnd].(uint8)
	x, _ := j[arrivalKeyX].(float32)
	y, _ := j[arrivalKeyY].(float32)
	z, _ := j[arrivalKeyZ].(float32)
	m.portal.arrival = &portalArrival{end: end != 0, target: mgl32.Vec3{x, y, z}}
}

// arrive does the mob's arrival on its region and reports whether it is done. Runs: the
// mob's region.
func (m *Mob) arrive(r *world.Region, a *portalArrival) bool {
	s := m.s
	if s.portals == nil {
		return true
	}
	if a.end {
		arrival := portal.EndArrival
		if !portalAreaLoaded(r, arrival) && m.portal.waited < arrivalWaitTicks {
			return false
		}
		s.portals.EndPlatform(r)
		m.Teleport(a.target)
		return true
	}
	at := world.BlockAt(a.target)
	if !portalAreaLoaded(r, at) {
		// With no player near the chunks never come: the mob waits, saved with its
		// arrival, until one loads them.
		return false
	}
	to := mcdb.Dimension(s.dimensionID(r.Dimension()))
	found, ok := s.portals.Find(r, to, at, portal.Origin{})
	if !ok {
		found = s.portals.Make(r, to, a.target, portal.Origin{}, rand.New(rand.NewPCG(r.Rand().Uint64(), r.Rand().Uint64()))) //nolint:gosec // gameplay randomness
	}
	m.Teleport(found.Pos)
	return true
}

// tickPortal is the mob's part of BDS's actor portal tick and the portal blocks' check of
// who is in them. Runs: the mob's region, each tick.
func (m *Mob) tickPortal(r *world.Region) {
	st := &m.portal
	if st.arrival != nil {
		st.waited++
		if m.arrive(r, st.arrival) {
			st.arrival, st.waited = nil, 0
		}
		return
	}
	if m.s.portals == nil {
		return
	}
	nether, end := m.portalBlocks(r)
	if (nether || end) && !m.canUsePortal() {
		nether, end = false, false
	}
	if end && st.cooldown == 0 {
		st.cooldown = mobPortalCooldown
		m.enterEndPortal(r)
		return
	}
	switch {
	case !nether:
		st.time = max(st.time-portalTimeDecay, 0)
	case st.cooldown > 0:
		st.cooldown = mobPortalCooldown
	default:
		old := st.time
		st.time++
		if old >= mobPortalTime {
			st.time, st.cooldown = mobPortalTime, mobPortalCooldown
			m.enterNetherPortal(r)
			return
		}
	}
	if st.cooldown > 0 {
		st.cooldown--
	}
}

// canUsePortal reports a mob a portal takes: alive, not riding, not ridden and not bound to
// its dimension.
func (m *Mob) canUsePortal() bool {
	return !m.m.Dead() && m.m.Vehicle() == behavior.NoID && len(m.m.Riders()) == 0 && !m.m.DimensionBound()
}

// portalBlocks reports whether the mob's box is in a nether portal or end portal block.
func (m *Mob) portalBlocks(r *world.Region) (nether, end bool) {
	box := m.m.Box()
	lo, hi := world.BlockAt(mglVec(box.Min)), world.BlockAt(mglVec(box.Max))
	for x := lo[0]; x <= hi[0]; x++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for z := lo[2]; z <= hi[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				nether = nether || m.s.portals.IsPortal(b)
				end = end || m.s.portals.IsEndPortal(b)
			}
		}
	}
	return nether, end
}

// enterNetherPortal sends the mob through a nether portal: to the Nether from the overworld
// and to the overworld from anywhere else, out of the nearest portal there. As measured on BDS
// 1.26.70, a mob builds none: with no portal within reach it stays.
func (m *Mob) enterNetherPortal(r *world.Region) {
	dest, out, ok := m.s.netherExit(r.Dimension(), m.Position())
	if !ok {
		return
	}
	m.changeDimension(dest, out.Pos, out.Turn, nil)
}

// netherExit is where anything but a player comes out of a nether portal it stands in with
// its feet at feet in from: in the Nether from the overworld, in the overworld from anywhere
// else, by the recorded portal nearest to the translated position. False when there is none
// within reach, as then it does not go.
func (s *Host) netherExit(from *world.Dimension, feet mgl32.Vec3) (*world.Dimension, portal.Arrival, bool) {
	old, to := mcdb.Dimension(s.dimensionID(from)), mcdb.Nether
	if old != mcdb.Overworld {
		to = mcdb.Overworld
	}
	dest := s.dimension(to)
	if dest == nil {
		return nil, portal.Arrival{}, false
	}
	target, _ := dimensionPos(old, to, feet)
	target[0], target[2] = clampWorld(target[0]), clampWorld(target[2])
	rg := dest.Range()
	target[1] = min(max(target[1], float32(rg[0])), float32(rg[1]))
	out, ok := s.portals.Exit(to, world.BlockAt(target), s.portals.Origin(old, world.BlockAt(feet), feet))
	return dest, out, ok
}

// enterEndPortal sends the mob through an end portal: onto the End's arrival platform, or
// out of the End to the world spawn.
func (m *Mob) enterEndPortal(r *world.Region) {
	s := m.s
	if r.Dimension() == s.end {
		if s.overworld == nil {
			return
		}
		m.changeDimension(s.overworld, s.endExitFeet(), 0, nil)
		return
	}
	if s.end == nil {
		return
	}
	feet, _ := dimensionPos(mcdb.Overworld, mcdb.End, mgl32.Vec3{})
	m.changeDimension(s.end, feet, 0, &portalArrival{end: true, target: feet})
}

// endExitFeet is where anything but a player lands in the overworld out of an end portal:
// the world spawn, at height 100 (or the world's surface) if the spawn's height is out of
// the overworld. The overworld must exist.
func (s *Host) endExitFeet() mgl32.Vec3 {
	lv := s.level
	at := s.worldSpawnBlock()
	spawn := mgl32.Vec3{float32(at[0]) + 0.5, float32(at[1]), float32(at[2]) + 0.5}
	if rg := s.overworld.Range(); int(at[1]) < rg[0] || int(at[1]) > rg[1] {
		spawn[1] = 100
		if lv.Surface != 0 {
			spawn[1] = float32(lv.Surface)
		}
	}
	return spawn
}

// changeDimension moves the mob to feet in another dimension, turned to its right by turn
// degrees: it is saved, taken out of its
// region and brought back from the save there, with arrival (nil for none) left for it to
// do there. Runs: the mob's region.
func (m *Mob) changeDimension(to *world.Dimension, feet mgl32.Vec3, turn float32, arrival *portalArrival) {
	e := m.entity
	if e == nil || m.gone || to == nil || e.Region() == nil || e.Region().Dimension() == to {
		return
	}
	saved, ok := m.saveEntity(e)
	if !ok {
		return
	}
	saved.Data[nbtkey.Pos] = []float32{feet[0], feet[1], feet[2]}
	rot := turned(e.Rotation(), turn)
	saved.Data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	s, typ, cooldown := m.s, m.Type(), m.portal.cooldown
	s.entityRemoved(e, RemoveChangedDimension)
	m.remove(e)
	block := world.BlockAt(feet)
	at := mcdb.ChunkPos{int32(block[0] >> 4), int32(block[2] >> 4)} //nolint:gosec // chunk coordinates fit int32
	e.TravelTo(to, at, func(r *world.Region) {
		o, pos, rot, ok := s.restoreMob(saved, typ)
		if !ok {
			return
		}
		o.portal.cooldown, o.portal.arrival = cooldown, arrival
		o.entity = r.AddLoadedEntity(at, o.config(pos, rot))
		o.entity.SetTags(e.Tags())
	})
}

// portalAreaLoaded reports whether the chunks within 16 blocks of at are loaded in r: what BDS
// waits for before it places a traveller.
func portalAreaLoaded(r *world.Region, at cube.Pos) bool {
	const reach = 16
	for _, d := range [...]cube.Pos{{0, 0, 0}, {-reach, 0, -reach}, {reach, 0, -reach}, {-reach, 0, reach}, {reach, 0, reach}} {
		if _, ok := r.Block(at.Add(d), 0); !ok {
			return false
		}
	}
	return true
}
