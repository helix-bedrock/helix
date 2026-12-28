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

// TestAddRules checks the registered enchantments are asked about each other: Sharpness refuses Smite
// by its group, and Riptide refuses Channeling by its own rule.
func TestAddRules(t *testing.T) {
	h := enchantPlayer(t).s
	for _, c := range []struct {
		name      string
		on, other int16
	}{
		{itemname.DiamondSword, item.EnchantSharpness, item.EnchantSmite},
		{itemname.Trident, item.EnchantRiptide, item.EnchantChanneling},
	} {
		s, ok := h.AddEnchant(ItemStack{Name: c.name, Count: 1}, c.on, 1)
		if !ok {
			t.Fatalf("%s refused enchantment %d", c.name, c.on)
		}
		if s, ok = h.AddEnchant(s, c.on, 1); !ok {
			t.Fatalf("enchantment %d stayed at its level", c.on)
		}
		if _, ok = h.AddEnchant(s, c.other, 1); ok {
			t.Fatalf("enchantment %d went on with %d", c.other, c.on)
		}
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
