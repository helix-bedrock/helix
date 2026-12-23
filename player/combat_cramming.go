package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

const (
	// scaffoldingLoose is the stability BDS gives no box at all.
	scaffoldingLoose = 7
	// scaffoldingEpsilon is how far under its top BDS still counts a box as above it.
	scaffoldingEpsilon = 0.000001
)

// scaffoldingBox is what scaffolding is to an entity above it. Shared: do not change it.
var scaffoldingBox = []registry.Box{{0, 0, 0, 1, 1, 1}}

// boxesAt returns the collision boxes of block b at pos, for anything that is not an entity's
// box moving: a ray, a stuck arrow, a lid. Most come straight from the state. The list is
// shared: do not change it.
func (s *Host) boxesAt(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	return s.boxesAsked(r, pos, b, nil)
}

// pearlBoxesAt is what a thrown ender pearl hits: the blocks' own boxes, and an end
// gateway with its block entity as a whole block. A pearl thrown into a gateway on BDS
// sends its thrower through it (seen in game; the gateway itself never takes the pearl),
// so the pearl stops on the gateway, the thrower lands in it and the gateway sends them on.
func (s *Host) pearlBoxesAt(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	if s.reg.Blocks.Name(b) == blockname.EndGateway {
		if be, ok := r.BlockEntity(pos); ok {
			if _, gateway := be.(*EndGateway); gateway {
				return endGatewayFull
			}
		}
		return nil
	}
	return s.boxesAt(r, pos, b)
}

// boxesFor is boxesAt for an entity whose box is lo..hi and of which nothing else is known.
func (s *Host) boxesFor(r *world.Region, pos cube.Pos, b uint32, lo, hi mgl32.Vec3) []registry.Box {
	return s.boxesAsked(r, pos, b, &shapeAsker{lo: lo, hi: hi})
}

// shapeAsker is the entity whose box is moving, as BDS's shape code sees it: the blocks
// whose shape depends on who asks (scaffolding, powder snow, end gateways) read it.
type shapeAsker struct {
	// lo and hi are the entity's box; lo's y is its feet.
	lo, hi mgl32.Vec3
	// fallDistance is how far it has fallen.
	fallDistance float32
	// descending is the actor flag a sneaking player gets over powder snow and scaffolding.
	descending bool
	// fallingBlock is set for a falling block, which lands on powder snow.
	fallingBlock bool
	// standsOnPowderSnow is set for an entity that walks on powder snow: one with the
	// entity component for it, or wearing leather boots.
	standsOnPowderSnow bool
	// riding and carrying are set for an entity on a mount or with passengers.
	riding, carrying bool
}

// boxesAsked returns the collision boxes of block b at pos for the entity a, nil for none
// (a ray, a lid). Most come straight from the state. The list may be shared: do not change
// it.
func (s *Host) boxesAsked(r *world.Region, pos cube.Pos, b uint32, a *shapeAsker) []registry.Box {
	blocks := s.reg.Blocks
	props := blocks.Properties(b)
	if !props.CollisionComputed {
		return props.CollisionAt(pos[0], pos[2])
	}
	switch name := blocks.Name(b); {
	case blockuse.IsDoor(blocks, b):
		return s.doorBoxes(r, pos, b)
	case name == blockname.Scaffolding:
		return scaffoldingBoxes(blocks, pos, b, a)
	case name == blockname.PowderSnow:
		return powderSnowBoxes(pos, a)
	case name == blockname.EndGateway:
		return s.endGatewayBoxes(r, pos, a)
	case name == blockname.PistonArmCollision || name == blockname.StickyPistonArmCollision:
		return pistonArmBoxes(r, pos, blocks.States(b))
	case name == blockname.MovingBlock:
		return movingBlockBoxes(r, pos)
	}
	return nil
}

// movingBlockBoxes is a block on its way under a piston, as BDS's moving block: the box
// of the block it carries over the whole blocks it was in at the start of the tick and is
// in now, which may reach out of pos into the block it came from. None when its piston is
// gone. Made only for moving blocks an entity's box meets, so it is not kept.
func movingBlockBoxes(r *world.Region, pos cube.Pos) []registry.Box {
	lo, hi, ok := circuit.MovingBlockBox(r, pos)
	if !ok {
		return nil
	}
	return []registry.Box{{lo[0], lo[1], lo[2], hi[0], hi[1], hi[2]}}
}

// isMovingBlock reports whether b is a moving block.
func (s *Host) isMovingBlock(b uint32) bool {
	blocks := s.reg.Blocks
	return blocks.Properties(b).CollisionComputed && blocks.Name(b) == blockname.MovingBlock
}

// scaffoldingBoxes: BDS asks scaffolding with the entity: it has a box only for one wholly
// above it that is not on its way down through it, and none for loose scaffolding or
// without an entity.
func scaffoldingBoxes(blocks *registry.Blocks, pos cube.Pos, b uint32, a *shapeAsker) []registry.Box {
	if a == nil || a.descending {
		return nil
	}
	if stability, _ := blocks.States(b)[statename.Stability].(int32); stability == scaffoldingLoose {
		return nil
	}
	x, y, z := float32(pos[0]), float32(pos[1]), float32(pos[2])
	lo, hi := a.lo, a.hi
	if lo[1] < y+1-scaffoldingEpsilon || hi[0] <= x || x+1 <= lo[0] || hi[2] <= z || z+1 <= lo[2] {
		return nil
	}
	return scaffoldingBox
}

// doorBoxes is DoorBlock's shape: the lower half holds the direction and open
// state, the upper the hinge. As in BDS, a half without its other half of the same
// door reads as a door with everything at zero.
func (s *Host) doorBoxes(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	blocks := s.reg.Blocks
	states := blocks.States(b)
	otherAt := pos.Side(cube.FaceUp)
	upperHalf := false
	if v, _ := states[statename.UpperBlockBit].(uint8); v != 0 {
		otherAt, upperHalf = pos.Side(cube.FaceDown), true
	}
	other, ok := r.Block(otherAt, 0)
	if !ok || blocks.Name(other) != blocks.Name(b) {
		return registry.DoorBoxes(nil, nil)
	}
	if upperHalf {
		return registry.DoorBoxes(blocks.States(other), states)
	}
	return registry.DoorBoxes(states, blocks.States(other))
}
