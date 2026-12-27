package registry

import (
	"slices"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// The shape rules of the blocks whose collision BDS 1.26.60 computes in code
// (helix-data's blocks.json (collision) names each block's rule). Rules that
// read only the block's own state are applied once when the registry is
// built; the others (doors, scaffolding) need the world and leave the state marked
// CollisionComputed. Research notes are private.

// The heights BDS gives fences, fence gates and walls: higher than a block,
// so nothing jumps over them.
const fenceHeight = 1.5

// stateRule is the shape function of a rule that reads only the state, for a block type with
// these flags; nil for a rule that needs more.
func stateRule(rule data.ShapeRule, flags data.BlockTypeFlags) func(name string, s map[string]any) []Box {
	switch rule {
	case data.ShapeSlab:
		if halfSlab(flags) {
			return halfSlabShape
		}
		return fullShape
	case data.ShapeStairs:
		return StairsShape
	case data.ShapeWall:
		return wallShape
	case data.ShapePane:
		return paneShape
	case data.ShapeFence:
		return FenceShape
	case data.ShapeFenceGate:
		return fenceGateShape
	case data.ShapeCarpet:
		return carpetShape
	case data.ShapeShulkerBox:
		return shulkerShape
	}
	return moreRule(rule)
}

// rayFromEndRules are the shape rules of the blocks whose BDS clip keeps the hit farthest
// from a ray's end (see Properties.RayFromEnd).
var rayFromEndRules = [...]data.ShapeRule{data.ShapeStairs, data.ShapeHopper}

// rayFromEnd reports whether block name's BDS clip keeps the hit farthest from a ray's end.
func rayFromEnd(c *data.Collision, name string) bool {
	comp, ok := c.Computed[name]
	return ok && slices.Contains(rayFromEndRules[:], comp.Rule)
}

// num returns an integer or boolean state's value, 0 when missing.
func num(s map[string]any, key string) int {
	switch v := s[key].(type) {
	case uint8:
		return int(v)
	case int32:
		return int(v)
	}
	return 0
}

// text returns a string state's value, "" when missing.
func text(s map[string]any, key string) string {
	v, _ := s[key].(string)
	return v
}

// facing returns the face a state's facing_direction names, down when missing.
func facing(s map[string]any) cube.Face { return cube.Face(num(s, statename.FacingDirection)) }

// directionOf returns a state's direction number as a Cardinal, south when missing. Trapdoors
// number theirs from east: see eastFirst.
func directionOf(s map[string]any) direction.Cardinal {
	return direction.Cardinal(num(s, statename.Direction)) //nolint:gosec // 0 to 3
}

// eastFirst returns the direction of a state numbered from east, which is what it gives when
// the number is out of range.
func eastFirst(s map[string]any, key string) direction.Cardinal {
	if c, ok := direction.FromEastFirst(num(s, key)); ok {
		return c
	}
	return direction.East
}

// cardinalOf returns a state's cardinal direction, south when missing.
func cardinalOf(s map[string]any) direction.Cardinal {
	c, _ := direction.Parse(text(s, direction.CardinalState))
	return c
}

// fullShape is a full block: a double slab, whose vertical half says nothing.
func fullShape(string, map[string]any) []Box { return []Box{{0, 0, 0, 1, 1, 1}} }

// halfSlabShape is a single slab: the top or bottom half by its vertical half.
func halfSlabShape(_ string, s map[string]any) []Box {
	if text(s, statename.VerticalHalf) == statename.ValueTop {
		return []Box{{0, 0.5, 0, 1, 1, 1}}
	}
	return []Box{{0, 0, 0, 1, 0.5, 1}}
}

// footprint is a box seen from above: min x, min z, max x, max z.
type footprint [4]float32

// box is the footprint from y0 up to y1.
func (f footprint) box(y0, y1 float32) Box { return Box{f[0], y0, f[1], f[2], y1, f[3]} }

// The parts of a stair by the side it rises to: the step along that side, the quarter of it
// left at an outer corner, and the extra quarter beside it at an inner corner.
var (
	stairStep = [4]footprint{
		direction.East: {0.5, 0, 1, 1}, direction.West: {0, 0, 0.5, 1}, direction.South: {0, 0.5, 1, 1}, direction.North: {0, 0, 1, 0.5},
	}
	stairOuterLeft = [4]footprint{
		direction.East: {0.5, 0, 1, 0.5}, direction.West: {0, 0.5, 0.5, 1}, direction.South: {0.5, 0.5, 1, 1}, direction.North: {0, 0, 0.5, 0.5},
	}
	stairOuterRight = [4]footprint{
		direction.East: {0.5, 0.5, 1, 1}, direction.West: {0, 0, 0.5, 0.5}, direction.South: {0, 0.5, 0.5, 1}, direction.North: {0.5, 0, 1, 0.5},
	}
	stairInnerLeft = [4]footprint{
		direction.East: {0, 0, 0.5, 0.5}, direction.West: {0.5, 0.5, 1, 1}, direction.South: {0.5, 0, 1, 0.5}, direction.North: {0, 0.5, 0.5, 1},
	}
	stairInnerRight = [4]footprint{
		direction.East: {0, 0.5, 0.5, 1}, direction.West: {0.5, 0, 1, 0.5}, direction.South: {0, 0, 0.5, 0.5}, direction.North: {0.5, 0.5, 1, 1},
	}
)

// StairsShape is BDS's three stair boxes: the half slab, the step and, for
// inner corners, the extra quarter, in that order.
func StairsShape(_ string, s map[string]any) []Box {
	// The slab half and the step's height.
	slab := Box{0, 0, 0, 1, 0.5, 1}
	var y0, y1 float32 = 0.5, 1
	if num(s, statename.UpsideDownBit) != 0 {
		slab = Box{0, 0.5, 0, 1, 1, 1}
		y0, y1 = 0, 0.5
	}
	dir := eastFirst(s, statename.WeirdoDirection)
	switch text(s, statename.Corner) {
	case statename.ValueOuterLeft:
		return []Box{slab, stairOuterLeft[dir].box(y0, y1)}
	case statename.ValueOuterRight:
		return []Box{slab, stairOuterRight[dir].box(y0, y1)}
	case statename.ValueInnerLeft:
		return []Box{slab, stairStep[dir].box(y0, y1), stairInnerLeft[dir].box(y0, y1)}
	case statename.ValueInnerRight:
		return []Box{slab, stairStep[dir].box(y0, y1), stairInnerRight[dir].box(y0, y1)}
	}
	return []Box{slab, stairStep[dir].box(y0, y1)}
}

// wallShape is one box 1.5 high: the post, widened to each connected side;
// a wall without a post running straight north-south or east-west is
// thinner.
func wallShape(_ string, s map[string]any) []Box {
	n := s[statename.WallConnectionTypeNorth] != statename.ValueNone
	e := s[statename.WallConnectionTypeEast] != statename.ValueNone
	so := s[statename.WallConnectionTypeSouth] != statename.ValueNone
	w := s[statename.WallConnectionTypeWest] != statename.ValueNone
	b := Box{0.25, 0, 0.25, 0.75, fenceHeight, 0.75}
	if n {
		b[2] = 0
	}
	if e {
		b[3] = 1
	}
	if so {
		b[5] = 1
	}
	if w {
		b[0] = 0
	}
	if num(s, statename.WallPostBit) == 0 {
		switch {
		case n && so && !e && !w:
			b[0], b[3] = 0.3125, 0.6875
		case e && w && !n && !so:
			b[2], b[5] = 0.3125, 0.6875
		}
	}
	return []Box{b}
}

// paneShape is one box a block high: the middle, widened to each connected
// side.
func paneShape(_ string, s map[string]any) []Box {
	b := Box{0.4375, 0, 0.4375, 0.5625, 1, 0.5625}
	if num(s, statename.ConnectionNorth) != 0 {
		b[2] = 0
	}
	if num(s, statename.ConnectionEast) != 0 {
		b[3] = 1
	}
	if num(s, statename.ConnectionSouth) != 0 {
		b[5] = 1
	}
	if num(s, statename.ConnectionWest) != 0 {
		b[0] = 0
	}
	return []Box{b}
}

// FenceShape is the north-south arm, then the east-west arm, each when it
// connects, or the post alone; all 1.5 high.
func FenceShape(_ string, s map[string]any) []Box {
	n := num(s, statename.ConnectionNorth) != 0
	e := num(s, statename.ConnectionEast) != 0
	so := num(s, statename.ConnectionSouth) != 0
	w := num(s, statename.ConnectionWest) != 0
	var boxes []Box
	if n || so {
		b := Box{0.375, 0, 0.375, 0.625, fenceHeight, 0.625}
		if n {
			b[2] = 0
		}
		if so {
			b[5] = 1
		}
		boxes = append(boxes, b)
	}
	if e || w {
		b := Box{0.375, 0, 0.375, 0.625, fenceHeight, 0.625}
		if w {
			b[0] = 0
		}
		if e {
			b[3] = 1
		}
		boxes = append(boxes, b)
	}
	if !n && !e && !so && !w {
		boxes = append(boxes, Box{0.375, 0, 0.375, 0.625, fenceHeight, 0.625})
	}
	return boxes
}

// fenceGateShape: nothing when open, else a bar across the gate's facing.
func fenceGateShape(_ string, s map[string]any) []Box {
	if num(s, statename.OpenBit) != 0 {
		return nil
	}
	if cardinalOf(s).FacesZ() {
		return []Box{{0, 0, 0.375, 1, fenceHeight, 0.625}}
	}
	return []Box{{0.375, 0, 0, 0.625, fenceHeight, 1}}
}

// carpetShape is a sixteenth of a block high. BDS gives no box instead to
// one kind of shape query (kind 83, not yet identified); players get the
// box.
func carpetShape(string, map[string]any) []Box {
	return []Box{{0, 0, 0, 1, 0.0625, 1}}
}

// shulkerShape is a whole block. BDS grows it to the box its open lid fills, which
// Helix does not keep yet, so an open one is the same.
func shulkerShape(string, map[string]any) []Box {
	return []Box{{0, 0, 0, 1, 1, 1}}
}

// doorPanels are the four places BDS puts a door's panel, by the side of the block it is at.
var doorPanels = [4]Box{
	direction.North: {0, 0, 0, 1, 1, trapdoorThin},
	direction.East:  {1 - trapdoorThin, 0, 0, 1, 1, 1},
	direction.South: {0, 0, 1 - trapdoorThin, 1, 1, 1},
	direction.West:  {0, 0, 0, trapdoorThin, 1, 1},
}

// Door returns a door's box from its lower and upper half: a thin panel at
// the side its direction, open state and hinge put it. The lower half
// holds the direction and open state, the upper the hinge.
func Door(lower, upper map[string]any) Box {
	return doorPanels[doorPanel(lower, upper)]
}

// DoorBoxes is Door as a list of boxes, for what reads every shape alike. The list is
// shared and allocates nothing: do not change it.
func DoorBoxes(lower, upper map[string]any) []Box {
	n := doorPanel(lower, upper)
	return doorPanels[n : n+1 : n+1]
}

// doorPanel is the side of the block a door's panel is at. Closed, it is a quarter turn clockwise
// from its direction; open, it is on the side its direction names if its hinge bit is set, else opposite.
func doorPanel(lower, upper map[string]any) direction.Cardinal {
	dir := cardinalOf(lower)
	switch {
	case num(lower, statename.OpenBit) == 0:
		return dir.Turned(1)
	case num(upper, statename.DoorHingeBit) == 0:
		return dir.Opposite()
	}
	return dir
}
