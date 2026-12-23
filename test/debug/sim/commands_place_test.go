package sim_test

import (
	"testing"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
)

// TestPlaceCommand runs /place from the console: a tree and a rule stand in the world after it,
// and what a running BDS refuses is refused.
func TestPlaceCommand(t *testing.T) {
	t.Parallel()
	const notLoaded, unfit = "-place.chunknotloaded.error", "-place.invalidposition.error"
	runCommandCasesOn(t, []commandCase{
		{"tp @s 0 -60 0", ""},
		{"place feature minecraft:oak_tree_feature 10 -60 10", `-generic.error.permissions ["place"]`},
	}, func(w *sim.World) {
		far := w.Host.Overworld().KeepLoaded(world.Radius(4000, 4000, 40), true)
		t.Cleanup(far.Release)
		// The vanilla features of a flat world are built in the background.
		eventually(t, "a tree", func() bool {
			return console(w, "place feature minecraft:oak_tree_feature 4000 -60 4000") == "+place.success"
		})
		for _, c := range []commandCase{
			{"testforblock 4000 -60 4000 oak_log", `+testforblock.success ["4000" "-60" "4000"]`},
			{"place feature minecraft:oak_tree_feature 4000 100 4000", unfit},
			{"place feature minecraft:oak_tree_feature 9000 -60 9000", notLoaded},
			{"place feature minecraft:nosuch 4000 -60 4000", `-generic.syntax ["e feature " "minecraft:nosuch" " 4000 -60 "]`},
			{"place featurerule minecraft:plains_after_surface_tall_grass_feature_rules 4000 -60 4000", "+place.success"},
			{"place featurerule minecraft:after_surface_silverfish_feature 4000 -60 4000", unfit},
			{"place featurerule minecraft:plains_after_surface_tall_grass_feature_rules 9000 -60 9000", notLoaded},
		} {
			if got := console(w, c.line); got != c.want {
				t.Errorf("%s = %s, want %s", c.line, got, c.want)
			}
		}
	})
}
