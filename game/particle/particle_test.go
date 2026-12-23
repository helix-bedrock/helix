package particle

import (
	"slices"
	"testing"
)

// The vanilla list is sorted and has bedrock-samples 1.26.60.5's 192 effects, and IsVanilla
// knows each.
func TestVanilla(t *testing.T) {
	v := Vanilla()
	if len(v) != 192 || !slices.IsSorted(v) {
		t.Fatalf("%d effects, sorted %v", len(v), slices.IsSorted(v))
	}
	for _, name := range []string{Heart, Note, BasicFlame, VillagerHappy, Endrod, WaterEvaporationBucketEmitter} {
		if !IsVanilla(name) {
			t.Errorf("%s is not vanilla", name)
		}
	}
	if IsVanilla("minecraft:no_such_particle") || IsVanilla("") {
		t.Error("an unknown name is vanilla")
	}
	v[0] = "changed"
	if Vanilla()[0] == "changed" {
		t.Error("Vanilla shares its list")
	}
}
