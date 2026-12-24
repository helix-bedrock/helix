package player

import (
	"maps"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/itemname"
)

// shieldBannerRecipe is the UUID BDS sends the recipe under in CraftingData.
var shieldBannerRecipe = uuid.UUID{15: 0xc8}

// The pattern and colour BDS draws on a shield made with an ominous banner.
const (
	ominousPattern = "ill"
	ominousColor   = 15
)

// ShieldBannerFunc is what a shield and a banner crafted together make; no item refuses
// the craft. The grid's items are read from the server's slots.
type ShieldBannerFunc func(s *Host, grid []ItemStack) ItemStack

// ShieldBannerEvent fires when a shield and banner craft has passed the ShieldBanner
// system. Cancel refuses it; changing Result changes what the player gets. Runs: owner of
// the player's entity.
type ShieldBannerEvent struct {
	Cancellable
	Player         *Player
	Shield, Banner ItemStack
	Result         ItemStack
}

// OnShieldBanner listens to players putting banners on shields.
func OnShieldBanner(s *Setup, fn func(e *ShieldBannerEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.shieldBannerEv, fn, p, opts...)
}

// shieldAndBanner finds the one shield and one banner of a grid as BDS's matches does:
// other items are not looked at, a shield already carrying a Base is refused, and so is a
// banner with more than BDS's 6 patterns.
func shieldAndBanner(grid []ItemStack) (shield, banner ItemStack, ok bool) {
	shields, banners := 0, 0
	for _, s := range grid {
		switch {
		case s.Empty():
		case s.Name == itemname.Shield:
			shields++
			if _, has := s.Tag[nbtkey.Base]; has {
				return ItemStack{}, ItemStack{}, false
			}
			shield = s
		case s.Name == itemname.Banner:
			if l, _ := s.Tag[item.BannerPatternsTag].([]any); len(l) > shieldBannerPatterns {
				return ItemStack{}, ItemStack{}, false
			}
			banners++
			banner = s
		}
	}
	return shield, banner, shields == 1 && banners == 1
}

// shieldBannerPatterns is the most patterns BDS's recipe takes from a banner.
const shieldBannerPatterns = 6

// vanillaShieldBanner is BDS's assemble: one shield keeping its data, with the banner's
// data added and its colour as Base; an ominous banner gives only the illager pattern in
// white.
func vanillaShieldBanner(_ *Host, grid []ItemStack) ItemStack {
	shield, banner, ok := shieldAndBanner(grid)
	if !ok {
		return ItemStack{}
	}
	result := shield
	result.Count = 1
	result.Tag = maps.Clone(shield.Tag)
	if result.Tag == nil {
		result.Tag = map[string]any{}
	}
	if t, _ := nbtnum.IntAt(banner.Tag, item.BannerTypeTag); t == item.BannerOminous {
		result.Tag[item.BannerPatternsTag] = []any{map[string]any{item.BannerPatternTag: ominousPattern, item.BannerColorTag: int32(ominousColor)}}
	} else {
		maps.Copy(result.Tag, banner.Tag)
	}
	result.Tag[nbtkey.Base] = int32(banner.Meta)
	return result
}

// shieldBannerResult runs the ShieldBanner system and its event for a grid, with the
// stack request status.
func (p *Player) shieldBannerResult(grid []ItemStack) (ItemStack, uint8) {
	g := p.s.game
	result := g.sys.ShieldBanner(p.s, grid)
	if result.Empty() {
		return result, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	if !g.shieldBannerEv.Has() {
		return result, protocol.ItemStackResponseStatusOK
	}
	shield, banner, _ := shieldAndBanner(grid)
	e := ShieldBannerEvent{Player: p, Shield: shield, Banner: banner, Result: result}
	g.shieldBannerEv.fire(&e)
	return specialEventResult(e.Cancelled(), e.Result)
}

// specialEventResult is the status a special recipe's event leaves: cancelled, or with
// its result taken away.
func specialEventResult(cancelled bool, result ItemStack) (ItemStack, uint8) {
	switch {
	case cancelled:
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	case result.Empty():
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftResultItem
	}
	return result, protocol.ItemStackResponseStatusOK
}
