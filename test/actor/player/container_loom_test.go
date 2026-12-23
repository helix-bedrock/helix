package player_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// The slots of a loom in the player's UI inventory, as a client numbers them.
const (
	loomBannerSlot   = 9
	loomDyeSlot      = 10
	loomMaterialSlot = 11
)

// maxPatterns is how many patterns a banner takes at a loom.
const maxPatterns = 6

// layer is a saved pattern of a banner.
func layer(pattern string, colour int32) map[string]any {
	return map[string]any{"Pattern": pattern, "Color": colour}
}

// withPatterns is st with these patterns on it.
func withPatterns(st player.ItemStack, layers ...any) player.ItemStack {
	st.Tag = map[string]any{"Patterns": layers}
	return st
}

// patterns are the patterns on st.
func patterns(st player.ItemStack) []any { l, _ := st.Tag["Patterns"].([]any); return l }

var (
	whiteBanner = player.ItemStack{Name: itemname.Banner, Meta: 15, Count: 1}
	redDye      = player.ItemStack{Name: itemname.RedDye, Count: 2}
)

// openLoom opens a loom with these in its slots.
func openLoom(t *testing.T) *station {
	t.Helper()
	return openStation(t, blockname.Loom, nil)
}

// draw puts these in the loom and asks for the pattern as a client does.
func (s *station) draw(pattern string, banner, dye, material player.ItemStack) uint8 {
	ui := s.Player.UI()
	ui.SetItem(loomBannerSlot, banner)
	ui.SetItem(loomDyeSlot, dye)
	ui.SetItem(loomMaterialSlot, material)
	s.Player.Inventory().SetItem(emptySlot, player.ItemStack{})
	return s.ask(nil, &protocol.CraftLoomRecipeStackRequestAction{Pattern: pattern, TimesCrafted: 1},
		s.consume(1, protocol.ContainerLoomInput, loomBannerSlot), s.consume(1, protocol.ContainerLoomDye, loomDyeSlot), takeResult())
}

// TestLoom draws a border: one banner and one dye go.
func TestLoom(t *testing.T) {
	t.Parallel()
	s := openLoom(t)
	s.Run(func(*world.Region) {
		if r := s.draw("bo", whiteBanner, redDye, player.ItemStack{}); r != protocol.ItemStackResponseStatusOK {
			t.Fatalf("refused: %d", r)
		}
		got := s.Player.Inventory().Item(emptySlot)
		if got.Name != itemname.Banner || got.Meta != whiteBanner.Meta || got.Count != 1 {
			t.Fatalf("result %+v", got)
		}
		if l := patterns(got); len(l) != 1 || !reflect.DeepEqual(l[0], layer("bo", 1)) {
			t.Fatalf("patterns %+v", l)
		}
		if ui := s.Player.UI(); !ui.Item(loomBannerSlot).Empty() || ui.Item(loomDyeSlot).Count != 1 {
			t.Fatalf("slots %+v %+v", ui.Item(loomBannerSlot), ui.Item(loomDyeSlot))
		}
	})
}

// TestLoomRefuses checks what BDS's loom refuses, and that a pattern with its item goes and the item stays.
func TestLoomRefuses(t *testing.T) {
	t.Parallel()
	six := make([]any, maxPatterns)
	for i := range six {
		six[i] = layer("bo", 1)
	}
	ominous := whiteBanner
	ominous.Tag = map[string]any{player.BannerTypeTag: player.BannerOminous}
	creeper := player.ItemStack{Name: itemname.CreeperBannerPattern, Count: 1}
	s := openLoom(t)
	s.Run(func(*world.Region) {
		for _, c := range []struct {
			name                  string
			pattern               string
			banner, dye, material player.ItemStack
		}{
			{"unknown pattern", "nope", whiteBanner, redDye, player.ItemStack{}},
			{"needs its item", "cre", whiteBanner, redDye, player.ItemStack{}},
			{"wrong item", "sku", whiteBanner, redDye, creeper},
			{"item for a dye pattern", "bo", whiteBanner, redDye, creeper},
			{"ink sac is no dye", "bo", whiteBanner, player.ItemStack{Name: itemname.InkSac, Count: 1}, player.ItemStack{}},
			{"ominous", "bo", ominous, redDye, player.ItemStack{}},
			{"full", "bo", withPatterns(whiteBanner, six...), redDye, player.ItemStack{}},
		} {
			in := player.LoomInput{Pattern: c.pattern, Times: 1, Banner: c.banner, Dye: c.dye, Material: c.material}
			if got := s.HostIn.Systems().Loom(s.Player, in); !got.Empty() {
				t.Errorf("%s: made %+v", c.name, got)
			}
			if r := s.draw(c.pattern, c.banner, c.dye, c.material); r == protocol.ItemStackResponseStatusOK || s.Player.UI().Item(loomBannerSlot).Empty() {
				t.Errorf("%s: the client's request got status %d", c.name, r)
			}
		}
		if r := s.draw("cre", whiteBanner, redDye, creeper); r != protocol.ItemStackResponseStatusOK || s.Player.UI().Item(loomMaterialSlot).Count != 1 {
			t.Errorf("creeper with its item: status %d, item %+v", r, s.Player.UI().Item(loomMaterialSlot))
		}
	})
}

// shieldRecipe is the recipe a client names to put a banner on a shield.
var shieldRecipe = uuid.UUID{15: 0xc8}

// TestShieldBanner crafts a patterned banner onto a shield as a client asks for it.
func TestShieldBanner(t *testing.T) {
	t.Parallel()
	// The first two slots of a crafting table's grid.
	const shieldSlot, bannerSlot = 32, 33
	s := openStation(t, blockname.CraftingTable, nil)
	recipes := s.Host.Registry().Crafting.Packet().MultiRecipes
	i := slices.IndexFunc(recipes, func(r protocol.MultiRecipe) bool { return r.UUID == shieldRecipe })
	if i < 0 {
		t.Fatal("no recipe in CraftingData")
	}
	s.Run(func(*world.Region) {
		banner := withPatterns(player.ItemStack{Name: itemname.Banner, Meta: 1, Count: 1}, layer("bo", 15))
		ui := s.Player.UI()
		ui.SetItem(shieldSlot, damaged(itemname.Shield, 3))
		ui.SetItem(bannerSlot, banner)
		if r := s.ask(nil, &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipes[i].RecipeNetworkID, NumberOfCrafts: 1},
			&protocol.CraftResultsDeprecatedStackRequestAction{TimesCrafted: 1},
			s.consume(1, protocol.ContainerCraftingInput, shieldSlot), s.consume(1, protocol.ContainerCraftingInput, bannerSlot), takeResult()); r != protocol.ItemStackResponseStatusOK {
			t.Fatalf("refused: %d", r)
		}
		made := s.Player.Inventory().Item(emptySlot)
		if made.Name != itemname.Shield || made.Tag[nbtkey.Base] != int32(1) || made.Damage() != 3 {
			t.Fatalf("result %+v", made)
		}
		if l := patterns(made); len(l) != 1 || !reflect.DeepEqual(l[0], layer("bo", 15)) {
			t.Fatalf("patterns %+v", l)
		}
		if !ui.Item(shieldSlot).Empty() || !ui.Item(bannerSlot).Empty() {
			t.Fatal("inputs not used")
		}
		// A decorated shield takes no second banner; an ominous banner gives the illager pattern.
		decorate := s.HostIn.Systems().ShieldBanner
		if got := decorate(s.Host, []player.ItemStack{made, banner}); !got.Empty() {
			t.Error("decorated shield took a banner")
		}
		ominous := whiteBanner
		ominous.Tag = map[string]any{player.BannerTypeTag: player.BannerOminous}
		got := decorate(s.Host, []player.ItemStack{{Name: itemname.Shield, Count: 1}, ominous})
		if l := patterns(got); len(l) != 1 || l[0].(map[string]any)["Pattern"] != "ill" {
			t.Errorf("ominous %+v", got.Tag)
		}
	})
}
