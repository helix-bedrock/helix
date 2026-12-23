package player

import (
	"github.com/go-gl/mathgl/mgl32"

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
		if overlaps(lo.Sub(grow), hi.Add(grow), s.at, s.at.Add(mgl32.Vec3{s.box[3], s.box[4], s.box[5]})) {
			solids = append(solids, s)
		}
	}
	return near, solids
}
