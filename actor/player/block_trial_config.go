package player

import (
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// Trial spawner configs: what a trial spawner spawns, how many, how fast, and what it gives
// back, as BDS 1.26.70 keeps them. A spawner holds two, one for normal and one for ominous
// runs, each given as a compound or by its name ("minecraft:trial_chamber/melee/zombie/normal"),
// and saved the way it was given. trialConfigs has the named ones; measured on BDS, a name that is
// none of them, spelled in full, gives the config of a spawner without one.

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
	// trialKeyEntityID is the entity's type.
	trialKeyEntityID = "id"
	// trialKeyBaby says the mob spawns as a baby.
	trialKeyBaby = "IsBaby"
	// trialKeySize is the size of a slime.
	trialKeySize = "Size"
	// trialKeyEquipment is a mob data's equipment compound.
	trialKeyEquipment = "equipment"
	// trialKeyEquipTable is the equipment's loot table.
	trialKeyEquipTable = "loot_table"
	// trialKeyDropChances is the equipment's drop chances: a compound with a chance for a slot's key,
	// or one chance for every slot.
	trialKeyDropChances = "slot_drop_chances"
	// The keys of the slots in the drop chances.
	trialKeyMainhand = "mainhand"
	trialKeyOffhand  = "offhand"
	trialKeyHead     = "head"
	trialKeyChest    = "chest"
	trialKeyLegs     = "legs"
	trialKeyFeet     = "feet"
)

// trialSlot is an equipment slot a trial spawner may give a drop chance.
type trialSlot struct {
	// key is the slot's key in the drop chances.
	key string
	// slot is the slot, one of package mob's.
	slot int
}

// trialSlots are the slots with a drop chance. The body slot has none.
var trialSlots = [...]trialSlot{
	{key: trialKeyMainhand, slot: mob.EquipMainhand}, {key: trialKeyOffhand, slot: mob.EquipOffhand},
	{key: trialKeyHead, slot: mob.EquipHead}, {key: trialKeyChest, slot: mob.EquipChest},
	{key: trialKeyLegs, slot: mob.EquipLegs}, {key: trialKeyFeet, slot: mob.EquipFeet},
}

// trialMob is one mob a config may spawn (a spawn potential), or the spawner's current mob.
type trialMob struct {
	// typ is the entity type.
	typ string
	// baby makes the mob spawn as a baby (BDS runs minecraft:as_baby).
	baby bool
	// size is the size of a slime, nil for none. It is only kept and sent: measured on BDS, slimes
	// of every size given here are as big as any other.
	size *int32
	// gear is what it wears and holds, nil for its definition's own.
	gear *trialGear
	// weight is its chance among the config's mobs.
	weight int32
}

// trialGear is the equipment of a trial spawner's mob.
type trialGear struct {
	// table is its loot table. When there is no such table the mob has its definition's gear.
	table string
	// drops are the chances given to some of its slots.
	drops []trialDrop
}

// trialDrop is the drop chance of one equipment slot.
type trialDrop struct {
	trialSlot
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
	// name is the name it was given by, "" for a config of the spawner's own.
	name string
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
		n := newTrialConfig(c)
		n.name = name
		t.named[name] = n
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

// read is the config a spawner's saved data gives: that of its name, or a compound's fields over those
// of a spawner without a config.
func (t *trialConfigs) read(v any) trialConfig {
	switch saved := v.(type) {
	case string:
		if c, ok := t.named[saved]; ok {
			return c
		}
	case map[string]any:
		return readTrialConfig(t.without, saved)
	}
	return t.without
}

// readTrialConfig is c with the fields m gives replaced, as BDS loads a config: a field of another
// kind of number is as good as missing.
func readTrialConfig(c trialConfig, m map[string]any) trialConfig {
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
		if v, ok := nbtnum.IntAt(m, key); ok {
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
			ent, _ := saved[trialKeyEntity].(map[string]any)
			if id, ok := ent[trialKeyEntityID].(string); ok {
				mb := readTrialMob(id, ent, saved)
				mb.weight = trialWeight(entry, trialMobWeight)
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
				c.eject = append(c.eject, trialTable{name: loot.Path(name), weight: trialWeight(entry, 0)})
			}
		}
	}
	if v, ok := m[trialKeyOminousDrops].(string); ok {
		c.ominousDrops = loot.Path(v)
	}
	return c
}

// trialWeight is a weighted entry's weight, or missing without one: BDS counts a mob then as 1 and a
// loot table as 0.
func trialWeight(entry map[string]any, missing int32) int32 {
	if w, ok := nbtnum.IntAt(entry, trialKeyWeight); ok {
		return w
	}
	return missing
}

// readTrialMob is a mob of type id, which may name a spawn event that BDS ignores here, with what ent
// says about it and the equipment of saved.
func readTrialMob(id string, ent, saved map[string]any) trialMob {
	mb := trialMob{typ: identifier.Full(spawnerType(id))}
	if baby, ok := ent[trialKeyBaby].(uint8); ok {
		mb.baby = baby != 0
	}
	if size, ok := nbtnum.IntAt(ent, trialKeySize); ok {
		mb.size = &size
	}
	if eq, ok := saved[trialKeyEquipment].(map[string]any); ok {
		table, _ := eq[trialKeyEquipTable].(string)
		mb.gear = &trialGear{table: loot.Path(table), drops: readTrialDrops(eq[trialKeyDropChances])}
	}
	return mb
}

// readTrialDrops reads the drop chances of an equipment: one for all slots, or those of some.
func readTrialDrops(v any) []trialDrop {
	all, one := v.(float32)
	some, _ := v.(map[string]any)
	var drops []trialDrop
	for _, slot := range trialSlots {
		chance, ok := some[slot.key].(float32)
		if one {
			chance, ok = all, true
		}
		if ok {
			drops = append(drops, trialDrop{trialSlot: slot, chance: chance})
		}
	}
	return drops
}

// readSpawnData reads the mob a spawner spawns next. BDS saves it with its type and weight beside its
// other fields, and also takes one written as a config's mob.
func readSpawnData(saved map[string]any) *trialMob {
	ent, id := saved, saved[trialNetTypeID]
	if e, ok := saved[trialKeyEntity].(map[string]any); ok {
		ent, id = e, e[trialKeyEntityID]
	}
	typ, _ := id.(string)
	mb := readTrialMob(typ, ent, saved)
	mb.weight, _ = nbtnum.IntAt(saved, trialNetWeight)
	return &mb
}

// saveFields writes what is said about the mob but its type and equipment to ent, and its equipment to m.
func (mb *trialMob) saveFields(ent, m map[string]any) {
	if mb.baby {
		ent[trialKeyBaby] = uint8(1)
	}
	if mb.size != nil {
		ent[trialKeySize] = *mb.size
	}
	if mb.gear == nil {
		return
	}
	chances := make(map[string]any, len(mb.gear.drops))
	for _, d := range mb.gear.drops {
		chances[d.key] = d.chance
	}
	m[trialKeyEquipment] = map[string]any{trialKeyEquipTable: mb.gear.table, trialKeyDropChances: chances}
}

// spawnData is the mob as the spawner's next one, as BDS saves and sends it.
func (mb *trialMob) spawnData() map[string]any {
	m := map[string]any{trialNetTypeID: mb.typ, trialNetWeight: mb.weight}
	mb.saveFields(m, m)
	return m
}

// potential is the mob as one of a config's, as BDS saves it.
func (mb *trialMob) potential() map[string]any {
	ent := map[string]any{trialKeyEntityID: mb.typ}
	m := map[string]any{trialKeyEntity: ent}
	mb.saveFields(ent, m)
	return map[string]any{trialKeyData: m, trialKeyWeight: mb.weight}
}

// save is the config as BDS saves it: its name, or a compound of all its fields.
func (c *trialConfig) save() any {
	if c.name != "" {
		return c.name
	}
	eject := make([]any, 0, len(c.eject))
	for _, t := range c.eject {
		eject = append(eject, map[string]any{trialKeyData: t.name, trialKeyWeight: t.weight})
	}
	m := map[string]any{
		trialKeyTotal: c.total, trialKeySimultaneous: c.simultaneous,
		trialKeyTotalPerPlayer: c.totalPerPlayer, trialKeySimultaneousPerPlayer: c.simultaneousPerPlayer,
		trialKeyCooldown: c.cooldown, trialKeySpawnRange: c.spawnRange, trialKeyTicksBetween: c.ticksBetween,
		trialKeyEject: eject, trialKeyOminousDrops: c.ominousDrops,
	}
	if len(c.mobs) > 0 {
		mobs := make([]any, 0, len(c.mobs))
		for i := range c.mobs {
			mobs = append(mobs, c.mobs[i].potential())
		}
		m[trialKeyPotentials] = mobs
	}
	return m
}

// newTrialMob is a mob of helix-data as a config holds it. The equipment lists no drop chances, as
// in BDS's trial chamber configs.
func newTrialMob(m data.TrialSpawnerMob) trialMob {
	mb := trialMob{typ: m.Entity, baby: m.Baby, size: m.Size, weight: m.Weight}
	if m.Equipment != "" {
		mb.gear = &trialGear{table: m.Equipment}
	}
	return mb
}
