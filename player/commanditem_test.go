package player

import (
	"slices"
	"testing"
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
		item, _, aux := commandItem(c.name, c.data, 1)
		if got := ItemShownName(ItemStack{Name: item, Count: 1, Meta: aux}); got != c.shown {
			t.Errorf("%s %d is %s %d, shown as %q, want %q", c.name, c.data, item, aux, got, c.shown)
		}
	}
	if item, n, aux := commandItem("diamond_sword", 5, 3); item != "diamond_sword" && item != "minecraft:diamond_sword" || n != 3 || aux != 5 {
		t.Errorf("a sword's damage became %s x%d %d", item, n, aux)
	}
}

// TestOldItemNames makes an item of every old name in the item list.
func TestOldItemNames(t *testing.T) {
	h := craftTestPlayer(t, nil).s
	for _, name := range slices.Concat(oldItemNames[:], oldItemAliases[:]) {
		if it, ok := h.CommandItem(name, 1, 0); !ok {
			t.Errorf("%s is no item: %+v", name, it)
		}
	}
}

// TestEntityShownName holds the names of entities without a name tag against a running BDS.
func TestEntityShownName(t *testing.T) {
	for typ, want := range map[string]string{
		"minecraft:cow": "Cow", "minecraft:armor_stand": "Armor Stand", "minecraft:tnt": "Block of TNT",
		"minecraft:chest_minecart": "Minecart with Chest", "minecraft:evocation_illager": "Evoker",
		"minecraft:villager_v2": "Villager", "my:big_mob": "Big Mob",
	} {
		if got := entityShownName(typ); got != want {
			t.Errorf("%s is shown as %q, want %q", typ, got, want)
		}
	}
	if n := testing.AllocsPerRun(100, func() { entityShownName("minecraft:cow") }); n != 0 {
		t.Errorf("a known name takes %v allocations", n)
	}
}
