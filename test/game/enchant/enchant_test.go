package enchant_test

import (
	"cmp"
	"maps"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/enchant"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/worldgen/rand"
)

// known are enchantments by ID that only exclude their own group.
type known map[int16]enchant.Kind

func (k known) Kind(id int16) (enchant.Kind, bool) {
	e, ok := k[id]
	return e, ok
}

func (k known) Kinds() []enchant.Kind {
	return slices.SortedFunc(maps.Values(k), func(a, b enchant.Kind) int { return cmp.Compare(a.ID, b.ID) })
}

func (k known) Fits(id, _ int16, group int32) bool { return k[id].Group == 0 || k[id].Group != group }

// vanillaBook is helix-data's enchantments with BDS's rules; binding and vanishing are curses.
func vanillaBook(t *testing.T) enchant.Book {
	t.Helper()
	d, err := data.EnchantingData()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := enchant.LoadRules(d)
	if err != nil {
		t.Fatal(err)
	}
	all := known{}
	for _, v := range d.Enchantments {
		all[v.ID] = enchant.Kind{
			ID: v.ID, Frequency: v.Frequency, Slots: v.Primary, SecondarySlots: v.Secondary, Group: v.Group, Activation: v.Activation,
			MinLevel: 1, MaxLevel: v.MaxLevel, MinCost: func(level int32) int32 { return v.MinCost[0] + v.MinCost[1]*level },
			Treasure: v.Treasure, Discoverable: v.Discoverable, Curse: v.ID == item.EnchantBinding || v.ID == item.EnchantVanishing,
		}
	}
	return enchant.Book{Known: all, Rules: rules}
}

// sword is a plain diamond sword.
func sword() item.Stack { return item.Stack{Name: itemname.DiamondSword, Count: 1} }

// TestDraw checks a draw is fixed by its seed, stays on the item's slot, has no treasure and no two
// enchantments that exclude each other.
func TestDraw(t *testing.T) {
	b := vanillaBook(t)
	slot := b.Rules.Item(itemname.DiamondSword).Slot
	for seed := range uint32(200) {
		l := b.Draw(rand.NewMT(seed), itemname.DiamondSword, 30, 0, false)
		again := b.Draw(rand.NewMT(seed), itemname.DiamondSword, 30, 0, false)
		seen, n := map[int32]bool{}, 0
		for i, list := range l.Lists {
			if !slices.Equal(list, again.Lists[i]) {
				t.Fatalf("seed %d: draw changed", seed)
			}
			for _, v := range list {
				n++
				k, _ := b.Known.Kind(v.ID)
				if (k.Slots|k.SecondarySlots)&slot == 0 || k.Treasure || int32(v.Level) > k.MaxLevel {
					t.Fatalf("seed %d: %+v on a sword", seed, v)
				}
				if k.Group != 0 && seen[k.Group] {
					t.Fatalf("seed %d: two of group %d", seed, k.Group)
				}
				seen[k.Group] = true
			}
		}
		if n == 0 {
			t.Fatalf("seed %d: nothing drawn", seed)
		}
	}
	if l := b.Draw(rand.NewMT(1), itemname.Stick, 30, 0, false); l.Slot != 0 || l.Lists[0] != nil {
		t.Fatalf("a stick drew %+v", l)
	}
}

// TestCosts pins BDS's three costs with 15 shelves: the last is always 30. No shelves never cost much.
func TestCosts(t *testing.T) {
	for seed := range uint32(2000) {
		c := enchant.Costs(rand.NewMT(seed), 40, enchant.MaxShelves)
		if c[2] != 30 || c[0] < 1 || c[1] <= c[0] {
			t.Fatalf("seed %d: costs %v", seed, c)
		}
		if c := enchant.Costs(rand.NewMT(seed), 0, enchant.MaxShelves); c[2] > 8 || c[0] < 1 {
			t.Fatalf("seed %d: no shelves cost %v", seed, c)
		}
	}
}

// TestOptions checks a table's options: three, numbered, named, the same for the same seed, and none
// for an enchanted item.
func TestOptions(t *testing.T) {
	b := vanillaBook(t)
	var last uint32
	options := func() []enchant.Option {
		last = 0
		return b.Options(7, itemname.DiamondSword, enchant.MaxShelves, enchant.MaxShelves, func() uint32 { last++; return last })
	}
	got, again := options(), options()
	if len(got) != enchant.OptionCount || last != enchant.OptionCount {
		t.Fatalf("%d options, %d numbers", len(got), last)
	}
	for i, o := range got {
		if o.Name == "" || o.Name != again[i].Name || o.Cost != again[i].Cost || int(o.NetworkID) != i+1 {
			t.Fatalf("option %d: %+v, then %+v", i, o, again[i])
		}
		if pk := o.Network(); pk.RecipeNetworkID != o.NetworkID || int32(pk.Cost) != o.Cost || len(pk.Enchantments.Enchantments[0]) != len(o.Enchants[0]) {
			t.Fatalf("option %d on the wire: %+v", i, pk)
		}
	}
	if !b.Takes(sword()) || b.Takes(sword().WithEnchant(item.EnchantSharpness, 1)) || b.Takes(item.Stack{Name: itemname.Stick, Count: 1}) || b.Takes(item.Stack{}) {
		t.Fatal("wrong items have options")
	}
}

// TestApply pins the list rules: the same level goes one up, the maximum stays, a group refuses, and a
// book becomes an enchanted one.
func TestApply(t *testing.T) {
	b := vanillaBook(t)
	level := func(s item.Stack, id int16) int16 { l, _ := s.EnchantLevel(id); return l }
	sharp := b.List(sword().WithEnchant(item.EnchantSharpness, 3))
	s := b.Apply(sword().WithEnchant(item.EnchantSharpness, 3), sharp)
	if level(s, item.EnchantSharpness) != 4 {
		t.Fatalf("3 and 3 give %v", s.Enchants())
	}
	if s = b.Apply(s, sharp); level(s, item.EnchantSharpness) != 4 {
		t.Fatalf("4 and 3 give %v", s.Enchants())
	}
	if s = b.Apply(s, b.List(sword().WithEnchant(item.EnchantSmite, 1))); s.HasEnchant(item.EnchantSmite) {
		t.Fatal("smite went on with sharpness")
	}
	top := sword().WithEnchant(item.EnchantSharpness, 5)
	if s = b.Apply(top, b.List(top)); level(s, item.EnchantSharpness) != 5 {
		t.Fatalf("5 and 5 give %v", s.Enchants())
	}
	if s = b.Apply(item.Stack{Name: itemname.Book, Count: 1}, sharp); s.Name != itemname.EnchantedBook {
		t.Fatalf("a book became %s", s.Name)
	}
}

// TestCurses checks what stays through a grindstone and a crafted repair, and what is paid back.
func TestCurses(t *testing.T) {
	b := vanillaBook(t)
	cursed := sword().WithEnchant(item.EnchantSharpness, 2).WithEnchant(item.EnchantVanishing, 1)
	left, n := b.OnlyCurses(cursed, cursed, cursed)
	if n != 2 || len(left.Enchants()) != 1 || !left.HasEnchant(item.EnchantVanishing) {
		t.Fatalf("%d curses left %v", n, left.Enchants())
	}
	if s := b.AddCurses(sword(), cursed, cursed); !slices.Equal(s.Enchants(), left.Enchants()) {
		t.Fatalf("a repair has %v", s.Enchants())
	}
	k, _ := b.Known.Kind(item.EnchantSharpness)
	if got := b.Refund(cursed); got != k.MinCost(2) {
		t.Fatalf("refund %d, want %d", got, k.MinCost(2))
	}
	if plain, book := b.Weight(cursed, false), b.Weight(cursed, true); plain <= book || book <= 0 {
		t.Fatalf("worth %d, on a book %d", plain, book)
	}
}

// TestShelves checks which bookshelves reach a table, and that a block in the way stops those behind it.
func TestShelves(t *testing.T) {
	b := vanillaBook(t)
	blocked := false
	name := func(x, y, z int) string {
		switch {
		case max(x, -x, z, -z) == 2:
			return b.Rules.Bookshelf
		case blocked && x == 1 && y == 0 && z == 0:
			return blockname.Stone
		}
		return blockname.Air
	}
	// 4 sides with 2 shelves and 4 corners with 6.
	const all, side = 32, 2
	if got := b.Rules.Shelves(name); got != all {
		t.Fatalf("%d shelves, want %d", got, all)
	}
	if blocked = true; b.Rules.Shelves(name) != all-side {
		t.Fatalf("%d shelves behind a stone, want %d", b.Rules.Shelves(name), all-side)
	}
}

// TestRulesClone checks a changed copy leaves the first rules as they were.
func TestRulesClone(t *testing.T) {
	r := enchant.NewRules()
	c := r.Clone()
	c.SetItem(itemname.Stick, 1, 2)
	c.SetRepair(itemname.Stick, []string{itemname.Coal})
	c.SetPath(blockname.Stone, true)
	if r.Item(itemname.Stick).Slot != 0 || r.RepairedBy(itemname.Stick, itemname.Coal) {
		t.Fatal("the first rules changed")
	}
	if c.Item(itemname.Stick).Value != 2 || !c.RepairedBy(itemname.Stick, itemname.Coal) {
		t.Fatal("the copy did not")
	}
	c.SetItem(itemname.Stick, 0, 0)
	c.SetRepair(itemname.Stick, nil)
	if c.Item(itemname.Stick).Slot != 0 || c.RepairedBy(itemname.Stick, itemname.Coal) {
		t.Fatal("not taken out again")
	}
}
