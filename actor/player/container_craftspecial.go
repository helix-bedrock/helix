package player

import (
	"reflect"
	"slices"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/crafting"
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

// The tags of firework stars and rockets, as BDS saves them.
const (
	starTag = "FireworksItem"
	// StarShapeTag holds an explosion's StarShape.
	StarShapeTag   = "FireworkType"
	starColoursTag = "FireworkColor"
	starFadeTag    = "FireworkFade"
	starTrailTag   = "FireworkTrail"
	starFlickerTag = "FireworkFlicker"
	// RocketTag is a rocket's own compound, and RocketExplosionsTag the list of explosions in it.
	RocketTag           = "Fireworks"
	RocketExplosionsTag = "Explosions"
	rocketFlightTag     = "Flight"
)

const (
	// rocketMaxPowder is the most gunpowder in a rocket, one a flight level.
	rocketMaxPowder = 3
	// rocketsMade is how many rockets one craft makes.
	rocketsMade = 3
	// starMaxColours is how many colours, and how many fade colours, a star keeps.
	starMaxColours = 8
)

// StarShape is the shape of a firework star's explosion, as BDS saves it.
type StarShape uint8

// The shapes: a star without an item for its shape is a small ball.
const (
	// StarSmallBall is a small ball.
	StarSmallBall StarShape = iota
	// StarLargeBall is a large ball, made with a fire charge.
	StarLargeBall
	// StarStar is a star, made with a gold nugget.
	StarStar
	// StarCreeper is a creeper's face, made with any mob head.
	StarCreeper
	// StarBurst is a burst, made with a feather.
	StarBurst
)

// starShapeOf is the shape an item gives a star, if it gives one: any mob head makes the
// creeper face.
func starShapeOf(name string) (StarShape, bool) {
	switch name {
	case itemname.FireCharge:
		return StarLargeBall, true
	case itemname.GoldNugget:
		return StarStar, true
	case itemname.Feather:
		return StarBurst, true
	}
	if _, head := skullTypes[name]; head {
		return StarCreeper, true
	}
	return StarSmallBall, false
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
		rockets := fireworkRocket(uint8(g.powder), g.stars...) //nolint:gosec // at most rocketMaxPowder
		rockets.Count = rocketsMade
		return []ItemStack{rockets}
	case g.powder == 1 && g.paper == 0 && len(g.stars) == 0 && len(g.dyes) > 0:
		return []ItemStack{fireworkStar(g.shape, g.dyes, nil, g.trail, g.flicker)}
	case g.powder == 0 && g.paper == 0 && len(g.stars) == 1 && len(g.dyes) > 0 && added == 0:
		old, isStar := g.stars[0].Tag[starTag].(map[string]any)
		colours := byteArray(old[starColoursTag])
		if !isStar || len(colours) == 0 {
			return nil
		}
		shape, _ := old[StarShapeTag].(uint8)
		trail, _ := old[starTrailTag].(uint8)
		flicker, _ := old[starFlickerTag].(uint8)
		return []ItemStack{fireworkStar(StarShape(shape), colours, g.dyes, trail != 0, flicker != 0)}
	}
	return nil
}

// fireworkRocket is one rocket that flies for flight gunpowder with the explosions of the stars.
func fireworkRocket(flight uint8, stars ...ItemStack) ItemStack {
	explosions := make([]any, 0, len(stars))
	for _, star := range stars {
		if e, isStar := star.Tag[starTag].(map[string]any); isStar {
			explosions = append(explosions, e)
		}
	}
	return ItemStack{Name: itemname.FireworkRocket, Count: 1, Tag: map[string]any{
		RocketTag: map[string]any{RocketExplosionsTag: explosions, rocketFlightTag: flight},
	}}
}

// fireworkStar is a star with its explosion, showing the mix of its colours.
func fireworkStar(shape StarShape, colours, fade []byte, trail, flicker bool) ItemStack {
	flag := func(on bool) uint8 {
		if on {
			return 1
		}
		return 0
	}
	colours, fade = colours[:min(len(colours), starMaxColours)], fade[:min(len(fade), starMaxColours)]
	return ItemStack{Name: itemname.FireworkStar, Meta: int16(colours[0]), Count: 1, Tag: map[string]any{
		starTag: map[string]any{
			StarShapeTag: uint8(shape), starColoursTag: nbtBytes(colours), starFadeTag: nbtBytes(fade),
			starTrailTag: flag(trail), starFlickerTag: flag(flicker),
		},
		customColorTag: int32(mixColours(colours)), //nolint:gosec // ARGB bits
	}}
}

// mixColours is the average of dye colours as ARGB, each channel cut down to a whole step.
func mixColours(dyes []byte) uint32 {
	var sum [3]uint32
	for _, d := range dyes {
		rgb := cauldronDyeColours[d&colorMask]
		sum[0], sum[1], sum[2] = sum[0]+rgb>>16&0xFF, sum[1]+rgb>>8&0xFF, sum[2]+rgb&0xFF
	}
	n := uint32(len(dyes)) //nolint:gosec // at most starMaxColours
	return 0xFF000000 | sum[0]/n<<16 | sum[1]/n<<8 | sum[2]/n
}

// nbtBytes is b as the array NBT writes as a byte array.
func nbtBytes(b []byte) any {
	a := reflect.New(reflect.ArrayOf(len(b), reflect.TypeFor[byte]())).Elem()
	reflect.Copy(a, reflect.ValueOf(b))
	return a.Interface()
}

// byteArray reads a byte array out of a tag, nil if v is none.
func byteArray(v any) []byte {
	a := reflect.ValueOf(v)
	if !a.IsValid() || (a.Kind() != reflect.Array && a.Kind() != reflect.Slice) || a.Type().Elem().Kind() != reflect.Uint8 {
		return nil
	}
	out := make([]byte, a.Len())
	reflect.Copy(reflect.ValueOf(out), a)
	return out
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
		if l, _ := it.Tag[bannerPatternsTag].([]any); len(l) != 0 {
			slot = &patterned
		}
		if !defaultBanner(it) || !slot.Empty() {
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
	var banner, dye, item ItemStack
	dyes, items := 0, 0
	cells := make([]byte, len(grid))
	for i, it := range grid {
		cells[i] = bannerShapeEmpty
		if it.Empty() {
			continue
		}
		if it.Name == itemname.Banner {
			if !defaultBanner(it) || !banner.Empty() {
				return nil
			}
			banner = it
			continue
		}
		if _, isDye := t.Dyes[it.Name]; !isDye {
			item = it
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
	if old, _ := banner.Tag[bannerPatternsTag].([]any); banner.Empty() || dyes == 0 || len(old) >= t.MaxPatterns {
		return nil
	}
	at := slices.IndexFunc(t.Patterns, func(pat BannerPattern) bool {
		if items != 0 {
			return items == 1 && dyes == 1 && pat.Ingredient == item.Name
		}
		return pat.Shape != "" && pat.Shape == string(cells)
	})
	if at < 0 {
		return nil
	}
	return []ItemStack{withPattern(banner, t.Patterns[at].ID, t.Dyes[dye.Name])}
}

// The cells of a banner pattern's shape.
const (
	bannerShapeEmpty = ' '
	bannerShapeDye   = '#'
)

// bookMaxGeneration is the generation of a written book that can no longer be copied.
const bookMaxGeneration = 2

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
	generation, _ := tagInt(book.Tag, bookGenerationTag)
	if book.Empty() || blank == 0 || generation >= bookMaxGeneration {
		return nil
	}
	book.Count = 1
	copies := withTag(ItemStack{Name: itemname.WrittenBook, Count: blank, Tag: book.Tag}, bookGenerationTag, generation+1)
	return []ItemStack{copies, book}
}
