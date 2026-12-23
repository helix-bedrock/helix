package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Bubble columns on players, items and boats, as BDS 1.26.70's entity inside system: each
// column cell an entity's box is in pushes its vertical speed (entity physics' BubblePush,
// the numbers mobs use too) and clears its fall distance. A player's push is its client's
// movement: BDS's client predicts it and its server replays the same code, so Helix takes
// the move as sent and only clears the fall distance. The columns themselves are
// block/bubble's; their bubbles and sounds are the client's.

// bubbleColumn reports whether block is a bubble column and whether it pulls down.
func (s *Host) bubbleColumn(block uint32) (down, ok bool) {
	if s.reg.Blocks.Properties(block).Material != registry.MaterialBubbleColumn {
		return false, false
	}
	v, _ := s.reg.Blocks.States(block)[statename.DragDown].(uint8)
	return v != 0, true
}

// bubblePush runs the bubble columns in the box from lo to hi on vertical speed vy: one push
// per column cell, stronger at a column's top (air right above it). It returns the new speed
// and whether the box was in any column.
func (s *Host) bubblePush(r *world.Region, lo, hi mgl32.Vec3, vy float32) (float32, bool) {
	return s.bubblePushCells(r, lo, hi, vy, false)
}

// bubblePushCells is bubblePush; insideOnly skips the cells at a column's top, as BDS does
// for a boat, whose top is its buoyancy's business.
func (s *Host) bubblePushCells(r *world.Region, lo, hi mgl32.Vec3, vy float32, insideOnly bool) (float32, bool) {
	shrink := mgl32.Vec3{insideShrink, insideShrink, insideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	in := false
	air := s.reg.Blocks.Air()
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				down, ok := s.bubbleColumn(b)
				if !ok {
					continue
				}
				above, _ := r.Block(cube.Pos{x, y + 1, z}, 0)
				if insideOnly && above == air {
					continue
				}
				vy = physics.BubblePush(vy, down, above == air)
				in = true
			}
		}
	}
	return vy, in
}
