package attach

import (
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// Supports reports whether face of block holds what is attached to it.
func (t *Table) Supports(block uint32, face cube.Face) bool {
	states := t.blocks.States(block)
	switch t.RuleOf(block) {
	case data.SupportAll:
		return true
	case data.SupportTop:
		return face == cube.FaceUp
	case data.SupportBottom:
		return face == cube.FaceDown
	case data.SupportEnds:
		return direction.Vertical(face)
	case data.SupportNotTop:
		return face != cube.FaceUp
	case data.SupportStairs:
		return stairsHold(states, face)
	case data.SupportSlab:
		top := stateString(states, statename.VerticalHalf) == statename.ValueTop
		return top && face == cube.FaceUp || !top && face == cube.FaceDown
	case data.SupportTrapdoor:
		return trapdoorHolds(states, face)
	case data.SupportShelf:
		side, ok := shelfSide(stateString(states, direction.CardinalState))
		return ok && side == face
	case data.SupportChain:
		return stateString(states, statename.PillarAxis) == statename.ValueY && direction.Vertical(face)
	case data.SupportRod:
		f := stateInt(states, statename.FacingDirection)
		return (f == int(cube.FaceDown) || f == int(cube.FaceUp)) && direction.Vertical(face)
	case data.SupportSkull:
		return face == cube.FaceDown && stateInt(states, statename.FacingDirection) == int(cube.FaceUp)
	case data.SupportPistonArm:
		f := stateInt(states, statename.FacingDirection)
		if f >= int(cube.FaceNorth) {
			f = int(cube.Face(f).Opposite())
		}
		return f == int(face)
	case data.SupportSnow:
		return stateInt(states, statename.Height) == SnowFull
	case data.SupportGrindstone:
		switch face {
		case cube.FaceUp:
			return stateString(states, statename.Attachment) == statename.ValueStanding
		case cube.FaceDown:
			return stateString(states, statename.Attachment) == statename.ValueHanging
		}
	}
	return false
}

// Kind is what a block asks of the face it rests on, as BDS's support types: a torch, a
// lantern or a flower pot needs the centre of the face, a door, rail survival or snow its
// edges, and a bed, a pressure plate or a diode any hold at all. Full is both centre and
// edge, which rails, redstone wire, buttons, levers and tripwire hooks are placed with.
type Kind uint8

// The kinds of hold.
const (
	Center Kind = iota
	Edge
	Any
	Full
)

// edgeless are the blocks of the bottom-only rule that hold their underside only for the centre
// and any kinds, beside edgelessFamilies: chests and brewing stands, turtle eggs and heavy cores.
// Measured on BDS: no lever and no button stays under them.
var edgeless = map[string]bool{
	blockname.Chest:        true,
	blockname.TrappedChest: true,
	blockname.EnderChest:   true,
	blockname.BrewingStand: true,
	blockname.TurtleEgg:    true,
	blockname.HeavyCore:    true,
}

// edgelessFamilies are the block families edgeless would name one by one.
var edgelessFamilies = [...]blockfamily.Family{blockfamily.CopperChest, blockfamily.Candle, blockfamily.HangingSign}

// isEdgeless reports whether name is one of edgeless or of edgelessFamilies.
func isEdgeless(name string) bool {
	for _, f := range edgelessFamilies {
		if f.Has(name) {
			return true
		}
	}
	return edgeless[name]
}

// Holds reports whether face of block holds what asks it for kind. The centre kind is
// Supports. Thin blocks (fences, walls, panes, bars, border blocks, decorated pots, sniffer
// eggs, chains, rods, heads, grindstones) and the edgeless ones hold the centre and any kinds only, while
// a composter's rim, which holds no centre, holds the other kinds. Every other block answers
// as for the centre kind.
func (t *Table) Holds(block uint32, face cube.Face, kind Kind) bool {
	switch kind {
	case Center:
		return t.Supports(block, face)
	case Full:
		return t.Supports(block, face) && t.Holds(block, face, Edge)
	}
	name := t.blocks.Name(block)
	switch t.RuleOf(block) {
	case data.SupportEnds:
		// Of the blocks with this rule, only the structure block uses the plain block's rule.
		if kind == Edge && name != blockname.StructureBlock {
			return false
		}
	case data.SupportChain, data.SupportRod, data.SupportSkull, data.SupportGrindstone:
		if kind == Edge {
			return false
		}
	case data.SupportNotTop:
		return true
	case data.SupportBottom:
		if kind == Edge && isEdgeless(name) {
			return false
		}
	}
	return t.Supports(block, face)
}

// HoldsFull is Holds with the full kind, the hold snow lies on.
func (t *Table) HoldsFull(block uint32, face cube.Face) bool { return t.Holds(block, face, Full) }

// HoldsDoor reports whether the top face of block holds a door's lower half: the edge kind.
func (t *Table) HoldsDoor(block uint32) bool { return t.Holds(block, cube.FaceUp, Edge) }

// stairsHold is a stair's full faces: its flat side, top or bottom, and its back.
func stairsHold(states map[string]any, face cube.Face) bool {
	upside := stateInt(states, statename.UpsideDownBit) != 0
	switch face {
	case cube.FaceDown:
		return !upside
	case cube.FaceUp:
		return upside
	}
	c, ok := direction.FromEastFirst(stateInt(states, statename.WeirdoDirection))
	return ok && c.Face() == face
}

// trapdoorHolds is a trapdoor's flat side: its panel shut, or standing open.
func trapdoorHolds(states map[string]any, face cube.Face) bool {
	open := stateInt(states, statename.OpenBit) != 0
	if direction.Vertical(face) {
		return !open && (stateInt(states, statename.UpsideDownBit) != 0) == (face == cube.FaceUp)
	}
	c, ok := direction.FromEastFirst(stateInt(states, statename.Direction))
	return open && ok && c.Opposite().Face() == face
}
