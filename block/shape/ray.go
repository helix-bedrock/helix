package shape

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Straight lines through blocks: a projectile's flight, a fishing line, the camera. A blast's
// rays stay beside the explosion: moved here they were measured slower.

// BoxesFunc gives the boxes, inside its block, a ray meets in block b at pos.
type BoxesFunc func(r *world.Region, pos cube.Pos, b uint32) []registry.Box

// RayClip is what a block's own clip does with a ray besides testing the boxes a BoxesFunc
// gives: Shapes answers it from the block table.
type RayClip interface {
	// FromEnd reports whether block b keeps, of its boxes' hits, the one farthest from the
	// ray's end (see registry.Properties.RayFromEnd).
	FromEnd(b uint32) bool
	// Outline returns the one box block b tests every ray against in place of its boxes
	// (see registry.Properties.RayOutline); false for a block that tests its boxes.
	Outline(b uint32) ([]registry.Box, bool)
}

// Ray walks at most limit blocks from from to to, and says how far along it first
// crosses a face of one of the boxes shapes gives (see RayHits), which block and which box. A
// block not loaded stops it. A block clip gives an outline for is tested against that, when
// shapes gives it any box. Of a block's boxes the nearest hit wins, or for a block clip's
// FromEnd names the hit farthest from to, where one exactly at to never counts, as BDS. A step that
// reaches to exactly ends the walk, as BDS's walk has nothing left to move: a line ending on a
// corner two blocks share never enters the end block.
func Ray(r *world.Region, from, to mgl32.Vec3, limit int, shapes BoxesFunc, clip RayClip) (float64, cube.Pos, mgl32.Vec3, mgl32.Vec3, bool) {
	var pos, end, step [3]int
	var next, delta [3]float64
	for n := range 3 {
		a, d := float64(from[n]), float64(to[n]-from[n])
		pos[n], end[n] = floor(from[n]), floor(to[n])
		switch {
		case d > 0:
			step[n], delta[n], next[n] = 1, 1/d, (float64(pos[n]+1)-a)/d
		case d < 0:
			step[n], delta[n], next[n] = -1, -1/d, (float64(pos[n])-a)/d
		default:
			next[n] = math.Inf(1)
		}
	}
	spent := false
	for range limit {
		at := cube.Pos{pos[0], pos[1], pos[2]}
		b, ok := r.Block(at, 0)
		if !ok {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		if best, lo, hi, found := blockHit(at, from, to, RayBoxes(r, at, b, shapes, clip), clip.FromEnd(b)); found {
			return best, at, lo, hi, true
		}
		if pos == end || spent {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		n := NextAxis(next)
		if next[n] > 1 {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		spent = next[n] == 1
		pos[n] += step[n]
		next[n] += delta[n]
	}
	return 0, cube.Pos{}, mgl32.Vec3{}, mgl32.Vec3{}, false
}

// RayBoxes are the boxes Ray tests in block b at at: the outline clip gives for it in place of
// the boxes shapes gives, when shapes gives any.
func RayBoxes(r *world.Region, at cube.Pos, b uint32, shapes BoxesFunc, clip RayClip) []registry.Box {
	boxes := shapes(r, at, b)
	if len(boxes) == 0 {
		return nil
	}
	if outline, ok := clip.Outline(b); ok {
		return outline
	}
	return boxes
}

// blockHit is the hit of the line from from to to on boxes, of the block at at: how far along,
// and the box. farthest picks as Ray says for a block clip's FromEnd names.
func blockHit(at cube.Pos, from, to mgl32.Vec3, boxes []registry.Box, farthest bool) (float64, mgl32.Vec3, mgl32.Vec3, bool) {
	best, far, found := 2.0, float32(0), false
	var bestLo, bestHi mgl32.Vec3
	for _, box := range boxes {
		lo := mgl32.Vec3{float32(at[0]) + box[0], float32(at[1]) + box[1], float32(at[2]) + box[2]}
		hi := mgl32.Vec3{float32(at[0]) + box[3], float32(at[1]) + box[4], float32(at[2]) + box[5]}
		v, hits := RayHits(from, to, lo, hi)
		if !hits {
			continue
		}
		if farthest {
			d := from.Add(to.Sub(from).Mul(float32(v))).Sub(to)
			if dist := d.Dot(d); dist > far {
				best, far, found, bestLo, bestHi = v, dist, true, lo, hi
			}
			continue
		}
		if v < best {
			best, found, bestLo, bestHi = v, true, lo, hi
		}
	}
	return best, bestLo, bestHi, found
}

// NextAxis is the axis a ray walk steps along next, given how far along the ray each axis
// reaches its next block face. On a tie z goes before y and y before x, as BDS: a ray through
// a block corner enters the z neighbour first.
func NextAxis(next [3]float64) int {
	n := 2
	if next[1] < next[n] {
		n = 1
	}
	if next[0] < next[n] {
		n = 0
	}
	return n
}

// Enters is how far along from to to it enters the box, 0 to 1.
func Enters(from, to, lo, hi mgl32.Vec3) (float64, bool) {
	t0, t1 := 0.0, 1.0
	for n := range 3 {
		a, d := float64(from[n]), float64(to[n]-from[n])
		l, h := float64(lo[n]), float64(hi[n])
		if d == 0 {
			if a < l || a > h {
				return 0, false
			}
			continue
		}
		e0, e1 := (l-a)/d, (h-a)/d
		if e0 > e1 {
			e0, e1 = e1, e0
		}
		t0, t1 = max(t0, e0), min(t1, e1)
		if t0 > t1 {
			return 0, false
		}
	}
	return t0, true
}

// Meets is where the line from o along d enters the box, if it meets it between
// t0 and t1.
func Meets(o, d, lo, hi mgl32.Vec3, t0, t1 float32) (float32, bool) {
	enter, exit := t0, t1
	for i := range 3 {
		if d[i] == 0 {
			if o[i] < lo[i] || o[i] > hi[i] {
				return 0, false
			}
			continue
		}
		a, b := (lo[i]-o[i])/d[i], (hi[i]-o[i])/d[i]
		if a > b {
			a, b = b, a
		}
		enter, exit = max(enter, a), min(exit, b)
		if enter > exit {
			return 0, false
		}
	}
	return enter, true
}

// clipStill is the square of the least move along an axis a block ray counts, as BDS:
// along an axis it moves less than that, the ray crosses neither of the box's faces.
const clipStill = 1e-7

// RayHits is how far along from to to the line first crosses a face of the box, 0 to 1, as
// BDS tests a ray against a block's box: each face counts where the line crosses its plane
// inside the face, edges included, and the nearest wins (on a tie the first of x, y, z, low
// face before high). So a line that starts inside the box hits where it leaves it, and one
// along a face, as a projectile lying on a block's top flying sideways, hits too. A box
// with no room in it is never hit.
func RayHits(from, to, lo, hi mgl32.Vec3) (float64, bool) {
	if lo[0] >= hi[0] || lo[1] >= hi[1] || lo[2] >= hi[2] {
		return 0, false
	}
	best, found := 0.0, false
	for n := range 3 {
		a, d := float64(from[n]), float64(to[n]-from[n])
		if d*d < clipStill {
			continue
		}
		for _, plane := range [2]float32{lo[n], hi[n]} {
			t := (float64(plane) - a) / d
			if t < 0 || t > 1 || found && t >= best || !onFace(from, to, lo, hi, n, t) {
				continue
			}
			best, found = t, true
		}
	}
	return best, found
}

// onFace reports whether the line from from to to, t along, is inside the box on the two
// axes other than n, edges included.
func onFace(from, to, lo, hi mgl32.Vec3, n int, t float64) bool {
	for m := range 3 {
		if m == n {
			continue
		}
		v := float64(from[m]) + float64(to[m]-from[m])*t
		if v < float64(lo[m]) || v > float64(hi[m]) {
			return false
		}
	}
	return true
}

// Clamp keeps a point on the box it hit: rounding can leave it just outside, and a stuck
// projectile must still count as in its block.
func Clamp(p, lo, hi mgl32.Vec3) mgl32.Vec3 {
	for n := range 3 {
		p[n] = min(max(p[n], lo[n]), hi[n])
	}
	return p
}

// Contains is BDS's test of whether a stuck projectile's block still holds it: the
// faces count, since that is where it hit.
func Contains(p, lo, hi mgl32.Vec3) bool {
	for n := range 3 {
		if p[n] < lo[n] || p[n] > hi[n] {
			return false
		}
	}
	return true
}

// NearestSide is the outward direction of the face of the box lo to hi that is nearest to pos inside
// it. On a tie, up to rounding, the higher axis of z, y and x wins, as in NextAxis.
func NearestSide(pos, lo, hi mgl32.Vec3) mgl32.Vec3 {
	const tie = 1e-4
	var n mgl32.Vec3
	best := float32(math.Inf(1))
	for a := 2; a >= 0; a-- {
		if d := pos[a] - lo[a]; d < best-tie {
			best, n = d, mgl32.Vec3{}
			n[a] = -1
		}
		if d := hi[a] - pos[a]; d < best-tie {
			best, n = d, mgl32.Vec3{}
			n[a] = 1
		}
	}
	return n
}

// Side is the outward direction of the face of the box lo to hi that a flight along vel hit
// at pos: the face it entered by, or for one that started inside (see RayHits) the face it
// left by.
func Side(pos, lo, hi, vel mgl32.Vec3) mgl32.Vec3 {
	const edge = 1e-4
	var n mgl32.Vec3
	for a := range 3 {
		switch {
		case vel[a] > 0 && pos[a]-lo[a] < edge:
			n[a] = -1
			return n
		case vel[a] < 0 && hi[a]-pos[a] < edge:
			n[a] = 1
			return n
		}
	}
	for a := range 3 {
		switch {
		case vel[a] > 0 && hi[a]-pos[a] < edge:
			n[a] = 1
			return n
		case vel[a] < 0 && pos[a]-lo[a] < edge:
			n[a] = -1
			return n
		}
	}
	return n
}
