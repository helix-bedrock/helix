package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// TestPickedActorItem checks the item picking an entity gives: spawn eggs by mob type,
// boats by wood, chest boats and nothing for a player.
func TestPickedActorItem(t *testing.T) {
	p := testPlayer(t)
	eggs := map[string]string{
		entityname.Zombie:           "minecraft:zombie_spawn_egg",
		entityname.VillagerV2:       itemname.VillagerSpawnEgg,
		entityname.EvocationIllager: itemname.EvokerSpawnEgg,
		entityname.Tropicalfish:     itemname.TropicalFishSpawnEgg,
		entityname.Player:           "",
	}
	for typ, want := range eggs {
		if got := p.s.spawnEggOf(typ); got != want {
			t.Errorf("spawnEggOf(%s) = %q, want %q", typ, got, want)
		}
	}
	boats := []struct {
		wood  int32
		chest bool
		want  string
	}{{0, false, "minecraft:oak_boat"}, {8, false, "minecraft:cherry_boat"}, {7, true, itemname.BambooChestRaft}, {9, true, "minecraft:pale_oak_chest_boat"}}
	for _, b := range boats {
		got, ok := p.s.pickedActorItem(p.s.newBoat(b.wood, b.chest), false)
		if !ok || got.Name != b.want {
			t.Errorf("boat wood %d chest %v = %q, want %q", b.wood, b.chest, got.Name, b.want)
		}
	}
	if got, ok := p.s.pickedActorItem(p, false); ok {
		t.Errorf("picking a player gave %q", got.Name)
	}
}
