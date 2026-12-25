package view

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// BlockRay walks the blocks a ray crosses, nearest first (a grid traversal: each step moves
// into the next block along the axis whose border is nearest). Make one with NewBlockRay.
type BlockRay struct {
	// pos is the block the ray is in now.
	pos cube.Pos
	// step is -1 or 1 per axis: the way the ray moves along it (0 when it does not).
	step [3]int
	// next is, per axis, how far along the ray its next block border is, in blocks; tDelta
	// how far the ray goes between two borders of that axis. Both are +Inf on an axis the
	// ray does not move along.
	next, tDelta [3]float32
	// at is how far along the ray pos was entered, in blocks (0 for the first block).
	at float32
	// reach is how far the ray goes, in blocks.
	reach float32
	// started is set once the first block was reported.
	started bool
}

// NewBlockRay is a ray from from along dir (a unit vector) for reach blocks.
func NewBlockRay(from, dir mgl32.Vec3, reach float32) BlockRay {
	r := BlockRay{pos: world.BlockAt(from), reach: reach}
	inf := float32(math.Inf(1))
	for i := range 3 {
		switch {
		case dir[i] > 0:
			r.step[i] = 1
			r.tDelta[i] = 1 / dir[i]
			r.next[i] = (float32(r.pos[i]+1) - from[i]) / dir[i]
		case dir[i] < 0:
			r.step[i] = -1
			r.tDelta[i] = -1 / dir[i]
			r.next[i] = (float32(r.pos[i]) - from[i]) / dir[i]
		default:
			r.tDelta[i], r.next[i] = inf, inf
		}
	}
	return r
}

// Advance reports the next block the ray enters and how far along the ray it enters it, in
// blocks; false once the ray has gone its reach. The first call reports the block the ray
// starts in, at 0.
func (r *BlockRay) Advance() (cube.Pos, float32, bool) {
	if !r.started {
		r.started = true
		return r.pos, 0, true
	}
	axis := 0
	if r.next[1] < r.next[axis] {
		axis = 1
	}
	if r.next[2] < r.next[axis] {
		axis = 2
	}
	if r.next[axis] > r.reach {
		return r.pos, r.at, false
	}
	r.at = r.next[axis]
	r.pos[axis] += r.step[axis]
	r.next[axis] += r.tDelta[axis]
	return r.pos, r.at, true
}

// RayBox reports how far along dir (a unit vector) from from the ray first meets the box
// lo-hi, and whether it does so within reach.
func RayBox(from, dir, lo, hi mgl32.Vec3, reach float32) (float32, bool) {
	near, far := float32(0), reach
	for i := range 3 {
		if dir[i] == 0 {
			if from[i] < lo[i] || from[i] > hi[i] {
				return 0, false
			}
			continue
		}
		t1, t2 := (lo[i]-from[i])/dir[i], (hi[i]-from[i])/dir[i]
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		near, far = max(near, t1), min(far, t2)
		if near > far {
			return 0, false
		}
	}
	return near, true
}
