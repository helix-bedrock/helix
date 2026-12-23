package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// stackScan is is_stackable's search: how far from a stackable entity's box another
// stackable entity's box counts as a solid in its move.
const stackScan = 2

// boatStackBox is a boat's box from its lower corner, as another stackable entity's move
// meets it.
var boatStackBox = registry.Box{0, 0, 0, boatWidth, boatHeight, boatWidth}

// stackSolid is one stackable entity's box in another's move: its lower corner and its
// box from there.
type stackSolid struct {
	// at is the box's lower corner.
	at mgl32.Vec3
	// box is the box from at.
	box registry.Box
}

// stackBox is the box of an entity with is_stackable, which in vanilla are the boats
// (chest boats too) and every minecart.
func stackBox(o *world.Entity) (stackSolid, bool) {
	switch v := o.Owner().(type) {
	case *Minecart:
		if v.gone {
			return stackSolid{}, false
		}
		lo, _ := cartBox(o.Position())
		return stackSolid{at: lo, box: cartStackBox}, true
	case *Boat:
		if v.gone {
			return stackSolid{}, false
		}
		lo, _ := boatBox(o.Position())
		return stackSolid{at: lo, box: boatStackBox}, true
	}
	return stackSolid{}, false
}

// appendStacked fills solids with the boxes of the stackable entities other than self
// within stackScan of the box lo..hi, using near as scratch for the entities around it,
// and returns both. is_stackable makes an entity's box a solid in the move of every other
// stackable entity near it, as a block's is: one dropped on another lands on top and
// stays, one run into another stops against it. Stackable only meets stackable: players,
// items and mobs pass. It runs while entities think, when nothing moves.
func appendStacked(r *world.Region, self *world.Entity, near []*world.Entity, solids []stackSolid, lo, hi mgl32.Vec3) ([]*world.Entity, []stackSolid) {
	solids = solids[:0]
	grow := mgl32.Vec3{stackScan, stackScan, stackScan}
	near = r.AppendEntitiesIn(near[:0], lo[0]-stackScan, lo[2]-stackScan, hi[0]+stackScan, hi[2]+stackScan)
	for _, o := range near {
		if o == self {
			continue
		}
		s, ok := stackBox(o)
		if !ok {
			continue
		}
		if shape.Overlaps(lo.Sub(grow), hi.Add(grow), s.at, s.at.Add(mgl32.Vec3{s.box[3], s.box[4], s.box[5]})) {
			solids = append(solids, s)
		}
	}
	return near, solids
}

// Sea pickles stack as BDS 1.26.60's sea pickle item does: a pickle placed on
// a pickle of fewer than 4 adds one to its cluster_count and keeps the rest of its state. Whether
// a new one is dead is the farm's placing rule, by the water it is placed in.

const (
	pickleMaxClusterSize = 3
)

// seaPickleBuiltOver reports whether placing block on the pickle b adds to it.
func seaPickleBuiltOver(blocks *registry.Blocks, b, block uint32) bool {
	if blocks.Name(b) != blockname.SeaPickle || blocks.Name(block) != blockname.SeaPickle {
		return false
	}
	n, _ := blocks.States(b)[statename.ClusterCount].(int32)
	return n < pickleMaxClusterSize
}

// seaPickleState is the pickle placed: one more on the pickle already there, else the item's.
func seaPickleState(pl *Placement) (uint32, bool) {
	blocks := pl.Player.s.reg.Blocks
	if r := pl.Player.entity.Region(); r != nil {
		if b, ok := r.Block(pl.Pos, 0); ok && blocks.Name(b) == blockname.SeaPickle {
			states := maps.Clone(blocks.States(b))
			n, _ := states[statename.ClusterCount].(int32)
			states[statename.ClusterCount] = n + 1
			return blocks.StateID(blockname.SeaPickle, states)
		}
	}
	return pl.Block, true
}

// Flower beds (wildflowers, pink petals, leaf litter), as in BDS 1.26.60. A bed whose type
// has the replaceable component (leaf litter) is built over by any block, its own included
// (a full one then stays as it is); any other bed (wildflowers, pink petals) only by its own block while its growth is below 3 (canBeBuiltOver), and
// placing it there adds one to the growth and keeps the bed's facing (getPlacementBlock),
// so one block holds up to four. A new bed faces by BDS's placement_direction trait,
// cardinal with a 180 degree offset (the block registrations). A
// broken bed drops growth + 1 of its item (helix-data's block drops). Natural beds are the
// same blocks, so they stack and drop the same way.
//
// Not done: canBeBuiltOver's other branch, which lets a block with a flag (bit 3) build
// over a bed when a check on the region (value 3) passes; what both mean was not read.

// flowerBeds are the blocks of FlowerBedBlock.
var flowerBeds = map[string]bool{
	blockname.Wildflowers: true,
	blockname.PinkPetals:  true,
	blockname.LeafLitter:  true,
}

const (
	// flowerBedMaxGrowth is the growth a bed stops taking more at.
	flowerBedMaxGrowth = 3
	// flowerBedFacingOffset is the placement_direction trait's y rotation offset.
	flowerBedFacingOffset = 180
)

// flowerBedBuiltOver is canBeBuiltOver of a bed that is not replaceable: the same bed placed on a bed that is not full.
func flowerBedBuiltOver(blocks *registry.Blocks, b, placed uint32) bool {
	if blocks.Name(b) != blocks.Name(placed) {
		return false
	}
	g, _ := blocks.States(b)[statename.Growth].(int32)
	return g < flowerBedMaxGrowth
}

// flowerBedState is getPlacementBlock: one more on the bed already there, else a new bed
// turned by the trait.
func flowerBedState(pl *Placement) (uint32, bool) {
	p := pl.Player
	blocks := p.s.reg.Blocks
	name := blocks.Name(pl.Block)
	if r := p.entity.Region(); r != nil {
		if b, ok := r.Block(pl.Pos, 0); ok && blocks.Name(b) == name {
			states := maps.Clone(blocks.States(b))
			g, _ := states[statename.Growth].(int32)
			if g >= flowerBedMaxGrowth {
				// BDS places the same state again, which changes nothing.
				return 0, false
			}
			states[statename.Growth] = g + 1
			return blocks.StateID(name, states)
		}
	}
	states := maps.Clone(blocks.States(pl.Block))
	look := direction.FromSteps((p.entity.Rotation().Yaw-flowerBedFacingOffset)/90 + 0.5)
	states[direction.CardinalState] = cardinalNames[look]
	return blocks.StateID(name, states)
}
