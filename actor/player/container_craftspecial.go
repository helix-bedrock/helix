package player

import (
	"slices"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol"
)

// BDS's special recipes that no other file has: fireworks, banner copies, banner patterns and
// book copies. The UUIDs are what BDS sends them under in CraftingData. The
// research note is private.
var (
	fireworksRecipe     = uuid.UUID{15: 0x02}
	bannerCopyRecipe    = uuid.UUID{0xb5, 0xc5, 0xd1, 0x05, 0x75, 0xa2, 0x40, 0x76, 0xaf, 0x2b, 0x92, 0x3e, 0xa2, 0xbf, 0x4b, 0xf0}
	bannerPatternRecipe = uuid.UUID{0xd8, 0x1a, 0xae, 0xaf, 0xe1, 0x72, 0x44, 0x40, 0x92, 0x25, 0x86, 0x8d, 0xf0, 0x30, 0xd2, 0x7b}
	bookCopyRecipe      = uuid.UUID{0xd1, 0xca, 0x6b, 0x84, 0x33, 0x8e, 0x4f, 0x2f, 0x9c, 0x6b, 0x76, 0xcc, 0x8b, 0x4b, 0xd9, 0x8d}
)

// gridRecipe works out what a grid makes by a special recipe: one craft's results, none if
// the grid does not fit. Each filled slot is worth one item a craft.
type gridRecipe func(s *Host, grid []ItemStack) []ItemStack

// gridRecipeOf is the special recipe with a UUID, nil for one no crafting grid makes.
func gridRecipeOf(id uuid.UUID) gridRecipe {
	switch id {
	case fireworksRecipe:
		return craftFireworks
	case bannerCopyRecipe:
		return copyBanner
	case bannerPatternRecipe:
		return craftBannerPattern
	case bookCopyRecipe:
		return copyBook
	case shieldBannerRecipe:
		return func(s *Host, grid []ItemStack) []ItemStack { return oneResult(s.game.sys.ShieldBanner(s, grid)) }
	case sherdPotRecipe:
		return func(s *Host, grid []ItemStack) []ItemStack { return oneResult(s.game.sys.CraftPot(s, grid)) }
	case repairItemRecipe:
		return func(s *Host, grid []ItemStack) []ItemStack { return oneResult(s.game.sys.CraftRepair(s, grid)) }
	case mapExtendRecipe, mapCloneRecipe, mapUpgradeRecipe:
		return func(s *Host, grid []ItemStack) []ItemStack {
			made, _ := s.mapRecipeResult(id)(grid)
			return oneResult(made)
		}
	}
	return nil
}

// oneResult is what a recipe with one result makes: nothing when the result is empty.
func oneResult(made ItemStack) []ItemStack {
	if made.Empty() {
		return nil
	}
	return []ItemStack{made}
}

// craftSpecial is a craft of one of BDS's special recipes, worked out in code.
func (p *Player) craftSpecial(a *protocol.CraftRecipeStackRequestAction, recipe uuid.UUID) (uint8, []slotRef) {
	st := &p.requests
	c := &st.craft
	start, size, _, ok := p.craftGrid()
	if !ok {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	if c.active || len(c.results) != 0 {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	if a.NumberOfCrafts == 0 {
		return protocol.ItemStackResponseStatusInvalidNumCrafts, nil
	}
	grid := slices.Clone(st.work.ui[start : start+size])
	made, status := p.specialResults(a, recipe, grid)
	if status != protocol.ItemStackResponseStatusOK {
		return status, nil
	}
	c.active, c.times = true, a.NumberOfCrafts
	for i := range size {
		if s := grid[i]; !s.Empty() {
			c.slots = append(c.slots, expectedSlot{container: protocol.ContainerCraftingInput, slot: byte(start + i), item: s, left: a.NumberOfCrafts}) //nolint:gosec // slots are small
		}
	}
	for _, s := range made {
		c.results = append(c.results, craftResult{stack: s, left: int32(s.Count) * int32(a.NumberOfCrafts)})
	}
	// As at a table: the client is sent the item the server made.
	st.refresh = true
	return protocol.ItemStackResponseStatusOK, nil
}

// specialResults is what one craft of a special recipe makes from the grid, after listeners
// had their say, with the stack request status.
func (p *Player) specialResults(a *protocol.CraftRecipeStackRequestAction, recipe uuid.UUID, grid []ItemStack) ([]ItemStack, uint8) {
	var one func([]ItemStack) (ItemStack, uint8)
	switch recipe {
	case shieldBannerRecipe:
		one = p.shieldBannerResult
	case sherdPotRecipe:
		one = p.craftPotResult
	case repairItemRecipe:
		one = p.craftRepairResult
	case mapExtendRecipe, mapCloneRecipe, mapUpgradeRecipe:
		one = p.s.mapRecipeResult(recipe)
	}
	if one != nil {
		made, status := one(grid)
		return []ItemStack{made}, status
	}
	works := gridRecipeOf(recipe)
	if works == nil {
		return nil, protocol.ItemStackResponseStatusFailedToFindRecipeByNetId
	}
	made := works(p.s, grid)
	if len(made) == 0 {
		return nil, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	if g := p.s.game; g.craftEv.Has() {
		e := CraftEvent{
			Player: p, Times: a.NumberOfCrafts, Results: made,
			Recipe: &crafting.Recipe{ID: recipe.String(), NetworkID: a.RecipeNetworkID, Block: craftingTableRecipes},
		}
		g.craftEv.fire(&e)
		if e.Cancelled() {
			return nil, protocol.ItemStackResponseStatusInvalidCraftRequest
		}
		made = e.Results
	}
	if len(made) == 0 {
		return nil, protocol.ItemStackResponseStatusEmptyCraftResults
	}
	if slices.ContainsFunc(made, ItemStack.Empty) {
		return nil, protocol.ItemStackResponseStatusInvalidCraftResultItem
	}
	return made, protocol.ItemStackResponseStatusOK
}

const (
	// rocketMaxPowder is the most gunpowder in a rocket, one a flight level.
	rocketMaxPowder = 3
	// rocketsMade is how many rockets one craft makes.
	rocketsMade = 3
)

// starShapeOf is the shape an item gives a star, if it gives one: any mob head makes the
// creeper face.
func starShapeOf(name string) (StarShape, bool) {
	switch name {
	case itemname.FireCharge:
		return item.StarLargeBall, true
	case itemname.GoldNugget:
		return item.StarStar, true
	case itemname.Feather:
		return item.StarBurst, true
	}
	if _, head := skullTypes[name]; head {
		return item.StarCreeper, true
	}
	return item.StarSmallBall, false
}

// fireworkGrid is what a grid holds for the fireworks recipe.
type fireworkGrid struct {
	powder, paper, shapes, extras int
	stars                         []ItemStack
	// dyes are the dyes' colours in slot order.
	dyes           []byte
	shape          StarShape
	trail, flicker bool
}

// readFireworks sorts a grid for the fireworks recipe, false if something else is in it.
func (s *Host) readFireworks(grid []ItemStack) (g fireworkGrid, ok bool) {
	dyes := s.banners().Dyes
	for _, it := range grid {
		if it.Empty() {
			continue
		}
		dye, isDye := dyes[it.Name]
		shape, isShape := starShapeOf(it.Name)
		switch {
		case it.Name == itemname.Gunpowder:
			g.powder++
		case it.Name == itemname.FireworkStar:
			g.stars = append(g.stars, it)
		case isDye:
			g.dyes = append(g.dyes, dye)
		case it.Name == itemname.Paper:
			g.paper++
		case it.Name == itemname.GlowstoneDust:
			g.flicker = true
			g.extras++
		case it.Name == itemname.Diamond:
			g.trail = true
			g.extras++
		case isShape:
			g.shape = shape
			g.shapes++
		default:
			return g, false
		}
	}
	return g, true
}

// craftFireworks is BDS's one recipe for all fireworks: rockets from paper, up to three
// gunpowder and any stars; a star from one gunpowder, dyes, at most one item for its shape
// and glowstone or diamonds; a star with fade colours from a star and dyes.
func craftFireworks(s *Host, grid []ItemStack) []ItemStack {
	g, ok := s.readFireworks(grid)
	if !ok || g.powder > rocketMaxPowder || g.paper > 1 || g.shapes > 1 {
		return nil
	}
	added := g.shapes + g.extras
	switch {
	case g.powder > 0 && g.paper == 1 && added == 0 && len(g.dyes) == 0:
		rockets := item.NewRocket(uint8(g.powder), g.stars...) //nolint:gosec // at most rocketMaxPowder
		rockets.Count = rocketsMade
		return []ItemStack{rockets}
	case g.powder == 1 && g.paper == 0 && len(g.stars) == 0 && len(g.dyes) > 0:
		return []ItemStack{item.NewStar(g.shape, g.dyes, nil, g.trail, g.flicker)}
	case g.powder == 0 && g.paper == 0 && len(g.stars) == 1 && len(g.dyes) > 0 && added == 0:
		old, isStar := g.stars[0].Tag[item.StarTag].(map[string]any)
		colours := nbtnum.ReadBytes(old[item.StarColoursTag])
		if !isStar || len(colours) == 0 {
			return nil
		}
		shape, _ := old[item.StarShapeTag].(uint8)
		trail, _ := old[item.StarTrailTag].(uint8)
		flicker, _ := old[item.StarFlickerTag].(uint8)
		return []ItemStack{item.NewStar(StarShape(shape), colours, g.dyes, trail != 0, flicker != 0)}
	}
	return nil
}

// bannerCopies is how many banners copying one gives: the one copied and the plain one.
const bannerCopies = 2

// copyBanner is BDS's banner duplicating: one banner with patterns and one without, of the
// same colour and neither ominous, become two like the first.
func copyBanner(_ *Host, grid []ItemStack) []ItemStack {
	var patterned, plain ItemStack
	for _, it := range grid {
		if it.Empty() {
			continue
		}
		slot := &plain
		if l, _ := it.Tag[item.BannerPatternsTag].([]any); len(l) != 0 {
			slot = &patterned
		}
		if !it.NormalBanner() || !slot.Empty() {
			return nil
		}
		*slot = it
	}
	if patterned.Empty() || plain.Empty() || patterned.Meta != plain.Meta {
		return nil
	}
	patterned.Count = bannerCopies
	return []ItemStack{patterned}
}

// craftBannerPattern is BDS's banner pattern recipe: one normal banner with room for a
// pattern, and either dyes of one colour laid out in a pattern's shape or one dye and the
// pattern's item.
func craftBannerPattern(s *Host, grid []ItemStack) []ItemStack {
	t := s.banners()
	var banner, dye, material ItemStack
	dyes, items := 0, 0
	cells := make([]byte, len(grid))
	for i, it := range grid {
		cells[i] = bannerShapeEmpty
		if it.Empty() {
			continue
		}
		if it.Name == itemname.Banner {
			if !it.NormalBanner() || !banner.Empty() {
				return nil
			}
			banner = it
			continue
		}
		if _, isDye := t.Dyes[it.Name]; !isDye {
			material = it
			items++
			continue
		}
		if dyes != 0 && it.Name != dye.Name {
			return nil
		}
		dye = it
		dyes++
		cells[i] = bannerShapeDye
	}
	if old, _ := banner.Tag[item.BannerPatternsTag].([]any); banner.Empty() || dyes == 0 || len(old) >= t.MaxPatterns {
		return nil
	}
	at := slices.IndexFunc(t.Patterns, func(pat BannerPattern) bool {
		if items != 0 {
			return items == 1 && dyes == 1 && pat.Ingredient == material.Name
		}
		return pat.Shape != "" && pat.Shape == string(cells)
	})
	if at < 0 {
		return nil
	}
	return []ItemStack{banner.WithPattern(t.Patterns[at].ID, t.Dyes[dye.Name])}
}

// The cells of a banner pattern's shape.
const (
	bannerShapeEmpty = ' '
	bannerShapeDye   = '#'
)

// copyBook is BDS's book copying: one written book that may be copied and any books and
// quills give a copy for each of those, one generation on, and the book itself back.
func copyBook(_ *Host, grid []ItemStack) []ItemStack {
	var book ItemStack
	blank := uint8(0)
	for _, it := range grid {
		switch {
		case it.Empty():
		case it.Name == itemname.WrittenBook && book.Empty():
			book = it
		case it.Name == itemname.WritableBook:
			blank++
		default:
			return nil
		}
	}
	generation, _ := nbtnum.IntAt(book.Tag, item.BookGenerationTag)
	if book.Empty() || blank == 0 || generation >= item.BookMaxGeneration {
		return nil
	}
	book.Count = 1
	copies := ItemStack{Name: itemname.WrittenBook, Count: blank, Tag: book.Tag}.WithTag(item.BookGenerationTag, generation+1)
	return []ItemStack{copies, book}
}
