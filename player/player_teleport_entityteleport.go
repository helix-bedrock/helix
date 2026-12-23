package player

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// feet is the bottom of the entity, which is not its position for all kinds: a boat's and a
// minecart's lie above it.
func (t EntityTarget) feet() mgl32.Vec3 {
	at := t.position()
	at[1] -= t.feetOffset()
	return at
}

// feetOffset is how far the entity's position lies above its feet.
func (t EntityTarget) feetOffset() float32 {
	if d := t.detail(); d != nil {
		return d.feet
	}
	switch t.e.Owner().(type) {
	case *PrimedTNT:
		return tntHalfSize
	case *Boat:
		return boatHeightOffset
	case *Minecart:
		lo, _ := cartBox(mgl32.Vec3{})
		return -lo[1]
	}
	return 0
}

// Teleport moves the entity to feet in dim facing rot, as /teleport does. A mob gets off what
// it rides first. A nil dim is the entity's own. One going to another dimension or to a chunk
// its region does not hold is saved, taken out and made again there, as through a portal. It
// reports false for an entity already gone, or one that is not saved and would have to be.
// One of another region goes at its next tick. Runs: the region that handed the target out.
func (t EntityTarget) Teleport(h *Host, dim *world.Dimension, feet mgl32.Vec3, rot world.Rotation) bool {
	if t.seen != nil {
		RunOnTarget(t, func(t command.Target) { t.(EntityTarget).Teleport(h, dim, feet, rot) })
		return true
	}
	e := t.e
	r := e.Region()
	if r == nil || e.Removed() {
		return false
	}
	at := feet
	at[1] += t.feetOffset()
	block := world.BlockAt(at)
	block[1] = 0
	if _, here := r.Block(block, 0); !here || dim != nil && dim != r.Dimension() {
		if dim == nil {
			dim = r.Dimension()
		}
		return h.remake(e, dim, at, rot)
	}
	if m, ok := e.Owner().(*Mob); ok {
		if m.gone {
			return false
		}
		m.m.StopRiding()
		m.m.Teleport(vec(feet))
		m.m.SetRotation(rot.Yaw, rot.Pitch)
		m.placeUnticked(e)
		return true
	}
	return e.Apply(world.Movement{Pos: at, Rot: rot, Teleport: true})
}

// remake takes an entity out and makes it again from its save at a position of a dimension,
// its chunk loaded for it. Runs: the entity's region.
func (h *Host) remake(e *world.Entity, to *world.Dimension, pos mgl32.Vec3, rot world.Rotation) bool {
	saved, ok := e.Saved()
	if !ok {
		return false
	}
	saved.Data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	saved.Data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	if !h.takeOut(e, RemoveChangedDimension) {
		return false
	}
	block := world.BlockAt(pos)
	at := mcdb.ChunkPos{int32(block[0] >> 4), int32(block[2] >> 4)} //nolint:gosec // chunk coordinates fit int32
	e.TravelTo(to, at, func(r *world.Region) { h.loadEntity(r, at, saved) })
	return true
}
