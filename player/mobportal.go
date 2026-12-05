package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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
	// arrive runs on the mob's region each tick after a trip until it reports done;
	// waited counts its ticks.
	arrive func(m *Mob, r *world.Region) bool
	waited int
}

// tickPortal is the mob's part of BDS's actor portal tick and the portal blocks' check of
// who is in them. Runs: the mob's region, each tick.
func (m *Mob) tickPortal(r *world.Region) {
	st := &m.portal
	if st.arrive != nil {
		st.waited++
		if st.arrive(m, r) {
			st.arrive, st.waited = nil, 0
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

// enterNetherPortal sends the mob through a nether portal as a player goes: to the Nether
// from the overworld and to the overworld from anywhere else, at the translated position,
// then to the nearest portal there or a new one.
func (m *Mob) enterNetherPortal(r *world.Region) {
	s := m.s
	from := s.dimensionID(r.Dimension())
	to := mcdb.Nether
	if from != int32(mcdb.Overworld) {
		to = mcdb.Overworld
	}
	dest := s.dimension(to)
	if dest == nil {
		return
	}
	feet := m.Position()
	along := s.portals.Along(mcdb.Dimension(from), world.BlockAt(feet), feet)
	target := feet
	switch {
	case to == mcdb.Nether:
		target[0], target[2] = target[0]/netherScale, target[2]/netherScale
	case from == int32(mcdb.Nether):
		target[0], target[2] = target[0]*netherScale, target[2]*netherScale
	}
	target[0], target[2] = clampWorld(target[0]), clampWorld(target[2])
	rg := dest.Range()
	target[1] = min(max(target[1], float32(rg[0])), float32(rg[1]))
	m.changeDimension(dest, target, func(o *Mob, r *world.Region) bool {
		at := world.BlockAt(target)
		if !portalAreaLoaded(r, at) && o.portal.waited < arrivalWaitTicks {
			return false
		}
		a, ok := s.portals.Find(r, to, at, along)
		if !ok {
			a = s.portals.Make(r, to, target, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))) //nolint:gosec // gameplay randomness
		}
		o.Teleport(a.Pos)
		return true
	})
}

// enterEndPortal sends the mob through an end portal: onto the End's arrival platform, or
// out of the End to the world spawn.
func (m *Mob) enterEndPortal(r *world.Region) {
	s := m.s
	if r.Dimension() == s.end {
		if s.overworld == nil {
			return
		}
		lv := s.level
		spawn := mgl32.Vec3{float32(lv.Spawn[0]) + 0.5, float32(lv.Spawn[1]), float32(lv.Spawn[2]) + 0.5}
		if rg := s.overworld.Range(); int(lv.Spawn[1]) < rg[0] || int(lv.Spawn[1]) > rg[1] {
			spawn[1] = 100
			if lv.Surface != 0 {
				spawn[1] = float32(lv.Surface)
			}
		}
		m.changeDimension(s.overworld, spawn, nil)
		return
	}
	if s.end == nil {
		return
	}
	arrival := portal.EndArrival
	feet := mgl32.Vec3{float32(arrival[0]) + 0.5, float32(arrival[1]), float32(arrival[2]) + 0.5}
	m.changeDimension(s.end, feet, func(o *Mob, r *world.Region) bool {
		if _, ok := r.Block(arrival, 0); !ok && o.portal.waited < arrivalWaitTicks {
			return false
		}
		s.portals.EndPlatform(r)
		o.Teleport(feet)
		return true
	})
}

// changeDimension moves the mob to feet in another dimension: it is saved, taken out of its
// region and brought back from the save there, with arrive (nil for none) run on its new
// region until it reports done. Runs: the mob's region.
func (m *Mob) changeDimension(to *world.Dimension, feet mgl32.Vec3, arrive func(*Mob, *world.Region) bool) {
	e := m.entity
	if e == nil || m.gone || to == nil || e.Region() == nil || e.Region().Dimension() == to {
		return
	}
	saved, ok := m.saveEntity(e)
	if !ok {
		return
	}
	saved.Data["Pos"] = []float32{feet[0], feet[1], feet[2]}
	s, typ, cooldown := m.s, m.Type(), m.portal.cooldown
	m.remove(e)
	block := world.BlockAt(feet)
	at := mcdb.ChunkPos{int32(block[0] >> 4), int32(block[2] >> 4)} //nolint:gosec // chunk coordinates fit int32
	to.RunAt(at, func(r *world.Region) {
		o, pos, rot, ok := s.restoreMob(saved, typ)
		if !ok {
			return
		}
		o.portal.cooldown, o.portal.arrive = cooldown, arrive
		o.entity = r.AddLoadedEntity(at, o.config(pos, rot))
	})
}

// portalAreaLoaded reports whether the portal search area around at is loaded in r.
func portalAreaLoaded(r *world.Region, at cube.Pos) bool {
	const reach = 16
	for _, d := range [...]cube.Pos{{0, 0, 0}, {-reach, 0, -reach}, {reach, 0, -reach}, {-reach, 0, reach}, {reach, 0, reach}} {
		if _, ok := r.Block(at.Add(d), 0); !ok {
			return false
		}
	}
	return true
}
