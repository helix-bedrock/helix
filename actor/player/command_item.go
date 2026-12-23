package player

import (
	"strings"
	"sync"

	"github.com/helix-bedrock/helix/server/registry"
)

// Items as commands name them: BDS 1.26.70 still takes the names from before blocks were split
// up, and the data value that told them apart, also after the new name: "stone" 1 is granite,
// "white_wool" 1 is orange wool.

// splitItems are the old names whose first item answers to all their data values.
var splitItems = [...]string{
	"carpet", "concrete", "concrete_powder", "coral", "coral_block", "coral_fan", "coral_fan_dead",
	"double_plant", "fence", "leaves", "leaves2", "log", "log2", "monster_egg", "planks", "red_flower",
	"sapling", "shulker_box", "stained_glass", "stained_glass_pane", "stained_hardened_clay",
	"stone_block_slab", "stone_block_slab2", "stone_block_slab3", "stone_block_slab4", "stonebrick",
	"wood", "wooden_slab", "wool",
}

// oldItemNames are the old item names in BDS's Item list, both with minecraft: and without, and
// oldItemAliases those it lists only without. BDS has six more that give nothing usable in Helix
// (spawn_egg, the piston arms and three of Education Edition).
var (
	oldItemNames = [...]string{
		"banner_pattern", "boat", "carpet", "chest_boat",
		"concrete", "concrete_powder", "coral", "coral_block", "coral_fan", "coral_fan_dead", "double_plant",
		"dye", "fence", "leaves", "leaves2", "light_block", "log", "log2", "monster_egg", "planks",
		"red_flower", "sapling", "shulker_box", "skull", "stained_glass", "stained_glass_pane",
		"stained_hardened_clay", "stone_block_slab", "stone_block_slab2", "stone_block_slab3", "stone_block_slab4",
		"stonebrick", "tallgrass", "wood", "wooden_slab", "wool",
	}
	oldItemAliases = [...]string{
		"appleenchanted", "carrotonastick", "chain", "chorus_fruit_popped", "concretepowder", "darkoak_sign",
		"double_stone_slab", "double_stone_slab2", "double_stone_slab3", "double_stone_slab4", "emptymap",
		"fireball", "fireworks", "fireworkscharge", "glazedterracotta.black", "glazedterracotta.blue",
		"glazedterracotta.brown", "glazedterracotta.cyan", "glazedterracotta.gray", "glazedterracotta.green",
		"glazedterracotta.light_blue", "glazedterracotta.lime", "glazedterracotta.magenta", "glazedterracotta.orange",
		"glazedterracotta.pink", "glazedterracotta.purple", "glazedterracotta.red", "glazedterracotta.silver",
		"glazedterracotta.white", "glazedterracotta.yellow", "grass", "horsearmordiamond", "horsearmorgold",
		"horsearmoriron", "horsearmorleather", "lodestonecompass", "map", "muttoncooked", "muttonraw",
		"nametag", "netherstar", "prismarineshard", "record_11", "record_13",
		"record_5", "record_blocks", "record_bounce", "record_cat", "record_chirp", "record_creator",
		"record_creator_music_box", "record_far", "record_flurry", "record_lava_chicken", "record_mall",
		"record_mellohi", "record_otherside", "record_pigstep", "record_precipice", "record_relic",
		"record_stal", "record_strad", "record_tears", "record_wait", "record_ward", "scute", "sealantern",
		"sign", "speckled_melon", "stone_slab", "stone_slab2", "stone_slab3",
		"stone_slab4", "totem", "turtle_shell_piece", "yellow_flower",
	}
)

// oddItemData are the data values of old names that do not follow the rest.
var oddItemData = map[string]map[int16]string{
	"coral_block": {13: "dead_tube_coral_block", 14: "dead_tube_coral_block", 15: "dead_tube_coral_block"},
	"log2":        {13: "dark_oak_log"},
	"tnt":         {2: "tnt"},
	"wood":        {14: "stripped_oak_wood", 15: "stripped_oak_wood"},
}

// itemFamilies are the splitItems by the name of their first item.
var itemFamilies = sync.OnceValue(func() map[string]string {
	families := make(map[string]string, len(splitItems))
	t := oldItemTables()
	if t == nil {
		return families
	}
	for _, old := range splitItems {
		first, _ := t.items.Upgrade("minecraft:"+old, 0)
		families[strings.TrimPrefix(first, "minecraft:")] = old
	}
	return families
})

// CommandItem is NewItem with the item a command names by name and data value. Runs: anywhere.
func (s *Host) CommandItem(name string, count int, data int16) (ItemStack, bool) {
	return s.NewItem(commandItem(name, data, count))
}

// commandItem is the item and aux value a command means by a name and data value, in the order
// NewItem takes them.
func commandItem(name string, data int16, count int) (item string, n int, aux int16) {
	t := oldItemTables()
	short := strings.TrimPrefix(name, "minecraft:")
	if t == nil || strings.Contains(short, ":") {
		return name, count, data
	}
	if family, ok := itemFamilies()[short]; ok {
		short = family
	}
	if odd, ok := oddItemData[short][data]; ok {
		return "minecraft:" + odd, count, 0
	}
	switch short {
	case "leaves", "leaves2":
		// The bits above are how the leaves decay.
		data &= 3
	case "sapling":
		// The bit above is its age.
		data &= 7
	}
	full := "minecraft:" + short
	item, aux = t.items.Upgrade(full, data)
	// A value no item had is the first item.
	if first, zero := t.items.Upgrade(full, 0); item != first && aux == data && data != 0 {
		return first, count, zero
	}
	return item, count, aux
}

// ItemShownName is the name shown for an item nobody has renamed. Potions are all shown as
// their water bottle. Runs: anywhere.
func ItemShownName(s ItemStack) string { return registry.ShownItemName(s.Name, s.Meta) }
