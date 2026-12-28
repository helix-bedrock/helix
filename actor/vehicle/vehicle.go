// Package vehicle is how minecarts and boats move by themselves, as BDS runs them: carts on
// rails (slopes, powered rails, curves, the push between carts) and off them, boats floating,
// sinking and in bubble columns. A [Cart] and a [Boat] are plain values the entity holds.
// Who rides them, their chests, damage, drops, events and packets are the caller's.
//
// API: advanced (movement follows Minecraft versions).
package vehicle

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// World is what vehicles ask about blocks. It is a few pointers: make one where it is needed.
type World struct {
	// Shapes answers the blocks' boxes.
	Shapes shape.Shapes
	// Attach says which blocks are solid; nil when nothing is.
	Attach *attach.Table
}

// solid reports whether block b stops a cart looking for a rail and holds one being kicked off.
func (w World) solid(b uint32) bool { return w.Attach != nil && w.Attach.Solid(b) }

// Solid is the box of a vehicle in another's move: boats and carts stop each other.
type Solid struct {
	// At is the box's lower corner.
	At mgl32.Vec3
	// Box is the box from At.
	Box registry.Box
}

// CartSolid is the box a cart at pos has for another vehicle.
func CartSolid(pos mgl32.Vec3) Solid {
	lo, _ := CartBox(pos)
	return Solid{At: lo, Box: cartSolidBox}
}

// BoatSolid is the box a boat at pos has for another vehicle.
func BoatSolid(pos mgl32.Vec3) Solid {
	lo, _ := BoatBox(pos)
	return Solid{At: lo, Box: boatSolidBox}
}

// solidScan is how far from a vehicle's box another vehicle's box counts as a solid in its
// move (is_stackable's search).
const solidScan = 2

// Near reports whether s is near enough to the box lo..hi to matter for its move.
func (s Solid) Near(lo, hi mgl32.Vec3) bool {
	grow := mgl32.Vec3{solidScan, solidScan, solidScan}
	return shape.Overlaps(lo.Sub(grow), hi.Add(grow), s.At, s.At.Add(mgl32.Vec3{s.Box[3], s.Box[4], s.Box[5]}))
}

// current is the push of the water or lava a vehicle with the box lo..hi lies in. The box looked in
// is shrunk as a mob's is (physics.Body.LiquidBoxes): of one as low as a boat only its middle's
// height is left.
func (w World) current(r *world.Region, lo, hi mgl32.Vec3) mgl32.Vec3 {
	body := physics.Body{Box: bodyBox(lo, hi)}
	lava, water := body.LiquidBoxes()
	return liquid.Push(w.Shapes.Blocks, r, liquid.Covered(lava), liquid.Covered(water))
}

// ColumnsIn looks for bubble columns in the box lo..hi: whether there is one that pulls down
// or pushes up, and how many of the cells are at a column's top.
func (w World) ColumnsIn(r *world.Region, lo, hi mgl32.Vec3) (down, up bool, tops int) {
	from, to := shape.CellsIn(lo, hi)
	air := w.Shapes.Blocks.Air()
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				block, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				pulls, ok := w.Shapes.BubbleColumn(block)
				if !ok {
					continue
				}
				down, up = down || pulls, up || !pulls
				if above, _ := r.Block(cube.Pos{x, y + 1, z}, 0); above == air {
					tops++
				}
			}
		}
	}
	return down, up, tops
}

// Footing is what a vehicle moves on in a tick, and whether its way up and down in water counts.
type Footing struct{ Ground, Rail, Water, Vertical bool }

// Noise is what a boat or minecart is heard by: its way over ground or through water, and its
// landings. The zero value is one not on the ground yet: the first time it is there is a landing.
type Noise struct {
	steps   gameevent.Steps
	falling gameevent.Falling
	settled bool
}

// Moved takes the tick's move, up being how far it came up, and reports a landing and the event
// its way makes, 0 for none.
func (n *Noise) Moved(feet mgl32.Vec3, up float32, on Footing) (landed bool, way gameevent.ID) {
	n.steps.Start(feet)
	landed = n.falling.Landed(up, on.Ground) || on.Ground && !n.settled
	n.settled = n.settled || on.Ground
	if !on.Ground && !on.Rail && !on.Water || !n.steps.Moved(feet, on.Vertical && on.Water) {
		return landed, 0
	}
	if on.Water {
		return landed, gameevent.Swim
	}
	return landed, gameevent.EntityMove
}

// BottomOf is the middle of the underside of a box.
func BottomOf(lo, hi mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{(lo[0] + hi[0]) / 2, lo[1], (lo[2] + hi[2]) / 2}
}
