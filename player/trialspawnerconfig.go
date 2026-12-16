package player

import (
	"strings"

	"github.com/helix-bedrock/helix-data/entityname"
)

// Trial spawner configs: what a trial spawner spawns, how many, how fast, and what it gives
// back, as BDS 1.26.70 keeps them. A spawner holds two, one for normal and one for ominous
// runs. Saved spawners carry them as compounds; trial chamber templates name them
// ("minecraft:trial_chamber/melee/zombie/normal") and trialNamedConfig builds the named one
// from the values the trial chamber structures give.

// The default config values (BDS's constructor data).
const (
	// trialDefaultTotal is how many mobs one player's run spawns in all.
	trialDefaultTotal = 6
	// trialDefaultSimultaneous is how many of them may be alive at once for one player.
	trialDefaultSimultaneous = 2
	// trialDefaultTotalPerPlayer is added to the total for each registered player past the first.
	trialDefaultTotalPerPlayer = 2
	// trialDefaultSimultaneousPerPlayer is added to the simultaneous count for each
	// registered player past the first.
	trialDefaultSimultaneousPerPlayer = 1
	// trialDefaultCooldown is the cooldown after a run, in ticks (30 minutes).
	trialDefaultCooldown = 36000
	// trialDefaultSpawnRange is how far from the spawner, in blocks, a mob may spawn.
	trialDefaultSpawnRange = 4
	// trialDefaultTicksBetween is the ticks between two spawns (BDS's 20, not Java's 40).
	trialDefaultTicksBetween = 20
)

// The loot tables trial spawners use, as loot table paths.
const (
	// trialTableKey is the normal reward of a trial key.
	trialTableKey = "loot_tables/spawners/trial_chamber/key.json"
	// trialTableConsumables is the normal reward of consumables.
	trialTableConsumables = "loot_tables/spawners/trial_chamber/consumables.json"
	// trialTableOminousDrops is what an ominous spawner drops on its players.
	trialTableOminousDrops = "loot_tables/spawners/trial_chamber/items_to_drop_when_ominous.json"
	// trialTableOminousKey is the ominous reward of an ominous trial key.
	trialTableOminousKey = "loot_tables/spawners/ominous/trial_chamber/key.json"
	// trialTableOminousConsumables is the ominous reward of consumables.
	trialTableOminousConsumables = "loot_tables/spawners/ominous/trial_chamber/consumables.json"
	// trialTableEquipMelee is the gear an ominous melee mob wears.
	trialTableEquipMelee = "loot_tables/equipment/trial_chamber_melee.json"
	// trialTableEquipRanged is the gear an ominous ranged mob wears.
	trialTableEquipRanged = "loot_tables/equipment/trial_chamber_ranged.json"
)

// The keys of a config compound and of its lists, as BDS saves them.
const (
	trialKeyTotal                 = "total_mobs"
	trialKeySimultaneous          = "simultaneous_mobs"
	trialKeyTotalPerPlayer        = "total_mobs_added_per_player"
	trialKeySimultaneousPerPlayer = "simultaneous_mobs_added_per_player"
	trialKeyCooldown              = "target_cooldown_length"
	trialKeySpawnRange            = "spawn_range"
	trialKeyTicksBetween          = "ticks_between_spawn"
	trialKeyPotentials            = "spawn_potentials"
	trialKeyEject                 = "loot_tables_to_eject"
	trialKeyOminousDrops          = "items_to_drop_when_ominous"
	// trialKeyData is a weighted entry's value: a mob's data compound or a table name.
	trialKeyData = "data"
	// trialKeyWeight is a weighted entry's weight, 1 when missing.
	trialKeyWeight = "weight"
	// trialKeyEntity is a mob data's entity compound, with its id and IsBaby.
	trialKeyEntity = "entity"
	// trialKeyEntityID is the entity's type, which may end in a spawn event in angle
	// brackets ("minecraft:slime<minecraft:spawn_small>").
	trialKeyEntityID = "id"
	// trialKeyBaby says the mob spawns as a baby.
	trialKeyBaby = "IsBaby"
	// trialKeyEquipment is a mob data's equipment compound.
	trialKeyEquipment = "equipment"
	// trialKeyEquipTable is the equipment's loot table.
	trialKeyEquipTable = "loot_table"
	// trialKeyDropChances is the equipment's drop chance per slot. The shape of its entries
	// ({slot, drop_chance}) is not checked against BDS.
	trialKeyDropChances = "slot_drop_chances"
	// trialKeySlot and trialKeyDropChance are one drop chance entry's fields.
	trialKeySlot       = "slot"
	trialKeyDropChance = "drop_chance"
)

// trialEquipSlots are the slot names an ominous mob's gear may not drop from.
var trialEquipSlots = [...]string{
	"slot.weapon.mainhand", "slot.weapon.offhand", "slot.armor.head", "slot.armor.chest",
	"slot.armor.legs", "slot.armor.feet", "slot.armor.body",
}

// trialMob is one mob a config may spawn (a spawn potential), or the spawner's current mob.
type trialMob struct {
	// typ is the entity type, without a spawn event.
	typ string
	// event is the spawn event the type named in angle brackets, "" for none.
	event string
	// baby makes the mob spawn as a baby (BDS runs minecraft:as_baby).
	baby bool
	// equipment is the loot table of its gear, "" for its definition's own.
	equipment string
	// drops are the drop chances of its gear's slots, by slot name.
	drops []trialDrop
	// weight is its chance among the config's mobs.
	weight int32
	// data is its data compound as saved and sent, kept whole.
	data map[string]any
}

// trialDrop is the drop chance of one equipment slot.
type trialDrop struct {
	// slot is the slot's name ("slot.armor.head").
	slot string
	// chance is the chance, 0 to 1, that the slot's item drops on death.
	chance float32
}

// trialTable is a loot table with a weight, as the reward list holds them.
type trialTable struct {
	// name is the loot table path.
	name string
	// weight is its chance among the list's tables.
	weight int32
}

// trialConfig is one of a trial spawner's two configs. Read-only once made: a copy shares
// its lists.
type trialConfig struct {
	// total, simultaneous and their per-player additions are the mob counts (floats, as BDS
	// keeps them; the limits are truncated after the per-player sums).
	total, simultaneous, totalPerPlayer, simultaneousPerPlayer float32
	// cooldown is the ticks from a finished run to the spawner waiting again.
	cooldown int32
	// spawnRange is how far, in blocks, a mob may spawn from the spawner.
	spawnRange int32
	// ticksBetween is the ticks between two spawns.
	ticksBetween int32
	// mobs are the mobs it spawns, by weight.
	mobs []trialMob
	// eject are the reward tables, one picked by weight per run.
	eject []trialTable
	// ominousDrops is the table an ominous run drops on its players.
	ominousDrops string
}

// defaultTrialConfig is BDS's config when nothing is given: no mobs.
func defaultTrialConfig() trialConfig {
	return trialConfig{
		total: trialDefaultTotal, simultaneous: trialDefaultSimultaneous,
		totalPerPlayer: trialDefaultTotalPerPlayer, simultaneousPerPlayer: trialDefaultSimultaneousPerPlayer,
		cooldown: trialDefaultCooldown, spawnRange: trialDefaultSpawnRange, ticksBetween: trialDefaultTicksBetween,
		eject:        []trialTable{{name: trialTableKey, weight: 1}, {name: trialTableConsumables, weight: 1}},
		ominousDrops: trialTableOminousDrops,
	}
}

// limits are the run's total and simultaneous mob counts for players registered players.
func (c *trialConfig) limits(players int) (total, simultaneous int32) {
	n := float32(max(players-1, 0))
	return int32(c.total + c.totalPerPlayer*n), int32(c.simultaneous + c.simultaneousPerPlayer*n)
}

// trialLootPath is a loot table name as a loot table path: Java's
// "minecraft:spawners/trial_chamber/key" is "loot_tables/spawners/trial_chamber/key.json".
func trialLootPath(name string) string {
	if name == "" || strings.HasPrefix(name, "loot_tables/") && strings.HasSuffix(name, ".json") {
		return name
	}
	name = strings.TrimPrefix(name, "minecraft:")
	if !strings.HasPrefix(name, "loot_tables/") {
		name = "loot_tables/" + name
	}
	if !strings.HasSuffix(name, ".json") {
		name += ".json"
	}
	return name
}

// readTrialConfig is base with the fields m gives replaced, as BDS loads a config.
func readTrialConfig(base trialConfig, m map[string]any) trialConfig {
	c := base
	f := func(key string, dst *float32) {
		if v, ok := m[key].(float32); ok {
			*dst = v
		}
	}
	f(trialKeyTotal, &c.total)
	f(trialKeySimultaneous, &c.simultaneous)
	f(trialKeyTotalPerPlayer, &c.totalPerPlayer)
	f(trialKeySimultaneousPerPlayer, &c.simultaneousPerPlayer)
	i := func(key string, dst *int32) {
		if v, ok := tagInt(m, key); ok {
			*dst = v
		}
	}
	i(trialKeyCooldown, &c.cooldown)
	i(trialKeySpawnRange, &c.spawnRange)
	i(trialKeyTicksBetween, &c.ticksBetween)
	if l, ok := m[trialKeyPotentials].([]any); ok {
		c.mobs = c.mobs[:0:0]
		for _, e := range l {
			entry, ok := e.(map[string]any)
			if !ok {
				continue
			}
			data, _ := entry[trialKeyData].(map[string]any)
			if mb, ok := readTrialMob(data); ok {
				mb.weight = trialWeight(entry)
				c.mobs = append(c.mobs, mb)
			}
		}
	}
	if l, ok := m[trialKeyEject].([]any); ok {
		c.eject = c.eject[:0:0]
		for _, e := range l {
			entry, ok := e.(map[string]any)
			if !ok {
				continue
			}
			if name, ok := entry[trialKeyData].(string); ok && name != "" {
				c.eject = append(c.eject, trialTable{name: trialLootPath(name), weight: trialWeight(entry)})
			}
		}
	}
	if v, ok := m[trialKeyOminousDrops].(string); ok {
		c.ominousDrops = trialLootPath(v)
	}
	return c
}

// trialWeight is a weighted entry's weight: 1 when missing, never below 0.
func trialWeight(entry map[string]any) int32 {
	if w, ok := tagInt(entry, trialKeyWeight); ok {
		return max(w, 0)
	}
	return 1
}

// readTrialMob reads a mob data compound; false without an entity type.
func readTrialMob(data map[string]any) (trialMob, bool) {
	ent, _ := data[trialKeyEntity].(map[string]any)
	id, _ := ent[trialKeyEntityID].(string)
	if id == "" {
		return trialMob{}, false
	}
	mb := trialMob{typ: spawnerType(id), data: data, weight: 1}
	if i := strings.IndexByte(id, '<'); i > 0 && strings.HasSuffix(id, ">") {
		mb.event = id[i+1 : len(id)-1]
	}
	switch v := ent[trialKeyBaby].(type) {
	case uint8:
		mb.baby = v != 0
	case bool:
		mb.baby = v
	}
	if eq, ok := data[trialKeyEquipment].(map[string]any); ok {
		if t, ok := eq[trialKeyEquipTable].(string); ok {
			mb.equipment = trialLootPath(t)
		}
		l, _ := eq[trialKeyDropChances].([]any)
		for _, e := range l {
			d, ok := e.(map[string]any)
			if !ok {
				continue
			}
			slot, _ := d[trialKeySlot].(string)
			chance, _ := d[trialKeyDropChance].(float32)
			if slot != "" {
				mb.drops = append(mb.drops, trialDrop{slot: slot, chance: chance})
			}
		}
	}
	return mb, true
}

// save is the config as BDS saves it.
func (c *trialConfig) save() map[string]any {
	mobs := make([]any, 0, len(c.mobs))
	for _, mb := range c.mobs {
		mobs = append(mobs, map[string]any{trialKeyData: mb.data, trialKeyWeight: mb.weight})
	}
	eject := make([]any, 0, len(c.eject))
	for _, t := range c.eject {
		eject = append(eject, map[string]any{trialKeyData: t.name, trialKeyWeight: t.weight})
	}
	return map[string]any{
		trialKeyTotal: c.total, trialKeySimultaneous: c.simultaneous,
		trialKeyTotalPerPlayer: c.totalPerPlayer, trialKeySimultaneousPerPlayer: c.simultaneousPerPlayer,
		trialKeyCooldown: c.cooldown, trialKeySpawnRange: c.spawnRange, trialKeyTicksBetween: c.ticksBetween,
		trialKeyPotentials: mobs, trialKeyEject: eject, trialKeyOminousDrops: c.ominousDrops,
	}
}

// newTrialMob builds a mob entry of type id (which may carry a spawn event), a baby or not,
// wearing gear from equipment ("" for none) that never drops.
func newTrialMob(id string, baby bool, equipment string, weight int32) trialMob {
	ent := map[string]any{trialKeyEntityID: id}
	if baby {
		ent[trialKeyBaby] = uint8(1)
	}
	data := map[string]any{trialKeyEntity: ent}
	if equipment != "" {
		chances := make([]any, 0, len(trialEquipSlots))
		for _, s := range trialEquipSlots {
			chances = append(chances, map[string]any{trialKeySlot: s, trialKeyDropChance: float32(0)})
		}
		data[trialKeyEquipment] = map[string]any{trialKeyEquipTable: equipment, trialKeyDropChances: chances}
	}
	mb, _ := readTrialMob(data)
	mb.weight = weight
	return mb
}

// trialChamberMob is one trial chamber spawner kind: its mob types and its gear when ominous.
type trialChamberMob struct {
	// ids are the entity types with their weights.
	ids []trialTable
	// baby spawns them as babies.
	baby bool
	// gear is the equipment table of the ominous config; "" makes the ominous config the
	// stronger count instead (simultaneous 4, total 12).
	gear string
}

// trialChamberMobs is the mob of a trial chamber spawner kind by its name, false for an
// unknown one. The slime's sizes go by its spawn events (size 1 weight 3, size 2 weight 1);
// which events BDS uses for them is not checked against BDS.
func trialChamberMobs(name string) (trialChamberMob, bool) {
	one := func(id string) []trialTable { return []trialTable{{name: id, weight: 1}} }
	switch name {
	case "zombie", "baby_zombie":
		return trialChamberMob{ids: one(entityname.Zombie), baby: name == "baby_zombie", gear: trialTableEquipMelee}, true
	case "husk":
		return trialChamberMob{ids: one(entityname.Husk), gear: trialTableEquipMelee}, true
	case "spider":
		return trialChamberMob{ids: one(entityname.Spider)}, true
	case "cave_spider":
		return trialChamberMob{ids: one(entityname.CaveSpider)}, true
	case "silverfish":
		return trialChamberMob{ids: one(entityname.Silverfish)}, true
	case "slime":
		return trialChamberMob{ids: []trialTable{
			{name: entityname.Slime + "<minecraft:spawn_small>", weight: 3},
			{name: entityname.Slime + "<minecraft:spawn_medium>", weight: 1},
		}}, true
	case "skeleton":
		return trialChamberMob{ids: one(entityname.Skeleton), gear: trialTableEquipRanged}, true
	case "stray":
		return trialChamberMob{ids: one(entityname.Stray), gear: trialTableEquipRanged}, true
	case "poison_skeleton":
		return trialChamberMob{ids: one(entityname.Bogged), gear: trialTableEquipRanged}, true
	case "breeze":
		return trialChamberMob{ids: one(entityname.Breeze)}, true
	}
	return trialChamberMob{}, false
}

// trialNamedConfig is the config a trial chamber template names
// ("minecraft:trial_chamber/<kind>/<mob>/<normal|ominous>", the breeze without a mob), built
// from the values the trial chamber structures give. False for a name it does not know.
// The per-player additions of the baby zombie and of the ominous breeze are not checked
// against BDS (taken as the other spawners').
func trialNamedConfig(name string) (trialConfig, bool) {
	parts := strings.Split(strings.TrimPrefix(name, "minecraft:"), "/")
	if len(parts) == 3 && parts[0] == "trial_chamber" && parts[1] == "breeze" {
		parts = []string{parts[0], parts[1], "breeze", parts[2]}
	}
	if len(parts) != 4 || parts[0] != "trial_chamber" || parts[3] != "normal" && parts[3] != "ominous" {
		return trialConfig{}, false
	}
	kind, mobName, ominous := parts[1], parts[2], parts[3] == "ominous"
	spec, ok := trialChamberMobs(mobName)
	if !ok {
		return trialConfig{}, false
	}
	c := defaultTrialConfig()
	c.simultaneous, c.simultaneousPerPlayer = 3, 0.5
	switch {
	case kind == "slow_ranged":
		c.simultaneous, c.simultaneousPerPlayer, c.ticksBetween = 4, 2, 160
	case kind == "breeze":
		c.simultaneous, c.simultaneousPerPlayer, c.total, c.totalPerPlayer = 1, 0.5, 2, 1
	case mobName == "baby_zombie":
		c.simultaneous = 2
	case kind != "melee" && kind != "ranged" && kind != "small_melee":
		return trialConfig{}, false
	}
	gear := ""
	if ominous {
		c.eject = []trialTable{{name: trialTableOminousKey, weight: 3}, {name: trialTableOminousConsumables, weight: 7}}
		gear = spec.gear
		if gear == "" {
			c.simultaneous, c.total = 4, 12
			if kind == "breeze" {
				c.simultaneous, c.total = 2, 4
			}
		}
	}
	for _, id := range spec.ids {
		c.mobs = append(c.mobs, newTrialMob(id.name, spec.baby, gear, id.weight))
	}
	return c, true
}
