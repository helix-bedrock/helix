package player

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// TestCraftPot crafts a pot from sherds at a crafting table as a client asks for it: its sides
// are the sherds in the grid's order, and the sherds are used up.
func TestCraftPot(t *testing.T) {
	p := testPlayer(t)
	craftGame(t, p, nil)
	p.window.open, p.window.kind = true, ContainerCraftingTable
	sherds := []string{itemname.AnglerPotterySherd, itemname.Brick, itemname.HeartPotterySherd, itemname.SkullPotterySherd}
	actions := make([]protocol.StackRequestAction, 0, len(sherds)+3)
	actions = append(actions,
		&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: specialRecipeID(t, p, sherdPotRecipe), NumberOfCrafts: 1},
		&protocol.CraftResultsDeprecatedStackRequestAction{TimesCrafted: 1})
	for i, name := range sherds {
		slot := byte(largeGridStart + 2*i + 1) //nolint:gosec // slots are small
		p.inventory.ui[slot] = p.s.freshStack(ItemStack{Name: name, Count: 1})
		actions = append(actions, consume(p, slot))
	}
	actions = append(actions, take(1, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, 1, 0)))
	if r := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: actions}); r.Status != protocol.ItemStackResponseStatusOK {
		t.Fatalf("refused: %d", r.Status)
	}
	got := p.inventory.main[1]
	list, _ := got.Tag[decoratedPotSherdsTag].([]any)
	if got.Name != blockname.DecoratedPot || got.Count != 1 || !slices.Equal(list, []any{sherds[0], sherds[1], sherds[2], sherds[3]}) {
		t.Fatalf("result %+v", got)
	}
	if !p.inventory.ui[largeGridStart+1].Empty() {
		t.Fatal("inputs not used")
	}
}

// TestCraftPotRules checks what the recipe refuses, and that four bricks make a pot with no data.
func TestCraftPotRules(t *testing.T) {
	p := testPlayer(t)
	brick, stone := ItemStack{Name: itemname.Brick, Count: 1}, ItemStack{Name: blockname.Stone, Count: 1}
	none := ItemStack{}
	plain := []ItemStack{none, brick, none, brick, none, brick, none, brick, none}
	if got := vanillaCraftPot(p.s, plain); got.Name != blockname.DecoratedPot || got.Tag != nil {
		t.Errorf("four bricks made %+v", got)
	}
	middle, wrong, missing := slices.Clone(plain), slices.Clone(plain), slices.Clone(plain)
	middle[4], wrong[3], missing[7] = brick, stone, none
	for name, grid := range map[string][]ItemStack{"middle": middle, "wrong item": wrong, "missing": missing, "small grid": {none, brick, brick, none}} {
		if got := vanillaCraftPot(p.s, grid); !got.Empty() {
			t.Errorf("%s: made %+v", name, got)
		}
	}
}
