package player

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Camera shapes, BDS's camera collision shape of a block: what stops a camera ray (the trial
// spawner's sight line). By default it is the block's collision shape as one box, and the
// block counts only when that box has volume on all three axes. Glass of every kind (plain,
// tinted, hard, stained, hard stained), glass panes of every kind and iron bars have none;
// soul sand is the full block though it collides lower; a snow layer uses its visual shape,
// the layer's height. A ray that skips thin blocks also passes through every block with a
// thickness: carpets (wool and moss), redstone wire, the four rails and snow layers.
//
// Not checked against BDS: thin blocks beyond the ones listed (candles, sea pickles,
// lichen, sculk veins, levers, trapdoors, signs, lanterns and others were not read), the
// pale moss carpet (not known to use the carpet type), camera overrides added after
// 1.21.3, and the ray's render-layer filter.

// blockShapes gives the boxes, inside its block, a ray meets in block b at pos.
type blockShapes func(r *world.Region, pos cube.Pos, b uint32) []registry.Box

// cameraRule is how a block's camera shape is worked out.
type cameraRule uint8

const (
	// cameraCollision is the default: the collision shape as one box, with volume.
	cameraCollision cameraRule = iota
	// cameraClear is a block with no camera shape (glass, panes, iron bars).
	cameraClear
	// cameraFull is a block whose camera shape is the whole block (soul sand).
	cameraFull
	// cameraVisual is a block whose camera shape is its visual shape (snow layer).
	cameraVisual
)

// cameraRuleOf is the camera rule of the block type name.
func cameraRuleOf(name string) cameraRule {
	switch name {
	case blockname.Glass, blockname.TintedGlass, blockname.HardGlass,
		blockname.GlassPane, blockname.HardGlassPane, blockname.IronBars:
		return cameraClear
	case blockname.SoulSand:
		return cameraFull
	case blockname.SnowLayer:
		return cameraVisual
	}
	if strings.HasSuffix(name, "_stained_glass") || strings.HasSuffix(name, "_stained_glass_pane") {
		return cameraClear
	}
	return cameraCollision
}

// thinBlock reports a block type with a ray thickness, which a ray skipping thin blocks
// passes through: carpets, redstone wire, rails and snow layers.
func thinBlock(name string) bool {
	switch name {
	case blockname.RedstoneWire, blockname.Rail, blockname.GoldenRail, blockname.DetectorRail,
		blockname.ActivatorRail, blockname.SnowLayer, blockname.MossCarpet:
		return true
	case blockname.PaleMossCarpet:
		return false
	}
	return strings.HasSuffix(name, "_carpet")
}

// cameraShape is the camera shape of block b at pos inside its block, and false for a block
// without one.
func (s *Host) cameraShape(r *world.Region, pos cube.Pos, b uint32) (registry.Box, bool) {
	switch cameraRuleOf(s.reg.Blocks.Name(b)) {
	case cameraClear:
		return registry.Box{}, false
	case cameraFull:
		return registry.Box{0, 0, 0, 1, 1, 1}, true
	case cameraVisual:
		h, _ := s.reg.Blocks.States(b)[statename.Height].(int32)
		return registry.Box{0, 0, 0, 1, float32(h+1) / 8, 1}, true
	}
	boxes := s.boxesAt(r, pos, b)
	if len(boxes) == 0 {
		return registry.Box{}, false
	}
	u := boxes[0]
	for _, box := range boxes[1:] {
		for n := range 3 {
			u[n], u[n+3] = min(u[n], box[n]), max(u[n+3], box[n+3])
		}
	}
	if u[3] <= u[0] || u[4] <= u[1] || u[5] <= u[2] {
		return registry.Box{}, false
	}
	return u, true
}

// cameraClip walks the blocks from from to to through their camera shapes, as BDS's camera
// ray that skips thin blocks: liquids are not hit, thin blocks are passed through and the
// walk stops after the Manhattan distance in blocks plus 3. It returns what clipBlocks does.
func (s *Host) cameraClip(r *world.Region, from, to mgl32.Vec3) (float64, cube.Pos, mgl32.Vec3, mgl32.Vec3, bool) {
	a, z := world.BlockAt(from), world.BlockAt(to)
	limit := 3
	for n := range 3 {
		limit += max(a[n]-z[n], z[n]-a[n])
	}
	var one [1]registry.Box
	return clipShapes(r, from, to, limit, func(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
		if thinBlock(s.reg.Blocks.Name(b)) {
			return nil
		}
		box, ok := s.cameraShape(r, pos, b)
		if !ok {
			return nil
		}
		one[0] = box
		return one[:]
	})
}
