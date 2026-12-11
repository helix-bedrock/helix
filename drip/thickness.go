package drip

import (
	"maps"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Thickness of pointed dripstone and icicles, matching BDS 1.26.70. Both blocks share it.
// A piece is worked out from the block ahead of it (in the way its tip points) and the
// block behind it:
//   - ahead is a piece of the same block pointing back at it: merge when asked to merge or
//     when that piece is already a merge, else tip;
//   - ahead is not a piece (of either block) pointing the same way: tip;
//   - ahead is a tip or merge: frustum;
//   - else middle when behind is a piece pointing the same way, base when it is not.
//
// A placed piece hangs when nothing holds it from below, or when something holds it from
// above and it was put against the bottom of a block; it asks to merge unless the player
// sneaks. When the block right above or below a piece that can stay changes, the piece is
// worked out again (asking to merge when it is a merge, or when ahead is not an opposite
// tip) and, if that changed, set with its neighbours told.
const (
	thicknessFrustum = "frustum"
	thicknessMiddle  = "middle"
	thicknessBase    = "base"
	thicknessMerge   = "merge"
)

// piece is what thickness reads of a block: a pointed dripstone or icicle (ok), which,
// which way it points and its thickness.
type piece struct {
	name      string
	thickness string
	hanging   bool
	ok        bool
}

// pieceAt reads the block at pos.
func pieceAt(r *world.Region, blocks *registry.Blocks, pos cube.Pos) piece {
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
	return piece{name: name, thickness: th, hanging: h == 1, ok: true}
}

// points reports whether p is a piece whose tip points down (hanging) or up.
func (p piece) points(down bool) bool { return p.ok && p.hanging == down }

// tipOrMerge reports whether p's thickness is tip or merge.
func (p piece) tipOrMerge() bool {
	return p.thickness == statename.ValueTip || p.thickness == thicknessMerge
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
	front := pieceAt(r, blocks, ahead)
	switch {
	case front.points(!hanging) && front.name == name:
		if merge || front.thickness == thicknessMerge {
			return thicknessMerge
		}
		return statename.ValueTip
	case !front.points(hanging):
		return statename.ValueTip
	case front.tipOrMerge():
		return thicknessFrustum
	case pieceAt(r, blocks, behind).points(hanging):
		return thicknessMiddle
	}
	return thicknessBase
}

// rethicken is the thickness part of neighborChanged for a piece that can stay: worked out
// again, and set with its neighbours told when it changed.
func (t *Ticker) rethicken(r *world.Region, pos cube.Pos, block uint32) {
	own := pieceAt(r, t.blocks, pos)
	if !own.ok {
		return
	}
	ahead, _ := aheadOf(pos, own.hanging)
	front := pieceAt(r, t.blocks, ahead)
	merge := own.thickness == thicknessMerge || !front.points(!own.hanging) || front.thickness != statename.ValueTip
	th := Thickness(r, t.blocks, pos, own.name, own.hanging, merge)
	if th == own.thickness {
		return
	}
	states := maps.Clone(t.blocks.States(block))
	states[statename.DripstoneThickness] = th
	if id, ok := t.blocks.StateID(own.name, states); ok && r.SetBlock(pos, 0, id) {
		r.UpdateNeighbours(pos)
	}
}
