package player

import (
	"testing"

	"github.com/helix-bedrock/protocol"
)

// TestLimitedCrafting checks that dolimitedcrafting refuses a recipe the player did not unlock.
func TestLimitedCrafting(t *testing.T) {
	p := craftTestPlayer(t, map[int]string{28: "minecraft:oak_planks", 30: "minecraft:oak_planks"})
	rules := *p.s.rules()
	rules.DoLimitedCrafting = true
	p.s.ruleSet.Store(&rules)
	craft := func() uint8 {
		_, status := p.recipeFor(recipeID(t, p, "minecraft:stick"))
		return status
	}
	if s := craft(); s != protocol.ItemStackResponseStatusFailedToFindRecipeByNetId {
		t.Errorf("a locked recipe: status %d", s)
	}
	if !p.UnlockRecipe("minecraft:stick") || p.UnlockRecipe("minecraft:stick") {
		t.Error("unlocking twice")
	}
	if s := craft(); s != protocol.ItemStackResponseStatusOK {
		t.Errorf("an unlocked recipe: status %d", s)
	}
}

// TestRecipeUnlockingSaved checks that unlocked recipes come back from the save, one the server
// does not know too.
func TestRecipeUnlockingSaved(t *testing.T) {
	p := testPlayer(t)
	p.unlocking.add("minecraft:stick")
	p.unlocking.add("test:gone")
	p.unlocking.used = contextAlways | contextWater
	data := map[string]any{}
	p.saveRecipeUnlocking(data)
	o := testPlayer(t)
	o.loadRecipeUnlocking(data)
	if !o.RecipeUnlocked("minecraft:stick") || !o.RecipeUnlocked("test:gone") || len(o.unlocking.ids) != 2 || o.unlocking.used != p.unlocking.used {
		t.Errorf("loaded %+v", o.unlocking)
	}
}
