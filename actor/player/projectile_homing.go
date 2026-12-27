package player

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// homingState is where a homing bullet is heading.
type homingState struct {
	started bool
	dir     mgl32.Vec3
	steps   int32
	axis    int32 // 0 x, 1 y, 2 z, -1 none
}

// homingFaces are the six faces as BDS numbers them: down, up, north, south, west, east.
var homingFaces = [6]cube.Pos{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

// homeTarget is the bullet's target: its shooter's target, nil if gone.
func (t *Projectile) homeTarget(r *world.Region) (feet mgl32.Vec3, w, h float32, ok bool) {
	if t.shooter == nil || t.shooter.gone {
		return
	}
	switch o := t.s.entityByID(r, t.shooter.m.Target()).(type) {
	case *Player:
		if o.entity == nil || o.dead() || o.spectating() {
			return
		}
		w, h = o.bodySize()
		return o.feet(), w, h, true
	case *Mob:
		if o.gone || o.m.Dead() {
			return
		}
		ww, hh := o.m.Size()
		return mglVec(o.m.Pos()), ww, hh, true
	}
	return
}

// home is the homing bullet's velocity for this tick; it reports false for any other
// projectile.
func (t *Projectile) home(r *world.Region, from mgl32.Vec3) bool {
	if !t.spec.Homing {
		return false
	}
	h := &t.homeState
	if !h.started {
		h.started, h.axis = true, -1
		t.homeSelect(r, from, 1)
	}
	if _, _, _, ok := t.homeTarget(r); ok {
		for i := range 3 {
			h.dir[i] = min(max(h.dir[i]*homingGrow, -1), 1)
			t.vel[i] += (h.dir[i] - t.vel[i]) * homingTurn
		}
	} else {
		t.vel[1] -= homingFall
	}
	return true
}

// homeAfter picks the next way after the bullet moved to pos.
func (t *Projectile) homeAfter(r *world.Region, pos mgl32.Vec3) {
	h := &t.homeState
	feet, _, _, ok := t.homeTarget(r)
	if !ok {
		return
	}
	if h.steps > 0 {
		if h.steps--; h.steps == 0 {
			t.homeSelect(r, pos, h.axis)
		}
	}
	if h.axis < 0 {
		return
	}
	bp := floorBlock(pos)
	if t.s.solidAt(r, bp.Add(homingFaces[h.axis])) {
		t.homeSelect(r, pos, h.axis)
		return
	}
	if bp[h.axis] == floorBlock(feet)[h.axis] {
		t.homeSelect(r, pos, h.axis)
	}
}

// homingAxisFaces are the faces down and up each axis.
var homingAxisFaces = [3][2]int{{4, 5}, {0, 1}, {2, 3}}

// floorBlock is the block holding v.
func floorBlock(v mgl32.Vec3) cube.Pos {
	return cube.Pos{int(math.Floor(float64(v[0]))), int(math.Floor(float64(v[1]))), int(math.Floor(float64(v[2])))}
}

// homeHalf is BDS's aim height on a target of width w and height h.
func homeHalf(w, h float32) float32 { return float32(math.Sqrt(float64(w*w+h*h))) * 0.5 }

// homeSelect picks the bullet's next way, not along axis.
func (t *Projectile) homeSelect(r *world.Region, pos mgl32.Vec3, axis int32) {
	h := &t.homeState
	half := float32(0.5)
	var b cube.Pos
	if feet, w, hh, ok := t.homeTarget(r); ok {
		half = homeHalf(w, hh)
		b = floorBlock(feet.Add(mgl32.Vec3{0, half, 0}))
	} else {
		b = floorBlock(pos).Sub(cube.Pos{0, 1, 0})
	}
	goal := mgl32.Vec3{float32(b[0]) + 0.5, float32(b[1]) + half, float32(b[2]) + 0.5}
	face := rand.IntN(6) //nolint:gosec // gameplay randomness
	c := mgl32.Vec3{float32(b[0]) + 0.5, float32(b[1]) + 0.5, float32(b[2]) + 0.5}.Sub(pos)
	if c.Dot(c) >= homingNear {
		cur := floorBlock(pos)
		empty := func(p cube.Pos) bool { bl, ok := r.Block(p, 0); return ok && bl == t.s.reg.Blocks.Air() }
		var faces []int
		for ax := range 3 {
			if int32(ax) == axis {
				continue
			}
			lo, hi := homingAxisFaces[ax][0], homingAxisFaces[ax][1]
			if cur[ax] < b[ax] && empty(cur.Add(homingFaces[hi])) {
				faces = append(faces, hi)
			}
			if cur[ax] > b[ax] && empty(cur.Add(homingFaces[lo])) {
				faces = append(faces, lo)
			}
		}
		if len(faces) == 0 {
			for i := homingRetries; i > 0 && !empty(cur.Add(homingFaces[face])); i-- {
				face = rand.IntN(6) //nolint:gosec // gameplay randomness
			}
		} else {
			face = faces[rand.IntN(len(faces))] //nolint:gosec // gameplay randomness
		}
		d := homingFaces[face]
		goal = pos.Add(mgl32.Vec3{float32(d[0]), float32(d[1]), float32(d[2])})
	}
	switch {
	case face >= 4:
		h.axis = 0
	case face < 2:
		h.axis = 1
	default:
		h.axis = 2
	}
	h.dir = mgl32.Vec3{}
	if way := goal.Sub(pos); way.Len() != 0 {
		h.dir = way.Normalize().Mul(homingSpeed)
	}
	h.steps = homingStepTick * int32(rand.IntN(homingStepMax)+1) //nolint:gosec // gameplay randomness
}

// Homing, as BDS's projectile homing: the bullet flies at homingSpeed along one axis at a time
// towards its target, easing homingTurn of the way to that each tick; it picks the next way
// when the steps run out, it reaches the target's row on that axis, or the way is blocked.
const (
	homingTurn     = 0.2
	homingSpeed    = 0.15
	homingGrow     = 1.025
	homingFall     = 0.04
	homingNear     = 4
	homingRetries  = 5
	homingStepTick = 10
	homingStepMax  = 5
)
