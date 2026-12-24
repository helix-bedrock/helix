package spawner

import (
	"strings"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// The keys of a config compound and of its lists, as BDS saves them.
const (
	// KeyTotal is the mobs of a run.
	KeyTotal = "total_mobs"
	// KeySimultaneous is how many live at once.
	KeySimultaneous = "simultaneous_mobs"
	// KeyTotalPerPlayer is what each further player adds to KeyTotal.
	KeyTotalPerPlayer = "total_mobs_added_per_player"
	// KeySimultaneousPerPlayer is what each further player adds to KeySimultaneous.
	KeySimultaneousPerPlayer = "simultaneous_mobs_added_per_player"
	// KeyCooldown is the ticks from a finished run to the spawner waiting again.
	KeyCooldown = "target_cooldown_length"
	// KeySpawnRange is how far, in blocks, a mob may spawn.
	KeySpawnRange = "spawn_range"
	// KeyTicksBetween is the ticks between two spawns.
	KeyTicksBetween = "ticks_between_spawn"
	// KeyPotentials is the list of mobs, by weight.
	KeyPotentials = "spawn_potentials"
	// KeyEject is the list of reward tables, by weight.
	KeyEject = "loot_tables_to_eject"
	// KeyOminousDrops is the table an ominous run drops on its players.
	KeyOminousDrops = "items_to_drop_when_ominous"
	// KeyData is a weighted entry's value: a mob's data compound or a table name.
	KeyData = "data"
	// KeyWeight is a weighted entry's weight, 1 when missing.
	KeyWeight = "weight"
	// KeyEntity is a mob data's entity compound, with its id and IsBaby.
	KeyEntity = "entity"
	// KeyEntityID is the entity's type.
	KeyEntityID = "id"
	// KeyBaby says the mob spawns as a baby.
	KeyBaby = "IsBaby"
	// KeySize is the size of a slime.
	KeySize = "Size"
	// KeyEquipment is a mob data's equipment compound.
	KeyEquipment = "equipment"
	// KeyEquipTable is the equipment's loot table.
	KeyEquipTable = "loot_table"
	// KeyDropChances is the equipment's drop chances: a compound with a chance for a slot's key,
	// or one chance for every slot.
	KeyDropChances = "slot_drop_chances"
	// KeyNextType and KeyNextWeight are the fields of the mob spawned next: its type and its weight.
	KeyNextType   = "TypeId"
	KeyNextWeight = "Weight"
)

// Slot is an equipment slot a trial spawner may give a drop chance, by its key in the drop chances.
type Slot string

// The slots with a drop chance. The body slot has none.
const (
	SlotMainhand Slot = "mainhand"
	SlotOffhand  Slot = "offhand"
	SlotHead     Slot = "head"
	SlotChest    Slot = "chest"
	SlotLegs     Slot = "legs"
	SlotFeet     Slot = "feet"
)

// slots are all slots with a drop chance.
var slots = [...]Slot{
	SlotMainhand, SlotOffhand, SlotHead, SlotChest, SlotLegs, SlotFeet,
}

// Mob is one mob a config may spawn (a spawn potential), or the spawner's current mob.
type Mob struct {
	// Type is the entity type.
	Type string
	// Baby makes the mob spawn as a baby (BDS runs minecraft:as_baby).
	Baby bool
	// Size is the size of a slime, nil for none. It is only kept and sent: measured on BDS, slimes
	// of every size given here are as big as any other.
	Size *int32
	// Gear is what it wears and holds, nil for its definition's own.
	Gear *Gear
	// Weight is its chance among the config's mobs.
	Weight int32
}

// Gear is the equipment of a trial spawner's mob.
type Gear struct {
	// Table is its loot table. When there is no such table the mob has its definition's gear.
	Table string
	// Drops are the chances given to some of its slots.
	Drops []Drop
}

// Drop is the drop chance of one equipment slot.
type Drop struct {
	// Slot is the slot.
	Slot Slot
	// Chance is the chance, 0 to 1, that the slot's item drops on death.
	Chance float32
}

// Config is one of a trial spawner's two configs. Read-only once made: a copy shares
// its lists.
type Config struct {
	// Name is the name it was given by, "" for a config of the spawner's own.
	Name string
	// Total, Simultaneous and their per-player additions are the mob counts (floats, as BDS
	// keeps them; the limits are truncated after the per-player sums).
	Total, Simultaneous, TotalPerPlayer, SimultaneousPerPlayer float32
	// Cooldown is the ticks from a finished run to the spawner waiting again.
	Cooldown int32
	// SpawnRange is how far, in blocks, a mob may spawn from the spawner.
	SpawnRange int32
	// TicksBetween is the ticks between two spawns.
	TicksBetween int32
	// Mobs are the mobs it spawns, by weight.
	Mobs []Mob
	// Eject are the reward tables, one picked by weight per run.
	Eject []Table
	// OminousDrops is the table an ominous run drops on its players.
	OminousDrops string
}

// Configs are what trial spawners do, from helix-data. Read-only once made.
type Configs struct {
	// Without is the config of a trial spawner that is given none: no mobs.
	Without Config
	// Named are the configs trial chamber structures name, by their full names.
	Named map[string]Config
}

// LoadConfigs reads the configs from helix-data.
func LoadConfigs() (Configs, error) {
	without, named, err := data.ReadTrialSpawnerConfigs()
	if err != nil {
		return Configs{}, err
	}
	t := Configs{Without: newConfig(without), Named: make(map[string]Config, len(named))}
	for name, c := range named {
		n := newConfig(c)
		n.Name = name
		t.Named[name] = n
	}
	return t, nil
}

// newConfig is a config of helix-data as a spawner holds it.
func newConfig(c data.TrialSpawnerConfig) Config {
	t := Config{
		Total: c.TotalMobs, Simultaneous: c.SimultaneousMobs,
		TotalPerPlayer: c.TotalMobsPerPlayer, SimultaneousPerPlayer: c.SimultaneousMobsPerPlayer,
		Cooldown: c.Cooldown, SpawnRange: c.SpawnRange, TicksBetween: c.TicksBetweenSpawns,
		OminousDrops: c.OminousDrops,
	}
	for _, m := range c.Mobs {
		t.Mobs = append(t.Mobs, newMob(m))
	}
	for _, r := range c.Rewards {
		t.Eject = append(t.Eject, Table{Name: r.Table, Weight: r.Weight})
	}
	return t
}

// Limits are the run's total and simultaneous mob counts for players registered players.
func (c *Config) Limits(players int) (total, simultaneous int32) {
	n := float32(max(players-1, 0))
	return int32(c.Total + c.TotalPerPlayer*n), int32(c.Simultaneous + c.SimultaneousPerPlayer*n)
}

// Read is the config a spawner's saved data gives: that of its name, or a compound's fields over those
// of a spawner without a config.
func (t *Configs) Read(v any) Config {
	switch saved := v.(type) {
	case string:
		if c, ok := t.Named[saved]; ok {
			return c
		}
	case map[string]any:
		return readConfig(t.Without, saved)
	}
	return t.Without
}

// readConfig is c with the fields m gives replaced, as BDS loads a config: a field of another
// kind of number is as good as missing.
func readConfig(c Config, m map[string]any) Config {
	f := func(key string, dst *float32) {
		if v, ok := m[key].(float32); ok {
			*dst = v
		}
	}
	f(KeyTotal, &c.Total)
	f(KeySimultaneous, &c.Simultaneous)
	f(KeyTotalPerPlayer, &c.TotalPerPlayer)
	f(KeySimultaneousPerPlayer, &c.SimultaneousPerPlayer)
	i := func(key string, dst *int32) {
		if v, ok := nbtnum.IntAt(m, key); ok {
			*dst = v
		}
	}
	i(KeyCooldown, &c.Cooldown)
	i(KeySpawnRange, &c.SpawnRange)
	i(KeyTicksBetween, &c.TicksBetween)
	if l, ok := m[KeyPotentials].([]any); ok {
		c.Mobs = c.Mobs[:0:0]
		for _, e := range l {
			entry, ok := e.(map[string]any)
			if !ok {
				continue
			}
			saved, _ := entry[KeyData].(map[string]any)
			ent, _ := saved[KeyEntity].(map[string]any)
			if id, ok := ent[KeyEntityID].(string); ok {
				mb := readMob(id, ent, saved)
				mb.Weight = entryWeight(entry, MobWeight)
				c.Mobs = append(c.Mobs, mb)
			}
		}
	}
	if l, ok := m[KeyEject].([]any); ok {
		c.Eject = c.Eject[:0:0]
		for _, e := range l {
			entry, ok := e.(map[string]any)
			if !ok {
				continue
			}
			if name, ok := entry[KeyData].(string); ok && name != "" {
				c.Eject = append(c.Eject, Table{Name: loot.Path(name), Weight: entryWeight(entry, 0)})
			}
		}
	}
	if v, ok := m[KeyOminousDrops].(string); ok {
		c.OminousDrops = loot.Path(v)
	}
	return c
}

// readMob is a mob of type id, which may name a spawn event that BDS ignores here, with what ent
// says about it and the equipment of saved.
func readMob(id string, ent, saved map[string]any) Mob {
	mb := Mob{Type: identifier.Full(EntityType(id))}
	if baby, ok := ent[KeyBaby].(uint8); ok {
		mb.Baby = baby != 0
	}
	if size, ok := nbtnum.IntAt(ent, KeySize); ok {
		mb.Size = &size
	}
	if eq, ok := saved[KeyEquipment].(map[string]any); ok {
		table, _ := eq[KeyEquipTable].(string)
		mb.Gear = &Gear{Table: loot.Path(table), Drops: readDrops(eq[KeyDropChances])}
	}
	return mb
}

// readDrops reads the drop chances of an equipment: one for all slots, or those of some.
func readDrops(v any) []Drop {
	all, one := v.(float32)
	some, _ := v.(map[string]any)
	var drops []Drop
	for _, slot := range slots {
		chance, ok := some[string(slot)].(float32)
		if one {
			chance, ok = all, true
		}
		if ok {
			drops = append(drops, Drop{Slot: slot, Chance: chance})
		}
	}
	return drops
}

// ReadNext reads the mob a spawner spawns next. BDS saves it with its type and weight beside its
// other fields, and also takes one written as a config's mob.
func ReadNext(saved map[string]any) *Mob {
	ent, id := saved, saved[KeyNextType]
	if e, ok := saved[KeyEntity].(map[string]any); ok {
		ent, id = e, e[KeyEntityID]
	}
	typ, _ := id.(string)
	mb := readMob(typ, ent, saved)
	mb.Weight, _ = nbtnum.IntAt(saved, KeyNextWeight)
	return &mb
}

// saveFields writes what is said about the mob but its type and equipment to ent, and its equipment to m.
func (mb *Mob) saveFields(ent, m map[string]any) {
	if mb.Baby {
		ent[KeyBaby] = uint8(1)
	}
	if mb.Size != nil {
		ent[KeySize] = *mb.Size
	}
	if mb.Gear == nil {
		return
	}
	chances := make(map[string]any, len(mb.Gear.Drops))
	for _, d := range mb.Gear.Drops {
		chances[string(d.Slot)] = d.Chance
	}
	m[KeyEquipment] = map[string]any{KeyEquipTable: mb.Gear.Table, KeyDropChances: chances}
}

// Next is the mob as the spawner's next one, as BDS saves and sends it.
func (mb *Mob) Next() map[string]any {
	m := map[string]any{KeyNextType: mb.Type, KeyNextWeight: mb.Weight}
	mb.saveFields(m, m)
	return m
}

// potential is the mob as one of a config's, as BDS saves it.
func (mb *Mob) potential() map[string]any {
	ent := map[string]any{KeyEntityID: mb.Type}
	m := map[string]any{KeyEntity: ent}
	mb.saveFields(ent, m)
	return map[string]any{KeyData: m, KeyWeight: mb.Weight}
}

// Save is the config as BDS saves it: its name, or a compound of all its fields.
func (c *Config) Save() any {
	if c.Name != "" {
		return c.Name
	}
	eject := make([]any, 0, len(c.Eject))
	for _, t := range c.Eject {
		eject = append(eject, map[string]any{KeyData: t.Name, KeyWeight: t.Weight})
	}
	m := map[string]any{
		KeyTotal: c.Total, KeySimultaneous: c.Simultaneous,
		KeyTotalPerPlayer: c.TotalPerPlayer, KeySimultaneousPerPlayer: c.SimultaneousPerPlayer,
		KeyCooldown: c.Cooldown, KeySpawnRange: c.SpawnRange, KeyTicksBetween: c.TicksBetween,
		KeyEject: eject, KeyOminousDrops: c.OminousDrops,
	}
	if len(c.Mobs) > 0 {
		mobs := make([]any, 0, len(c.Mobs))
		for i := range c.Mobs {
			mobs = append(mobs, c.Mobs[i].potential())
		}
		m[KeyPotentials] = mobs
	}
	return m
}

// newMob is a mob of helix-data as a config holds it. The equipment lists no drop chances, as
// in BDS's trial chamber configs.
func newMob(m data.TrialSpawnerMob) Mob {
	mb := Mob{Type: m.Entity, Baby: m.Baby, Size: m.Size, Weight: m.Weight}
	if m.Equipment != "" {
		mb.Gear = &Gear{Table: m.Equipment}
	}
	return mb
}

// EntityType is the mob type of an identifier that may carry a spawn event.
func EntityType(id string) string {
	if i := strings.IndexByte(id, '<'); i > 0 {
		return id[:i]
	}
	return id
}
