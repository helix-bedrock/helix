package player_test

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// maxShelves is how many bookshelves count at an enchanting table; the third option then asks for bestLevel.
const maxShelves, bestLevel = 15, 30

// TestEditEnchantment changes a default while running.
func TestEditEnchantment(t *testing.T) {
	t.Parallel()
	host, _ := playertest.OpenHost(t, func(*player.Setup) {})
	if !host.EditEnchantment(nil, player.EnchantSharpness, func(e *player.Enchantment) { e.MaxLevel = 9 }) {
		t.Fatal("not found")
	}
	if e, _ := host.Enchantment(player.EnchantSharpness); e.MaxLevel != 9 {
		t.Fatalf("max %d", e.MaxLevel)
	}
}

// enchanting is a player at an enchanting table with every shelf.
type enchanting struct {
	*station
	// options are what the table last offered.
	options []player.EnchantOption
}

// openEnchanting opens an enchanting table with every shelf that counts for a player of that level, with what
// register adds.
func openEnchanting(t *testing.T, level int32, register func(s *player.Setup)) *enchanting {
	t.Helper()
	e := &enchanting{}
	e.station = openStation(t, blockname.EnchantingTable, func(s *player.Setup) {
		s.Systems().Bookshelves = func(*player.Player, *world.Region, cube.Pos) int32 { return maxShelves }
		if err := player.OnEnchantOptions(s, func(ev *player.EnchantOptionsEvent) { e.options = ev.Options }, player.Normal); err != nil {
			t.Fatal(err)
		}
		if register != nil {
			register(s)
		}
	})
	e.Run(func(*world.Region) { e.Player.SetLevel(level, 0) })
	return e
}

// offer puts st in the table and checks there are three options for it.
func (e *enchanting) offer(t *testing.T, st player.ItemStack) {
	t.Helper()
	e.put(t, st, protocol.ContainerEnchantingInput, enchantInputSlot)
	if len(e.options) != 3 {
		t.Fatalf("%d options for %s", len(e.options), st.Name)
	}
}

// enchant is the client's request for the option of that index, using up so much lapis.
func (e *enchanting) enchant(option int, lapis byte) uint8 {
	actions := []protocol.StackRequestAction{
		&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: e.options[option].NetworkID, NumberOfCrafts: 1},
		&protocol.CraftResultsDeprecatedStackRequestAction{TimesCrafted: 1},
		e.consume(1, protocol.ContainerEnchantingInput, enchantInputSlot),
	}
	if lapis > 0 {
		actions = append(actions, e.consume(lapis, protocol.ContainerEnchantingMaterial, enchantLapisSlot))
	}
	return e.ask(nil, append(actions, takeResult())...)
}

// left is how much lapis is in the table.
func (e *enchanting) left() byte { return e.Player.UI().Item(enchantLapisSlot).Count }

// TestEnchantAction checks what a table's option asks for and takes, and its level check.
func TestEnchantAction(t *testing.T) {
	t.Parallel()
	e := openEnchanting(t, bestLevel, nil)
	e.Run(func(*world.Region) {
		e.put(t, player.ItemStack{Name: itemname.LapisLazuli, Count: 5}, protocol.ContainerEnchantingMaterial, enchantLapisSlot)
		sword := player.ItemStack{Name: itemname.IronSword, Count: 1}
		e.offer(t, sword)
		first := e.options[2].NetworkID
		if status := e.enchant(2, 3); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("status %d", status)
		}
		if got := e.Player.Inventory().Item(emptySlot); got.Name != sword.Name || len(got.Enchants()) == 0 {
			t.Errorf("result %+v", got)
		}
		if e.Player.Level() != bestLevel-3 || e.left() != 2 || !e.Player.UI().Item(enchantInputSlot).Empty() {
			t.Errorf("level %d, %d lapis left, input %+v", e.Player.Level(), e.left(), e.Player.UI().Item(enchantInputSlot))
		}

		e.Player.UI().SetItem(enchantLapisSlot, player.ItemStack{Name: itemname.LapisLazuli, Count: 5})
		e.Player.SetLevel(1, 0)
		e.offer(t, sword)
		if e.options[2].NetworkID == first {
			t.Error("the same option as before the enchanting")
		}
		if status := e.enchant(2, 3); status != protocol.ItemStackResponseStatusInsufficientPlayerLevelToEnchant {
			t.Errorf("level 1 got status %d", status)
		}
		if e.left() != 5 || len(e.Player.UI().Item(enchantInputSlot).Enchants()) != 0 {
			t.Error("a refused enchanting changed something")
		}
	})
}

// TestEnchantSwappedItem checks options work only on the item they were made for: a
// request that swaps another item in first gets nothing.
func TestEnchantSwappedItem(t *testing.T) {
	t.Parallel()
	e := openEnchanting(t, bestLevel, nil)
	e.Run(func(*world.Region) {
		e.put(t, player.ItemStack{Name: itemname.LapisLazuli, Count: 5}, protocol.ContainerEnchantingMaterial, enchantLapisSlot)
		e.offer(t, player.ItemStack{Name: itemname.IronSword, Count: 1})
		inv := e.Player.Inventory()
		inv.SetItem(emptySlot, player.ItemStack{Name: itemname.WoodenSword, Count: 1})
		status := e.ask(nil, &protocol.SwapStackRequestAction{
			Source:      slot(protocol.ContainerHotBar, emptySlot, inv.Item(emptySlot)),
			Destination: slot(protocol.ContainerEnchantingInput, enchantInputSlot, e.Player.UI().Item(enchantInputSlot)),
		}, &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: e.options[0].NetworkID, NumberOfCrafts: 1})
		if status != protocol.ItemStackResponseStatusFailedToEnchant {
			t.Fatalf("status %d", status)
		}
	})
}

// TestEnchantBook checks a table turns a book into an enchanted book and sends it.
func TestEnchantBook(t *testing.T) {
	t.Parallel()
	e := openEnchanting(t, bestLevel, nil)
	e.Run(func(*world.Region) {
		e.put(t, player.ItemStack{Name: itemname.LapisLazuli, Count: 5}, protocol.ContainerEnchantingMaterial, enchantLapisSlot)
		e.offer(t, player.ItemStack{Name: itemname.Book, Count: 1})
		e.sent.Reset()
		if status := e.enchant(2, 3); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("status %d", status)
		}
		if got := e.Player.Inventory().Item(emptySlot); got.Name != itemname.EnchantedBook || len(got.Enchants()) == 0 {
			t.Fatalf("result %+v", got)
		}
		if !e.told(itemname.EnchantedBook) {
			t.Error("the client was not sent the book")
		}
	})
}

// TestRequire lets a plugin ask for nothing, with no lapis there, and for less than the
// client will use, which is settled after the request.
func TestRequire(t *testing.T) {
	t.Parallel()
	e := openEnchanting(t, 0, func(s *player.Setup) {
		s.Systems().EnchantRequire = func(*player.Player, player.EnchantOption, int32) player.EnchantRequirement {
			return player.EnchantRequirement{}
		}
	})
	e.Run(func(*world.Region) {
		sword := player.ItemStack{Name: itemname.IronSword, Count: 1}
		e.offer(t, sword)
		if status := e.enchant(2, 0); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("no lapis, level 0: status %d", status)
		}
		e.put(t, player.ItemStack{Name: itemname.LapisLazuli, Count: 5}, protocol.ContainerEnchantingMaterial, enchantLapisSlot)
		e.offer(t, sword)
		if status := e.enchant(2, 3); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("with lapis: status %d", status)
		}
		if e.left() != 5 || e.Player.Level() != 0 {
			t.Fatalf("%d lapis left, level %d", e.left(), e.Player.Level())
		}
	})
}

// TestLiveRules changes an item's enchant rule, and what a table takes for it, while running.
func TestLiveRules(t *testing.T) {
	t.Parallel()
	const swordSlot, value = 16, 10
	e := openEnchanting(t, bestLevel, nil)
	e.Run(func(*world.Region) {
		stick := player.ItemStack{Name: itemname.Stick, Count: 1}
		if got := e.Host.EnchantItem(stick, bestLevel, 0, false).Enchants(); len(got) != 0 {
			t.Fatalf("a stick draws %v before", got)
		}
		e.Host.SetItemEnchantable(nil, itemname.Stick, swordSlot, value)
		if len(e.Host.EnchantItem(stick, bestLevel, 0, false).Enchants()) == 0 {
			t.Fatal("a stick draws nothing")
		}
		e.offer(t, stick)
		e.Host.SetEnchantMaterial(nil, itemname.Emerald)
		e.put(t, player.ItemStack{Name: itemname.Emerald, Count: 1}, protocol.ContainerEnchantingMaterial, enchantLapisSlot)
		it := stick.WithEnchant(player.EnchantSharpness, 99)
		if it.Enchants()[0].Level != 99 || len(it.WithoutEnchant(player.EnchantSharpness).Enchants()) != 0 {
			t.Fatalf("item api: %+v", it.Enchants())
		}
	})
}

// TestRemoved checks a removed enchantment stops counting on items and in draws.
func TestRemoved(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	w.Wait(t, func(r *world.Region) bool { return w.Player.Entity().Region() == r })
	w.Run(func(*world.Region) {
		s := &station{World: w, sent: &regiontest.PacketLog{}}
		*w.In.Flush, *w.In.Unsent = func() {}, s.sent.Add
		binding := w.EnchantID(t, enchantname.Binding)
		worn := w.Player.Armour()
		worn.SetItem(0, player.ItemStack{Name: itemname.IronHelmet, Count: 1}.WithEnchant(binding, 1))
		takeOff := func() uint8 {
			a := &protocol.TakeStackRequestAction{}
			a.Count = 1
			a.Source, a.Destination = slot(protocol.ContainerArmor, 0, worn.Item(0)), slot(protocol.ContainerCursor, 0, player.ItemStack{})
			return s.ask(nil, a)
		}
		if takeOff() == protocol.ItemStackResponseStatusOK {
			t.Fatal("binding does nothing")
		}
		w.Host.RemoveEnchantment(nil, binding)
		if status := takeOff(); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("removed binding still counts: status %d", status)
		}
		w.Host.RemoveEnchantment(nil, player.EnchantSharpness)
		for range 100 {
			for _, v := range w.Host.EnchantItem(player.ItemStack{Name: itemname.DiamondSword, Count: 1}, bestLevel, 0, false).Enchants() {
				if v.ID == player.EnchantSharpness {
					t.Fatal("removed sharpness drawn")
				}
			}
		}
	})
	setup, err := player.NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.RemoveEnchantment(player.EnchantSharpness); err != nil {
		t.Fatal(err)
	}
	if _, ok := setup.Enchantment(player.EnchantSharpness); ok {
		t.Fatal("still registered")
	}
}

// TestAnvil runs BDS's paths: a material, two of one item, a book, a rename, and the
// price of earlier work.
func TestAnvil(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	w.Run(func(*world.Region) {
		p := w.Player
		p.SetLevel(bestLevel, 0)
		anvil := func(first, second player.ItemStack, name string) player.AnvilResult {
			return w.HostIn.Systems().Anvil(p, first, second, name)
		}
		out := anvil(damaged(itemname.DiamondSword, 1000), player.ItemStack{Name: itemname.Diamond, Count: 5}, "")
		// 1561/4 = 390 per diamond; 1000 takes three steps at 390, 390, 220.
		if d := out.Result.Damage(); d != 0 || out.Cost != 3 || out.SecondUsed != 3 {
			t.Fatalf("material: damage %d cost %d used %d", d, out.Cost, out.SecondUsed)
		}
		if out.Result.RepairCost() != 1 {
			t.Fatalf("material: price %d", out.Result.RepairCost())
		}

		iron, stick := player.ItemStack{Name: itemname.IronSword, Count: 1}, player.ItemStack{Name: itemname.Stick, Count: 1}
		used := damaged(itemname.IronSword, 200)
		out = anvil(used, used, "")
		// 200-250-30 = 120; repairing alone costs 2.
		if out.Result.Damage() != 120 || out.Cost != 2 {
			t.Fatalf("merge: damage %d cost %d", out.Result.Damage(), out.Cost)
		}

		book := player.ItemStack{Name: itemname.EnchantedBook, Count: 1}.WithEnchant(player.EnchantSharpness, 3)
		out = anvil(iron, book, "")
		if !hasEnchant(out.Result, player.EnchantSharpness) || out.Cost != 3 {
			t.Fatalf("book: cost %d", out.Cost)
		}

		out = anvil(stick, player.ItemStack{}, "Wand")
		if out.Result.CustomName() != "Wand" || out.Cost != 1 || out.Result.RepairCost() != 0 {
			t.Fatalf("name: %q cost %d price %d", out.Result.CustomName(), out.Cost, out.Result.RepairCost())
		}

		if out = anvil(stick, player.ItemStack{}, ""); !out.Result.Empty() {
			t.Fatal("nothing to do made a result")
		}

		dear := used.WithRepairCost(40)
		if out = anvil(dear, used, ""); !out.TooExpensive {
			t.Fatal("not too expensive")
		}
		p.SetTuning(player.TuneAnvilTooExpensive, 1000)
		if out = anvil(dear, used, ""); out.TooExpensive {
			t.Fatal("the limit did not change")
		}
		p.ClearAllTuning()
		if out = anvil(dear, player.ItemStack{}, "Old"); out.Cost != 39 {
			t.Fatalf("name only held at %d", out.Cost)
		}
	})
}

// damaged is a tool or weapon with that much damage.
func damaged(name string, damage int32) player.ItemStack {
	return player.ItemStack{Name: name, Count: 1, Tag: map[string]any{nbtkey.Damage: damage}}
}

// hasEnchant reports whether st has the enchantment.
func hasEnchant(st player.ItemStack, id int16) bool {
	for _, v := range st.Enchants() {
		if v.ID == id {
			return true
		}
	}
	return false
}

// TestGrindstone runs BDS's paths: enchantments off, curses kept and priced, a book back
// to a book, two items merged, and nothing to do.
func TestGrindstone(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	w.Run(func(*world.Region) {
		grind := func(first, second player.ItemStack) player.GrindstoneResult {
			return w.HostIn.Systems().Grindstone(w.Player, first, second)
		}
		vanishing := w.EnchantID(t, enchantname.Vanishing)
		out := grind(player.ItemStack{Name: itemname.IronSword, Count: 1}.WithEnchant(player.EnchantSharpness, 2).WithEnchant(vanishing, 1), player.ItemStack{})
		if hasEnchant(out.Result, player.EnchantSharpness) || !hasEnchant(out.Result, vanishing) || out.Result.RepairCost() != 1 || out.Experience != 12 {
			t.Fatalf("curse: %+v", out)
		}
		out = grind(player.ItemStack{Name: itemname.EnchantedBook, Count: 1}.WithEnchant(player.EnchantSharpness, 1), player.ItemStack{})
		if out.Result.Name != itemname.Book {
			t.Fatalf("book: %s", out.Result.Name)
		}
		out = grind(damaged(itemname.IronSword, 200), damaged(itemname.IronSword, 100))
		// 200-250-12 = 38.
		if out.Result.Damage() != 38 {
			t.Fatalf("merge: %d", out.Result.Damage())
		}
		if out = grind(damaged(itemname.IronSword, 5), player.ItemStack{}); !out.Result.Empty() {
			t.Fatal("plain sword made a result")
		}
	})
}

// TestAnvilNameLength checks a name over the text box's limit is refused, counted in
// characters, and that the limit can be changed.
func TestAnvilNameLength(t *testing.T) {
	t.Parallel()
	s := openStation(t, blockname.Anvil, nil)
	s.Run(func(*world.Region) {
		limit := int(s.Player.Tuning(player.TuneAnvilNameLength))
		try := func(name string) uint8 {
			t.Helper()
			s.Player.SetLevel(bestLevel, 0)
			s.Player.Inventory().SetItem(emptySlot, player.ItemStack{})
			s.Player.UI().SetItem(anvilInputSlot, player.ItemStack{Name: itemname.Stick, Count: 1})
			status := s.ask([]string{name}, &protocol.CraftRecipeOptionalStackRequestAction{}, &protocol.CraftResultsDeprecatedStackRequestAction{TimesCrafted: 1},
				s.consume(1, protocol.ContainerAnvilInput, anvilInputSlot), takeResult())
			if got := s.Player.Inventory().Item(emptySlot).CustomName(); status == protocol.ItemStackResponseStatusOK && got != name {
				t.Errorf("named %q, want %q", got, name)
			}
			return status
		}
		if status := try(strings.Repeat("é", limit)); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("at the limit: status %d", status)
		}
		long := strings.Repeat("a", limit+1)
		if status := try(long); status != protocol.ItemStackResponseStatusInvalidCraftRequest {
			t.Fatalf("over the limit: status %d", status)
		}
		s.Player.SetTuning(player.TuneAnvilNameLength, float32(limit+1))
		if status := try(long); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("limit raised: status %d", status)
		}
	})
}

// TestAnvilWear walks an anvil down BDS's steps and checks the direction stays, that a
// damaged one goes without a trace, and that creative and other blocks are left alone.
func TestAnvilWear(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	blocks, p := w.Blocks, w.Player
	at := func(name string) uint32 {
		t.Helper()
		b, ok := blocks.StateID(name, map[string]any{statename.CardinalDirection: "east"})
		if !ok {
			t.Fatalf("no state of %s", name)
		}
		return b
	}
	stone, ok := blocks.Block(blockname.Stone)
	if !ok {
		t.Fatal("no stone")
	}
	pos := cube.Pos{8, 0, 8}
	w.Run(func(r *world.Region) {
		wear := func(from uint32, want uint32) {
			t.Helper()
			r.SetBlock(pos, 0, from)
			w.HostIn.Systems().AnvilWear(p, r, pos)
			if got, _ := r.Block(pos, 0); got != want {
				t.Errorf("%s became %s, want %s", blocks.Name(from), blocks.Name(got), blocks.Name(want))
			}
		}
		p.SetTuning(player.TuneAnvilWearChance, 2)
		wear(at(blockname.Anvil), at(blockname.ChippedAnvil))
		wear(at(blockname.DeprecatedAnvil), at(blockname.ChippedAnvil))
		wear(at(blockname.ChippedAnvil), at(blockname.DamagedAnvil))
		wear(at(blockname.DamagedAnvil), blocks.Air())
		wear(stone, stone)
		p.SetTuning(player.TuneAnvilWearChance, 0)
		wear(at(blockname.Anvil), at(blockname.Anvil))
		p.SetTuning(player.TuneAnvilWearChance, 2)
		*w.In.GameMode = player.GameModeCreative
		wear(at(blockname.Anvil), at(blockname.Anvil))
	})
}

// TestBookshelves pins BDS's count on real blocks.
func TestBookshelves(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	table := cube.Pos{8, 0, 8}
	w.Run(func(r *world.Region) {
		set := func(x, y, z int, name string) { w.Set(t, r, table.Add(cube.Pos{x, y, z}), name, nil) }
		want := func(n int32, what string) {
			t.Helper()
			if got := w.HostIn.Systems().Bookshelves(w.Player, r, table); got != n {
				t.Errorf("%s: %d shelves, want %d", what, got, n)
			}
		}
		for y := range 2 {
			for z := -2; z <= 2; z++ {
				for x := -2; x <= 2; x++ {
					set(x, y, z, blockname.Air)
				}
			}
		}
		want(0, "none")
		set(1, 0, 0, blockname.Bookshelf)
		want(0, "touching the table")
		set(1, 0, 0, blockname.Air)
		set(2, 0, 0, blockname.Bookshelf)
		want(1, "one away")
		set(2, 1, 0, blockname.Bookshelf)
		want(2, "one level up")
		set(1, 1, 0, blockname.Obsidian)
		want(0, "path blocked on the upper level")
		set(1, 1, 0, blockname.Air)
		set(2, 0, 1, blockname.Bookshelf)
		want(3, "beside a corner")
		set(2, 0, 2, blockname.Bookshelf)
		want(4, "the corner")
		set(1, 0, 1, blockname.Obsidian)
		want(2, "corner path blocked")
	})
}

// TestMending pins BDS's sum: a value of 5 repairs up to 10, and half of it is used; a whole item takes nothing.
func TestMending(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	w.Run(func(*world.Region) {
		*w.In.Flush = func() {}
		w.Player.SetHeldSlot(emptySlot)
		w.Player.Inventory().SetItem(emptySlot, damaged(itemname.IronSword, 7).WithEnchant(player.EnchantMending, 1))
		if rest := w.In.Mend(5); rest != 2 || w.Player.Held().Damage() != 0 {
			t.Fatalf("rest %d damage %d", rest, w.Player.Held().Damage())
		}
		if rest := w.In.Mend(5); rest != 5 {
			t.Fatalf("a whole item still takes experience: %d of 5 left", rest)
		}
	})
}
