package shape

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Loose is what the move of a cube-shaped thing that is no mob keeps from tick to tick, as BDS keeps it for lit TNT
// and falling blocks: its depenetration state, and its box. BDS moves the box and works the position out from it, so
// the box is kept while nothing else moves the thing: worked out again from the position, a box resting on a block
// would sink a float32 rounding into it. The zero value is a new thing's, which is pushed out of the blocks it was put
// in before its first move, as BDS does when it adds it, losing its speed along the way it is pushed; call Loaded for one loaded from a save. Runs: the thing's
// owner.
type Loose struct {
	// depen is whether the next move may push it out of the blocks it is in.
	depen physics.Depenetration
	// box is its box after the last move, at the position at; kept only while the position is still at.
	box physics.Box
	at  mgl32.Vec3
	// kept is whether box and at are set.
	kept bool
	// entered is whether it was pushed out of the blocks it was put in, or needs not be: loaded from a save.
	entered bool
	// boxes is the buffer of the block boxes a move goes through.
	boxes []physics.Box
}

// Steps moves pos, the middle of a box half across on each axis, by vel through the blocks' collision boxes as BDS
// moves items' and lit TNT's kind of thing: y, then x, then z, pushing the box out of a block it is less than a block
// deep in the shortest way, sideways too, while l's state allows it. An axis it moves less far on than vel hit
// something: on x and z its speed is lost, a hit on y is reported in hitY. A block not loaded stops it. Runs: a think
// step or the owner.
func (s Shapes) Steps(r *world.Region, pos mgl32.Vec3, half float32, vel *mgl32.Vec3, l *Loose) (out mgl32.Vec3, hitY bool) {
	box := l.box
	if !l.kept || l.at != pos {
		box = physics.Box{
			Min: physics.Vec3{X: pos[0] - half, Y: pos[1] - half, Z: pos[2] - half},
			Max: physics.Vec3{X: pos[0] + half, Y: pos[1] + half, Z: pos[2] + half},
		}
	}
	ok := true
	if !l.entered {
		// As measured on BDS 1.26.70: the push out loses the speed along the way it pushed, so lit TNT summoned into
		// the floor does not hop.
		var out physics.Vec3
		if out, box, ok = s.move(r, l, box, physics.Vec3{}); ok {
			for n, d := range [3]float32{out.X, out.Y, out.Z} {
				if d != 0 {
					vel[n] = 0
				}
			}
		}
		l.entered = ok
	}
	delta := physics.Vec3{X: vel[0], Y: vel[1], Z: vel[2]}
	var done physics.Vec3
	if ok {
		done, box, ok = s.move(r, l, box, delta)
	}
	if !ok {
		vel[0], vel[2] = 0, 0
		return pos, vel[1] != 0
	}
	hitY = done.Y != delta.Y
	if done.X != delta.X {
		vel[0] = 0
	}
	if done.Z != delta.Z {
		vel[2] = 0
	}
	out = mgl32.Vec3{(box.Min.X + box.Max.X) / 2, (box.Min.Y + box.Max.Y) / 2, (box.Min.Z + box.Max.Z) / 2}
	l.box, l.at, l.kept = box, out, true
	return out, hitY
}

// BoxesAround adds to dst the collision boxes of the blocks a box moving by delta may touch: those around the box
// stretched along delta and the blocks around it, for boxes that reach out of their block (see gatherCells). loaded
// is false when one of those blocks is not loaded. Runs: r's region or a think step.
func (s Shapes) BoxesAround(dst []physics.Box, r *world.Region, box physics.Box, delta physics.Vec3) (_ []physics.Box, loaded bool) {
	lo, hi := mgl32.Vec3{box.Min.X, box.Min.Y, box.Min.Z}, mgl32.Vec3{box.Max.X, box.Max.Y, box.Max.Z}
	for n, d := range [3]float32{delta.X, delta.Y, delta.Z} {
		if d < 0 {
			lo[n] += d
		} else {
			hi[n] += d
		}
	}
	var cc world.ChunkCache
	from, to := gatherCells(lo, hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				at := cube.Pos{x, y, z}
				b, ok := r.CachedBlock(&cc, at, 0)
				if !ok {
					return dst, false
				}
				corner := mgl32.Vec3{float32(x), float32(y), float32(z)}
				for _, bx := range s.ForBox(r, at, b, lo, hi) {
					dst = append(dst, physics.Box{
						Min: physics.Vec3{X: corner[0] + bx[0], Y: corner[1] + bx[1], Z: corner[2] + bx[2]},
						Max: physics.Vec3{X: corner[0] + bx[3], Y: corner[1] + bx[4], Z: corner[2] + bx[5]},
					})
				}
			}
		}
	}
	return dst, true
}

// Push moves the box lo..hi by through the blocks' collision boxes as BDS's actor move does when a piston pushes
// something, with the actor's depenetration state d: y, then x, then z, pushed first out of a box it is less than a
// block deep in, the shortest way, while d allows it (a trident stuck in the side of a pushed block leaves it sideways
// before the block's push; a minecart, or a trident inside a trapdoor, is not pushed out). It returns how far the box
// went; loaded is false, and nothing moved, when a block around it is not loaded. Runs: r's region.
func (s Shapes) Push(r *world.Region, lo, hi, by mgl32.Vec3, d *physics.Depenetration) (_ mgl32.Vec3, loaded bool) {
	box := PhysicsBox(lo, hi)
	delta := physics.Vec3{X: by[0], Y: by[1], Z: by[2]}
	boxes, loaded := s.BoxesAround(nil, r, box, delta)
	if !loaded {
		return mgl32.Vec3{}, false
	}
	done, _ := d.Move(box, delta, boxes)
	return mgl32.Vec3{done.X, done.Y, done.Z}, true
}

// PhysicsBox is the box lo..hi as entity physics holds it.
func PhysicsBox(lo, hi mgl32.Vec3) physics.Box {
	return physics.Box{Min: physics.Vec3{X: lo[0], Y: lo[1], Z: lo[2]}, Max: physics.Vec3{X: hi[0], Y: hi[1], Z: hi[2]}}
}

// Depen returns the thing's depenetration state, which its moves use and change, and so does a piston's push.
func (l *Loose) Depen() *physics.Depenetration { return &l.depen }

// Loaded marks a thing loaded from a save: it was in the world before, so its first move does not push it out of
// blocks first.
func (l *Loose) Loaded() { l.entered = true }

// move is one move of box by delta through the blocks around it, with l's state and buffer. ok is false, and nothing
// moved, when one of those blocks is not loaded.
func (s Shapes) move(r *world.Region, l *Loose, box physics.Box, delta physics.Vec3) (done physics.Vec3, out physics.Box, ok bool) {
	if l.boxes, ok = s.BoxesAround(l.boxes[:0], r, box, delta); !ok {
		return physics.Vec3{}, box, false
	}
	done, out = l.depen.Move(box, delta, l.boxes)
	return done, out, true
}
