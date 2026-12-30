package sim

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
)

// How a player's body moves, in blocks and blocks per tick, as the vanilla client moves it.
const (
	bodyHalfWidth = 0.3
	bodyHeight    = 1.8
	gravity       = 0.08
	airDrag       = 0.98
	jumpSpeed     = 0.42
	// swimSpeed is how fast a body rises in a liquid, swimSlow what is left of its walking speed there.
	swimSpeed = 0.1
	swimSlow  = 0.4
	// touching is how close to a face counts as standing against it.
	touching = 1e-3
)

// body is a crowd player's body on the client's side: it falls, stands on the blocks the bot was
// sent, jumps up single blocks and swims.
type body struct {
	// feet is where it stands and dim the dimension.
	feet mgl32.Vec3
	dim  int32
	// fall is its speed up (down when negative).
	fall float32
	// ground says it stands on something, blocked that a wall stopped the last step.
	ground, blocked bool
}

// step moves the body one tick, walking by dx, dz. It waits where the ground is not known yet, as
// a client whose chunks have not come does.
func (o *body) step(a *atlas, dx, dz float32) {
	at := blockAt(o.feet)
	if _, known := a.block(o.dim, at); !known {
		return
	}
	swims := a.liquid(o.dim, at)
	if swims {
		dx, dz, o.fall = dx*swimSlow, dz*swimSlow, swimSpeed
	}
	next := o.feet.Add(mgl32.Vec3{dx, 0, dz})
	if _, known := a.block(o.dim, blockAt(next)); !known {
		dx, dz = 0, 0
	}
	hitX, hitZ := o.slide(a, 0, dx), o.slide(a, 2, dz)
	o.blocked = hitX || hitZ
	if o.blocked && o.ground && !swims {
		o.fall = jumpSpeed
	}
	hitY := o.slide(a, 1, o.fall)
	o.ground = hitY && o.fall <= 0
	if hitY {
		o.fall = 0
	}
	if !swims {
		o.fall = (o.fall - gravity) * airDrag
	}
}

// slide moves the body by d along one axis up to the first block in its way, and reports whether
// one was.
func (o *body) slide(a *atlas, axis int, d float32) bool {
	if d == 0 {
		return false
	}
	low := mgl32.Vec3{o.feet[0] - bodyHalfWidth, o.feet[1], o.feet[2] - bodyHalfWidth}
	high := mgl32.Vec3{o.feet[0] + bodyHalfWidth, o.feet[1] + bodyHeight, o.feet[2] + bodyHalfWidth}
	from, to := low, high
	if d < 0 {
		from[axis] += d
	} else {
		to[axis] += d
	}
	left := d
	// One lower, for the blocks taller than one, such as fences.
	first, last := blockAt(from.Sub(mgl32.Vec3{0, 1, 0})), blockAt(to)
	for x := first[0]; x <= last[0]; x++ {
		for y := first[1]; y <= last[1]; y++ {
			for z := first[2]; z <= last[2]; z++ {
				left = o.stop(a, protocol.BlockPos{x, y, z}, axis, low, high, left)
			}
		}
	}
	o.feet[axis] += left
	return left != d
}

// stop shortens the way left along axis for the boxes of the block at pos.
func (o *body) stop(a *atlas, pos protocol.BlockPos, axis int, low, high mgl32.Vec3, left float32) float32 {
	state, _ := a.block(o.dim, pos)
	base := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
	for _, b := range a.blocks.Properties(state).Collision {
		bl, bh := base.Add(mgl32.Vec3(b[:3])), base.Add(mgl32.Vec3(b[3:]))
		aside := false
		for i := range 3 {
			aside = aside || i != axis && (high[i] <= bl[i]+touching || low[i] >= bh[i]-touching)
		}
		switch {
		case aside:
		case left > 0 && high[axis] <= bl[axis]+touching:
			left = max(min(left, bl[axis]-high[axis]), 0)
		case left < 0 && low[axis] >= bh[axis]-touching:
			left = min(max(left, bh[axis]-low[axis]), 0)
		}
	}
	return left
}

// flat is the distance between two points seen from above.
func flat(a, b mgl32.Vec3) float64 { return math.Hypot(float64(a[0]-b[0]), float64(a[2]-b[2])) }
