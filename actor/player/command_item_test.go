package player

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/game/item"
)

// TestCommandItem holds the item a command means by a name and data value, and the name shown
// for it, against the answers a running BDS gave.
func TestCommandItem(t *testing.T) {
	for _, c := range []struct {
		name  string
		data  int16
		shown string
	}{
		{"stone", 0, "Stone"},
		{"stone", 1, "Granite"},
		{"stone", 2, "Polished Granite"},
		{"oak_planks", 1, "Spruce Planks"},
		{"minecraft:oak_planks", 2, "Birch Planks"},
		{"planks", 16, "Oak Planks"},
		{"white_wool", 1, "Orange Wool"},
		{"orange_wool", 1, "Orange Wool"},
		{"wool", 3, "Light Blue Wool"},
		{"leaves", 13, "Spruce Leaves"},
		{"leaves", 14, "Birch Leaves"},
		{"leaves2", 2, "Acacia Leaves"},
		{"sapling", 12, "Acacia Sapling"},
		{"coral_block", 13, "Dead Tube Coral Block"},
		{"double_plant", 6, "Sunflower"},
		{"dye", 1, "Red Dye"},
		{"bucket", 1, "Milk Bucket"},
		{"chest_boat", 7, "Bamboo Raft with Chest"},
		{"bed", 1, "Orange Bed"},
		{"banner", 1, "Red Banner"},
		{"tnt", 2, "TNT"},
		{"quartz_block", 1, "Chiseled Quartz Block"},
		{"diamond_sword", 5, "Diamond Sword"},
		{"music_disc_cat", 0, "Music Disc"},
		{"vex_armor_trim_smithing_template", 0, "Vex Armor Trim"},
	} {
		name, _, aux := item.FromCommand(c.name, c.data, 1)
		if got := ItemShownName(ItemStack{Name: name, Count: 1, Meta: aux}); got != c.shown {
			t.Errorf("%s %d is %s %d, shown as %q, want %q", c.name, c.data, name, aux, got, c.shown)
		}
	}
	if name, n, aux := item.FromCommand("diamond_sword", 5, 3); name != "diamond_sword" && name != "minecraft:diamond_sword" || n != 3 || aux != 5 {
		t.Errorf("a sword's damage became %s x%d %d", name, n, aux)
	}
}

// TestOldItemNames makes an item of every old name in the item list.
func TestOldItemNames(t *testing.T) {
	h := craftTestPlayer(t, nil).s
	names := item.CommandNames()
	if names == nil {
		t.Fatal("no old names")
	}
	for _, name := range slices.Concat(names.Listed, names.ListedShort) {
		if it, ok := h.CommandItem(name, 1, 0); !ok {
			t.Errorf("%s is no item: %+v", name, it)
		}
	}
}

// TestCommandItemDamage checks that a tool's data value is its damage, also more than it has, and that
// another item keeps its data value.
func TestCommandItemDamage(t *testing.T) {
	h := craftTestPlayer(t, nil).s
	for _, c := range []struct {
		name               string
		data, meta, damage int32
	}{
		{"diamond_sword", 100, 0, 100},
		{"diamond_sword", 5000, 0, 5000},
		{"elytra", int32(item.AnyAux), 0, 0},
		{"diamond_sword", 0, 0, 0},
		{"potion", 5, 5, 0},
	} {
		it, ok := h.CommandItem(c.name, 1, int16(c.data)) //nolint:gosec // small
		if !ok || int32(it.Meta) != c.meta || it.Damage() != c.damage || it.Data() != max(c.meta, c.damage) {
			t.Errorf("%s %d: aux %d, damage %d", c.name, c.data, it.Meta, it.Damage())
		}
	}
}

// TestHiddenItems checks that commands make the spawn eggs they do not list by their old name and data value.
func TestHiddenItems(t *testing.T) {
	h := craftTestPlayer(t, nil).s
	for data, want := range map[int16]string{51: "minecraft:npc_spawn_egg", 56: "minecraft:agent_spawn_egg"} {
		it, ok := h.CommandItem("spawn_egg", 1, data)
		if !ok || it.Name != want || it.Meta != 0 || h.MaxStack(it.Name) != 64 {
			t.Errorf("spawn_egg %d is %+v, want %s", data, it, want)
		}
		if slices.Contains(h.commandItemList(), want) {
			t.Errorf("commands list %s", want)
		}
	}
}
