package farm

import (
	"math"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Bone meal on moss (MossBlock's onFertilized): with air above, the moss block places
// worldgen's moss patch for bone meal one block above itself, with the level's random. The
// patch turns stone, dirt and moss around it into moss and grows moss carpets, grass and
// azaleas on it. The pale moss block does the same with the pale moss patch (the data's
// pale_moss_patch_bonemeal_feature; its onFertilized is not checked against BDS). Bone meal
// is used only when the patch says it grew.

// The worldgen features the moss blocks place.
const (
	mossPatchFeature     = "minecraft:moss_patch_bonemeal_feature"
	paleMossPatchFeature = "minecraft:pale_moss_patch_bonemeal_feature"
)

// mossKit holds the moss blocks, made once by NewTicker.
type mossKit struct {
	// patches is the feature each moss block places.
	patches map[uint32]string
}

// newMossKit finds the moss blocks.
func (t *Ticker) newMossKit() *mossKit {
	k := &mossKit{patches: map[uint32]string{}}
	for name, feature := range map[string]string{
		blockname.MossBlock:     mossPatchFeature,
		blockname.PaleMossBlock: paleMossPatchFeature,
	} {
		if b := blockOrNone(t.blocks, name); b != math.MaxUint32 {
			k.patches[b] = feature
		}
	}
	return k
}

// fertilizeMoss is bone meal on the moss block at pos placing feature. True if it grew.
func (t *Ticker) fertilizeMoss(r *world.Region, pos cube.Pos, feature string) bool {
	if !t.air(r, pos.Side(cube.FaceUp)) {
		return false
	}
	g := t.saplingKit.grower.Load()
	if g == nil {
		return false
	}
	return g.g.GrowFeature(r, feature, pos.Side(cube.FaceUp), t.rng(r).Uint32())
}
