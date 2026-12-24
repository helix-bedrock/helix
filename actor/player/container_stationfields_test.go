package player

import (
	"maps"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestStationsKeepFields works items that carry data Helix does not know and the two adventure lists at each station
// that gives the item itself back changed: all of it is still there. A netherite upgrade makes a new item, which in the
// game takes the data only.
func TestStationsKeepFields(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	const unknown = "from_a_newer_version"
	marked := func(s ItemStack, more map[string]any) ItemStack {
		s.Count, s.Tag = 1, map[string]any{unknown: map[string]any{unknown: int32(7)}}
		maps.Copy(s.Tag, more)
		return s.WithCanPlaceOn([]string{blockname.Dirt}).WithCanDestroy([]string{blockname.Sand})
	}
	worn := map[string]any{nbtkey.Damage: int32(100)}
	pickaxe := marked(ItemStack{Name: itemname.DiamondPickaxe}, worn)
	plain := ItemStack{Name: itemname.DiamondPickaxe, Count: 1, Tag: maps.Clone(worn)}
	chestplate := marked(ItemStack{Name: itemname.DiamondChestplate}, nil)
	enchanted := pickaxe.WithEnchant(item.EnchantEfficiency, 1)
	banner := marked(ItemStack{Name: itemname.Banner}, nil)
	filled := marked(ItemStack{Name: itemname.FilledMap}, nil)
	runIn(t, d, func(*world.Region) {
		trimmed, _ := p.trimmed(ItemStack{Name: itemname.CoastArmorTrimSmithingTemplate, Count: 1}, chestplate, ItemStack{Name: itemname.Diamond, Count: 1})
		for name, got := range map[string]ItemStack{
			"anvil, renamed":        vanillaAnvil(p, pickaxe, ItemStack{}, "a name").Result,
			"anvil, material":       vanillaAnvil(p, pickaxe, ItemStack{Name: itemname.Diamond, Count: 1}, "").Result,
			"anvil, two of a kind":  vanillaAnvil(p, pickaxe, plain, "").Result,
			"grindstone, one":       vanillaGrindstone(p, enchanted, ItemStack{}).Result,
			"grindstone, two":       vanillaGrindstone(p, pickaxe, plain).Result,
			"smithing table, trim":  trimmed,
			"loom":                  banner.WithPattern("bo", 1),
			"cartography table map": mapResult(filled),
		} {
			if got.Empty() {
				t.Errorf("%s: nothing made", name)
				continue
			}
			if got.Tag[unknown] == nil || !slices.Equal(got.CanPlaceOn(), pickaxe.CanPlaceOn()) || !slices.Equal(got.CanDestroy(), pickaxe.CanDestroy()) {
				t.Errorf("%s: %v placed on %v, breaks %v", name, got.Tag, got.CanPlaceOn(), got.CanDestroy())
			}
		}
	})
}
