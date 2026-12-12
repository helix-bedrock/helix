package loot

import (
	"strings"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// oldNames are the old item names vanilla's loot tables still use, by their current names,
// as BDS 1.26.60's item alias table maps them (looked up in lower case). minecraft:chain is
// not in that table; it is the iron chain's name from before it was renamed.
var oldNames = map[string]string{
	"minecraft:fish":              "minecraft:cod",
	"minecraft:cooked_fish":       itemname.CookedCod,
	"minecraft:clownfish":         itemname.TropicalFish,
	"minecraft:muttonraw":         itemname.Mutton,
	"minecraft:muttoncooked":      itemname.CookedMutton,
	"minecraft:appleenchanted":    itemname.EnchantedGoldenApple,
	"minecraft:fireball":          itemname.FireCharge,
	"minecraft:speckled_melon":    itemname.GlisteringMelonSlice,
	"minecraft:netherstar":        itemname.NetherStar,
	"minecraft:totem":             itemname.TotemOfUndying,
	"minecraft:map":               itemname.FilledMap,
	"minecraft:sign":              itemname.OakSign,
	"minecraft:chain":             blockname.IronChain,
	"minecraft:horsearmorleather": itemname.LeatherHorseArmor,
	"minecraft:horsearmoriron":    itemname.IronHorseArmor,
	"minecraft:horsearmorgold":    itemname.GoldenHorseArmor,
	"minecraft:horsearmordiamond": itemname.DiamondHorseArmor,
	"minecraft:record_11":         itemname.MusicDisc11,
	"minecraft:record_13":         itemname.MusicDisc13,
	"minecraft:record_blocks":     itemname.MusicDiscBlocks,
	"minecraft:record_cat":        itemname.MusicDiscCat,
	"minecraft:record_chirp":      itemname.MusicDiscChirp,
	"minecraft:record_far":        itemname.MusicDiscFar,
	"minecraft:record_mall":       itemname.MusicDiscMall,
	"minecraft:record_mellohi":    itemname.MusicDiscMellohi,
	"minecraft:record_otherside":  itemname.MusicDiscOtherside,
	"minecraft:record_pigstep":    itemname.MusicDiscPigstep,
	"minecraft:record_stal":       itemname.MusicDiscStal,
	"minecraft:record_strad":      itemname.MusicDiscStrad,
	"minecraft:record_wait":       itemname.MusicDiscWait,
	"minecraft:record_ward":       itemname.MusicDiscWard,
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
