package loot

import (
	"github.com/helix-bedrock/helix-data/identifier"
)

// Folders and names of the loot table files, as they lie in helix-data.
const (
	// vanillaRoot is the folder of the game's own files. The rest of a path names the table.
	vanillaRoot = "vanilla/"
	// tablePaths starts the path of every loot table.
	tablePaths = "loot_tables/"
	// tableRoot is the folder of every loot table.
	tableRoot = vanillaRoot + tablePaths
	// tableExt ends the name of a table's file.
	tableExt = ".json"
	// blockTables is the folder of the tables blocks drop by, each named as its block.
	blockTables = tableRoot + "blocks/"
	// chestTables is the folder of the tables of generated chests.
	chestTables = tableRoot + "chests"
	// barrelTables is the folder of the tables of the barrels of abandoned camps.
	barrelTables = tableRoot + "barrels"
	// potTables is the folder of the tables of decorated pots.
	potTables = tableRoot + "pots"
	// dispenserTables is the folder of the tables of the dispensers of trial chambers.
	dispenserTables = tableRoot + "dispensers"
	// spawnerTables is the folder of the tables of trial spawners' rewards and ominous drops.
	spawnerTables = tableRoot + "spawners"
	// equipmentTables is the folder of the tables of what ominous mobs wear.
	equipmentTables = tableRoot + "equipment"
)

// TablePath is the path of a table by its short name: "chests/simple_dungeon" is
// "loot_tables/chests/simple_dungeon.json".
func TablePath(short string) string { return tablePaths + short + tableExt }

// The tables of what shears take from a mob, which a dispenser rolls by its own rule.
const (
	// TableSheepShear is a sheep's wool.
	TableSheepShear = tablePaths + "entities/sheep_shear" + tableExt
	// TableArmadilloBrush is the scute brushed off an armadillo.
	TableArmadilloBrush = tablePaths + "entities/armadillo_brush" + tableExt
	// TableSnowGolemShear is a snow golem's pumpkin.
	TableSnowGolemShear = tablePaths + "entities/snow_golem_shear" + tableExt
	// TableBoggedShear is a bogged's mushrooms.
	TableBoggedShear = tablePaths + "entities/bogged_shear" + tableExt
	// TableMooshroomShear is a red mooshroom's mushrooms.
	TableMooshroomShear = tablePaths + "entities/mooshroom_shear" + tableExt
	// TableBrownMooshroomShear is a brown mooshroom's mushrooms.
	TableBrownMooshroomShear = tablePaths + "entities/brown_mooshroom_shear" + tableExt
)

// Path is the path of a table by a name trial spawners and vaults are given: Java's
// "minecraft:spawners/trial_chamber/key" is "loot_tables/spawners/trial_chamber/key.json", and any name
// without that namespace is the path itself.
func Path(name string) string {
	if !identifier.Vanilla(name) {
		return name
	}
	return TablePath(identifier.Short(name))
}

// Kinds of entries of a pool.
const (
	// entryItem gives an item.
	entryItem = "item"
	// entryTable rolls another table.
	entryTable = "loot_table"
)

// Functions of an entry, which change what it gives. Trades use them too. A table may write one with
// its namespace.
const (
	// FunctionSetCount gives a number of the item from a range.
	FunctionSetCount = "set_count"
	// FunctionLootingEnchant gives more of it for each level of Looting.
	FunctionLootingEnchant = "looting_enchant"
	// FunctionExplosionDecay loses each item with a chance that grows with the blast.
	FunctionExplosionDecay = "explosion_decay"
	// FunctionEnchantRandomGear enchants gear by chance, more often and higher where the area is harder.
	FunctionEnchantRandomGear = "enchant_random_gear"
	// FunctionEnchantWithLevels enchants as an enchanting table does with a number of levels from a range.
	FunctionEnchantWithLevels = "enchant_with_levels"
	// FunctionEnchantRandomly gives one enchantment drawn at random.
	FunctionEnchantRandomly = "enchant_randomly"
	// FunctionSpecificEnchants gives the enchantments listed.
	FunctionSpecificEnchants = "specific_enchants"
	// FunctionEnchantBookForTrading makes a book hold one enchantment, and prices it in a trade.
	FunctionEnchantBookForTrading = "enchant_book_for_trading"
	// FunctionRandomDye dyes leather armour with a mix of one to three dyes.
	FunctionRandomDye = "random_dye"
	// FunctionFurnaceSmelt gives what the item smelts to.
	FunctionFurnaceSmelt = "furnace_smelt"
	// FunctionSetDamage wears the item down by a part of its durability.
	FunctionSetDamage = "set_damage"
	// FunctionSetData sets the item's data value from a range.
	FunctionSetData = "set_data"
	// FunctionRandomAuxValue sets the item's data value from a range, as trades do.
	FunctionRandomAuxValue = "random_aux_value"
	// FunctionSetDataFromColorIndex sets the data value to the mob's colour.
	FunctionSetDataFromColorIndex = "set_data_from_color_index"
	// FunctionSetStewEffect gives a suspicious stew one of the listed effects.
	FunctionSetStewEffect = "set_stew_effect"
	// FunctionSetPotion makes it a potion or tipped arrow of a kind.
	FunctionSetPotion = "set_potion"
	// FunctionSetBannerDetails gives a banner its pattern.
	FunctionSetBannerDetails = "set_banner_details"
	// FunctionExplorationMap makes it a map to a structure.
	FunctionExplorationMap = "exploration_map"
	// FunctionSetOminousBottleAmplifier sets how strong an ominous bottle is.
	FunctionSetOminousBottleAmplifier = "set_ominous_bottle_amplifier"
)

// Conditions of a pool, an entry or a function.
const (
	// conditionRandomChance passes by chance.
	conditionRandomChance = "random_chance"
	// conditionRandomChanceWithLooting passes by a chance that grows with Looting.
	conditionRandomChanceWithLooting = "random_chance_with_looting"
	// conditionRandomDifficultyChance passes by a chance for each difficulty.
	conditionRandomDifficultyChance = "random_difficulty_chance"
	// conditionRandomRegionalDifficultyChance passes by a chance that grows where the area is harder.
	conditionRandomRegionalDifficultyChance = "random_regional_difficulty_chance"
	// conditionKilledByPlayer asks for a player as the killer.
	conditionKilledByPlayer = "killed_by_player"
	// conditionKilledByPlayerOrPets asks for a player or a player's pet as the killer.
	conditionKilledByPlayerOrPets = "killed_by_player_or_pets"
	// conditionKilledByEntity asks for a killer of an entity type.
	conditionKilledByEntity = "killed_by_entity"
	// conditionDamagedByEntity asks for an entity type that hit last.
	conditionDamagedByEntity = "damaged_by_entity"
	// conditionEntityKilled asks for the entity type of the one killed.
	conditionEntityKilled = "entity_killed"
	// conditionPassengerOfEntity asks for the entity type of what the mob rode.
	conditionPassengerOfEntity = "passenger_of_entity"
	// conditionIsBaby asks for a baby.
	conditionIsBaby = "is_baby"
	// conditionHasVariant asks for a variant.
	conditionHasVariant = "has_variant"
	// conditionHasMarkVariant asks for a mark variant.
	conditionHasMarkVariant = "has_mark_variant"
	// conditionEntityProperties asks for flags of the mob, such as propertyOnFire.
	conditionEntityProperties = "entity_properties"
	// conditionBoolProperty asks for an entity property that is true or false.
	conditionBoolProperty = "bool_property"
	// conditionMatchTool asks for a tool.
	conditionMatchTool = "match_tool"
	// conditionBiomeHasTag asks for a tag of the biome.
	conditionBiomeHasTag = "biome_has_tag"
)

// propertyOnFire is the flag of conditionEntityProperties for a mob that burns.
const propertyOnFire = "on_fire"

// Words a condition may write for == and !=.
const (
	// operatorEquals has the condition hold as it is.
	operatorEquals = "equals"
	// operatorNot turns the condition round.
	operatorNot = "not"
)
