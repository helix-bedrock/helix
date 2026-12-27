package shape

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Shapes answers which boxes a world's blocks have. It is two pointers: make one where it is
// needed.
type Shapes struct {
	// Blocks is the block table.
	Blocks *registry.Blocks
	// End is the dimension where an end gateway lets things through; nil when there is none.
	End *world.Dimension
}

// EndGateway is the block entity of an end gateway: a gateway without one has no box.
type EndGateway interface {
	// IsEndGateway marks the type; it does nothing.
	IsEndGateway()
}

const (
	// scaffoldingLoose is the stability BDS gives no box at all.
	scaffoldingLoose = 7
	// scaffoldingEpsilon is how far under its top BDS still counts a box as above it.
	scaffoldingEpsilon = 0.000001
)

// scaffoldingBox is what scaffolding is to an entity above it. Shared: do not change it.
var scaffoldingBox = []registry.Box{{0, 0, 0, 1, 1, 1}}

// At returns the collision boxes of block b at pos, for anything that is not an entity's
// box moving: a ray, a stuck arrow, a lid. Most come straight from the state. The list is
// shared: do not change it.
func (s Shapes) At(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	return s.ForMover(r, pos, b, nil)
}

// Bounds is the box around the collision boxes of block b at pos (see At), in the block's own space; false for a
// block with no shape.
func (s Shapes) Bounds(r *world.Region, pos cube.Pos, b uint32) (lo, hi mgl32.Vec3, ok bool) {
	for i, bx := range s.At(r, pos, b) {
		bLo, bHi := mgl32.Vec3{bx[0], bx[1], bx[2]}, mgl32.Vec3{bx[3], bx[4], bx[5]}
		if i == 0 {
			lo, hi = bLo, bHi
			continue
		}
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], bLo[a]), max(hi[a], bHi[a])
		}
	}
	return lo, hi, lo != hi
}

// ForRay is At for a projectile's flight, as BDS's ray: a moving block has its box only in
// the whole block its drawn place is in now (see circuit.MovingBlockRayBox).
func (s Shapes) ForRay(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	if s.IsMovingBlock(b) {
		lo, hi, ok := circuit.MovingBlockRayBox(r, pos)
		if !ok {
			return nil
		}
		return []registry.Box{{lo[0], lo[1], lo[2], hi[0], hi[1], hi[2]}}
	}
	return s.ForProjectile(r, pos, b)
}

// ForProjectile is At as BDS's blocks answer a projectile asking for their shape: a piston's
// arm has none for it, so a projectile stuck in a block a piston's arm takes the place of
// falls, and one in flight passes the arm. Moving entities still meet the arm (ForBox).
func (s Shapes) ForProjectile(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	if s.IsPistonArm(b) {
		return nil
	}
	return s.At(r, pos, b)
}

// FromEnd reports whether block b keeps the ray hit farthest from the ray's end (see
// registry.Properties.RayFromEnd).
func (s Shapes) FromEnd(b uint32) bool {
	return s.Blocks.Properties(b).RayFromEnd
}

// Outline returns the one box block b's own clip tests every ray against (see
// registry.Properties.RayOutline); false for a block that tests its boxes.
func (s Shapes) Outline(b uint32) ([]registry.Box, bool) {
	p := s.Blocks.Properties(b)
	return p.Selection, p.RayOutline
}

// IsPistonArm reports whether b is a piston's or a sticky piston's arm.
func (s Shapes) IsPistonArm(b uint32) bool {
	name := s.Blocks.Name(b)
	return name == blockname.PistonArmCollision || name == blockname.StickyPistonArmCollision
}

// ForPearl is what a thrown ender pearl hits: the blocks' own boxes, and an end
// gateway with its block entity as a whole block. A pearl thrown into a gateway on BDS
// sends its thrower through it (seen in game; the gateway itself never takes the pearl),
// so the pearl stops on the gateway, the thrower lands in it and the gateway sends them on.
func (s Shapes) ForPearl(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	if s.Blocks.Name(b) == blockname.EndGateway {
		if be, ok := r.BlockEntity(pos); ok {
			if _, gateway := be.(EndGateway); gateway {
				return endGatewayFull
			}
		}
		return nil
	}
	return s.ForRay(r, pos, b)
}

// ForBox is At for an entity whose box is lo..hi and of which nothing else is known.
func (s Shapes) ForBox(r *world.Region, pos cube.Pos, b uint32, lo, hi mgl32.Vec3) []registry.Box {
	return s.ForMover(r, pos, b, &Mover{Lo: lo, Hi: hi})
}

// Mover is the entity whose box is moving, as BDS's shape code sees it: the blocks
// whose shape depends on who asks (scaffolding, powder snow, end gateways) read it.
type Mover struct {
	// Lo and Hi are the entity's box; Lo's y is its feet.
	Lo, Hi mgl32.Vec3
	// FallDistance is how far it has fallen.
	FallDistance float32
	// Descending is the actor flag a sneaking player gets over powder snow and scaffolding.
	Descending bool
	// FallingBlock is set for a falling block, which lands on powder snow.
	FallingBlock bool
	// StandsOnPowderSnow is set for an entity that walks on powder snow: one with the
	// entity component for it, or wearing leather boots.
	StandsOnPowderSnow bool
	// Riding and Carrying are set for an entity on a mount or with passengers.
	Riding, Carrying bool
}

// ForMover returns the collision boxes of block b at pos for the entity a, nil for none
// (a ray, a lid). Most come straight from the state. The list may be shared: do not change
// it.
func (s Shapes) ForMover(r *world.Region, pos cube.Pos, b uint32, a *Mover) []registry.Box {
	blocks := s.Blocks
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
	case s.IsPistonArm(b):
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

// IsMovingBlock reports whether b is a moving block.
func (s Shapes) IsMovingBlock(b uint32) bool {
	blocks := s.Blocks
	return blocks.Properties(b).CollisionComputed && blocks.Name(b) == blockname.MovingBlock
}

// jumpThroughRods are the blocks other than moving blocks and piston bases that carry the
// block property with which BDS lets a long piston push jump into them (see JumpsThrough).
var jumpThroughRods = [...]string{blockname.EndRod}

// JumpsThrough reports whether BDS's check before a long piston push jumps passes over b:
// moving blocks, and the blocks with one block property, which are the bases of pistons and
// sticky pistons and the end rod. Their boxes still stop the push's last part.
func (s Shapes) JumpsThrough(b uint32) bool {
	if s.IsMovingBlock(b) {
		return true
	}
	name := s.Blocks.Name(b)
	if circuit.IsPiston(name) {
		return true
	}
	for _, rod := range jumpThroughRods {
		if name == rod {
			return true
		}
	}
	return false
}

// scaffoldingBoxes: BDS asks scaffolding with the entity: it has a box only for one wholly
// above it that is not on its way down through it, and none for loose scaffolding or
// without an entity.
func scaffoldingBoxes(blocks *registry.Blocks, pos cube.Pos, b uint32, a *Mover) []registry.Box {
	if a == nil || a.Descending {
		return nil
	}
	if stability, _ := blocks.States(b)[statename.Stability].(int32); stability == scaffoldingLoose {
		return nil
	}
	x, y, z := float32(pos[0]), float32(pos[1]), float32(pos[2])
	lo, hi := a.Lo, a.Hi
	if lo[1] < y+1-scaffoldingEpsilon || hi[0] <= x || x+1 <= lo[0] || hi[2] <= z || z+1 <= lo[2] {
		return nil
	}
	return scaffoldingBox
}

// doorBoxes is DoorBlock's shape: the lower half holds the direction and open
// state, the upper the hinge. As in BDS, a half without its other half of the same
// door reads as a door with everything at zero.
func (s Shapes) doorBoxes(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	blocks := s.Blocks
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

// The shapes of the blocks whose collision BDS 1.26.60 works out from more than their
// state: who asks (powder snow, end gateways) or a block entity (piston arms).

// Powder snow, as BDS has it.
const (
	// powderSnowFallDistance is how far an entity must have fallen to land on powder snow.
	powderSnowFallDistance = 2.5
	// powderSnowEpsilon is how far under the block's top an entity's feet may be and still
	// stand on it.
	powderSnowEpsilon = 0.00000011920929
)

var (
	// powderSnowFull is powder snow to an entity that walks on it.
	powderSnowFull = []registry.Box{{0, 0, 0, 1, 1, 1}}
	// powderSnowLanding is powder snow to an entity falling onto it: a little lower.
	powderSnowLanding = []registry.Box{{0, 0, 0, 1, 0.9, 1}}
	// endGatewayFull is an end gateway that stops an entity: the whole block.
	endGatewayFull = []registry.Box{{0, 0, 0, 1, 1, 1}}
)

// powderSnowBoxes is BDS's powder snow: nothing without an entity, nor for one whose feet
// are under its top or that is sneaking down through it; the landing box for one that has
// fallen far enough; the whole block for a falling block or an entity that walks on it;
// else nothing, so the entity sinks in.
func powderSnowBoxes(pos cube.Pos, a *Mover) []registry.Box {
	if a == nil {
		return nil
	}
	top := float32(pos[1]) + 1
	if top-powderSnowEpsilon > a.Lo[1] || a.Descending {
		return nil
	}
	if a.FallDistance > powderSnowFallDistance {
		return powderSnowLanding
	}
	if a.FallingBlock || a.StandsOnPowderSnow {
		return powderSnowFull
	}
	return nil
}

// endGatewayBoxes is BDS's end gateway: a whole block to an entity, except in the End,
// where only an entity riding or carrying another stops on it (the rest go through it).
// A gateway without its block entity has no box at all, as in BDS.
func (s Shapes) endGatewayBoxes(r *world.Region, pos cube.Pos, a *Mover) []registry.Box {
	if a == nil {
		return nil
	}
	if be, ok := r.BlockEntity(pos); !ok {
		return nil
	} else if _, gateway := be.(EndGateway); !gateway {
		return nil
	}
	if d := r.Dimension(); d != nil && d == s.End && !a.Riding && !a.Carrying {
		return nil
	}
	return endGatewayFull
}

// pistonArmDirs is the way each arm's facing_direction points, from the piston to the
// arm: BDS's piston table, sides the other way round from other blocks.
var pistonArmDirs = [6][3]float32{{0, -1, 0}, {0, 1, 0}, {0, 0, 1}, {0, 0, -1}, {1, 0, 0}, {-1, 0, 0}}

// pistonArmShapes are an arm's three boxes when fully out, by facing_direction: the rod
// reaching back into the piston, the rod in the arm's own block, and the head.
var pistonArmShapes = [6][]registry.Box{
	{{0.3125, 0.75, 0.3125, 0.6875, 1.25, 0.6875}, {0.375, 0.25, 0.375, 0.625, 0.75, 0.625}, {0, 0, 0, 1, 0.25, 1}},
	{{0.3125, -0.25, 0.3125, 0.6875, 0.25, 0.6875}, {0.375, 0.25, 0.375, 0.625, 0.75, 0.625}, {0, 0.75, 0, 1, 1, 1}},
	{{0.3125, 0.3125, -0.25, 0.6875, 0.6875, 0.25}, {0.375, 0.375, 0.25, 0.625, 0.625, 0.75}, {0, 0, 0.75, 1, 1, 1}},
	{{0.3125, 0.3125, 0.75, 0.6875, 0.6875, 1.25}, {0.375, 0.375, 0.25, 0.625, 0.625, 0.75}, {0, 0, 0, 1, 1, 0.25}},
	{{-0.25, 0.3125, 0.3125, 0.25, 0.6875, 0.6875}, {0.25, 0.375, 0.375, 0.75, 0.625, 0.625}, {0.75, 0, 0, 1, 1, 1}},
	{{0.75, 0.3125, 0.3125, 1.25, 0.6875, 0.6875}, {0.25, 0.375, 0.375, 0.75, 0.625, 0.625}, {0, 0, 0, 0.25, 1, 1}},
}

// pistonArmBoxes is BDS's piston arm: its three boxes, moved back toward the piston by how
// far the arm is still from fully out. The piston sits one block behind the arm; without
// its block entity the arm has no boxes. A fully out arm, the usual case, returns the
// shared boxes; a moving one makes new ones.
func pistonArmBoxes(r *world.Region, pos cube.Pos, states map[string]any) []registry.Box {
	f, _ := states[statename.FacingDirection].(int32)
	if f < 0 || int(f) >= len(pistonArmDirs) {
		f = 0
	}
	dir := pistonArmDirs[f]
	base := cube.Pos{pos[0] - int(dir[0]), pos[1] - int(dir[1]), pos[2] - int(dir[2])}
	be, ok := r.BlockEntity(base)
	if !ok {
		return nil
	}
	progress, ok := circuit.PistonProgress(be)
	if !ok {
		return nil
	}
	shapes := pistonArmShapes[f]
	if progress == 1 {
		return shapes
	}
	back := progress - 1
	dx, dy, dz := dir[0]*back, dir[1]*back, dir[2]*back
	out := make([]registry.Box, 0, len(shapes))
	for _, b := range shapes {
		out = append(out, registry.Box{b[0] + dx, b[1] + dy, b[2] + dz, b[3] + dx, b[4] + dy, b[5] + dz})
	}
	return out
}
