package player

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// enchantPlayer is a survival player on a host with vanilla's gameplay set up.
func enchantPlayer(t *testing.T) *Player {
	t.Helper()
	p := testPlayer(t)
	craftGame(t, p, nil)
	p.rng = rand.New(rand.NewPCG(1, 2))
	return p
}

// TestMT pins BDS's generator to the standard one: the first result for seed 5489.
func TestMT(t *testing.T) {
	if got := newMT(5489).u32(); got != 3499211612 {
		t.Fatalf("first result %d", got)
	}
}

// TestDraw checks a draw is fixed by its seed, stays on the item's slot and has no
// two enchantments that exclude each other.
func TestDraw(t *testing.T) {
	g := enchantPlayer(t).s.game
	for seed := range uint32(200) {
		l := g.drawEnchants(newMT(seed), "minecraft:diamond_sword", 30, 0, false)
		again := g.drawEnchants(newMT(seed), "minecraft:diamond_sword", 30, 0, false)
		seen := map[int32]bool{}
		n := 0
		for i, list := range l.lists {
			for j, v := range list {
				n++
				if again.lists[i][j] != v {
					t.Fatalf("seed %d: draw changed", seed)
				}
				e, _ := g.enchant(v.ID)
				if e.Slots&16 == 0 && e.SecondarySlots&16 == 0 {
					t.Fatalf("seed %d: %s on a sword", seed, e.Name)
				}
				if e.Treasure {
					t.Fatalf("seed %d: treasure %s", seed, e.Name)
				}
				if e.Group != 0 && seen[e.Group] {
					t.Fatalf("seed %d: two of group %d", seed, e.Group)
				}
				seen[e.Group] = true
			}
		}
		if n == 0 {
			t.Fatalf("seed %d: nothing drawn", seed)
		}
	}
}

// TestOptionCosts pins BDS's three costs with 15 shelves: the last is always 30. No shelves never
// cost much.
func TestOptionCosts(t *testing.T) {
	for seed := range uint32(50) {
		c := optionCosts(newMT(seed), 40, enchantMaxShelves)
		if c[2] != 30 || c[0] < 1 || c[1] <= c[0] {
			t.Fatalf("seed %d: costs %v", seed, c)
		}
	}
	for seed := range uint32(2000) {
		if c := optionCosts(newMT(seed), 0, enchantMaxShelves); c[2] > 8 || c[0] < 1 {
			t.Fatalf("seed %d: no shelves cost %v", seed, c)
		}
	}
}

// TestAddRules pins the list rules: the same level goes one up, the maximum stays, and a
// group refuses.
func TestAddRules(t *testing.T) {
	g := enchantPlayer(t).s.game
	l := enchantList{slot: allSlots}
	for range 2 {
		if !g.add(&l, EnchantLevel{ID: item.EnchantSharpness, Level: 3}) {
			t.Fatal("refused")
		}
	}
	if got := l.lists[g.activationOf(item.EnchantSharpness)][0].Level; got != 4 {
		t.Fatalf("level %d", got)
	}
	if g.add(&l, EnchantLevel{ID: 10, Level: 1}) {
		t.Fatal("smite went on with sharpness")
	}
	l = enchantList{slot: allSlots}
	g.add(&l, EnchantLevel{ID: item.EnchantRiptide, Level: 1})
	if g.add(&l, EnchantLevel{ID: item.EnchantChanneling, Level: 1}) {
		t.Fatal("channeling went on with riptide")
	}
}

// TestEnchantTableEntity checks a table has BDS's block entity, kept through a load.
func TestEnchantTableEntity(t *testing.T) {
	t.Parallel()
	p, _ := apiWorld(t, func(*Setup) {})
	made := chestEntities{s: p.s}
	block, ok := p.s.reg.Blocks.StateID(blockname.EnchantingTable, map[string]any{})
	if !ok {
		t.Fatal("no table block")
	}
	be := made.New(block)
	if be == nil {
		t.Fatal("no block entity")
	}
	pos := cube.Pos{1, 2, 3}
	saved := be.SaveData(pos)
	if saved["id"] != nbtkey.BlockEntityEnchantTable || saved[enchantTableRotation] != float32(0) || saved["y"] != int32(2) {
		t.Fatalf("saved %v", saved)
	}
	saved["CustomName"] = "Mine"
	loaded, ok := made.Load(pos, saved)
	if !ok || loaded.NetworkData(pos)["CustomName"] != "Mine" {
		t.Fatalf("loaded %v %v", loaded, ok)
	}
}

// TestEnchantResultSlot checks the result may go back in the slot the craft emptied,
// however the client names it, and only in that case.
func TestEnchantResultSlot(t *testing.T) {
	t.Parallel()
	p, _ := apiWorld(t, func(*Setup) {})
	p.window.kind, p.window.open = ContainerEnchantingTable, true
	book := p.s.freshStack(ItemStack{Name: itemname.Book, Count: 1})
	p.inventory.ui[enchantInputSlot] = book
	st := &p.requests
	st.work = p.inventory
	st.current = -7
	st.work.ui[enchantInputSlot] = ItemStack{}
	slot := func(id int32) protocol.StackRequestSlotInfo {
		return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerEnchantingInput}, Slot: enchantInputSlot, StackNetworkID: id}
	}
	if _, ok := p.validate(slot(book.NetID), false); ok {
		t.Fatal("named the old stack with no craft running")
	}
	st.craft.active = true
	for _, id := range []int32{0, book.NetID, st.current} {
		if _, ok := p.validate(slot(id), false); !ok {
			t.Fatalf("refused %d", id)
		}
	}
	if _, ok := p.validate(slot(book.NetID+1000), false); ok {
		t.Fatal("took a stack that was never there")
	}
	if _, ok := p.validate(slot(book.NetID), true); ok {
		t.Fatal("took an item from an empty slot")
	}
}

// TestUIItemsAtLoad pins BDS's load: UI items go to a live player's inventory, what does
// not fit stays to be dropped, and a dead player keeps them all for the drop.
func TestUIItemsAtLoad(t *testing.T) {
	t.Parallel()
	p, _ := apiWorld(t, func(*Setup) {})
	ids := func() int32 { return p.s.stackIDs.Add(1) }
	var inv playerItems
	inv.ui[enchantInputSlot] = ItemStack{Name: itemname.Book, Count: 1}
	inv.ui[enchantLapisSlot] = ItemStack{Name: itemname.LapisLazuli, Count: 5}
	if inv.takeUIItems(p.s.reg, ids, true) || !inv.ui[enchantInputSlot].Empty() || !inv.ui[enchantLapisSlot].Empty() {
		t.Fatalf("items stayed: %+v", inv.ui[enchantInputSlot])
	}
	if inv.main[0].Name != itemname.Book || inv.main[1].Name != itemname.LapisLazuli {
		t.Fatalf("inventory %+v %+v", inv.main[0], inv.main[1])
	}
	var full playerItems
	for i := range full.main {
		full.main[i] = ItemStack{Name: "minecraft:iron_sword", Count: 1}
	}
	full.ui[enchantInputSlot] = ItemStack{Name: itemname.Book, Count: 1}
	if !full.takeUIItems(p.s.reg, ids, true) || full.ui[enchantInputSlot].Empty() {
		t.Fatal("no room, but nothing left to drop")
	}
	var dead playerItems
	dead.ui[enchantInputSlot] = ItemStack{Name: itemname.Book, Count: 1}
	if !dead.takeUIItems(p.s.reg, ids, false) || !dead.main[0].Empty() {
		t.Fatal("a dead player's item went to the inventory")
	}
}
