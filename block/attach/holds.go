package attach

import (
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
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

// leanRule reports whether block at pos has what it hangs from or leans on. One in a chunk that is
// not loaded counts as there. Runs: owner of the chunk.
type leanRule func(t *Table, r *world.Region, pos cube.Pos, block uint32) bool

// leans are the blocks that hang under a block or lean on any block at all, which look at it at
// every change around them. Measured on BDS with 56 kinds of holders.
var leans = map[string]leanRule{
	blockname.SporeBlossom:    hangsByCentre,
	blockname.HangingRoots:    hangsByCentre,
	blockname.PaleHangingMoss: mossHangs,
	blockname.Grindstone:      grindstoneHeld,
}

// hangsByCentre is the rule of what hangs from the middle of the block above: a fence, a chain or
// a bottom slab holds it, leaves and a hopper do not.
func hangsByCentre(t *Table, r *world.Region, pos cube.Pos, _ uint32) bool {
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	return !ok || t.Supports(above, cube.FaceDown)
}

// mossHangs is pale hanging moss's rule: from more of itself, from leaves, or from a full
// underside.
func mossHangs(t *Table, r *world.Region, pos cube.Pos, block uint32) bool {
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	if !ok {
		return true
	}
	name := t.blocks.Name(above)
	return name == t.blocks.Name(block) || blockfamily.Leaves.Has(name) || t.HoldsFull(above, cube.FaceDown)
}

// grindstoneHeld is a grindstone's rule: any block but air, water and lava too, where it is fixed:
// under one that stands, above one that hangs, behind one on a side. One fixed to several blocks
// always stays.
func grindstoneHeld(t *Table, r *world.Region, pos cube.Pos, block uint32) bool {
	states := t.blocks.States(block)
	side := cube.FaceDown
	switch stateString(states, statename.Attachment) {
	case statename.ValueHanging:
		side = cube.FaceUp
	case statename.ValueSide:
		facing := direction.Cardinal(stateInt(states, statename.Direction) & cardinals) //nolint:gosec // 0 to 3
		side = facing.Opposite().Face()
	case statename.ValueMultiple:
		return true
	}
	holder := pos.Side(side)
	return !loaded(r, holder) || t.notAir(r, holder)
}

// cardinals masks the direction state to the four cardinal directions.
const cardinals = 3

// isHangingSign reports whether name is a hanging sign. The other signs are held the way a
// banner is: by solid material below or behind.
func isHangingSign(name string) bool { return blockfamily.HangingSign.Has(name) }

// hangingSignHeld is HangingSignBlock's canSurvive: one hanging from a side always stays,
// one under a block needs something above to hang from. BDS asks the block above for its
// support type; Helix reads that as a lantern's rule (written from BDS 1.26.60, medium).
func (t *Table) hangingSignHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	if stateInt(t.blocks.States(block), statename.Hanging) == 0 {
		return true
	}
	return t.canHang(r, pos)
}
