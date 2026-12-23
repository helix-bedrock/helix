package drip

import (
	"maps"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// piece is what thickness reads of a block: a pointed dripstone or icicle (ok), which,
// which way it points and its thickness.
type piece struct {
	name string
	// Thickness is the dripstone_thickness state value of the piece.
	Thickness string
	hanging   bool
	ok        bool
}

// PieceAt reads the block at pos.
func PieceAt(r *world.Region, blocks *registry.Blocks, pos cube.Pos) piece {
	b, ok := r.Block(pos, 0)
	if !ok {
		return piece{}
	}
	name := blocks.Name(b)
	if name != blockname.PointedDripstone && name != blockname.Icicle {
		return piece{}
	}
	states := blocks.States(b)
	h, _ := states[statename.Hanging].(uint8)
	th, _ := states[statename.DripstoneThickness].(string)
	return piece{name: name, Thickness: th, hanging: h == 1, ok: true}
}

// points reports whether p is a piece whose tip points down (hanging) or up.
func (p piece) points(down bool) bool { return p.ok && p.hanging == down }

// tipOrMerge reports whether p's thickness is tip or merge.
func (p piece) tipOrMerge() bool {
	return p.Thickness == statename.ValueTip || p.Thickness == statename.ValueMerge
}

// aheadOf is the block a piece at pos points at, and behind the one it grows from.
func aheadOf(pos cube.Pos, hanging bool) (ahead, behind cube.Pos) {
	if hanging {
		return pos.Side(cube.FaceDown), pos.Side(cube.FaceUp)
	}
	return pos.Side(cube.FaceUp), pos.Side(cube.FaceDown)
}

// Thickness is the dripstone_thickness of a piece of the block name at pos, hanging or
// standing; merge says whether it joins an opposite tip of its own block as a merge. See
// the package's thickness rules. Runs: owner of the region.
func Thickness(r *world.Region, blocks *registry.Blocks, pos cube.Pos, name string, hanging, merge bool) string {
	ahead, behind := aheadOf(pos, hanging)
	front := PieceAt(r, blocks, ahead)
	switch {
	case front.points(!hanging) && front.name == name:
		if merge || front.Thickness == statename.ValueMerge {
			return statename.ValueMerge
		}
		return statename.ValueTip
	case !front.points(hanging):
		return statename.ValueTip
	case front.tipOrMerge():
		return statename.ValueFrustum
	case PieceAt(r, blocks, behind).points(hanging):
		return statename.ValueMiddle
	}
	return statename.ValueBase
}

// rethicken is the thickness part of neighborChanged for a piece that can stay: worked out
// again, and set with its neighbours told when it changed.
func (t *Ticker) rethicken(r *world.Region, pos cube.Pos, block uint32) {
	own := PieceAt(r, t.blocks, pos)
	if !own.ok {
		return
	}
	ahead, _ := aheadOf(pos, own.hanging)
	front := PieceAt(r, t.blocks, ahead)
	merge := own.Thickness == statename.ValueMerge || !front.points(!own.hanging) || front.Thickness != statename.ValueTip
	th := Thickness(r, t.blocks, pos, own.name, own.hanging, merge)
	if th == own.Thickness {
		return
	}
	states := maps.Clone(t.blocks.States(block))
	states[statename.DripstoneThickness] = th
	if id, ok := t.blocks.StateID(own.name, states); ok && r.SetBlock(pos, 0, id) {
		r.UpdateNeighbours(pos)
	}
}
