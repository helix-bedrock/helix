package player

import (
	"strings"

	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Vertical halves of a single slab.
const (
	slabBottom = "bottom"
	slabTop    = "top"
)

// doubleSlabName is the double slab made of two single slabs named name: "x_slab" becomes
// "x_double_slab", and the cut copper slabs put "double_" before "cut_copper_slab". False
// for a name that is not a single slab.
func doubleSlabName(name string) (string, bool) {
	if !strings.HasSuffix(name, "_slab") || strings.Contains(name, "double_") {
		return "", false
	}
	if base, ok := strings.CutSuffix(name, "cut_copper_slab"); ok {
		return base + "double_cut_copper_slab", true
	}
	return strings.TrimSuffix(name, "_slab") + "_double_slab", true
}

// singleSlabName is the block one half of the double slab called name is, false for any other block.
func singleSlabName(name string) (string, bool) {
	if !strings.Contains(name, "double_") || !strings.HasSuffix(name, "_slab") {
		return "", false
	}
	return strings.Replace(name, "double_", "", 1), true
}

// mergeSlab is the slab item's own use on a block, as BDS has it, run before the normal
// placing: a slab put onto a single slab of its own kind makes the double slab. It merges
// into the clicked slab when the top of a bottom slab or the bottom of a top slab is
// clicked, else into a slab of its kind on the side clicked, whatever its half and the
// face. ok is false when neither holds, and the slab is placed the normal way. Placing a
// slab never makes both halves at once.
func (p *Player) mergeSlab(r *world.Region, clicked cube.Pos, face int32, held ItemStack) (used, ok bool) {
	if held.Count <= 0 {
		return false, false
	}
	slab, ok := p.itemBlock(held)
	if !ok {
		return false, false
	}
	blocks := p.s.reg.Blocks
	name := blocks.Name(slab)
	doubleName, ok := doubleSlabName(name)
	if !ok {
		return false, false
	}
	double, ok := blocks.Block(doubleName)
	if !ok {
		return false, false
	}
	if b, ok := r.Block(clicked, 0); ok && blocks.Name(b) == name {
		half, _ := blocks.States(b)[statename.VerticalHalf].(string)
		f := cube.Face(face)
		if f == cube.FaceUp && half == slabBottom || f == cube.FaceDown && half == slabTop {
			return p.placeDoubleSlab(r, clicked, face, double, false), true
		}
	}
	side := clicked.Side(cube.Face(face))
	if b, ok := r.Block(side, 0); ok && blocks.Name(b) == name {
		return p.placeDoubleSlab(r, clicked, face, double, true), true
	}
	return false, false
}

// placeDoubleSlab turns the single slab at the merge target (the side clicked when onSide,
// else the clicked block) into double: the place event first, then, unless an entity is
// in the full block's way, the block, the place sound and one item used up outside
// creative. As in BDS, a merge an entity blocks still counts as the item used, with
// nothing changed; the client is sent the blocks back so its own merge does not stay.
func (p *Player) placeDoubleSlab(r *world.Region, clicked cube.Pos, face int32, double uint32, onSide bool) bool {
	pos := clicked
	if onSide {
		pos = clicked.Side(cube.Face(face))
	}
	g := p.s.game
	if g.placeEv.Has() {
		e := BlockPlaceEvent{Player: p, Pos: pos, Block: double}
		g.placeEv.fire(&e)
		if e.Cancelled() {
			p.resendPlace(clicked, face)
			return false
		}
		double = e.Block
	}
	if p.inside(pos, double) || p.s.obstructed(r, pos, double) || !r.SetBlock(pos, 0, double) {
		p.resendPlace(clicked, face)
		return true
	}
	r.UpdateNeighbours(pos)
	playSound(r, pos, p.s.blockSound(packet.SoundEventPlace, blockCenter(pos), double), nil)
	if onSide {
		p.s.postBlockGameEvent(r, gameevent.BlockPlace, pos, p, double, true)
	}
	if !p.creative() {
		p.useHeld()
	}
	return true
}
