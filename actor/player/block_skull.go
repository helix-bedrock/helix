package player

import (
	"math"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Skulls and heads, matching BDS 1.26.70's skull block entity: the block takes the face
// clicked, one stood on a block is turned to one of sixteen directions the way the player
// looks, and a dragon or piglin head moves its mouth while redstone powers it.

// The skull block entity's saved keys, as BDS writes and reads them.
const (
	// skullTypeTag is the head's kind, a byte (see skullTypes).
	skullTypeTag = "SkullType"
	// skullAnimTag is 1 while power moves the mouth, a byte.
	skullAnimTag = "DoingAnimation"
	// skullMouthTag counts the powered ticks the mouth has moved for, an int.
	skullMouthTag = "MouthTickCount"
	// skullOldRotTag is the old turn in steps of 22.5 degrees, a byte, read only.
	skullOldRotTag = "Rot"
	// skullOldMouthTag is the old powered flag, a byte, read only; it wins over
	// DoingAnimation when it is set.
	skullOldMouthTag = "MouthMoving"
)

// skullRotStep is the turn of one of the sixteen directions, in degrees.
const skullRotStep = 22.5

// skullTypes is BDS's SkullType of each head block: 0 skeleton, 1 wither skeleton, 2 zombie,
// 3 player, 4 creeper, 5 dragon, 6 piglin.
var skullTypes = map[string]uint8{
	blockname.SkeletonSkull: 0, blockname.WitherSkeletonSkull: 1, blockname.ZombieHead: 2,
	blockname.PlayerHead: 3, blockname.CreeperHead: 4, blockname.DragonHead: 5, blockname.PiglinHead: 6,
}

// skullEntity is a skull's block entity (BDS's "Skull").
type skullEntity struct {
	// s is the server, for the block names and the circuit strength.
	s *Host
	// h is the chunk the entity is in, marked for saving when the powered flag flips.
	h world.ChunkHandle
	// rotation is how far a head stood on a block is turned, in degrees (0 to 337.5).
	rotation float32
	// skullType is the head's kind as saved (see skullTypes); the block decides it once the
	// entity ticks or is placed.
	skullType uint8
	// animating is DoingAnimation: true while redstone powers a dragon or piglin head.
	animating bool
	// mouthTicks is MouthTickCount: the powered ticks so far. It never goes back, so an
	// unpowered head stops mid-move and goes on from there.
	mouthTicks int32
}

// loadSkull reads a saved skull as BDS does: the old Rot and MouthMoving keys too, missing
// keys giving 0.
func (s *Host) loadSkull(saved map[string]any) *skullEntity {
	e := &skullEntity{s: s}
	e.skullType, _ = saved[skullTypeTag].(uint8)
	if rot, ok := saved[nbtkey.Rotation].(float32); ok {
		e.rotation = rot
	} else if old, ok := saved[skullOldRotTag].(uint8); ok {
		e.rotation = float32(old) * skullRotStep
	}
	anim, _ := saved[skullAnimTag].(uint8)
	if old, _ := saved[skullOldMouthTag].(uint8); old != 0 {
		anim = old
	}
	e.animating = anim != 0
	e.mouthTicks, _ = saved[skullMouthTag].(int32)
	return e
}

// SaveData is the skull as BDS saves it.
func (e *skullEntity) SaveData(pos cube.Pos) map[string]any {
	return map[string]any{
		nbtkey.ID: nbtkey.BlockEntitySkull, nbtkey.IsMovable: uint8(1),
		nbtkey.X: int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
		nbtkey.Rotation: e.rotation, skullTypeTag: e.skullType,
		skullAnimTag: nbtnum.Bool(e.animating), skullMouthTag: e.mouthTicks,
	}
}

// NetworkData is the same: the client moves the mouth from DoingAnimation and
// MouthTickCount.
func (e *skullEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// BindBlockEntity keeps the chunk, to save the skull when its powered flag flips.
func (e *skullEntity) BindBlockEntity(h world.ChunkHandle) { e.h = h }

// TickBlockEntity is BDS's skull tick: a dragon or piglin head takes its powered flag from
// the circuit strength at it (any strength above 0; no circuit part leaves it as it is),
// and a flip is saved and sent so the clients start or stop the mouth. Every powered tick
// then counts one more mouth tick. Runs: owner of the region.
func (e *skullEntity) TickBlockEntity(r *world.Region, pos cube.Pos) {
	block, ok := r.Block(pos, 0)
	if !ok || e.s == nil {
		return
	}
	name := e.s.reg.Blocks.Name(block)
	if name != blockname.DragonHead && name != blockname.PiglinHead {
		return
	}
	strength := int32(-1)
	if signal := e.s.circuits.Signal; signal != nil {
		strength = signal(r, pos)
	}
	if e.power(strength) {
		e.skullType = skullTypes[name]
		e.h.Changed()
		r.SendBlockEntity(pos)
	}
}

// power is one tick of a dragon or piglin head given the circuit strength at it (-1 for no
// circuit part, which keeps the flag): the flag follows the strength, then a powered tick
// counts one mouth tick. It reports whether the flag flipped.
func (e *skullEntity) power(strength int32) bool {
	flipped := strength >= 0 && (strength != 0) != e.animating
	if flipped {
		e.animating = strength != 0
	}
	if e.animating {
		e.mouthTicks++
	}
	return flipped
}

// placedSkull turns a skull just placed to the player when it stands on a block, and sets
// its SkullType from the block.
func (p *Player) placedSkull(r *world.Region, pl *Placement) {
	name := p.s.reg.Blocks.Name(pl.Block)
	kind, ok := skullTypes[name]
	if !ok {
		return
	}
	e := &skullEntity{s: p.s}
	if be, ok := r.BlockEntity(pl.Pos); ok {
		if had, ok := be.(*skullEntity); ok {
			e = had
		}
	}
	e.skullType = kind
	if cube.Face(pl.Face) == cube.FaceUp {
		e.rotation = float32(math.Floor(float64(p.entity.Rotation().Yaw*16/360+0.5))) * skullRotStep
	}
	if r.SetBlockEntity(pl.Pos, e) {
		r.SendBlockEntity(pl.Pos)
	}
}
