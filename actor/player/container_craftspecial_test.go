package player

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// oneOfEach is one of each named item.
func oneOfEach(names ...string) []ItemStack {
	out := make([]ItemStack, len(names))
	for i, n := range names {
		if n != "" {
			out[i] = ItemStack{Name: n, Count: 1}
		}
	}
	return out
}

// TestStarsAreTheCreativeOnes crafts a star of every dye and compares it with the creative
// inventory's, which is BDS's own data.
func TestStarsAreTheCreativeOnes(t *testing.T) {
	p := craftTestPlayer(t, nil)
	stars := map[int16]ItemStack{}
	for _, c := range p.s.reg.Creative.Packet().Items {
		if it := item.FromNetwork(p.s.reg, c.Item); it.Name == itemname.FireworkStar {
			stars[it.Meta] = it
		}
	}
	if len(stars) != item.ColorMask+1 || len(p.s.banners().Dyes) < len(stars) {
		t.Fatalf("%d creative stars, %d dyes", len(stars), len(p.s.banners().Dyes))
	}
	for dye, colour := range p.s.banners().Dyes {
		got := craftFireworks(p.s, oneOfEach(itemname.Gunpowder, dye))
		if len(got) != 1 {
			t.Fatalf("%s makes %d results", dye, len(got))
		}
		if want := stars[int16(colour)]; !got[0].Same(want) {
			t.Errorf("%s:\n got %#v\nwant %#v", dye, got[0], want)
		}
	}
}

// TestFireworksRecipe checks what BDS's fireworks recipe makes and refuses.
func TestFireworksRecipe(t *testing.T) {
	p := craftTestPlayer(t, nil)
	const powder, paper, red = itemname.Gunpowder, itemname.Paper, itemname.RedDye
	star := craftFireworks(p.s, oneOfEach(powder, red, itemname.BlueDye, itemname.Diamond, itemname.GlowstoneDust, blockname.CreeperHead))
	if len(star) != 1 {
		t.Fatal("no star")
	}
	e, _ := star[0].Tag[item.StarTag].(map[string]any)
	if e[item.StarShapeTag] != uint8(item.StarCreeper) || e[item.StarTrailTag] != uint8(1) || e[item.StarFlickerTag] != uint8(1) || len(nbtnum.ReadBytes(e[item.StarColoursTag])) != 2 {
		t.Fatalf("star %+v", e)
	}
	faded := craftFireworks(p.s, append(oneOfEach(itemname.WhiteDye), star[0]))
	if len(faded) != 1 {
		t.Fatal("no faded star")
	}
	if f, _ := faded[0].Tag[item.StarTag].(map[string]any); len(nbtnum.ReadBytes(f[item.StarFadeTag])) != 1 || f[item.StarShapeTag] != uint8(item.StarCreeper) || f[item.StarTrailTag] != uint8(1) {
		t.Fatalf("faded %+v", f)
	}
	rocket := craftFireworks(p.s, append(oneOfEach(powder, powder, paper), star[0], faded[0]))
	if len(rocket) != 1 || rocket[0].Count != 3 || rocket[0].RocketExplosions() != 2 || rocket[0].Rocket()[item.RocketFlightTag] != uint8(2) {
		t.Fatalf("rocket %+v", rocket)
	}
	for name, grid := range map[string][]ItemStack{
		"four powder":    oneOfEach(powder, powder, powder, powder, paper),
		"two papers":     oneOfEach(powder, paper, paper),
		"dye in rocket":  oneOfEach(powder, paper, red),
		"no dye":         oneOfEach(powder, itemname.Diamond),
		"two shapes":     oneOfEach(powder, red, itemname.Feather, itemname.GoldNugget),
		"star too rich":  oneOfEach(powder, powder, red),
		"something else": oneOfEach(powder, paper, itemname.Stick),
		"blank star":     oneOfEach(itemname.FireworkStar, red),
		"fade and gem":   append(oneOfEach(red, itemname.Diamond), star[0]),
	} {
		if got := craftFireworks(p.s, grid); got != nil {
			t.Errorf("%s: made %+v", name, got)
		}
	}
}

// TestBannerRecipes checks copying a banner and every pattern a crafting grid draws.
func TestBannerRecipes(t *testing.T) {
	p := craftTestPlayer(t, nil)
	plain := ItemStack{Name: itemname.Banner, Meta: 1, Count: 1}
	drawn := plain.WithTag(item.BannerPatternsTag, item.PatternList([]BannerLayer{{Pattern: "bo", Color: 15}}))
	if got := copyBanner(p.s, []ItemStack{plain, drawn}); len(got) != 1 || got[0].Count != 2 || !got[0].StacksWith(drawn) {
		t.Errorf("copy %+v", got)
	}
	other := plain
	other.Meta = 2
	for name, grid := range map[string][]ItemStack{
		"two plain": {plain, plain}, "two drawn": {drawn, drawn}, "other colour": {other, drawn}, "alone": {drawn},
		"ominous": {plain, drawn.WithTag(item.BannerTypeTag, item.BannerOminous)},
	} {
		if got := copyBanner(p.s, grid); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	shapes, items := 0, 0
	for _, pat := range p.s.banners().Patterns {
		var grid []ItemStack
		switch {
		case pat.Shape != "":
			shapes++
			grid = make([]ItemStack, len(pat.Shape))
			for i, cell := range pat.Shape {
				if cell == bannerShapeDye {
					grid[i] = ItemStack{Name: itemname.RedDye, Count: 1}
				}
			}
			free := slices.IndexFunc(grid, ItemStack.Empty)
			grid[free] = drawn
		case pat.Ingredient != "":
			items++
			grid = append(oneOfEach(pat.Ingredient, itemname.RedDye), drawn)
		default:
			continue
		}
		got := craftBannerPattern(p.s, grid)
		if len(got) != 1 {
			t.Errorf("%s: not made", pat.Name)
			continue
		}
		l := p.s.banners().ReadPatterns(got[0].Tag[item.BannerPatternsTag], p.s.banners().MaxPatterns)
		if len(l) != 2 || l[1] != (BannerLayer{Pattern: pat.ID, Color: 1}) || got[0].Meta != plain.Meta {
			t.Errorf("%s: %+v", pat.Name, l)
		}
	}
	if shapes == 0 || items == 0 {
		t.Fatalf("%d shapes, %d items in the data", shapes, items)
	}
}

// craftSpecialAs asks for a special recipe as a client does, taking each result.
func craftSpecialAs(t *testing.T, p *Player, recipe uuid.UUID, times uint8, taken ...byte) uint8 {
	t.Helper()
	actions := []protocol.StackRequestAction{&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: specialRecipeID(t, p, recipe), NumberOfCrafts: times}}
	for slot := range p.inventory.ui {
		if slot >= smallGridStart && slot < smallGridStart+smallGridSize && !p.inventory.ui[slot].Empty() {
			c := consume(p, byte(slot))
			c.Count = times
			actions = append(actions, c)
		}
	}
	for i, n := range taken {
		if len(taken) > 1 {
			actions = append(actions, &protocol.CreateStackRequestAction{ResultsSlot: byte(i)})
		}
		actions = append(actions, take(n, slotInfo(containerCreatedOutput, createdOutputSlot, 0), slotInfo(containerCombined, byte(20+i), 0)))
	}
	return p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: actions}).Status
}

// TestCraftRocketsAndBooks runs both through a client's request: rockets, two crafts at once,
// and a book copy, whose original comes back.
func TestCraftRocketsAndBooks(t *testing.T) {
	p := craftTestPlayer(t, map[int]string{28: itemname.Gunpowder, 29: itemname.Paper})
	if s := craftSpecialAs(t, p, fireworksRecipe, 2, 6); s != protocol.ItemStackResponseStatusOK {
		t.Fatalf("rockets refused: %d", s)
	}
	if got := p.inventory.main[20]; got.Name != itemname.FireworkRocket || got.Count != 6 || p.inventory.ui[28].Count != 2 || p.inventory.ui[29].Count != 2 {
		t.Fatalf("got %+v, left %+v %+v", got, p.inventory.ui[28], p.inventory.ui[29])
	}
	p = craftTestPlayer(t, nil)
	book := ItemStack{Name: itemname.WrittenBook, Count: 1}.WithTag(nbtkey.Display, map[string]any{nbtkey.Name: "mine"})
	p.inventory.ui[28] = p.s.freshStack(book)
	p.inventory.ui[29] = p.s.freshStack(ItemStack{Name: itemname.WritableBook, Count: 1})
	p.inventory.ui[30] = p.s.freshStack(ItemStack{Name: itemname.WritableBook, Count: 1})
	if s := craftSpecialAs(t, p, bookCopyRecipe, 1, 2, 1); s != protocol.ItemStackResponseStatusOK {
		t.Fatalf("book refused: %d", s)
	}
	copies, original := p.inventory.main[20], p.inventory.main[21]
	if g, _ := nbtnum.IntAt(copies.Tag, item.BookGenerationTag); copies.Count != 2 || g != 1 || copies.CustomName() != "mine" {
		t.Errorf("copies %+v", copies)
	}
	if original.Count != 1 || !original.StacksWith(book) {
		t.Errorf("original %+v", original)
	}
	if got := copyBook(p.s, append(oneOfEach(itemname.WritableBook), book.WithTag(item.BookGenerationTag, int32(item.BookMaxGeneration)))); got != nil {
		t.Errorf("a copy of a copy was copied: %+v", got)
	}
}

// TestCrafterMakesRockets runs a crafter with a special recipe in it.
func TestCrafterMakesRockets(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	c, chest, at := crafterAt(t, p, d)
	onRegion(d, func(r *world.Region) {
		inv := c.Inventory(r)
		inv.SetItem(0, ItemStack{Name: itemname.Gunpowder, Count: 1})
		inv.SetItem(1, ItemStack{Name: itemname.Paper, Count: 1})
		block, _ := r.Block(at, 0)
		p.s.Dispense(r, at, block)
		if got := chest.Inventory(r).Item(0); got.Name != itemname.FireworkRocket || got.Count != rocketsMade {
			t.Errorf("chest holds %+v", got)
		}
	})
}

// TestCrafterMakesSpecials checks a crafter makes what takes code to work out, as a player's grid does: a repair, a
// decorated pot, a shield with a banner and copies of a map.
func TestCrafterMakesSpecials(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.s.maps = worldmap.NewStore(nil, p.s.log)
	c, chest, at := crafterAt(t, p, d)
	worn := func(damage int32) ItemStack {
		return ItemStack{Name: itemname.IronPickaxe, Count: 1}.WithDamage(damage)
	}
	brick := ItemStack{Name: itemname.Brick, Count: 1}
	onRegion(d, func(r *world.Region) {
		charted := ItemStack{Name: itemname.FilledMap, Count: 1}.WithTag(worldmap.TagID, p.s.maps.Create(p.s.Rand(), mcdb.Overworld, at, 0).ID())
		for name, c2 := range map[string]struct {
			grid  map[int]ItemStack
			count uint8
			check func(ItemStack) bool
		}{
			itemname.IronPickaxe:   {map[int]ItemStack{2: worn(200), 7: worn(200)}, 1, func(s ItemStack) bool { return s.Damage() > 0 && s.Damage() < 200 }},
			blockname.DecoratedPot: {map[int]ItemStack{1: brick, 3: brick, 5: brick, 7: brick}, 1, func(s ItemStack) bool { return s.Tag == nil }},
			itemname.Shield: {map[int]ItemStack{0: {Name: itemname.Shield, Count: 1}, 1: {Name: itemname.Banner, Meta: 4, Count: 1}}, 1, func(s ItemStack) bool {
				return s.Tag[nbtkey.Base] == int32(4)
			}},
			itemname.FilledMap: {map[int]ItemStack{0: charted, 1: {Name: itemname.EmptyMap, Count: 1}, 2: {Name: itemname.EmptyMap, Count: 1}}, 3, func(s ItemStack) bool {
				return worldmap.ItemID(s) == worldmap.ItemID(charted)
			}},
		} {
			inv := c.Inventory(r)
			for i := range container.CrafterSize {
				inv.SetItem(i, c2.grid[i])
			}
			chest.Inventory(r).SetItem(0, ItemStack{})
			block, _ := r.Block(at, 0)
			p.s.Dispense(r, at, block)
			if got := chest.Inventory(r).Item(0); got.Name != name || got.Count != c2.count || !c2.check(got) {
				t.Errorf("%s: chest holds %+v", name, got)
			}
			for i := range container.CrafterSize {
				if left := inv.Item(i); !left.Empty() {
					t.Errorf("%s: %+v stays in the crafter", name, left)
				}
			}
		}
	})
}

// TestStewAndArrowRecipes checks every flower's stew gives an effect when eaten, and that the arrows made with a lingering
// potion carry that potion.
func TestStewAndArrowRecipes(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	freeze(d)
	p.flush = func() {}
	if food := item.Foods(p.s.reg.Items)[itemname.SuspiciousStew]; food.OnUseAction != item.OnUseSuspiciousStew {
		t.Fatalf("a suspicious stew does %q", food.OnUseAction)
	}
	stews, arrows := 0, 0
	pk := p.s.reg.Crafting.Packet()
	ids := make([]uint32, 0, len(pk.ShapedRecipes)+len(pk.ShapelessRecipes))
	for i := range pk.ShapedRecipes {
		ids = append(ids, pk.ShapedRecipes[i].RecipeNetworkID)
	}
	for i := range pk.ShapelessRecipes {
		ids = append(ids, pk.ShapelessRecipes[i].RecipeNetworkID)
	}
	for _, id := range ids {
		r, ok := p.s.Recipes().Recipe(id)
		if !ok || len(r.Output) != 1 {
			continue
		}
		switch made := item.FromNetwork(p.s.reg, r.Output[0]); made.Name {
		case itemname.SuspiciousStew:
			stews++
			p.effects = effect.List{}
			p.SetFood(Food{Hunger: 6})
			runIn(t, d, func(*world.Region) { p.stewEffect(made) })
			if stewEffects[made.Meta].effect == EffectSaturation {
				// Works at once and is not kept.
				if p.Food().Hunger <= 6 {
					t.Errorf("%s: hunger %v", r.ID, p.Food().Hunger)
				}
				continue
			}
			if got := p.Effects(); len(got) != 1 || got[0].ID != stewEffects[made.Meta].effect || got[0].Duration != stewEffects[made.Meta].ticks {
				t.Errorf("%s: effects %+v", r.ID, got)
			}
		case itemname.Arrow:
			for _, in := range r.Ingredients() {
				if in.Name == itemname.LingeringPotion {
					arrows++
					if made.Count != 8 || int32(made.Meta) != in.Meta+1 {
						t.Errorf("%s: %d arrows of potion %d from potion %d", r.ID, made.Count, made.Meta-1, in.Meta)
					}
				}
			}
		}
	}
	if stews < len(stewEffects) || arrows < 40 {
		t.Errorf("%d stews and %d tipped arrows", stews, arrows)
	}
}
