package shape

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Sweep returns how far of d the box from lo to hi can move along axis before it hits
// a block. A block not loaded stops it. It looks one block lower than the box too: a
// fence's, wall's or fence gate's box is 1.5 high and reaches into the block above it.
func (s Shapes) Sweep(r *world.Region, lo, hi mgl32.Vec3, axis int, d float32) float32 {
	sweepLo, sweepHi := lo, hi
	if d < 0 {
		sweepLo[axis] += d
	} else {
		sweepHi[axis] += d
	}
	var cc world.ChunkCache
	for x := floor(sweepLo[0]); x <= floor(sweepHi[0]); x++ {
		for y := floor(sweepLo[1]) - 1; y <= floor(sweepHi[1]); y++ {
			for z := floor(sweepLo[2]); z <= floor(sweepHi[2]); z++ {
				b, ok := r.CachedBlock(&cc, cube.Pos{x, y, z}, 0)
				if !ok {
					return 0
				}
				origin := mgl32.Vec3{float32(x), float32(y), float32(z)}
				for _, box := range s.ForBox(r, cube.Pos{x, y, z}, b, lo, hi) {
					d = Clip(lo, hi, origin, box, axis, d)
				}
			}
		}
	}
	return d
}

// SweepCube returns how far of d a box half across around pos can move along axis before
// it hits a block. A block not loaded stops it.
func (s Shapes) SweepCube(r *world.Region, pos mgl32.Vec3, half float32, axis int, d float32) float32 {
	if d == 0 {
		return 0
	}
	lo := mgl32.Vec3{pos[0] - half, pos[1] - half, pos[2] - half}
	hi := mgl32.Vec3{pos[0] + half, pos[1] + half, pos[2] + half}
	return s.Sweep(r, lo, hi, axis, d)
}

// clipSkin is how far a box may overlap a block's box and still count as touching it.
// Entities keep their centre, so the box worked out from it is off by float32 rounding:
// TNT lit on a block with its top at y=64 has feet at 63.999996, inside the block,
// which would then not stop it and it fell through.
const clipSkin = 1e-3

// Clip shortens d if the box lo..hi moving along axis hits box, a block's
// collision box at origin. A box it is already inside, by more than clipSkin, does
// not stop it.
func Clip(lo, hi, origin mgl32.Vec3, box registry.Box, axis int, d float32) float32 {
	for n := range 3 {
		if n != axis && (hi[n] <= origin[n]+box[n]+clipSkin || lo[n] >= origin[n]+box[n+3]-clipSkin) {
			return d
		}
	}
	if d > 0 {
		if gap := origin[axis] + box[axis] - hi[axis]; gap >= -clipSkin && gap < d {
			return max(gap, 0)
		}
		return d
	}
	if gap := origin[axis] + box[axis+3] - lo[axis]; gap <= clipSkin && gap > d {
		return min(gap, 0)
	}
	return d
}

// Steps moves pos by vel through the blocks' collision axis by axis (y, x, z), the way
// items, XP orbs, TNT and falling blocks move. A side that hits loses its speed; hitY reports
// the vertical one hitting. Runs: a think step or the owner.
func (s Shapes) Steps(r *world.Region, pos mgl32.Vec3, half float32, vel *mgl32.Vec3) (mgl32.Vec3, bool) {
	hitY := false
	for _, axis := range [...]int{1, 0, 2} {
		if axis == 1 && vel[1] < 0 {
			if up := s.LiftOut(r, pos, half); up > 0 {
				pos[1] += up
				hitY = true
				continue
			}
		}
		d := s.SweepCube(r, pos, half, axis, vel[axis])
		if d != vel[axis] {
			if axis == 1 {
				hitY = true
			} else {
				vel[axis] = 0
			}
		}
		pos[axis] += d
	}
	return pos, hitY
}

// LiftOut is how far up a falling entity whose box is half around pos goes to stand on a
// block it is in, as BDS's move does for a box less than a block deep in one: TNT a piston
// pulled a trapdoor or slab up into ends on top of it, not under it, whatever is above. 0
// when it is in none.
func (s Shapes) LiftOut(r *world.Region, pos mgl32.Vec3, half float32) float32 {
	lo := mgl32.Vec3{pos[0] - half, pos[1] - half, pos[2] - half}
	hi := mgl32.Vec3{pos[0] + half, pos[1] + half, pos[2] + half}
	var up float32
	var cc world.ChunkCache
	for x := floor(lo[0]); x <= floor(hi[0]); x++ {
		for y := floor(lo[1]); y <= floor(hi[1]); y++ {
			for z := floor(lo[2]); z <= floor(hi[2]); z++ {
				at := cube.Pos{x, y, z}
				b, ok := r.CachedBlock(&cc, at, 0)
				if !ok {
					return 0
				}
				origin := mgl32.Vec3{float32(x), float32(y), float32(z)}
				for _, box := range s.ForBox(r, at, b, lo, hi) {
					if hi[0] <= origin[0]+box[0]+clipSkin || lo[0] >= origin[0]+box[3]-clipSkin ||
						hi[2] <= origin[2]+box[2]+clipSkin || lo[2] >= origin[2]+box[5]-clipSkin ||
						hi[1] <= origin[1]+box[1]+clipSkin {
						continue
					}
					if deep := origin[1] + box[4] - lo[1]; deep > clipSkin && deep < 1 {
						up = max(up, deep)
					}
				}
			}
		}
	}
	return up
}

// depenetrateLimit is the deepest overlap with a block's box, in blocks on each axis,
// that the move pushes an item out of at once, as BDS's move does.
const depenetrateLimit = 1.0

// Depenetrate moves a box half across around pos out of the block boxes it is inside,
// as BDS's move does before it sweeps: each box it overlaps on all three axes pushes it
// the shortest way out (x before y before z on a tie), boxes taken from the last to the
// first, each seeing where the earlier ones moved it. So an item dropped into the lower
// half of a stair is pushed off the step onto the slab instead of falling through.
// pushed reports the axes it was moved along.
func (s Shapes) Depenetrate(r *world.Region, pos mgl32.Vec3, half float32) (out mgl32.Vec3, pushed [3]bool) {
	lo := mgl32.Vec3{pos[0] - half, pos[1] - half, pos[2] - half}
	hi := mgl32.Vec3{pos[0] + half, pos[1] + half, pos[2] + half}
	// One block lower too, for the 1.5 high boxes of fences and walls.
	for x := floor(hi[0]); x >= floor(lo[0]); x-- {
		for y := floor(hi[1]); y >= floor(lo[1])-1; y-- {
			for z := floor(hi[2]); z >= floor(lo[2]); z-- {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				origin := mgl32.Vec3{float32(x), float32(y), float32(z)}
				boxes := s.ForBox(r, cube.Pos{x, y, z}, b, lo, hi)
				for n := len(boxes) - 1; n >= 0; n-- {
					axis, by := exitBox(lo, hi, origin, boxes[n])
					if by == 0 {
						continue
					}
					lo[axis] += by
					hi[axis] += by
					pos[axis] += by
					pushed[axis] = true
				}
			}
		}
	}
	return pos, pushed
}

// exitBox returns the shortest way out of a block's box at origin for the box lo..hi:
// the axis and the signed distance, or 0 when lo..hi is not inside it on all three axes
// or the way out is deeper than depenetrateLimit.
func exitBox(lo, hi, origin mgl32.Vec3, box registry.Box) (int, float32) {
	best, by := 0, float32(0)
	for n := range 3 {
		up := origin[n] + box[n+3] - lo[n]
		down := hi[n] - (origin[n] + box[n])
		if up <= clipSkin || down <= clipSkin {
			return 0, 0
		}
		d := up
		if down < up {
			d = -down
		}
		if n == 0 || abs32(d) < abs32(by) {
			best, by = n, d
		}
	}
	if abs32(by) > depenetrateLimit {
		return 0, 0
	}
	return best, by
}

// Blocked reports whether a block's collision box overlaps the box lo..hi. As BDS's
// check before a long piston push jumps, moving blocks do not count.
func (s Shapes) Blocked(r *world.Region, lo, hi mgl32.Vec3) bool {
	for x := floor(lo[0]); x <= floor(hi[0]); x++ {
		for y := floor(lo[1]); y <= floor(hi[1]); y++ {
			for z := floor(lo[2]); z <= floor(hi[2]); z++ {
				pos := cube.Pos{x, y, z}
				b, ok := r.Block(pos, 0)
				if !ok {
					return true
				}
				if s.IsMovingBlock(b) {
					continue
				}
				for _, box := range s.ForBox(r, pos, b, lo, hi) {
					if TouchesBlock(lo, hi, pos, box) {
						return true
					}
				}
			}
		}
	}
	return false
}

// TouchesBlock reports whether lo..hi overlaps box, a block box at pos.
func TouchesBlock(lo, hi mgl32.Vec3, pos cube.Pos, box registry.Box) bool {
	x, y, z := float32(pos[0]), float32(pos[1]), float32(pos[2])
	return lo[0] < x+box[3] && hi[0] > x+box[0] &&
		lo[1] < y+box[4] && hi[1] > y+box[1] &&
		lo[2] < z+box[5] && hi[2] > z+box[2]
}

// Overlaps reports whether the boxes aLo..aHi and bLo..bHi share any space.
func Overlaps(aLo, aHi, bLo, bHi mgl32.Vec3) bool {
	return aHi[0] > bLo[0] && aLo[0] < bHi[0] && aHi[1] > bLo[1] && aLo[1] < bHi[1] && aHi[2] > bLo[2] && aLo[2] < bHi[2]
}

func floor(f float32) int { return int(math.Floor(float64(f))) }

func abs32(v float32) float32 { return max(v, -v) }
