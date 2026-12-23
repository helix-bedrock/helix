package vanilla

import (
	"slices"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// /place as BDS 1.26.70 has it, its feature and featurerule forms. The structure and jigsaw forms
// need structures assembled in a running world, which Helix does not have.

var placeSpec = command.Spec{
	Name: "place", Description: "commands.place.description", Permission: command.Admin,
	Overloads: []command.Runnable{placeFeature{}, placeFeatureRule{}},
}

// placeFeatureName is a feature /place takes.
type placeFeatureName string

// Type is the enum's name in BDS.
func (placeFeatureName) Type() string { return string(data.EnumFeatures) }

// Options are the features BDS lists.
func (placeFeatureName) Options(command.Source) []string { return slices.Clone(placeWords().features) }

// placeRuleName is a feature rule /place takes.
type placeRuleName string

// Type is the enum's name in BDS.
func (placeRuleName) Type() string { return string(data.EnumFeatureRules) }

// Options are the feature rules BDS lists.
func (placeRuleName) Options(command.Source) []string { return slices.Clone(placeWords().rules) }

// placeNames are the names /place takes, with minecraft:, the only way BDS takes them here.
type placeNames struct {
	// features are the features, rules the feature rules, in BDS's order.
	features, rules []string
}

// placeWords reads the names once. A list helix-data does not have is empty, and /place then
// refuses every name.
var placeWords = sync.OnceValue(func() placeNames {
	features, _ := data.EnumFeatures.Values()
	rules, _ := data.EnumFeatureRules.Values()
	return placeNames{features: features, rules: rules}
})

// placeFeature is /place feature <feature> [position].
type placeFeature struct {
	Action   command.Literal `cmd:"feature"`
	Feature  placeFeatureName
	Position command.Optional[command.BlockPosition]
}

// placeFeatureRule is /place featurerule <featurerule> [position].
type placeFeatureRule struct {
	Action      command.Literal `cmd:"featurerule"`
	FeatureRule placeRuleName   `cmd:"featurerule"`
	Position    command.Optional[command.BlockPosition]
}

// Run places the feature at the position.
func (c placeFeature) Run(src command.Source, out *command.Output) {
	placeAt(src, out, c.Position, func(h *player.Host, r *world.Region, pos cube.Pos) bool {
		return h.PlaceFeature(r, string(c.Feature), pos)
	})
}

// Run applies the rule once to the chunk of the position, whatever its biome.
func (c placeFeatureRule) Run(src command.Source, out *command.Output) {
	placeAt(src, out, c.Position, func(h *player.Host, r *world.Region, pos cube.Pos) bool {
		return h.PlaceFeatureRule(r, string(c.FeatureRule), pos)
	})
}

// placeAt runs place at a position, the source's own by default, and answers.
func placeAt(src command.Source, out *command.Output, at command.Optional[command.BlockPosition], place func(h *player.Host, r *world.Region, pos cube.Pos) bool) {
	pos := world.BlockAt(src.Position())
	if at.Set {
		pos = cube.Pos(at.Value.Resolve(src))
	}
	run := func(src command.Source, out *command.Output) {
		s, ok := spaceOf(src)
		switch {
		case !ok || !s.loaded(box{pos.Add(cube.Pos{-1, 0, -1}), pos.Add(cube.Pos{1, 0, 1})}):
			out.Fail(keyPlaceNotLoaded)
		case place(s.h, s.r, pos):
			out.Success("commands.place.success")
		default:
			out.Fail("commands.place.invalidposition.error")
		}
	}
	if player.SourceRegion(src) != nil {
		run(src, out)
	} else if !player.RunAtBlock(src, out, pos, run) {
		out.Fail(keyPlaceNotLoaded)
	}
}

// keyPlaceNotLoaded is the answer for a place near chunks that are not loaded.
const keyPlaceNotLoaded = "commands.place.chunknotloaded.error"
