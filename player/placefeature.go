package player

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// FeaturePlacer places the features of world generation into a running world, for /place. The
// vanilla generator is one. entity is given each block entity a feature makes, once its block is
// there.
type FeaturePlacer interface {
	// PlaceFeature places a feature at pos; false when it does not fit there. Runs: r.
	PlaceFeature(r *world.Region, feature string, pos cube.Pos, seed uint32, entity func(pos cube.Pos, data map[string]any)) bool
	// PlaceFeatureRule applies a feature rule once to the chunk that holds pos, its biomes left
	// aside; false when nothing was placed. Runs: r.
	PlaceFeatureRule(r *world.Region, rule string, pos cube.Pos, entity func(pos cube.Pos, data map[string]any)) bool
}

// PlaceFeature places a feature of world generation at pos, as /place feature does; false when
// it does not fit there. Runs: r.
func (h *Host) PlaceFeature(r *world.Region, feature string, pos cube.Pos) bool {
	p, ok := h.features()
	return ok && p.PlaceFeature(r, feature, pos, rand.Uint32(), h.featureEntity(r)) //nolint:gosec // where leaves grow is no secret
}

// PlaceFeatureRule applies a feature rule of world generation once to the chunk of pos, as
// /place featurerule does; false when nothing was placed. Runs: r.
func (h *Host) PlaceFeatureRule(r *world.Region, rule string, pos cube.Pos) bool {
	p, ok := h.features()
	return ok && p.PlaceFeatureRule(r, rule, pos, h.featureEntity(r))
}

// features is what places features: the one that grows the saplings' trees.
func (h *Host) features() (FeaturePlacer, bool) {
	if h.farm == nil {
		return nil, false
	}
	p, ok := h.farm.Trees().(FeaturePlacer)
	return p, ok
}

// featureEntity puts the block entities of a feature into r.
func (h *Host) featureEntity(r *world.Region) func(pos cube.Pos, data map[string]any) {
	return func(pos cube.Pos, data map[string]any) {
		if be, ok := h.blockEntityMaker(r).Load(pos, data); ok {
			r.TakeBlockEntity(pos)
			r.SetBlockEntity(pos, be)
			r.SendBlockEntity(pos)
		}
	}
}
