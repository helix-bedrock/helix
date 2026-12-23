package circuit

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/nbtkey"
)

// BDS's names for a bell.
const (
	bellRingingTag = "Ringing"
	bellTicksTag   = "Ticks"
	bellDirTag     = "Direction"
)

// bellEntity is a bell's block entity. BDS has it look at its power each tick and ring
// as power comes; powered is not saved, so a powered bell rings again when loaded.
type bellEntity struct {
	t       *Ticker
	saved   map[string]any
	ticks   int32
	dir     int32
	ringing bool
	powered bool
	// quiet counts down the ticks until the bell warns again.
	quiet int32
}

// BellHeardFunc is told of a bell that rang to warn whoever is near. Runs: owner of r.
type BellHeardFunc func(r *world.Region, pos cube.Pos)

// SetBellHeard sets what bells that warn call. Safe while the world ticks.
func (t *Ticker) SetBellHeard(fn BellHeardFunc) { t.bellHeard.set(fn) }

// loadBell brings back a bell's block entity.
func (t *Ticker) loadBell(saved map[string]any) *bellEntity {
	e := &bellEntity{t: t, saved: maps.Clone(saved)}
	ringing, _ := saved[bellRingingTag].(uint8)
	e.ringing = ringing != 0
	e.ticks, _ = saved[bellTicksTag].(int32)
	e.dir, _ = saved[bellDirTag].(int32)
	for _, k := range [...]string{bellRingingTag, bellTicksTag, bellDirTag} {
		delete(e.saved, k)
	}
	return e
}

// SaveData is what BDS saves of a bell.
func (e *bellEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityBell
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[bellRingingTag] = flag(e.ringing)
	m[bellTicksTag] = e.ticks
	m[bellDirTag] = e.dir
	return m
}

// NetworkData is the same: BDS sends it as it saves it.
func (e *bellEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// TickBlockEntity is BDS's bell tick: the count, then a ring if power just came. Power
// rings it the way its state faces.
func (e *bellEntity) TickBlockEntity(r *world.Region, pos cube.Pos) {
	e.quiet = max(e.quiet-1, 0)
	e.ticks++
	if e.ringing {
		e.ticks++
	}
	if e.ticks >= e.t.settings.Get().Bell.RingTicks {
		e.ringing, e.ticks = false, 0
	}
	// BDS reads the power only on the tick after the circuits evaluate.
	sys := e.t.circuitOf(r).sys
	if sys.SignalTick() {
		return
	}
	if sys.Strength(toPos(pos)) <= 0 {
		e.powered = false
		return
	}
	if e.powered {
		return
	}
	e.powered = true
	if block, ok := r.Block(pos, 0); ok && e.t.kind(block) == kindBell {
		e.ring(r, pos, block, intState(e.t.blocks.States(block), statename.Direction), true)
	}
}

// ring is BDS's ring: the sound and the toggle, which tells the neighbours. BDS sends the block entity only when power rang
// it; it goes out every time here, so everyone swings the bell the same way.
// With warn it tells those near to hide, unless it did so a moment ago; a village's own bells
// ring without.
func (e *bellEntity) ring(r *world.Region, pos cube.Pos, block uint32, dir int32, warn bool) {
	e.ticks, e.ringing, e.dir = 0, true, dir
	r.Broadcast(pos, &packet.LevelSoundEvent{
		SoundType: packet.SoundEventBell,
		Position:  mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
		ExtraData: -1,
	}, nil)
	toggled := !bitState(e.t.blocks.States(block), statename.ToggleBit)
	e.t.setByCircuit(e.t.circuitOf(r), pos, e.t.With(block, statename.ToggleBit, flag(toggled)))
	r.SendBlockEntity(pos)
	if heard := e.t.bellHeard.get(); warn && e.quiet == 0 && heard != nil {
		heard(r, pos)
		e.quiet = e.t.settings.Get().Bell.WarnTicks
	}
}

// RingBell is a player clicking a bell, false if the click does not ring it. A bell on
// the floor rings from its front and back, one on a side from its sides, a hanging one
// from anywhere. Runs: owner of the region.
func (t *Ticker) RingBell(r *world.Region, pos cube.Pos, block uint32, yaw float32) bool {
	if t.kind(block) != kindBell {
		return false
	}
	look := lookOf(yaw)
	states := t.blocks.States(block)
	lengthwise := look.FacesZ() == direction.Cardinal(intState(states, statename.Direction)).FacesZ()
	switch states[statename.Attachment] {
	case statename.ValueHanging:
	case statename.ValueStanding:
		if !lengthwise {
			return false
		}
	case statename.ValueSide, statename.ValueMultiple:
		if lengthwise {
			return false
		}
	default:
		return false
	}
	t.ensureBell(r, pos).ring(r, pos, block, int32(look.Opposite()), true)
	return true
}

// WindBell is a wind burst reaching a bell, as in BDS: one not
// already ringing rings the way its state faces. False if the block is not a bell or it
// was ringing. Runs: owner of the region.
func (t *Ticker) WindBell(r *world.Region, pos cube.Pos, block uint32) bool {
	if t.kind(block) != kindBell {
		return false
	}
	e := t.ensureBell(r, pos)
	if e.ringing {
		return false
	}
	e.ring(r, pos, block, intState(t.blocks.States(block), statename.Direction), true)
	return true
}

// HitBell is a projectile hitting a bell, as in BDS: it rings the way its state faces,
// also while it is already ringing. False if the block is not a bell. Runs: owner of the
// region.
func (t *Ticker) HitBell(r *world.Region, pos cube.Pos, block uint32) bool {
	if t.kind(block) != kindBell {
		return false
	}
	t.ensureBell(r, pos).ring(r, pos, block, intState(t.blocks.States(block), statename.Direction), true)
	return true
}

// SwingBell rings a bell the way dir (0 to 3), as a village under attack does. False if the
// block is not a bell. Runs: owner of the region.
func (t *Ticker) SwingBell(r *world.Region, pos cube.Pos, block uint32, dir int32) bool {
	if t.kind(block) != kindBell {
		return false
	}
	t.ensureBell(r, pos).ring(r, pos, block, dir, false)
	return true
}

// lookOf is the way BDS's bell takes a player to look: the larger of the table's sine and
// cosine of the yaw, the cosine on a tie.
func lookOf(yaw float32) direction.Cardinal {
	units := direction.Units(yaw)
	sin, cos := direction.Sin(units), direction.Cos(units)
	if abs32(sin) <= abs32(cos) {
		if cos < 0 {
			return direction.North
		}
		return direction.South
	}
	if sin <= 0 {
		return direction.East
	}
	return direction.West
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// ensureBell returns the block entity of the bell at pos, making one if the world holds
// none.
func (t *Ticker) ensureBell(r *world.Region, pos cube.Pos) *bellEntity {
	if be, ok := r.BlockEntity(pos); ok {
		if e, ok := be.(*bellEntity); ok {
			return e
		}
	}
	e := &bellEntity{t: t}
	r.SetBlockEntity(pos, e)
	return e
}

// bellNeighbour is BDS's bell hearing a neighbour: a bell on a side takes a new holder
// behind it and becomes one between two, one between two that lost a holder goes back on
// the side it has left. With nothing holding it, it falls next tick.
func (t *Ticker) bellNeighbour(r *world.Region, pos, from cube.Pos, block uint32) {
	states := t.blocks.States(block)
	facing := direction.Cardinal(intState(states, statename.Direction)).Face()
	for _, f := range direction.Updates() {
		if from.Side(f) != pos {
			continue
		}
		nb, ok := r.Block(from, 0)
		if !ok {
			return
		}
		holds := t.attach.Supports(nb, f)
		switch attachment := states[statename.Attachment]; {
		case attachment == statename.ValueSide && facing == f.Opposite() && holds:
			block = t.With(block, statename.Attachment, statename.ValueMultiple)
		case attachment == statename.ValueMultiple && (facing == f || facing == f.Opposite()) && !holds:
			if away, ok := direction.Of(f.Opposite()); ok {
				block = t.With(t.With(block, statename.Attachment, statename.ValueSide), statename.Direction, int32(away))
			}
		}
		break
	}
	t.setByCircuit(t.circuitOf(r), pos, block)
	if !t.bellHeld(r, pos, block) {
		r.ScheduleTick(pos, block, 1, 0)
	}
}

// bellHeld is BDS's canSurvive for a bell.
func (t *Ticker) bellHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	states := t.blocks.States(block)
	facing := direction.Cardinal(intState(states, statename.Direction)).Face()
	holds := func(at cube.Pos, face cube.Face) bool {
		b, ok := r.Block(at, 0)
		return ok && t.attach.Supports(b, face)
	}
	switch states[statename.Attachment] {
	case statename.ValueHanging:
		return t.attach.CanHang(r, pos)
	case statename.ValueSide:
		return holds(pos.Side(facing.Opposite()), facing)
	case statename.ValueMultiple:
		return holds(pos.Side(facing.Opposite()), facing) || holds(pos.Side(facing), facing.Opposite())
	}
	return holds(pos.Side(cube.FaceDown), cube.FaceUp)
}
