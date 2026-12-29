package circuit

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
)

// A piston's arm, and the rule by which a piston stands only with its own arm in front.

// armOf is the arm of a piston block, facing as it does.
func (t *Ticker) armOf(piston uint32) uint32 {
	name := blockname.PistonArmCollision
	if t.blocks.Name(piston) == blockname.StickyPiston {
		name = blockname.StickyPistonArmCollision
	}
	return t.named(name, piston)
}

// IsArm reports whether block is a piston's arm.
func (t *Ticker) IsArm(block uint32) bool {
	return int(block) < len(t.arms) && t.arms[block]
}

// ArmAlone reports whether block at pos is a piston's arm with no piston behind it. A piston in a
// chunk that is not loaded counts as there. Runs: owner of the chunk.
func (t *Ticker) ArmAlone(r *world.Region, pos cube.Pos, block uint32) bool {
	if !t.IsArm(block) {
		return false
	}
	b, ok := r.Block(pos.Side(pistonFaces[t.facingOf(block)].Opposite()), 0)
	return ok && t.kind(b) != kindPiston
}

// armNeighbour removes an arm whose piston is gone, and asks a piston that can no longer
// stand to go a tick later (holds), as BDS: a piston looks only when the block in its front,
// from, changed. So one put down out with no arm in front stands and draws back on its own.
func (t *Ticker) armNeighbour(r *world.Region, pos, from cube.Pos, block uint32) {
	if t.IsArm(block) {
		behind := pos.Side(pistonFaces[t.facingOf(block)].Opposite())
		if b, ok := r.Block(behind, 0); ok && t.kind(b) != kindPiston && r.SetBlock(pos, 0, t.blocks.Air()) {
			r.UpdateNeighbours(pos)
		}
		return
	}
	if from != pos.Side(pistonFaces[t.facingOf(block)]) {
		return
	}
	if e, ok := t.pistonAt(r, pos); ok && !e.holds(r, pos, block) {
		r.ScheduleTick(pos, block, 1, 0)
	}
}

// pistonAt is the piston block entity at pos, if there is one.
func (t *Ticker) pistonAt(r *world.Region, pos cube.Pos) (*pistonEntity, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	e, ok := be.(*pistonEntity)
	return e, ok
}

// holds is BDS's survival rule of a piston block: one whose arm has left its base must have its
// own arm in front, unless it is drawing back. A piston that is in, or whose move has just
// started, always stands.
func (e *pistonEntity) holds(r *world.Region, pos cube.Pos, block uint32) bool {
	if e.state == pistonRetracting || e.last <= pistonAtRest {
		return true
	}
	front, ok := r.Block(pos.Side(pistonFaces[e.t.facingOf(block)]), 0)
	return !ok || front == e.t.armOf(block)
}

// removeLoose takes away a piston that can no longer stand (holds), without drops and leaving
// what is in front, as BDS. Runs: owner of the chunk.
func (t *Ticker) removeLoose(r *world.Region, pos cube.Pos, block uint32) {
	if e, ok := t.pistonAt(r, pos); ok && !e.holds(r, pos, block) && r.SetBlock(pos, 0, t.blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
}

// pistonFront is the way a piston or arm block points, as a circuit face.
func (t *Ticker) pistonFront(block uint32) redstone.Face {
	return redstone.Face(pistonFaces[t.facingOf(block)]) //nolint:gosec // faces fit
}
