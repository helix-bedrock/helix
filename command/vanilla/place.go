package vanilla

import (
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
func (placeFeatureName) Type() string { return "features" }

// Options are the features BDS lists.
func (placeFeatureName) Options(command.Source) []string { return fullNames(placeFeatures[:]) }

// placeRuleName is a feature rule /place takes.
type placeRuleName string

// Type is the enum's name in BDS.
func (placeRuleName) Type() string { return "featureRules" }

// Options are the feature rules BDS lists.
func (placeRuleName) Options(command.Source) []string { return fullNames(placeFeatureRules[:]) }

// fullNames are the names with minecraft: in front, the only way BDS takes them here.
func fullNames(short []string) []string {
	full := make([]string, len(short))
	for i, n := range short {
		full[i] = "minecraft:" + n
	}
	return full
}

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
