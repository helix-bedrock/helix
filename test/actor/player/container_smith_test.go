package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// The slots of a smithing table in the player's UI inventory, as a client numbers them.
const (
	smithBaseSlot     = 51
	smithAdditionSlot = 52
	smithTemplateSlot = 53
)

// trimKey is where an item saves its armour trim, trimMaterial and trimPattern its two fields.
const trimKey, trimMaterial, trimPattern = "Trim", "Material", "Pattern"

// smithing is a player at an open smithing table.
type smithing struct{ *station }

// openSmithing opens a smithing table with an enchanted diamond sword, netherite ingots and templates in it, on a
// host with this registry, nil for vanilla's, and what register adds.
func openSmithing(t *testing.T, reg *registry.Registry, register func(*player.Setup)) smithing {
	t.Helper()
	s := smithing{openStationOf(t, blockname.SmithingTable, player.Start{Registry: reg, Register: register})}
	s.Run(func(*world.Region) {
		s.fill(player.ItemStack{Name: itemname.NetheriteUpgradeSmithingTemplate, Count: 2}, damaged(itemname.DiamondSword, 7), player.ItemStack{Name: itemname.NetheriteIngot, Count: 3})
	})
	return s
}

// fill puts these in the table's slots and takes the last result away.
func (s smithing) fill(template, base, addition player.ItemStack) {
	ui := s.Player.UI()
	ui.SetItem(smithTemplateSlot, template)
	ui.SetItem(smithBaseSlot, base)
	ui.SetItem(smithAdditionSlot, addition)
	s.Player.Inventory().SetItem(emptySlot, player.ItemStack{})
}

// one is a single item of that name.
func one(name string) player.ItemStack { return player.ItemStack{Name: name, Count: 1} }

// recipe is the network ID of the smithing recipe of that name.
func (s smithing) recipe(t *testing.T, id string) uint32 {
	t.Helper()
	for _, r := range s.Host.Registry().Crafting.Packet().SmithingTransformRecipes {
		if r.RecipeID == id {
			return r.RecipeNetworkID
		}
	}
	t.Fatalf("no smithing recipe %s", id)
	return 0
}

// smith is the client using the table with that recipe.
func (s smithing) smith(id uint32) uint8 {
	return s.ask(nil, &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: id, NumberOfCrafts: 1},
		s.consume(1, protocol.ContainerSmithingTableTemplate, smithTemplateSlot),
		s.consume(1, protocol.ContainerSmithingTableInput, smithBaseSlot),
		s.consume(1, protocol.ContainerSmithingTableMaterial, smithAdditionSlot), takeResult())
}

// made is what the client took from the table.
func (s smithing) made() player.ItemStack { return s.Player.Inventory().Item(emptySlot) }

// TestSmithing runs an upgrade: the result keeps the base's data, one of each is used.
func TestSmithing(t *testing.T) {
	t.Parallel()
	s := openSmithing(t, nil, nil)
	s.Run(func(*world.Region) {
		id := s.recipe(t, "minecraft:smithing_netherite_sword")
		if r := s.smith(id); r != protocol.ItemStackResponseStatusOK {
			t.Fatalf("refused: %d", r)
		}
		made := s.made()
		if made.Name != itemname.NetheriteSword || made.Damage() != 7 {
			t.Errorf("result %+v", made)
		}
		ui := s.Player.UI()
		if template, base, addition := ui.Item(smithTemplateSlot).Count, ui.Item(smithBaseSlot).Count, ui.Item(smithAdditionSlot).Count; template != 1 || base != 0 || addition != 2 {
			t.Errorf("slots %d %d %d", template, base, addition)
		}
	})
}

// TestSmithingAPI checks a plugin can clear, remove and change recipes while running,
// and that the table follows.
func TestSmithingAPI(t *testing.T) {
	t.Parallel()
	reg := regtest.Own(t) // its recipes change
	s := openSmithing(t, reg, nil)
	s.Run(func(*world.Region) {
		sword := "minecraft:smithing_netherite_sword"
		id := s.recipe(t, sword)

		if err := reg.EditSmithing(func(s *registry.Smithing) error {
			r, ok := s.Recipe(sword)
			if !ok || r.Result != itemname.NetheriteSword || r.Base.Name != itemname.DiamondSword {
				t.Errorf("read %+v", r)
			}
			r.Result = itemname.Apple
			return s.Set(r)
		}); err != nil {
			t.Fatal(err)
		}
		if got := s.recipe(t, sword); got != id {
			t.Errorf("changing a recipe moved its ID from %d to %d", id, got)
		}
		if r := s.smith(id); r != protocol.ItemStackResponseStatusOK || s.made().Name != itemname.Apple {
			t.Fatalf("changed recipe: status %d, item %+v", r, s.made())
		}

		var removed int
		if err := reg.EditSmithing(func(s *registry.Smithing) error {
			removed = s.RemoveFor(itemname.NetheriteAxe)
			if !s.Remove("minecraft:smithing_netherite_hoe") || s.Remove("minecraft:nothing") {
				t.Error("Remove by ID")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if removed != 1 {
			t.Errorf("RemoveFor removed %d", removed)
		}

		before := len(reg.Crafting.Packet().SmithingTransformRecipes)
		if err := reg.EditSmithing(func(s *registry.Smithing) error {
			s.Clear()
			return s.Set(registry.SmithingRecipe{ID: "x", Base: crafting.Tagged("t"), Addition: crafting.AnyVariant("a"), Result: "minecraft:nothing"})
		}); err == nil {
			t.Error("an unknown result was taken")
		}
		if got := len(reg.Crafting.Packet().SmithingTransformRecipes); got != before {
			t.Errorf("a failed edit changed the list: %d to %d", before, got)
		}

		if err := reg.EditSmithing(func(s *registry.Smithing) error {
			s.Clear()
			return s.Set(registry.SmithingRecipe{
				ID: "test:gold", Base: crafting.AnyVariant(itemname.Stick), Addition: crafting.AnyVariant(itemname.GoldIngot),
				Result: itemname.GoldenSword,
			})
		}); err != nil {
			t.Fatal(err)
		}
		pk := reg.Crafting.Packet()
		if len(pk.SmithingTransformRecipes) != 1 || len(pk.SmithingTrimRecipes) != 0 || pk.SmithingTransformRecipes[0].RecipeNetworkID == 0 {
			t.Fatalf("after clear: %d transforms, %d trims", len(pk.SmithingTransformRecipes), len(pk.SmithingTrimRecipes))
		}
		if _, ok := s.Host.Recipes().Smithing(id); ok {
			t.Error("a cleared recipe still works")
		}
		s.fill(player.ItemStack{}, player.ItemStack{}, player.ItemStack{})
		s.put(t, one(itemname.Stick), protocol.ContainerSmithingTableInput, smithBaseSlot)
		s.Player.UI().SetItem(smithBaseSlot, player.ItemStack{})
		if r := s.move(one(itemname.Apple), protocol.ContainerSmithingTableInput, smithBaseSlot); r != protocol.ItemStackResponseStatusCannotPlaceItem {
			t.Errorf("an apple in the base slot: status %d", r)
		}
	})
}

// TestSmithEvent checks a plugin can refuse or change one use of the table.
func TestSmithEvent(t *testing.T) {
	t.Parallel()
	refuse := false
	s := openSmithing(t, nil, func(setup *player.Setup) {
		if err := player.OnSmith(setup, func(e *player.SmithEvent) {
			if refuse {
				e.Cancel()
				return
			}
			e.Result.Name = itemname.Apple
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	})
	s.Run(func(*world.Region) {
		id := s.recipe(t, "minecraft:smithing_netherite_sword")
		refuse = true
		if r := s.smith(id); r != protocol.ItemStackResponseStatusInvalidCraftRequest || s.Player.UI().Item(smithBaseSlot).Empty() {
			t.Errorf("refuse: status %d", r)
		}
		refuse = false
		if r := s.smith(id); r != protocol.ItemStackResponseStatusOK || s.made().Name != itemname.Apple || !s.told(itemname.Apple) {
			t.Errorf("change: status %d, item %+v", r, s.made())
		}
	})
}

// TestSmithingClientCannotLie checks what a client may not ask the smithing table for, and that nothing changes then.
func TestSmithingClientCannotLie(t *testing.T) {
	t.Parallel()
	s := openSmithing(t, nil, nil)
	s.Run(func(*world.Region) {
		sword := s.recipe(t, "minecraft:smithing_netherite_sword")
		axe := s.recipe(t, "minecraft:smithing_netherite_axe")
		var stick uint32
		for _, r := range s.Host.Registry().Crafting.Packet().ShapedRecipes {
			if len(r.Output) == 1 && s.isItem(r.Output[0].NetworkID, itemname.Stick) {
				stick = r.RecipeNetworkID
			}
		}
		if stick == 0 {
			t.Fatal("no recipe of sticks")
		}
		craft := &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: sword, NumberOfCrafts: 1}
		for name, c := range map[string]struct {
			actions []protocol.StackRequestAction
			want    uint8
		}{
			"takes the result, uses nothing":      {[]protocol.StackRequestAction{craft, takeResult()}, protocol.ItemStackResponseStatusExpectedItemSlotNotFullyConsumed},
			"keeps the ingot":                     {[]protocol.StackRequestAction{craft, s.consume(1, protocol.ContainerSmithingTableTemplate, smithTemplateSlot), s.consume(1, protocol.ContainerSmithingTableInput, smithBaseSlot), takeResult()}, protocol.ItemStackResponseStatusExpectedItemSlotNotFullyConsumed},
			"names a recipe it has no items for":  {[]protocol.StackRequestAction{&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: axe, NumberOfCrafts: 1}}, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems},
			"names a recipe that is not smithing": {[]protocol.StackRequestAction{&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: stick, NumberOfCrafts: 1}}, protocol.ItemStackResponseStatusFailedToFindRecipeByNetId},
		} {
			if r := s.ask(nil, c.actions...); r != c.want {
				t.Errorf("%s: status %d, want %d", name, r, c.want)
			}
			if s.Player.UI().Item(smithBaseSlot).Name != itemname.DiamondSword || s.Player.UI().Item(smithAdditionSlot).Count != 3 || !s.made().Empty() {
				t.Fatalf("%s changed items", name)
			}
		}

		// Each slot takes only what the table allows, and without the template no upgrade.
		s.Player.UI().SetItem(smithTemplateSlot, player.ItemStack{})
		if r := s.move(one(itemname.Apple), protocol.ContainerSmithingTableTemplate, smithTemplateSlot); r != protocol.ItemStackResponseStatusCannotPlaceItem {
			t.Errorf("apple as a template: status %d", r)
		}
		if r := s.ask(nil, craft); r != protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems {
			t.Errorf("no template: status %d", r)
		}
	})
}

// TestArmourTrim runs every pattern and material through the trim recipe, keeps the
// armour's own data, and refuses what BDS refuses.
func TestArmourTrim(t *testing.T) {
	t.Parallel()
	s := openSmithing(t, nil, nil)
	s.Run(func(*world.Region) {
		trims := s.Host.Registry().Trims.Packet()
		if len(trims.Patterns) != 18 || len(trims.Materials) != 11 {
			t.Fatalf("%d patterns, %d materials", len(trims.Patterns), len(trims.Materials))
		}
		pk := s.Host.Registry().Crafting.Packet()
		if len(pk.SmithingTrimRecipes) != 1 {
			t.Fatalf("%d trim recipes", len(pk.SmithingTrimRecipes))
		}
		id := pk.SmithingTrimRecipes[0].RecipeNetworkID

		fill := func(template, base, addition string, tag map[string]any) {
			s.fill(one(template), player.ItemStack{Name: base, Count: 1, Tag: tag}, one(addition))
		}
		request := func() uint8 { return s.smith(id) }

		for _, pattern := range trims.Patterns {
			for _, material := range trims.Materials {
				fill(pattern.ItemName, itemname.IronChestplate, material.ItemName, map[string]any{nbtkey.Damage: int32(9)})
				if r := request(); r != protocol.ItemStackResponseStatusOK {
					t.Fatalf("%s + %s refused: %d", pattern.PatternID, material.MaterialID, r)
				}
				made := s.made()
				trim, _ := made.Tag[trimKey].(map[string]any)
				if made.Name != itemname.IronChestplate || made.Damage() != 9 || trim[trimPattern] != pattern.PatternID || trim[trimMaterial] != material.MaterialID {
					t.Fatalf("%s + %s made %+v", pattern.PatternID, material.MaterialID, made)
				}
			}
		}

		tag := func(pattern, material string) map[string]any {
			return map[string]any{trimKey: map[string]any{trimMaterial: material, trimPattern: pattern}}
		}
		wild := itemname.WildArmorTrimSmithingTemplate
		fill(wild, itemname.IronChestplate, itemname.Diamond, tag("wild", "diamond"))
		if r := request(); r != protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems {
			t.Errorf("the same trim again: status %d", r)
		}
		fill(wild, itemname.IronChestplate, itemname.GoldIngot, tag("wild", "diamond"))
		if r := request(); r != protocol.ItemStackResponseStatusOK {
			t.Errorf("a new material over an old trim: status %d", r)
		}
		fill(wild, itemname.IronSword, itemname.GoldIngot, nil)
		if r := request(); r != protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems {
			t.Errorf("trimming a sword: status %d", r)
		}
		fill(itemname.NetheriteUpgradeSmithingTemplate, itemname.IronChestplate, itemname.GoldIngot, nil)
		if r := request(); r != protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems {
			t.Errorf("a template that is no pattern: status %d", r)
		}
	})
}

// TestSmithingEveryUpgrade runs every vanilla upgrade from the server's own items.
func TestSmithingEveryUpgrade(t *testing.T) {
	t.Parallel()
	s := openSmithing(t, nil, nil)
	s.Run(func(*world.Region) {
		for _, r := range s.Host.Registry().Crafting.Packet().SmithingTransformRecipes {
			recipe, ok := s.Host.Recipes().Smithing(r.RecipeNetworkID)
			if !ok {
				t.Fatalf("%s is not in the table", r.RecipeID)
			}
			s.fill(one(recipe.Template.Name), one(recipe.Base.Name), one(recipe.Addition.Name))
			if resp := s.smith(r.RecipeNetworkID); resp != protocol.ItemStackResponseStatusOK {
				t.Errorf("%s (%s, %s, %s) refused: %d", r.RecipeID, recipe.Template.Name, recipe.Base.Name, recipe.Addition.Name, resp)
				continue
			}
			if !s.isItem(r.Result.NetworkID, s.made().Name) {
				t.Errorf("%s made %s, want item %d", r.RecipeID, s.made().Name, r.Result.NetworkID)
			}
		}
	})
}
