package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/debug/view"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Look rays: what a player's look meets, for the debug views (mob info, redstone links) and
// /nbt. view.BlockRay walks the blocks a ray passes through, every one in order, with no step size
// to skip a corner; lookBlock stops it at the first block that really blocks the look; and
// lookAt adds the entities in front of that block. None of it allocates.

// lookBlock is the first block within reach of the ray from from along dir (a unit vector)
// that blocks the look: one whose real collision boxes (the registry's, at their random
// offset, or worked out for blocks such as doors) the ray meets, so the look passes over a
// slab or a fence's gap; else one whose selection boxes it meets (the registry's outline of
// a block without collision: item frames, signs, banners, buttons, levers, torches, flowers,
// rails...); else, for a block with neither, one with a block entity, met where the ray
// enters its block. It reports the block, its runtime ID, how far along the ray it is met and
// false for none. Runs: the region's owner.
func (s *Host) lookBlock(r *world.Region, from, dir mgl32.Vec3, reach float32) (cube.Pos, uint32, float32, bool) {
	ray := view.NewBlockRay(from, dir, reach)
	air := s.reg.Blocks.Air()
	for {
		pos, at, ok := ray.Advance()
		if !ok {
			return cube.Pos{}, 0, 0, false
		}
		b, ok := r.Block(pos, 0)
		if !ok {
			// Not loaded here: nothing past it can be known either.
			return cube.Pos{}, 0, 0, false
		}
		if b == air {
			continue
		}
		base := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
		// A look goes through the block's own clip, as a projectile's flight (shape.RayBoxes).
		boxes := shape.RayBoxes(r, pos, b, s.shapes().At, s.shapes())
		if d, ok := nearestBox(from, dir, base, boxes, reach); ok {
			return pos, b, d, true
		}
		props := s.reg.Blocks.Properties(b)
		sel := props.Selection
		switch props.SelectionRule {
		case registry.SelectionUnmoved:
			// BDS's fire outline is not moved to its block (registry.SelectionUnmoved).
			base = mgl32.Vec3{}
		case registry.SelectionVine:
			// One box on the stack: nearestBox keeps no slice, so this does not allocate.
			var one [1]registry.Box
			one[0] = registry.VineSelection(s.vineHeld(r, pos, cube.FaceUp), s.vineHeld(r, pos, cube.FaceDown))
			sel = one[:]
		}
		if d, ok := nearestBox(from, dir, base, sel, reach); ok {
			return pos, b, d, true
		}
		if len(boxes) == 0 && len(sel) == 0 {
			if _, ok := r.BlockEntity(pos); ok {
				return pos, b, at, true
			}
		}
	}
}

// lookHit is what a player's look meets first: an entity or a block.
type lookHit struct {
	// entity is the entity met, nil when the look meets a block or nothing first.
	entity *world.Entity
	// pos and block are the block met and its runtime ID, set when isBlock is.
	pos   cube.Pos
	block uint32
	// isBlock is set when the look meets a block before any entity.
	isBlock bool
	// dist is how far from the eyes the hit is, in blocks.
	dist float32
}

// lookAt is what the player's look meets first within reach blocks of its eyes: the first
// entity, other than its own, whose server box it meets before the first block that blocks
// it (lookBlock), else that block. near is a buffer for the entities, returned cleared for
// reuse. Runs: the player's region, r.
func (p *Player) lookAt(r *world.Region, reach float32, near []*world.Entity) (lookHit, []*world.Entity) {
	eye := p.EyePosition()
	dir := p.entity.Rotation().Direction()
	var hit lookHit
	limit := reach
	if pos, b, d, ok := p.s.lookBlock(r, eye, dir, reach); ok {
		hit = lookHit{pos: pos, block: b, isBlock: true, dist: d}
		limit = d
	}
	near = r.AppendEntitiesIn(near[:0], eye[0]-reach, eye[2]-reach, eye[0]+reach, eye[2]+reach)
	for _, e := range near {
		if e == p.entity {
			continue
		}
		lo, hi, _, _, ok := hitboxOf(e)
		if !ok {
			continue
		}
		if d, ok := view.RayBox(eye, dir, lo, hi, limit); ok {
			hit, limit = lookHit{entity: e, dist: d}, d
		}
	}
	clear(near)
	return hit, near[:0]
}

// nearestBox is how far along the ray from from along dir it first meets one of boxes (each
// inside the block at base), within reach; false when it meets none.
func nearestBox(from, dir, base mgl32.Vec3, boxes []registry.Box, reach float32) (float32, bool) {
	best, hit := reach, false
	for _, box := range boxes {
		lo := base.Add(mgl32.Vec3{box[0], box[1], box[2]})
		hi := base.Add(mgl32.Vec3{box[3], box[4], box[5]})
		if d, ok := view.RayBox(from, dir, lo, hi, best); ok {
			best, hit = d, true
		}
	}
	return best, hit
}

// vineHeld reports whether the block on side f of the vine at pos is one it can hang on: a
// block whose face toward the vine holds things.
func (s *Host) vineHeld(r *world.Region, pos cube.Pos, f cube.Face) bool {
	b, ok := r.Block(pos.Side(f), 0)
	return ok && b != s.reg.Blocks.Air() && s.attach != nil && s.attach.Supports(b, f.Opposite())
}
