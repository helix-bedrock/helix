package loot

import "strings"

// oldNames are the old item names vanilla's loot tables still use, by their current names,
// as BDS 1.26.60's item alias table maps them (looked up in lower case). minecraft:chain is
// not in that table; it is the iron chain's name from before it was renamed.
var oldNames = map[string]string{
	"minecraft:fish":              "minecraft:cod",
	"minecraft:cooked_fish":       "minecraft:cooked_cod",
	"minecraft:clownfish":         "minecraft:tropical_fish",
	"minecraft:muttonraw":         "minecraft:mutton",
	"minecraft:muttoncooked":      "minecraft:cooked_mutton",
	"minecraft:appleenchanted":    "minecraft:enchanted_golden_apple",
	"minecraft:fireball":          "minecraft:fire_charge",
	"minecraft:speckled_melon":    "minecraft:glistering_melon_slice",
	"minecraft:netherstar":        "minecraft:nether_star",
	"minecraft:totem":             "minecraft:totem_of_undying",
	"minecraft:map":               "minecraft:filled_map",
	"minecraft:sign":              "minecraft:oak_sign",
	"minecraft:chain":             "minecraft:iron_chain",
	"minecraft:horsearmorleather": "minecraft:leather_horse_armor",
	"minecraft:horsearmoriron":    "minecraft:iron_horse_armor",
	"minecraft:horsearmorgold":    "minecraft:golden_horse_armor",
	"minecraft:horsearmordiamond": "minecraft:diamond_horse_armor",
	"minecraft:record_11":         "minecraft:music_disc_11",
	"minecraft:record_13":         "minecraft:music_disc_13",
	"minecraft:record_blocks":     "minecraft:music_disc_blocks",
	"minecraft:record_cat":        "minecraft:music_disc_cat",
	"minecraft:record_chirp":      "minecraft:music_disc_chirp",
	"minecraft:record_far":        "minecraft:music_disc_far",
	"minecraft:record_mall":       "minecraft:music_disc_mall",
	"minecraft:record_mellohi":    "minecraft:music_disc_mellohi",
	"minecraft:record_otherside":  "minecraft:music_disc_otherside",
	"minecraft:record_pigstep":    "minecraft:music_disc_pigstep",
	"minecraft:record_stal":       "minecraft:music_disc_stal",
	"minecraft:record_strad":      "minecraft:music_disc_strad",
	"minecraft:record_wait":       "minecraft:music_disc_wait",
	"minecraft:record_ward":       "minecraft:music_disc_ward",
}

// oldNamesByData are the old names that became one item per data value, in data order as
// BDS 1.26.60 lists them.
var oldNamesByData = map[string][]string{
	"minecraft:wool": {"white_wool", "orange_wool", "magenta_wool", "light_blue_wool", "yellow_wool", "lime_wool",
		"pink_wool", "gray_wool", "light_gray_wool", "cyan_wool", "purple_wool", "blue_wool", "brown_wool",
		"green_wool", "red_wool", "black_wool"},
	"minecraft:dye": {"ink_sac", "red_dye", "green_dye", "cocoa_beans", "lapis_lazuli", "purple_dye", "cyan_dye",
		"light_gray_dye", "gray_dye", "pink_dye", "lime_dye", "yellow_dye", "light_blue_dye", "magenta_dye",
		"orange_dye", "bone_meal", "black_dye", "brown_dye", "blue_dye", "white_dye"},
	"minecraft:skull": {"skeleton_skull", "wither_skeleton_skull", "zombie_head", "player_head", "creeper_head",
		"dragon_head", "piglin_head"},
	"minecraft:sapling": {"oak_sapling", "spruce_sapling", "birch_sapling", "jungle_sapling", "acacia_sapling",
		"dark_oak_sapling"},
	"minecraft:banner_pattern": {"flower_banner_pattern", "creeper_banner_pattern", "skull_banner_pattern",
		"mojang_banner_pattern", "field_masoned_banner_pattern", "bordure_indented_banner_pattern",
		"piglin_banner_pattern", "globe_banner_pattern", "flow_banner_pattern", "guster_banner_pattern"},
}

// rename gives a drop with an old item name its current one. A name that split by data uses
// the data up; no data, or data past the list, is the first.
func (d *Drop) rename() {
	name := strings.ToLower(d.Name)
	if now, ok := oldNames[name]; ok {
		d.Name = now
		return
	}
	split, ok := oldNamesByData[name]
	if !ok {
		return
	}
	i := int(d.Data)
	if i < 0 || i >= len(split) {
		i = 0
	}
	d.Name, d.Data = ns(split[i]), -1
}
