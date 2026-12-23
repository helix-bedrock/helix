package particle_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/game/particle"
)

// The vanilla list is sorted and has bedrock-samples 1.26.60.5's 192 effects, and IsVanilla
// knows each.
func TestVanilla(t *testing.T) {
	v := particle.Vanilla()
	if len(v) != 192 || !slices.IsSorted(v) {
		t.Fatalf("%d effects, sorted %v", len(v), slices.IsSorted(v))
	}
	for _, name := range []string{particle.Heart, particle.Note, particle.BasicFlame, particle.VillagerHappy, particle.Endrod, particle.WaterEvaporationBucketEmitter} {
		if !particle.IsVanilla(name) {
			t.Errorf("%s is not vanilla", name)
		}
	}
	if particle.IsVanilla("minecraft:no_such_particle") || particle.IsVanilla("") {
		t.Error("an unknown name is vanilla")
	}
	v[0] = "changed"
	if particle.Vanilla()[0] == "changed" {
		t.Error("Vanilla shares its list")
	}
}
