// Package item is what is true of an item by its name alone, without a stack of it: the name
// clients show for it (and, from the same list, for entities). Item stacks are player.ItemStack.
//
// API: advanced (the tables follow Minecraft versions).
package item

import (
	"maps"
	"strings"
	"sync/atomic"
)

// The names clients show for entities and items, as a running BDS 1.26.70 puts them into the
// answers of its commands. Most follow the identifier: "minecraft:polar_bear" is "Polar Bear".

// clientEntityNames are the entity types whose shown name does not follow the type.
var clientEntityNames = map[string]string{
	"breeze_wind_charge_projectile": "Wind Charge",
	"chest_boat":                    "Boat with Chest",
	"chest_minecart":                "Minecart with Chest",
	"command_block_minecart":        "Minecart with Command Block",
	"evocation_illager":             "Evoker",
	"eye_of_ender_signal":           "Eye of Ender",
	"fireworks_rocket":              "Firework Rocket",
	"hopper_minecart":               "Minecart with Hopper",
	"npc":                           "NPC",
	"splash_potion":                 "Potion",
	"thrown_trident":                "Trident",
	"tnt":                           "Block of TNT",
	"tnt_minecart":                  "Minecart with TNT",
	"tropicalfish":                  "Tropical Fish",
	"villager_v2":                   "Villager",
	"wind_charge_projectile":        "Wind Charge",
	"wither_skull_dangerous":        "Wither Skull",
	"xp_bottle":                     "Bottle o' Enchanting",
	"xp_orb":                        "Experience Orb",
	"zombie_pigman":                 "Zombified Piglin",
	"zombie_villager_v2":            "Zombie Villager",
}

// clientItemNames are the items whose shown name does not follow the item's name, besides the
// families of itemShownName.
var clientItemNames = map[string]string{
	"acacia_chest_boat":              "Acacia Boat with Chest",
	"amethyst_block":                 "Block of Amethyst",
	"appleEnchanted":                 "Enchanted Golden Apple",
	"axolotl_bucket":                 "Bucket of Axolotl",
	"azalea_leaves_flowered":         "Flowering Azalea Leaves",
	"bamboo_block":                   "Block of Bamboo",
	"bamboo_chest_raft":              "Bamboo Raft with Chest",
	"banner":                         "Black Banner",
	"bed":                            "White Bed",
	"beef":                           "Raw Beef",
	"birch_chest_boat":               "Birch Boat with Chest",
	"border_block":                   "Border",
	"brick_block":                    "Bricks",
	"carrot_on_a_stick":              "Carrot on a Stick",
	"cherry_chest_boat":              "Cherry Boat with Chest",
	"chest_minecart":                 "Minecart with Chest",
	"chicken":                        "Raw Chicken",
	"clownfish":                      "Tropical Fish",
	"coal_block":                     "Block of Coal",
	"cod":                            "Raw Cod",
	"cod_bucket":                     "Bucket of Cod",
	"command_block_minecart":         "Minecart with Command Block",
	"cooked_beef":                    "Steak",
	"cooked_fish":                    "Cooked Cod",
	"copper_block":                   "Block of Copper",
	"creeper_banner_pattern":         "Creeper Charge Banner Pattern",
	"dark_oak_chest_boat":            "Dark Oak Boat with Chest",
	"deadbush":                       "Dead Bush",
	"deepslate_lapis_ore":            "Deepslate Lapis Lazuli Ore",
	"deprecated_purpur_block_1":      "Chiseled Purpur",
	"diamond_block":                  "Block of Diamond",
	"dirt_with_roots":                "Rooted Dirt",
	"disc_fragment_5":                "Disc Fragment",
	"dragon_breath":                  "Dragon's Breath",
	"emerald_block":                  "Block of Emerald",
	"end_brick_stairs":               "End Stone Brick Stairs",
	"end_bricks":                     "End Stone Bricks",
	"ender_eye":                      "Eye of Ender",
	"experience_bottle":              "Bottle o' Enchanting",
	"fence_gate":                     "Oak Fence Gate",
	"filled_map":                     "Map",
	"fish":                           "Raw Cod",
	"flint_and_steel":                "Flint and Steel",
	"flower_banner_pattern":          "Flower Charge Banner Pattern",
	"frame":                          "Item Frame",
	"frog_spawn":                     "Frogspawn",
	"glow_frame":                     "Glow Item Frame",
	"gold_block":                     "Block of Gold",
	"golden_rail":                    "Powered Rail",
	"grass_path":                     "Dirt Path",
	"hardened_clay":                  "Terracotta",
	"hay_block":                      "Hay Bale",
	"heart_of_the_sea":               "Heart of the Sea",
	"hopper_minecart":                "Minecart with Hopper",
	"infested_chiseled_stone_bricks": "Infested Chiseled Stone Brick",
	"infested_cracked_stone_bricks":  "Infested Cracked Stone Brick",
	"infested_mossy_stone_bricks":    "Infested Mossy Stone Brick",
	"iron_block":                     "Block of Iron",
	"jigsaw":                         "Jigsaw Block",
	"jungle_chest_boat":              "Jungle Boat with Chest",
	"lapis_block":                    "Block of Lapis Lazuli",
	"lapis_ore":                      "Lapis Lazuli Ore",
	"leather_chestplate":             "Leather Tunic",
	"leather_helmet":                 "Leather Cap",
	"leather_leggings":               "Leather Pants",
	"lily_of_the_valley":             "Lily of the Valley",
	"lingering_potion":               "Lingering Water Bottle",
	"lit_pumpkin":                    "Jack o'Lantern",
	"magma":                          "Magma Block",
	"mangrove_chest_boat":            "Mangrove Boat with Chest",
	"melon":                          "Melon Slice",
	"melon_block":                    "Melon",
	"mob_spawner":                    "Monster Spawner",
	"mojang_banner_pattern":          "Thing Banner Pattern",
	"mutton":                         "Raw Mutton",
	"muttonCooked":                   "Cooked Mutton",
	"muttonRaw":                      "Raw Mutton",
	"nether_brick":                   "Nether Bricks",
	"netherbrick":                    "Nether Brick",
	"netherite_block":                "Block of Netherite",
	"normal_stone_slab":              "Stone Slab",
	"normal_stone_stairs":            "Stone Stairs",
	"noteblock":                      "Note Block",
	"oak_chest_boat":                 "Oak Boat with Chest",
	"pale_oak_chest_boat":            "Pale Oak Boat with Chest",
	"petrified_oak_slab":             "Wooden Slab",
	"piglin_banner_pattern":          "Snout Banner Pattern",
	"poplar_chest_boat":              "Poplar Boat with Chest",
	"porkchop":                       "Raw Porkchop",
	"potion":                         "Water Bottle",
	"prismarine_bricks_stairs":       "Prismarine Brick Stairs",
	"pufferfish_bucket":              "Bucket of Pufferfish",
	"quartz":                         "Nether Quartz",
	"quartz_block":                   "Block of Quartz",
	"quartz_ore":                     "Nether Quartz Ore",
	"rabbit":                         "Raw Rabbit",
	"rabbit_foot":                    "Rabbit's Foot",
	"raw_copper_block":               "Block of Raw Copper",
	"raw_gold_block":                 "Block of Raw Gold",
	"raw_iron_block":                 "Block of Raw Iron",
	"red_nether_brick":               "Red Nether Bricks",
	"redstone":                       "Redstone Dust",
	"redstone_block":                 "Block of Redstone",
	"reeds":                          "Sugar Cane",
	"resin_block":                    "Block of Resin",
	"salmon":                         "Raw Salmon",
	"salmon_bucket":                  "Bucket of Salmon",
	"silver_glazed_terracotta":       "Light Gray Glazed Terracotta",
	"skull_banner_pattern":           "Skull Charge Banner Pattern",
	"slime":                          "Slime Block",
	"slime_ball":                     "Slimeball",
	"small_dripleaf_block":           "Small Dripleaf",
	"smooth_quartz":                  "Smooth Quartz Block",
	"snow":                           "Snow Block",
	"snow_layer":                     "Snow",
	"splash_potion":                  "Splash Water Bottle",
	"spruce_chest_boat":              "Spruce Boat with Chest",
	"stone_stairs":                   "Cobblestone Stairs",
	"stonecutter_block":              "Stonecutter",
	"stripped_bamboo_block":          "Block of Stripped Bamboo",
	"tadpole_bucket":                 "Bucket of Tadpole",
	"tnt":                            "TNT",
	"tnt_minecart":                   "Minecart with TNT",
	"totem_of_undying":               "Totem of Undying",
	"trapdoor":                       "Oak Trapdoor",
	"tropical_fish_bucket":           "Bucket of Tropical Fish",
	"turtle_helmet":                  "Turtle Shell",
	"undyed_shulker_box":             "Shulker Box",
	"vine":                           "Vines",
	"warped_fungus_on_a_stick":       "Warped Fungus on a Stick",
	"waterlily":                      "Lily Pad",
	"waxed_copper":                   "Waxed Block of Copper",
	"web":                            "Cobweb",
	"wooden_button":                  "Oak Button",
	"wooden_door":                    "Oak Door",
	"wooden_pressure_plate":          "Oak Pressure Plate",
	"writable_book":                  "Book and Quill",
}

// shownColours are the dye colours in the order beds have them; banners count them backwards.
var shownColours = [...]string{
	"White", "Orange", "Magenta", "Light Blue", "Yellow", "Lime", "Pink", "Gray",
	"Light Gray", "Cyan", "Purple", "Blue", "Brown", "Green", "Red", "Black",
}

// shownCache keeps the names worked out so far. The map in it is never changed, only swapped,
// so reading it costs nothing.
type shownCache struct {
	names atomic.Pointer[map[string]string]
}

// get is the shown name of id, worked out by of the first time.
func (c *shownCache) get(id string, of func(id string) string) string {
	old := c.names.Load()
	if old != nil {
		if name, ok := (*old)[id]; ok {
			return name
		}
	}
	next := map[string]string{}
	if old != nil {
		next = maps.Clone(*old)
	}
	name := of(id)
	next[id] = name
	// Another region may have added one in between; then this one is worked out again later.
	c.names.CompareAndSwap(old, &next)
	return name
}

// The names worked out so far.
var shownEntityCache, shownItemCache shownCache

// ShownEntityName is the name shown for an entity type without a name tag. Runs: anywhere.
func ShownEntityName(typ string) string {
	return shownEntityCache.get(typ, func(typ string) string {
		typ = strings.TrimPrefix(typ, "minecraft:")
		if name, ok := clientEntityNames[typ]; ok {
			return name
		}
		return titleCase(typ)
	})
}

// ShownName is the name shown for an item nobody has renamed, by its name and aux value. Potions
// are all shown as their water bottle. Runs: anywhere.
func ShownName(name string, aux int16) string {
	switch colour := int(aux); {
	case colour < 0 || colour >= len(shownColours):
	case name == "minecraft:bed":
		return shownColours[colour] + " Bed"
	case name == "minecraft:banner":
		return shownColours[len(shownColours)-1-colour] + " Banner"
	}
	return shownItemCache.get(name, itemShownName)
}

// itemShownName works out the shown name of an item from its name.
func itemShownName(name string) string {
	name = strings.TrimPrefix(name, "minecraft:")
	if shown, ok := clientItemNames[name]; ok {
		return shown
	}
	switch {
	case strings.HasPrefix(name, "light_block_"):
		return "Light"
	case strings.HasPrefix(name, "music_disc_"):
		return "Music Disc"
	}
	return titleCase(strings.TrimSuffix(name, "_smithing_template"))
}

// titleCase is an identifier with spaces for its underscores and every word in capitals.
func titleCase(id string) string {
	if i := strings.IndexByte(id, ':'); i >= 0 {
		id = id[i+1:]
	}
	words := strings.Split(id, "_")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
