package player

import (
	"maps"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/cube"
)

// Every item of the table is real and places a real block.
func TestPlantedBlocks(t *testing.T) {
	p := testPlayer(t)
	for item, block := range item.PlantedBlocks {
		if _, ok := p.s.reg.Items.ByName(item); !ok {
			t.Errorf("no item %s", item)
		}
		id, ok := p.itemBlock(ItemStack{Name: item, Count: 1})
		if !ok || p.s.reg.Blocks.Name(id) != block {
			t.Errorf("%s places %s, want %s", item, p.s.reg.Blocks.Name(id), block)
		}
	}
}

// Redstone taken from the creative inventory places, as a player does it.
func TestCreativeRedstonePlaces(t *testing.T) {
	p := testPlayer(t)
	pk, err := data.CreativeContent()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"minecraft:redstone":   "minecraft:redstone_wire",
		"minecraft:repeater":   "minecraft:unpowered_repeater",
		"minecraft:comparator": "minecraft:unpowered_comparator",
	}
	for _, it := range pk.Items {
		s := item.FromNetwork(p.s.reg, it.Item)
		block, ok := want[s.Name]
		if !ok {
			continue
		}
		delete(want, s.Name)
		id, ok := p.itemBlock(s)
		if !ok || p.s.reg.Blocks.Name(id) != block {
			t.Errorf("%s places %s, want %s", s.Name, p.s.reg.Blocks.Name(id), block)
		}
	}
	if len(want) != 0 {
		t.Errorf("not in the creative inventory: %v", want)
	}
}

// A grindstone put against a side leans on it and turns to it; the block data names its rule.
func TestGrindstoneTakesTheSideClicked(t *testing.T) {
	p := testPlayer(t)
	id, ok := p.s.reg.Blocks.Block(blockname.Grindstone)
	if !ok {
		t.Fatal("no grindstone")
	}
	s := &placeState{pl: &Placement{Player: p, Face: int32(cube.FaceEast)}, name: blockname.Grindstone, states: maps.Clone(p.s.reg.Blocks.States(id))}
	placement, err := data.PlacementData()
	if err != nil {
		t.Fatal(err)
	}
	s.rule(placement[blockname.Grindstone].Rule)
	if got := s.get(s.states, statename.Attachment); got != attachSide {
		t.Errorf("attachment %d, want %d", got, attachSide)
	}
	if got := s.get(s.states, statename.Direction); got != int(direction.East) {
		t.Errorf("direction %d, want %d", got, direction.East)
	}
}
