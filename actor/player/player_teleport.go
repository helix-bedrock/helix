package player

import (
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Teleport moves the player to feet in dim facing rot, as /teleport does: off any
// vehicle first, then a teleport in its own dimension, or a dimension change (with its
// loading screen) that places it at feet on arrival. A nil dim is the player's own. It
// reports false while the player is not in the world or already changing dimension.
// Runs: the player's region (use Run from elsewhere).
func (p *Player) Teleport(dim *world.Dimension, feet mgl32.Vec3, rot world.Rotation) bool {
	if p.entity == nil || p.moving != nil {
		return false
	}
	if ev := &p.s.game.teleportEv; ev.Has() {
		e := TeleportEvent{Player: p, From: p.feet(), Dimension: dim, To: feet, Rotation: rot}
		ev.fire(&e)
		// A listener may have moved the player itself.
		if e.Cancelled() || p.entity == nil || p.moving != nil {
			return false
		}
		dim, feet, rot = e.Dimension, e.To, e.Rotation
	}
	p.leaveVehicle()
	if dim == nil || dim == p.dim {
		p.teleportFeet(feet, rot)
		return true
	}
	p.changeDimension(&dimMove{to: dim, eyes: positionAt(feet), rot: rot, arrive: func(*world.Region) bool {
		p.teleportFeet(feet, rot)
		return true
	}})
	return true
}

// Dimension is the dimension the player is in. Runs: the player's region; elsewhere,
// read State().Region.Dimension().
func (p *Player) Dimension() *world.Dimension { return p.dim }

// teleportAckInputs is how many inputs movement waits for a teleport's acknowledgement
// before it is taken again anyway, for a client that never acknowledges one (one sent
// while it was dead or loading): 2 seconds.
const teleportAckInputs = 40

// teleportWait holds back the client's movement after a teleport until the client says it
// took it (InputFlagHandledTeleport): until then it still sends where it was before, which
// would move the player back to where it was. Helix's own rule, not checked against BDS.
type teleportWait struct {
	pending atomic.Bool
	inputs  atomic.Int32
}

// start begins a wait, when a teleport is sent. Runs: anywhere.
func (w *teleportWait) start() {
	w.inputs.Store(0)
	w.pending.Store(true)
}

// holds reports whether an input must be skipped: one from before the client took the
// teleport. handled is the input's teleport acknowledgement. Region tick.
func (w *teleportWait) holds(handled bool) bool {
	if !w.pending.Load() {
		return false
	}
	if handled || w.inputs.Add(1) > teleportAckInputs {
		w.pending.Store(false)
		return false
	}
	return true
}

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
		return TNTHalfSize
	case *Boat:
		return vehicle.BoatOffset
	case *Minecart:
		lo, _ := vehicle.CartBox(mgl32.Vec3{})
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
	if !e.Apply(world.Movement{Pos: at, Rot: rot, Teleport: true}) {
		return false
	}
	if s, ok := e.Owner().(teleportStopped); ok {
		s.teleportStop()
	}
	return true
}

// teleportStopped is a thing a teleport stops, as measured on BDS 1.26.70 for lit TNT: it starts again from where it
// was put with no speed, so one put into a wall is pushed out of it straight and falls from there.
type teleportStopped interface {
	// teleportStop takes its speed away. Runs: its region.
	teleportStop()
}

// remake takes an entity out and makes it again from its save at a position of a dimension,
// its chunk loaded for it. Runs: the entity's region.
func (h *Host) remake(e *world.Entity, to *world.Dimension, pos mgl32.Vec3, rot world.Rotation) bool {
	if v, ok := e.Owner().(seatOwner); ok {
		// They stay behind. Saved with them, it would keep a seat for each, as for a player who left the game.
		letOffAll(v)
	}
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
