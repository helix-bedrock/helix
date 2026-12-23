package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// stackScan is is_stackable's search: how far from a stackable entity's box another
// stackable entity's box counts as a solid in its move.
const stackScan = 2

// stackBox is the box of an entity with is_stackable, which in vanilla are the boats
// (chest boats too) and every minecart.
func stackBox(o *world.Entity) (vehicle.Solid, bool) {
	switch v := o.Owner().(type) {
	case *Minecart:
		if v.gone {
			return vehicle.Solid{}, false
		}
		return vehicle.CartSolid(o.Position()), true
	case *Boat:
		if v.gone {
			return vehicle.Solid{}, false
		}
		return vehicle.BoatSolid(o.Position()), true
	}
	return vehicle.Solid{}, false
}

// appendStacked fills solids with the boxes of the stackable entities other than self
// within stackScan of the box lo..hi, using near as scratch for the entities around it,
// and returns both. is_stackable makes an entity's box a solid in the move of every other
// stackable entity near it, as a block's is: one dropped on another lands on top and
// stays, one run into another stops against it. Stackable only meets stackable: players,
// items and mobs pass. It runs while entities think, when nothing moves.
func appendStacked(r *world.Region, self *world.Entity, near []*world.Entity, solids []vehicle.Solid, lo, hi mgl32.Vec3) ([]*world.Entity, []vehicle.Solid) {
	solids = solids[:0]
	near = r.AppendEntitiesIn(near[:0], lo[0]-stackScan, lo[2]-stackScan, hi[0]+stackScan, hi[2]+stackScan)
	for _, o := range near {
		if o == self {
			continue
		}
		s, ok := stackBox(o)
		if !ok {
			continue
		}
		if s.Near(lo, hi) {
			solids = append(solids, s)
		}
	}
	return near, solids
}

// Blocks that take more of their own kind into the same block, as in BDS 1.26.60: a candle on the
// same candle, a sea pickle on a sea pickle, a flower bed (wildflowers, pink petals, leaf litter)
// on the same bed, snow on snow. The block placed adds one to the state that counts them and keeps
// the others: whether a candle burns, which way a bed faces. Whether a new pickle is dead is the
// farm's placing rule, by the water it is placed in.
//
// A block of these that is replaceable besides (leaf litter, snow) is built over by any block, its
// own included; full leaf litter then stays as it is. Snow is placed by the rule of landing snow,
// which puts what does not fit on top.
//
// Not done: a flower bed's other branch, which lets a block with a flag (bit 3) build over it when
// a check on the region (value 3) passes; what both mean was not read.

// pile is how a block takes more of itself.
type pile struct {
	// count is the state that counts what is in the block beside the first.
	count string
	// full is the count at which it takes no more.
	full int32
	// lands is set for what is placed by the falling rule, not by adding here.
	lands bool
	// turns is set for a block whose first one is placed facing the player.
	turns bool
}

// piles are the blocks that take more of themselves, besides the candles: see pileOf.
var piles = map[string]pile{
	blockname.SeaPickle:   {count: statename.ClusterCount, full: farm.PickleFull},
	blockname.Wildflowers: flowerBed,
	blockname.PinkPetals:  flowerBed,
	blockname.LeafLitter:  flowerBed,
	blockname.SnowLayer:   {count: statename.Height, full: attach.SnowFull, lands: true},
}

var (
	// candlePile is a candle of any colour: up to four in a block.
	candlePile = pile{count: statename.Candles, full: 3}
	// flowerBed holds up to four, though its growth has values above. A broken one drops
	// growth + 1 of its item (helix-data's block drops).
	flowerBed = pile{count: statename.Growth, full: 3, turns: true}
)

// flowerBedOffset is how far a new flower bed is turned from the way the player looks, the y
// rotation offset of its placement_direction trait.
const flowerBedOffset = 180

// pileOf is how the block called name takes more of itself, false for one that does not.
func pileOf(name string) (pile, bool) {
	if blockfamily.Candle.Has(name) {
		return candlePile, true
	}
	k, ok := piles[name]
	return k, ok
}

// room reports whether the block b, of the pile's type, takes one more.
func (k pile) room(blocks *registry.Blocks, b uint32) bool {
	n, _ := blocks.States(b)[k.count].(int32)
	return n < k.full
}

// place is the state placed: one more on the block of the same type already there, else a new one.
// False if the block there is full, which leaves it as it is.
func (k pile) place(pl *Placement) (uint32, bool) {
	p := pl.Player
	blocks := p.s.reg.Blocks
	name := blocks.Name(pl.Block)
	if r := p.entity.Region(); r != nil {
		if b, ok := r.Block(pl.Pos, 0); ok && blocks.Name(b) == name {
			if !k.room(blocks, b) {
				return 0, false
			}
			states := maps.Clone(blocks.States(b))
			n, _ := states[k.count].(int32)
			states[k.count] = n + 1
			return blocks.StateID(name, states)
		}
	}
	if !k.turns {
		return pl.Block, true
	}
	states := maps.Clone(blocks.States(pl.Block))
	states[direction.CardinalState] = direction.FromSteps((p.entity.Rotation().Yaw-flowerBedOffset)/90 + 0.5).String()
	return blocks.StateID(name, states)
}
