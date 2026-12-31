package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// keepID is the network ID of the data-keeping recipe making one item from another.
func keepID(t *testing.T, p *Player, from, to string) uint32 {
	t.Helper()
	for _, r := range p.s.reg.Crafting.Packet().UserDataShapelessRecipes {
		rec, ok := p.s.Recipes().Recipe(r.RecipeNetworkID)
		if ok && rec.Input[0].Name == from && item.FromNetwork(p.s.reg, r.Output[0]).Name == to {
			return r.RecipeNetworkID
		}
	}
	t.Fatalf("no recipe from %s to %s", from, to)
	return 0
}

// TestEveryDataKeepingRecipe crafts all recipes that keep an item's data by hand: each is
// known, and boxes and bundles keep their name while other items do not, as in BDS.
func TestEveryDataKeepingRecipe(t *testing.T) {
	p := craftTestPlayer(t, nil)
	name := map[string]any{nbtkey.Name: "mine"}
	list := p.s.reg.Crafting.Packet().UserDataShapelessRecipes
	if len(list) == 0 {
		t.Fatal("no recipes")
	}
	for _, r := range list {
		rec, ok := p.s.Recipes().Recipe(r.RecipeNetworkID)
		if !ok {
			t.Fatalf("%s is unknown", r.RecipeID)
		}
		p.inventory.ui[28] = p.s.freshStack(ItemStack{Name: rec.Input[0].Name, Count: 1}.WithTag(nbtkey.Display, name))
		p.inventory.ui[29] = p.s.freshStack(ItemStack{Name: rec.Input[1].Name, Count: 1})
		p.inventory.main[1] = ItemStack{}
		res := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{
			&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: r.RecipeNetworkID, NumberOfCrafts: 1},
			consume(p, 28), consume(p, 29),
			take(1, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, 1, 0)),
		}})
		got := p.inventory.main[1]
		if res.Status != protocol.ItemStackResponseStatusOK || got.Name != item.FromNetwork(p.s.reg, r.Output[0]).Name {
			t.Fatalf("%s: status %d, got %+v", r.RecipeID, res.Status, got)
		}
		want := ""
		if p.s.handsOnData(got) {
			want = "mine"
		}
		if got.CustomName() != want {
			t.Fatalf("%s: named %q, want %q", r.RecipeID, got.CustomName(), want)
		}
	}
}

// TestDyeKeepsContents checks that a dyed bundle holds what it held, and once.
func TestDyeKeepsContents(t *testing.T) {
	p := craftTestPlayer(t, map[int]string{29: itemname.RedDye})
	inside := []ItemStack{{Name: itemname.Diamond, Count: 7}}
	p.inventory.ui[28] = p.s.freshStack(ItemStack{Name: itemname.Bundle, Count: 1, Holds: inside, HoldsWeight: 7, StorageID: 3})
	res := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{
		&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: keepID(t, p, itemname.Bundle, itemname.RedBundle), NumberOfCrafts: 1},
		consume(p, 28), consume(p, 29),
		take(1, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, 1, 0)),
	}})
	got := p.inventory.main[1]
	if res.Status != protocol.ItemStackResponseStatusOK || got.Name != itemname.RedBundle || len(got.Holds) != 1 || got.Holds[0].Count != 7 || got.HoldsWeight != 7 {
		t.Fatalf("status %d, got %+v", res.Status, got)
	}
	if !p.inventory.ui[28].Empty() {
		t.Fatal("the old bundle is still there")
	}
}

// TestCraftUsesWhatItCopied checks that a dyed or renamed bundle is made only from one that
// holds what the result holds; a refused request moves nothing.
func TestCraftUsesWhatItCopied(t *testing.T) {
	p, d := apiWorld(t, func(*Setup) {})
	craftGame(t, p, nil)
	// In no region: only the items count here.
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: p.uniqueID, RuntimeID: p.runtimeID, Owner: p})
	p.window.open, p.gameMode = true, GameModeSurvival
	inside := func(n uint8) []ItemStack { return []ItemStack{{Name: itemname.Diamond, Count: n}} }
	for name, c := range map[string]struct {
		other []ItemStack
		ok    bool
	}{
		"empty": {}, "fewer": {other: inside(6)}, "more": {other: inside(8)}, "same": {other: inside(7), ok: true},
	} {
		for _, anvil := range []bool{false, true} {
			p.inventory = playerItems{}
			p.inventory.ui[29] = p.s.freshStack(ItemStack{Name: itemname.RedDye, Count: 1})
			p.window.kind = ContainerInventory
			p.attributes.set(attrLevel, 30)
			slot, from := byte(28), byte(protocol.ContainerCraftingInput)
			head := protocol.StackRequestAction(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: keepID(t, p, itemname.Bundle, itemname.RedBundle), NumberOfCrafts: 1})
			if anvil {
				slot, from = container.AnvilFirst, protocol.ContainerAnvilInput
				head = &protocol.CraftRecipeOptionalStackRequestAction{}
				p.window.kind = ContainerAnvil
			}
			full := p.s.freshStack(ItemStack{Name: itemname.Bundle, Count: 1, Holds: inside(7), HoldsWeight: 7})
			other := p.s.freshStack(ItemStack{Name: itemname.Bundle, Count: 1, Holds: c.other})
			p.inventory.ui[slot], p.inventory.main[2] = full, other
			swap := &protocol.SwapStackRequestAction{}
			swap.Source, swap.Destination = slotInfo(from, slot, full.NetID), slotInfo(containerCombined, 2, other.NetID)
			use := &protocol.ConsumeStackRequestAction{}
			use.Count, use.Source = 1, slotInfo(from, slot, other.NetID)
			actions := []protocol.StackRequestAction{head, swap, use}
			if !anvil {
				actions = append(actions, consume(p, 29))
			}
			actions = append(actions, take(1, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, 1, 0)))
			res := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, FilterStrings: []string{"mine"}, Actions: actions})
			if ok := res.Status == protocol.ItemStackResponseStatusOK; ok != c.ok {
				t.Errorf("%s, anvil %v: status %d", name, anvil, res.Status)
			}
			if !c.ok && (!p.inventory.ui[slot].Unchanged(full) || !p.inventory.main[2].Unchanged(other) || !p.inventory.main[1].Empty()) {
				t.Errorf("%s, anvil %v: refused, but items moved", name, anvil)
			}
		}
	}
}

// TestEnchantPriceStaysInItsSlot has a listener lower what an enchantment takes, and checks
// that what is left of the lapis stays in its slot.
func TestEnchantPriceStaysInItsSlot(t *testing.T) {
	const lapis, asked = 9, 1
	p, d := apiWorld(t, func(*Setup) {})
	craftGame(t, p, func(s *Setup) {
		_ = OnEnchant(s, func(e *EnchantEvent) { e.Lapis = asked }, Normal)
	})
	// In no region: only the items count here.
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: p.uniqueID, RuntimeID: p.runtimeID, Owner: p})
	p.window.open, p.window.kind, p.gameMode = true, ContainerEnchantingTable, GameModeSurvival
	for _, moved := range []byte{0, 1, lapis - 2} {
		p.inventory = playerItems{}
		p.attributes.set(attrLevel, 30)
		sword := p.s.freshStack(ItemStack{Name: itemname.DiamondSword, Count: 1})
		material := p.s.freshStack(ItemStack{Name: itemname.LapisLazuli, Count: lapis})
		p.inventory.ui[enchantInputSlot], p.inventory.ui[enchantLapisSlot] = sword, material
		p.enchant.options, p.enchant.input = vanillaEnchantOptions(p, sword, 15), sword.NetID
		from := slotInfo(protocol.ContainerEnchantingMaterial, enchantLapisSlot, material.NetID)
		use := func(count byte, source protocol.StackRequestSlotInfo) protocol.StackRequestAction {
			a := &protocol.ConsumeStackRequestAction{}
			a.Count, a.Source = count, source
			return a
		}
		actions := []protocol.StackRequestAction{
			&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: p.enchant.options[1].NetworkID, NumberOfCrafts: 1},
			use(1, slotInfo(protocol.ContainerEnchantingInput, enchantInputSlot, sword.NetID)), use(2, from),
			take(1, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, 1, 0)),
		}
		left := lapis - asked
		if moved > 0 {
			actions = append(actions, take(moved, from, slotInfo(containerCombined, 2, 0)))
			left = lapis
		}
		status := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: actions}).Status
		if ok := status == protocol.ItemStackResponseStatusOK; ok != (moved == 0) {
			t.Errorf("%d moved: status %d", moved, status)
		}
		if got := int(p.inventory.ui[enchantLapisSlot].Count) + int(p.inventory.main[2].Count); got != left {
			t.Errorf("%d moved: %d lapis, want %d", moved, got, left)
		}
	}
}

// TestDyeSeveralAtOnce checks the recipe book's craft of two boxes: boxes holding different
// things are refused and stay, and results cannot be asked for before both are used.
func TestDyeSeveralAtOnce(t *testing.T) {
	box := func(n uint8) ItemStack {
		return ItemStack{Name: blockname.UndyedShulkerBox, Count: 1}.WithTag(nbtkey.Items, []any{map[string]any{nbtkey.Name: itemname.Diamond, nbtkey.Count: n}})
	}
	for name, c := range map[string]struct {
		second ItemStack
		early  bool
		ok     bool
	}{
		"different": {second: box(1)},
		"early":     {second: box(64), early: true},
		"same":      {second: box(64), ok: true},
	} {
		p := craftTestPlayer(t, nil)
		m := &p.inventory.main
		m[1], m[3], m[4] = p.s.freshStack(box(64)), p.s.freshStack(c.second), p.s.freshStack(ItemStack{Name: itemname.RedDye, Count: 2})
		use := func(slot, n byte) protocol.StackRequestAction {
			a := &protocol.ConsumeStackRequestAction{}
			a.Count, a.Source = n, slotInfo(containerCombined, slot, m[slot].NetID)
			return a
		}
		out := func(slot byte) protocol.StackRequestAction {
			return take(1, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, slot, 0))
		}
		actions := []protocol.StackRequestAction{
			&protocol.AutoCraftRecipeStackRequestAction{RecipeNetworkID: keepID(t, p, blockname.UndyedShulkerBox, blockname.RedShulkerBox), NumberOfCrafts: 2},
			use(1, 1), use(4, 2),
		}
		if c.early {
			actions = append(actions, out(6), use(3, 1), out(7))
		} else {
			actions = append(actions, use(3, 1), out(6), out(7))
		}
		res := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: actions})
		if ok := res.Status == protocol.ItemStackResponseStatusOK; ok != c.ok {
			t.Errorf("%s: status %d", name, res.Status)
		}
		if !c.ok && (m[1].Empty() || m[3].Empty() || !m[6].Empty()) {
			t.Errorf("%s: refused, but items moved", name)
		}
		if c.ok && (m[6].Tag == nil || m[7].Tag == nil || !m[1].Empty() || !m[3].Empty()) {
			t.Errorf("%s: boxes lost their contents: %+v %+v", name, m[6], m[7])
		}
	}
}

// TestCrafterKeepsContents runs a crafter dyeing a filled box into the chest under it.
func TestCrafterKeepsContents(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	c, chest, at := crafterAt(t, p, d)
	onRegion(d, func(r *world.Region) {
		inv := c.Inventory(r)
		inv.SetItem(0, ItemStack{Name: blockname.UndyedShulkerBox, Count: 1}.WithTag(nbtkey.Items, []any{map[string]any{nbtkey.Name: itemname.Diamond, nbtkey.Count: uint8(5)}}))
		inv.SetItem(1, ItemStack{Name: itemname.RedDye, Count: 1})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		got := chest.Inventory(r).Item(0)
		if l, _ := got.Tag[nbtkey.Items].([]any); got.Name != blockname.RedShulkerBox || len(l) != 1 {
			t.Errorf("chest holds %+v", got)
		}
		if !c.items[0].Empty() {
			t.Errorf("the old box is still there: %+v", c.items[0])
		}
	})
}
