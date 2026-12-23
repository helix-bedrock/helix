package player

import (
	"strings"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/game/loot"
)

// Trial spawner configs: what a trial spawner spawns, how many, how fast, and what it gives
// back, as BDS 1.26.70 keeps them. A spawner holds two, one for normal and one for ominous
// runs. Saved spawners carry them as compounds; trial chamber templates name them
// ("minecraft:trial_chamber/melee/zombie/normal"); trialConfigs has those.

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

// trialConfigs are what trial spawners do, from helix-data. Read-only once made.
type trialConfigs struct {
	// without is the config of a trial spawner that is given none: no mobs.
	without trialConfig
	// named are the configs trial chamber structures name, by their full names.
	named map[string]trialConfig
}

// loadTrialConfigs reads the configs from helix-data.
func loadTrialConfigs() (trialConfigs, error) {
	without, named, err := data.ReadTrialSpawnerConfigs()
	if err != nil {
		return trialConfigs{}, err
	}
	t := trialConfigs{without: newTrialConfig(without), named: make(map[string]trialConfig, len(named))}
	for name, c := range named {
		t.named[name] = newTrialConfig(c)
	}
	return t, nil
}

// newTrialConfig is a config of helix-data as a spawner holds it.
func newTrialConfig(c data.TrialSpawnerConfig) trialConfig {
	t := trialConfig{
		total: c.TotalMobs, simultaneous: c.SimultaneousMobs,
		totalPerPlayer: c.TotalMobsPerPlayer, simultaneousPerPlayer: c.SimultaneousMobsPerPlayer,
		cooldown: c.Cooldown, spawnRange: c.SpawnRange, ticksBetween: c.TicksBetweenSpawns,
		ominousDrops: c.OminousDrops,
	}
	for _, m := range c.Mobs {
		t.mobs = append(t.mobs, newTrialMob(m))
	}
	for _, r := range c.Rewards {
		t.eject = append(t.eject, trialTable{name: r.Table, weight: r.Weight})
	}
	return t
}

// limits are the run's total and simultaneous mob counts for players registered players.
func (c *trialConfig) limits(players int) (total, simultaneous int32) {
	n := float32(max(players-1, 0))
	return int32(c.total + c.totalPerPlayer*n), int32(c.simultaneous + c.simultaneousPerPlayer*n)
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
			saved, _ := entry[trialKeyData].(map[string]any)
			if mb, ok := readTrialMob(saved); ok {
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
				c.eject = append(c.eject, trialTable{name: loot.Path(name), weight: trialWeight(entry)})
			}
		}
	}
	if v, ok := m[trialKeyOminousDrops].(string); ok {
		c.ominousDrops = loot.Path(v)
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
func readTrialMob(saved map[string]any) (trialMob, bool) {
	ent, _ := saved[trialKeyEntity].(map[string]any)
	id, _ := ent[trialKeyEntityID].(string)
	if id == "" {
		return trialMob{}, false
	}
	mb := trialMob{typ: spawnerType(id), data: saved, weight: 1}
	if i := strings.IndexByte(id, '<'); i > 0 && strings.HasSuffix(id, ">") {
		mb.event = id[i+1 : len(id)-1]
	}
	switch v := ent[trialKeyBaby].(type) {
	case uint8:
		mb.baby = v != 0
	case bool:
		mb.baby = v
	}
	if eq, ok := saved[trialKeyEquipment].(map[string]any); ok {
		if t, ok := eq[trialKeyEquipTable].(string); ok {
			mb.equipment = loot.Path(t)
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

// newTrialMob is a mob of helix-data as a config holds it. The equipment lists no drop chances, as
// in BDS's trial chamber configs.
func newTrialMob(m data.TrialSpawnerMob) trialMob {
	id := m.Entity
	if m.Event != "" {
		id += "<" + m.Event + ">"
	}
	ent := map[string]any{trialKeyEntityID: id}
	if m.Baby {
		ent[trialKeyBaby] = uint8(1)
	}
	saved := map[string]any{trialKeyEntity: ent}
	if m.Equipment != "" {
		saved[trialKeyEquipment] = map[string]any{trialKeyEquipTable: m.Equipment, trialKeyDropChances: []any{}}
	}
	mb, _ := readTrialMob(saved)
	mb.weight = m.Weight
	return mb
}
