package player

import "testing"

// TestDoubleSlabName checks the double slab named for each kind of single slab.
func TestDoubleSlabName(t *testing.T) {
	for in, want := range map[string]string{
		"minecraft:oak_slab":                      "minecraft:oak_double_slab",
		"minecraft:stone_brick_slab":              "minecraft:stone_brick_double_slab",
		"minecraft:cut_copper_slab":               "minecraft:double_cut_copper_slab",
		"minecraft:waxed_exposed_cut_copper_slab": "minecraft:waxed_exposed_double_cut_copper_slab",
		"minecraft:oak_double_slab":               "",
		"minecraft:double_cut_copper_slab":        "",
		"minecraft:stone":                         "",
	} {
		got, ok := doubleSlabName(in)
		if got != want || ok != (want != "") {
			t.Errorf("doubleSlabName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}
