package loose

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// BDS 1.26.70's push out of blocks, which only items and experience orbs run.
const (
	// pushSpeed is how fast it leaves a block, pushSpeedStairs how fast it leaves stairs.
	pushSpeed       = 0.25
	pushSpeedStairs = 0.1

	// PushDown to PushEast are the ways out of a block, by the side it leaves through.
	PushDown = iota - 2
	// PushUp is through the top.
	PushUp
	// PushNorth is through the side towards -z.
	PushNorth
	// PushSouth is through the side towards +z.
	PushSouth
	// PushWest is through the side towards -x.
	PushWest
	// PushEast is through the side towards +x.
	PushEast
	// PushNowhere is for a block with every side closed, and how many sides there are.
	PushNowhere
)

// pushDirs are BDS's directions, in the order of the push constants.
var pushDirs = [...]mgl32.Vec3{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

// PushDirection is BDS's choice of way out from a position in a block: the nearest open
// side, tried in the order west, east, down, up, north, south, each only when strictly
// nearer, so a tie goes to the side tried first. closed is in the order of the push
// constants.
func PushDirection(at cube.Pos, pos mgl32.Vec3, closed *[PushNowhere]bool) int {
	fx, fy, fz := pos[0]-float32(at[0]), pos[1]-float32(at[1]), pos[2]-float32(at[2])
	dist, dir := float32(math.MaxFloat32), PushNowhere
	if !closed[PushWest] && fx < dist {
		dist, dir = fx, PushWest
	}
	if !closed[PushEast] && dist > 1-fx {
		dist, dir = 1-fx, PushEast
	}
	if !closed[PushDown] && dist > fy {
		dist, dir = fy, PushDown
	}
	if !closed[PushUp] && dist > 1-fy {
		dist, dir = 1-fy, PushUp
	}
	if !closed[PushNorth] && dist > fz {
		dist, dir = fz, PushNorth
	}
	if !closed[PushSouth] && dist > 1-fz {
		dir = PushSouth
	}
	return dir
}

// closedSide reports whether the block at pos counts as a closed side. One not loaded does not.
func closedSide(s shape.Shapes, r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && s.Blocks.Properties(b).PushesOut
}

// PushOut is the push out of blocks. pos is where the block is looked for, centre the middle
// of the box. It sets the speed outright, so what a moving item had is forgotten. With every
// side closed and a plain block, it rises through the blocks with its collision off until it
// is out.
func (b *Body) PushOut(s shape.Shapes, r *world.Region, pos, centre mgl32.Vec3) {
	at := world.BlockAt(pos)
	block, ok := r.Block(at, 0)
	if !ok {
		b.NoClip = false
		return
	}
	props := s.Blocks.Properties(block)
	lo, hi := Box(centre, HalfSize)
	origin := mgl32.Vec3{float32(at[0]), float32(at[1]), float32(at[2])}
	if !props.PushesOut || !boxesHit(props.CollisionAt(at[0], at[2]), origin, lo, hi) {
		b.NoClip = false
		return
	}
	var closed [PushNowhere]bool
	allClosed := true
	for n, side := range [...]cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		closed[n] = closedSide(s, r, at.Side(side))
		allClosed = allClosed && closed[n]
	}
	b.NoClip = allClosed && len(props.Collision) < 2

	speed := float32(pushSpeed)
	if props.Stairs {
		speed = pushSpeedStairs
	}
	dir := PushDirection(at, pos, &closed)
	switch dir {
	case PushNowhere:
		dir = PushUp
	case PushUp:
		// Rising from a lower shape only needs to clear its top, so it goes slower near it.
		height, hit := topBoxHeight(props.CollisionAt(at[0], at[2]), origin, lo, hi)
		if !hit {
			if len(props.Collision) > 1 {
				return
			}
		} else {
			speed *= max(height+2*HalfSize+float32(at[1])-pos[1], 0)
		}
	}
	b.Vel = pushDirs[dir].Mul(speed)
}

// boxesHit reports whether the box lo..hi overlaps the box around all of a block's collision
// boxes, which is the one shape BDS's first check looks at.
func boxesHit(boxes []registry.Box, origin, lo, hi mgl32.Vec3) bool {
	if len(boxes) == 0 {
		return false
	}
	all := boxes[0]
	for _, b := range boxes[1:] {
		for n := range 3 {
			all[n] = min(all[n], b[n])
			all[n+3] = max(all[n+3], b[n+3])
		}
	}
	return boxHits(all, origin, lo, hi)
}

// topBoxHeight is the height of the last of a block's boxes the box lo..hi overlaps.
func topBoxHeight(boxes []registry.Box, origin, lo, hi mgl32.Vec3) (float32, bool) {
	var height float32
	hit := false
	for _, b := range boxes {
		if boxHits(b, origin, lo, hi) {
			height, hit = b[4]-b[1], true
		}
	}
	return height, hit
}

// boxHits reports whether the box lo..hi overlaps b of the block at origin.
func boxHits(b registry.Box, origin, lo, hi mgl32.Vec3) bool {
	for n := range 3 {
		if lo[n] >= origin[n]+b[n+3] || hi[n] <= origin[n]+b[n] {
			return false
		}
	}
	return true
}
