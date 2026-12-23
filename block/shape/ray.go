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

// Ray walks at most limit blocks from from to to, and says how far along it first
// enters one of the boxes shapes gives, which block and which box. A block not loaded stops
// it.
func Ray(r *world.Region, from, to mgl32.Vec3, limit int, shapes BoxesFunc) (float64, cube.Pos, mgl32.Vec3, mgl32.Vec3, bool) {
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
	for range limit {
		at := cube.Pos{pos[0], pos[1], pos[2]}
		b, ok := r.Block(at, 0)
		if !ok {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		best, found := 2.0, false
		var bestLo, bestHi mgl32.Vec3
		for _, box := range shapes(r, at, b) {
			lo := mgl32.Vec3{float32(at[0]) + box[0], float32(at[1]) + box[1], float32(at[2]) + box[2]}
			hi := mgl32.Vec3{float32(at[0]) + box[3], float32(at[1]) + box[4], float32(at[2]) + box[5]}
			if v, hits := Enters(from, to, lo, hi); hits && v < best {
				best, found, bestLo, bestHi = v, true, lo, hi
			}
		}
		if found {
			return best, at, bestLo, bestHi, true
		}
		if pos == end {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		n := 0
		if next[1] < next[n] {
			n = 1
		}
		if next[2] < next[n] {
			n = 2
		}
		if next[n] > 1 {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		pos[n] += step[n]
		next[n] += delta[n]
	}
	return 0, cube.Pos{}, mgl32.Vec3{}, mgl32.Vec3{}, false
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

// Side is the face of the box lo to hi that a flight along vel entered at pos.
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
	return n
}
