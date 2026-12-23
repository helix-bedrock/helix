package crafting_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/game/crafting"
)

// TestUnlocks checks what items unlock against what a running BDS 1.26.70 told a client.
func TestUnlocks(t *testing.T) {
	pk, err := data.CraftingData()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := data.ItemRegistry()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int32{}
	for _, e := range entries {
		ids[e.Name] = int32(e.RuntimeID)
	}
	u := crafting.NewTable(pk).Unlocks()
	names := func(list []int32) []string {
		slices.Sort(list)
		list = slices.Compact(list)
		if len(list) == 0 {
			return nil
		}
		out := make([]string, 0, len(list))
		for _, r := range list {
			out = append(out, u.ID(r))
		}
		return out
	}
	for _, c := range []struct {
		item crafting.Item
		want []string
	}{
		{crafting.Item{Name: "minecraft:oak_log", Tags: []string{"minecraft:logs_that_burn"}}, []string{"minecraft:furnace_log", "minecraft:oak_planks", "minecraft:oak_wood"}},
		{crafting.Item{Name: "minecraft:arrow", Meta: 10}, []string{"weapon_arrow_recipe_9"}},
		{crafting.Item{Name: "minecraft:arrow"}, []string{"minecraft:arrow"}},
		{crafting.Item{Name: "minecraft:iron_pickaxe", Tags: []string{"minecraft:is_pickaxe"}}, []string{"minecraft:furnace_iron_pickaxe", "minecraft:torch", "minecraft:iron_pickaxe"}},
		{crafting.Item{Name: "minecraft:flint"}, []string{"minecraft:arrow", "minecraft:fletching_table", "minecraft:flint_and_steel"}},
		{crafting.Item{Name: "minecraft:banner", Meta: 3}, []string{"minecraft:brown_banner"}},
		{crafting.Item{Name: "minecraft:dirt"}, nil},
	} {
		if got := names(u.AppendByItem(nil, c.item, ids[c.item.Name])); !slices.Equal(got, c.want) {
			t.Errorf("%s:%d unlocks %v, want %v", c.item.Name, c.item.Meta, got, c.want)
		}
	}
	for item, want := range map[string]int{"minecraft:diamond": 15, "minecraft:iron_ingot": 31, "minecraft:gold_ingot": 20, "minecraft:copper_ingot": 25} {
		if got := names(u.AppendByItem(nil, crafting.Item{Name: item}, ids[item])); len(got) != want {
			t.Errorf("%s unlocks %d recipes, want %d", item, len(got), want)
		}
	}
	if a, w, m := len(u.Always()), len(u.InWater()), len(u.ManyItems()); a != 20 || w != 11 || m != 1 {
		t.Errorf("%d always, %d in water, %d by many items", a, w, m)
	}
	if u.Can("minecraft:barrel") || !u.Can("minecraft:acacia_boat") {
		t.Error("the wrong recipes can be unlocked")
	}
}
