package sim_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestRecipeCommand checks /recipe's answers and what unlocks recipes, as a running BDS did it.
func TestRecipeCommand(t *testing.T) {
	t.Parallel()
	packets := runCommandCasesKeeping(t, []commandCase{
		{"gamemode survival", ""},
		{"clear @s", ""},
		{"recipe give @s stick", `-recipes.notFound`},
		{"recipe give @s minecraft:stick", `+recipes.unlockedRecipe ["Probe" "minecraft:stick"]`},
		{"recipe give @s minecraft:stick", `-recipes.playerHasRecipe ["Probe" "minecraft:stick"]`},
		{"recipe take @s minecraft:stick", `+recipes.removedRecipe ["Probe" "minecraft:stick"]`},
		{"recipe take @s minecraft:stick", `-recipes.playerDoesNotHaveRecipe ["Probe" "minecraft:stick"]`},
		{"recipe take @s minecraft:WorkBench_recipeId", `+recipes.removedRecipe ["Probe" "minecraft:WorkBench_recipeId"]`},
		{"recipe give @s minecraft:WorkBench_recipeId", `-recipes.playerHasRecipe ["Probe" "minecraft:WorkBench_recipeId"]`},
		{"recipe give @s minecraft:barrel", `-recipes.notUnlockable`},
		{"recipe give nobody *", `-generic.noTargetMatch | -generic.player.notFound`},
		{"recipe give @e[type=!player] *", ""},
		{"give @s diamond", ""},
		{"gamerule recipesunlock false", ""},
		{"give @s oak_log", ""},
		{"recipe take @s *", `+recipes.removedAllRecipes ["Probe"]`},
		{"give @s dirt 640", ""},
		{"recipe give @s *", `+recipes.unlockedAllRecipes ["Probe"]`},
		{"recipe give @s *", `+recipes.unlockedAllRecipes ["Probe"]`},
		{"recipe take @s *", `+recipes.removedAllRecipes ["Probe"]`},
	}, func(*sim.World) {}, packet.IDUnlockedRecipes)
	got := make([]string, 0, len(packets))
	for _, pk := range packets {
		u, _ := pk.(*packet.UnlockedRecipes)
		s := fmt.Sprint(u.UnlockType, " ", len(u.Recipes))
		if len(u.Recipes) == 1 {
			s = fmt.Sprint(u.UnlockType, " ", u.Recipes[0])
		}
		if len(u.Recipes) > 1000 {
			s = fmt.Sprint(u.UnlockType, " all")
		}
		got = append(got, s)
	}
	want := []string{
		"1 20", "2 minecraft:stick", "3 minecraft:stick", "3 minecraft:WorkBench_recipeId", "1 minecraft:WorkBench_recipeId",
		"2 15", "2 3", "4 0", "1 20", "2 minecraft:Chest_recipeId", "2 all", "4 0", "1 20",
	}
	if !slices.Equal(got, want) {
		t.Errorf("unlock packets\n%q, want\n%q", got, want)
	}
}
