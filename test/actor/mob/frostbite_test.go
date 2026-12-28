package mob_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/mob"
)

// TestZombieAux checks the zombie class's aux value actor data.
func TestZombieAux(t *testing.T) {
	for typ, want := range map[string]int16{
		"minecraft:zombie": 0, "minecraft:husk": 2, "minecraft:drowned": 4, "minecraft:frostbite": 5,
		"minecraft:zombie_pigman": 3, "minecraft:zombie_villager": 1, "minecraft:zombie_villager_v2": 1,
	} {
		if got, ok := mob.ZombieAux(typ); !ok || got != want {
			t.Errorf("%s: %d %v, want %d", typ, got, ok, want)
		}
	}
	if _, ok := mob.ZombieAux("minecraft:skeleton"); ok {
		t.Error("a skeleton has the zombie aux value")
	}
}
