package shape_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/block/shape"
)

// A projectile that hit a box must count as in it, or it falls out the next tick. Hits land on
// a face, and rounding can put them just off it.
func TestHitStaysInBox(t *testing.T) {
	lo, hi := mgl32.Vec3{10, 64, 30}, mgl32.Vec3{11, 65, 31}
	for i := range 20000 {
		f := float32(i) / 20000
		from := mgl32.Vec3{10 + f, 65.03 + 3*f, 30.7 - f/2}
		to := from.Add(mgl32.Vec3{0.05 - f/10, -0.1 - 3*f, f/10 - 0.05})
		at, hits := shape.Enters(from, to, lo, hi)
		if !hits {
			continue
		}
		pos := shape.Clamp(from.Add(to.Sub(from).Mul(float32(at))), lo, hi)
		if !shape.Contains(pos, lo, hi) {
			t.Fatalf("hit %v counts as outside its box", pos)
		}
	}
	if shape.Contains(mgl32.Vec3{10.5, 65.01, 30.5}, lo, hi) {
		t.Error("a point above the block counts as inside")
	}
}

// TestRayHits checks a block ray as BDS tests one against a box: a line starting inside the box
// hits where it leaves it, one along a face hits it, one that does not move misses.
func TestRayHits(t *testing.T) {
	lo, hi := mgl32.Vec3{4, 100, 11}, mgl32.Vec3{5, 100.1825, 12}
	cases := []struct {
		name     string
		from, to mgl32.Vec3
		at       float64
		hits     bool
	}{
		{"inside, leaves by the far side", mgl32.Vec3{4.5, 100.1, 11.125}, mgl32.Vec3{4.5, 100.1, 12.125}, 0.875, true},
		{"along the top", mgl32.Vec3{4.5, 100.1825, 11.125}, mgl32.Vec3{4.5, 100.1825, 12.125}, 0.875, true},
		{"from outside", mgl32.Vec3{4.5, 100.1, 10.5}, mgl32.Vec3{4.5, 100.1, 11.5}, 0.5, true},
		{"still", mgl32.Vec3{4.5, 100.1, 11.5}, mgl32.Vec3{4.5, 100.1, 11.5}, 0, false},
		{"above", mgl32.Vec3{4.5, 100.2, 10.5}, mgl32.Vec3{4.5, 100.2, 11.5}, 0, false},
	}
	for _, c := range cases {
		at, hits := shape.RayHits(c.from, c.to, lo, hi)
		if hits != c.hits || hits && math.Abs(at-c.at) > 1e-4 {
			t.Errorf("%s: at %v, hits %v; want %v, %v", c.name, at, hits, c.at, c.hits)
		}
	}
}

// TestNextAxisTies checks which way a ray walk steps when it reaches block faces on several axes
// at once, as through a block corner: z before y before x, x only when it is strictly first.
func TestNextAxisTies(t *testing.T) {
	cases := []struct {
		name string
		next [3]float64
		want int
	}{
		{"all three", [3]float64{0.5, 0.5, 0.5}, 2},
		{"x and z", [3]float64{0.5, 0.9, 0.5}, 2},
		{"x and y", [3]float64{0.5, 0.5, 0.9}, 1},
		{"y and z", [3]float64{0.9, 0.5, 0.5}, 2},
		{"x first", [3]float64{0.4, 0.5, 0.5}, 0},
		{"y first", [3]float64{0.5, 0.4, 0.5}, 1},
	}
	for _, c := range cases {
		if got := shape.NextAxis(c.next); got != c.want {
			t.Errorf("%s: axis %d, want %d", c.name, got, c.want)
		}
	}
}
