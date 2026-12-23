package item_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/item"
)

// TestShownEntityName holds the names of entities without a name tag against a running BDS.
func TestShownEntityName(t *testing.T) {
	for typ, want := range map[string]string{
		"minecraft:cow": "Cow", "minecraft:armor_stand": "Armor Stand", "minecraft:tnt": "Block of TNT",
		"minecraft:chest_minecart": "Minecart with Chest", "minecraft:evocation_illager": "Evoker",
		"minecraft:villager_v2": "Villager", "my:big_mob": "Big Mob",
	} {
		if got := item.ShownEntityName(typ); got != want {
			t.Errorf("%s is shown as %q, want %q", typ, got, want)
		}
	}
	if n := testing.AllocsPerRun(100, func() { item.ShownEntityName("minecraft:cow") }); n != 0 {
		t.Errorf("a known name takes %v allocations", n)
	}
}
