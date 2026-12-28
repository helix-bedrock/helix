package loot

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"strings"

	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix/game/daytime"
)

// Entity loot tables: what mobs drop when they die and what they spawn wearing, as BDS
// 1.26.60 rolls them (pool roll). The table is the
// path a definition names, such as "loot_tables/entities/zombie.json".
//
// A pool runs when all its conditions pass. A pool with tiers picks one entry by index:
// a random index below initial_range, raised by one for each of bonus_rolls draws under
// bonus_chance. Other pools draw rolls (min plus a random part of the range) plus
// bonus_rolls times luck, and each draw picks one entry by weight (weight plus quality
// times luck, rounded down) among the entries whose conditions pass. An entry's nested
// pools run when it gave something. Conditions and functions are BDS's
// loot conditions and functions; see each case.

// Random is what a roll draws from: the mob's own random, as BDS does.
type Random interface {
	// Intn returns 0 to n-1; Float returns 0 to 1.
	Intn(n int32) int32
	Float() float32
}

// EntityContext is what an entity roll depends on (BDS's LootTableContext).
type EntityContext struct {
	Random Random
	// Difficulty is the game difficulty, 0 peaceful to 3 hard; Special is the level's
	// special multiplier, the clamped regional difficulty (0 to 1).
	Difficulty int32
	Special    float32
	// Luck is the killer player's luck; Looting the Looting level of the killer's item.
	Luck    float32
	Looting int32
	// KillerPlayer is set when a player killed the entity (its last attacker was one);
	// KillerPet when a tamed mob a player owns did.
	KillerPlayer, KillerPet bool
	// Killer is the entity type that killed it, Damager the one that dealt the blow
	// (an arrow's, for a shot), Killed the type the entity itself killed, Vehicle the
	// type it rides; empty for none.
	Killer, Damager, Killed, Vehicle string
	// OnFire, Baby and Variant are about the entity itself; Property answers its bool
	// properties.
	OnFire  bool
	Baby    bool
	Variant int32
	// MarkVariant is its mark variant, for a mooshroom the flower it was fed (-1 for none).
	MarkVariant int32
	Color       int32
	// BoolProperty answers the entity's bool property by name; nil answers none.
	BoolProperty func(name string) (bool, bool)
	// BiomeHasTag answers whether the biome where the entity that caused the roll (the
	// player opening a chest) stands has a tag; nil when nobody caused it, and then
	// biome_has_tag lets everything through, as in BDS.
	BiomeHasTag func(tag string) bool
	// Tool is the item match_tool asks about, nil for none.
	Tool *Tool
}

// Drop is one stack a roll gave, for the engine to turn into an item.
type Drop struct {
	Name  string
	Count int32
	// Data is the aux value, set by set_data and the like; -1 leaves the item's own.
	Data int32
	// Damage is the share of durability used (set_damage), -1 for none.
	Damage float32
	// EnchantDraw enchants the item at EnchantLevel, which can be 0, Treasure letting
	// treasure enchantments in. EnchantBonus is added to the item's enchantability for the
	// draw.
	EnchantDraw  bool
	EnchantLevel int32
	Treasure     bool
	EnchantBonus int32
	// Enchants are specific enchantments by name and level.
	Enchants []Enchant
	// Smelt is set when furnace_smelt applied: the engine smelts the item.
	Smelt bool
	// Potion names the potion of set_potion; Banner is set_banner_details's type;
	// Ominous is set_ominous_bottle_amplifier's amplifier, -1 for none.
	Potion  string
	Banner  int32
	Ominous int32
	// Map is where exploration_map's explorer map leads ("abandoned_camp_swampland"), as
	// the table names it; empty for none.
	Map string
}

// Enchant is one enchantment of specific_enchants.
type Enchant struct {
	ID    string
	Level int32
}

// EntityTables holds the entity loot tables by path. Read-only once made.
type EntityTables struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	tables map[string]*table
	// old are the item names tables still use from before they changed.
	old *data.OldItemNames
	// durability is what BDS lets each item take before it breaks, by name.
	durability map[string]data.Durability
}

// NewEntityTables reads BDS 1.26.60's entity loot tables from helix-data, and its
// container tables (loot_tables/chests, barrels, pots, dispensers), which generated chests, barrels and pots
// roll when first opened.
func NewEntityTables() (*EntityTables, error) {
	raw, err := data.EntityLoot()
	if err != nil {
		return nil, fmt.Errorf("loot: %w", err)
	}
	old, err := data.ReadOldItemNames()
	if err != nil {
		return nil, fmt.Errorf("loot: %w", err)
	}
	items, err := data.BreakPlaceData()
	if err != nil {
		return nil, fmt.Errorf("loot: %w", err)
	}
	t := &EntityTables{tables: make(map[string]*table, len(raw)), old: old, durability: items.Items}
	for name, b := range raw {
		var tb table
		if err := json.Unmarshal(b, &tb); err != nil {
			return nil, fmt.Errorf("loot: table %s: %w", name, err)
		}
		t.tables[name] = &tb
	}
	if err := t.readContainerTables(); err != nil {
		return nil, fmt.Errorf("loot: %w", err)
	}
	return t, nil
}

// readContainerTables adds every container table, keyed as worldgen saves them
// ("loot_tables/chests/village/village_plains_house.json"). helix-data keeps BDS's
// container tables under the path a container names after "loot_tables/": chests,
// barrels (abandoned camps), decorated pots and dispensers (trial chambers); the trial
// spawners' reward and ominous drop tables (spawners) and the equipment tables their
// ominous mobs wear (equipment) are read the same way.
func (t *EntityTables) readContainerTables() error {
	for _, dir := range [...]string{
		chestTables,
		barrelTables,
		potTables,
		dispenserTables,
		spawnerTables,
		equipmentTables,
	} {
		if err := t.readContainerDir(dir); err != nil {
			return err
		}
	}
	return nil
}

// readContainerDir adds the container tables under one folder.
func (t *EntityTables) readContainerDir(dir string) error {
	return fs.WalkDir(files.Files(), dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, tableExt) {
			return err
		}
		raw, err := fs.ReadFile(files.Files(), path)
		if err != nil {
			return err
		}
		var tb table
		if err := json.Unmarshal(raw, &tb); err != nil {
			return fmt.Errorf("table %s: %w", path, err)
		}
		t.tables[strings.TrimPrefix(path, vanillaRoot)] = &tb
		return nil
	})
}

// Has reports a table by path.
func (t *EntityTables) Has(name string) bool {
	_, ok := t.tables[name]
	return ok
}

// Roll rolls a table and appends what it gave to dst. An unknown table gives nothing.
// Runs: anywhere; it only reads the tables.
func (t *EntityTables) Roll(name string, c *EntityContext, dst []Drop) []Drop {
	return t.roll(name, c, dst, 0)
}

// durable reports whether the item called name can take damage.
func (t *EntityTables) durable(name string) bool { return t.durability[name].MaxDamage > 0 }

// maxDepth stops tables that name each other.
const maxDepth = 16

func (t *EntityTables) roll(name string, c *EntityContext, dst []Drop, depth int) []Drop {
	tb, ok := t.tables[name]
	if !ok || depth > maxDepth || c.Random == nil {
		return dst
	}
	for i := range tb.Pools {
		dst = t.pool(&tb.Pools[i], c, dst, depth)
	}
	return dst
}

// pool is BDS's pool roll.
func (t *EntityTables) pool(p *pool, c *EntityContext, dst []Drop, depth int) []Drop {
	if !passes(p.Conditions, c) {
		return dst
	}
	if p.Tiers != nil {
		tier := int32(0)
		if p.Tiers.InitialRange > 0 {
			tier = c.Random.Intn(p.Tiers.InitialRange)
		}
		for range max(p.Tiers.BonusRolls, 0) {
			if p.Tiers.BonusChance > c.Random.Float() {
				tier++
			}
		}
		if tier >= 0 && int(tier) < len(p.Entries) {
			dst = t.entry(&p.Entries[tier], c, dst, depth)
		}
		return dst
	}
	// The roll count is drawn first, then the bonus float, which is taken even with no luck.
	// Matches BDS 1.26.70: checked against real vault rewards from a seeded roll.
	n := p.Rolls.Min
	if p.Rolls.Max >= p.Rolls.Min {
		n += c.Random.Intn(p.Rolls.Max - p.Rolls.Min + 1)
	}
	f := c.Random.Float()
	n += int32(math.Floor(float64(((p.Bonus.Max-p.Bonus.Min)*f + p.Bonus.Min) * c.Luck)))
	for range max(n, 0) {
		total := int32(0)
		for i := range p.Entries {
			if e := &p.Entries[i]; passes(e.Conditions, c) {
				total += e.weight(c.Luck)
			}
		}
		if total <= 0 {
			continue
		}
		left := c.Random.Intn(total)
		for i := range p.Entries {
			e := &p.Entries[i]
			if !passes(e.Conditions, c) {
				continue
			}
			if left -= e.weight(c.Luck); left < 0 {
				dst = t.entry(e, c, dst, depth)
				break
			}
		}
	}
	return dst
}

// entry gives what an entry gives, then runs its nested pools when it gave something.
func (t *EntityTables) entry(e *entry, c *EntityContext, dst []Drop, depth int) []Drop {
	gave := false
	switch e.Type {
	case entryItem:
		d := Drop{Name: ns(e.Name), Count: 1, Data: -1, Damage: -1, Ominous: -1}
		for i := range e.Functions {
			e.Functions[i].apply(t, &d, c)
		}
		d.rename(t.old)
		if d.Count > 0 {
			dst = append(dst, d)
			gave = true
		}
	case entryTable:
		dst = t.roll(e.Name, c, dst, depth+1)
		gave = true
	}
	if gave {
		for i := range e.Pools {
			dst = t.pool(&e.Pools[i], c, dst, depth+1)
		}
	}
	return dst
}

func ns(name string) string {
	if name == "" || strings.Contains(name, identifier.Separator) {
		return name
	}
	return identifier.Prefix + name
}

// table is a loot table file.
type table struct {
	Pools []pool `json:"pools"`
}

type pool struct {
	Conditions []Condition `json:"conditions"`
	Rolls      intRange    `json:"rolls"`
	Bonus      floatRange  `json:"bonus_rolls"`
	Tiers      *tiers      `json:"tiers"`
	Entries    []entry     `json:"entries"`
}

type tiers struct {
	InitialRange int32   `json:"initial_range"`
	BonusRolls   int32   `json:"bonus_rolls"`
	BonusChance  float32 `json:"bonus_chance"`
}

type entry struct {
	Type       string      `json:"type"`
	Name       string      `json:"name"`
	Weight     *int32      `json:"weight"`
	Quality    int32       `json:"quality"`
	Conditions []Condition `json:"conditions"`
	Functions  []function  `json:"functions"`
	Pools      []pool      `json:"pools"`
}

// weight is weight + quality * luck, rounded down, at least 0.
func (e *entry) weight(luck float32) int32 {
	w := int32(1)
	if e.Weight != nil {
		w = *e.Weight
	}
	return max(int32(math.Floor(float64(float32(w)+float32(e.Quality)*luck))), 0)
}

// intRange is a number or {min, max}, read as BDS reads rolls: floats rounded down.
type intRange struct{ Min, Max int32 }

func (r *intRange) UnmarshalJSON(b []byte) error {
	var f floatRange
	if err := f.UnmarshalJSON(b); err != nil {
		return err
	}
	*r = f.whole()
	return nil
}

// floatRange is a number, [min, max] or {min, max}.
type floatRange struct{ Min, Max float32 }

// whole is the range with its ends rounded down.
func (r floatRange) whole() intRange {
	return intRange{Min: int32(math.Floor(float64(r.Min))), Max: int32(math.Floor(float64(r.Max)))}
}

func (r *floatRange) UnmarshalJSON(b []byte) error {
	var n float32
	if json.Unmarshal(b, &n) == nil {
		r.Min, r.Max = n, n
		return nil
	}
	var a []float32
	if json.Unmarshal(b, &a) == nil && len(a) == 2 {
		r.Min, r.Max = a[0], a[1]
		return nil
	}
	var o struct {
		Min *float32 `json:"min"`
		Max *float32 `json:"max"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	if o.Min != nil {
		r.Min = *o.Min
	}
	r.Max = r.Min
	if o.Max != nil {
		r.Max = *o.Max
	}
	return nil
}

// randomInt is min plus a random part of the range. It draws even when the range is one number: a
// container's slots depend on every draw, as on BDS.
func (r intRange) randomInt(rnd Random) int32 {
	n := r.Min
	if r.Max >= r.Min {
		n += rnd.Intn(r.Max - r.Min + 1)
	}
	return n
}

// Condition is one LootItem*Condition.
type Condition struct {
	Condition         string          `json:"condition"`
	Chance            float32         `json:"chance"`
	LootingMultiplier float32         `json:"looting_multiplier"`
	MaxChance         float32         `json:"max_chance"`
	DefaultChance     *float32        `json:"default_chance"`
	Peaceful          *float32        `json:"peaceful"`
	Easy              *float32        `json:"easy"`
	Normal            *float32        `json:"normal"`
	Hard              *float32        `json:"hard"`
	EntityType        string          `json:"entity_type"`
	Value             json.RawMessage `json:"value"`
	Domain            string          `json:"domain"`
	Properties        map[string]bool `json:"properties"`
	Tag               string          `json:"tag"`
	Operator          string          `json:"operator"`
	// tool is match_tool's own part.
	tool toolCondition
}

// UnmarshalJSON reads the condition; what match_tool asks is read only for it, as its keys
// mean other things elsewhere.
func (k *Condition) UnmarshalJSON(b []byte) error {
	type plain Condition
	if err := json.Unmarshal(b, (*plain)(k)); err != nil {
		return err
	}
	if k.Condition != conditionMatchTool {
		return nil
	}
	return json.Unmarshal(b, &k.tool)
}

func passes(cs []Condition, c *EntityContext) bool {
	for i := range cs {
		if !cs[i].Applies(c) {
			return false
		}
	}
	return true
}

// Applies runs the condition, turned round by a "!=" operator. BDS drops a condition whose
// name or operator it does not know, so that one stops nothing.
func (k *Condition) Applies(c *EntityContext) bool {
	switch k.Operator {
	case "", "==", operatorEquals:
		holds, known := k.holds(c)
		return holds || !known
	case "!=", operatorNot:
		holds, known := k.holds(c)
		return !holds || !known
	}
	return true
}

// holds is the condition itself; known is false for a name BDS does not know, or a question
// nobody can answer. Draws come in BDS's order: a chance condition draws once.
func (k *Condition) holds(c *EntityContext) (holds, known bool) {
	switch k.Condition {
	case conditionRandomChance:
		return k.Chance > c.Random.Float(), true
	case conditionRandomChanceWithLooting:
		// BDS: chance + looting * multiplier.
		return k.Chance+float32(c.Looting)*k.LootingMultiplier > c.Random.Float(), true
	case conditionRandomDifficultyChance:
		// reads default_chance, then each difficulty with it as the default;
		// draws once.
		return k.difficultyChance(c.Difficulty) > c.Random.Float(), true
	case conditionRandomRegionalDifficultyChance:
		// BDS: max_chance times the level's special multiplier.
		return c.Special*k.MaxChance > c.Random.Float(), true
	case conditionKilledByPlayer:
		return c.KillerPlayer, true
	case conditionKilledByPlayerOrPets:
		return c.KillerPlayer || c.KillerPet, true
	case conditionKilledByEntity:
		return c.Killer != "" && c.Killer == ns(k.EntityType), true
	case conditionDamagedByEntity:
		return c.Damager != "" && c.Damager == ns(k.EntityType), true
	case conditionEntityKilled:
		return c.Killed != "" && c.Killed == ns(k.EntityType), true
	case conditionPassengerOfEntity:
		return c.Vehicle != "" && c.Vehicle == ns(k.EntityType), true
	case conditionIsBaby:
		return c.Baby, true
	case conditionHasVariant:
		var v int32
		_ = json.Unmarshal(k.Value, &v)
		return c.Variant == v, true
	case conditionHasMarkVariant:
		var v int32
		_ = json.Unmarshal(k.Value, &v)
		return c.MarkVariant == v, true
	case conditionEntityProperties:
		for name, want := range k.Properties {
			if name == propertyOnFire && c.OnFire != want {
				return false, true
			}
		}
		return true, true
	case conditionBoolProperty:
		if c.BoolProperty == nil {
			return false, true
		}
		got, ok := c.BoolProperty(k.Domain)
		var want bool
		_ = json.Unmarshal(k.Value, &want)
		return ok && got == want, true
	case conditionMatchTool:
		return k.tool.matches(c.Tool), true
	case conditionBiomeHasTag:
		if c.BiomeHasTag == nil {
			return false, false
		}
		return c.BiomeHasTag(k.Tag), true
	}
	return false, false
}

func (k *Condition) difficultyChance(d int32) float32 {
	def := float32(0)
	if k.DefaultChance != nil {
		def = *k.DefaultChance
	}
	pick := func(p *float32) float32 {
		if p != nil {
			return *p
		}
		return def
	}
	switch d {
	case 0:
		return pick(k.Peaceful)
	case 1:
		return pick(k.Easy)
	case 2:
		return pick(k.Normal)
	}
	return pick(k.Hard)
}

// enchantRandomlyLevels is how many levels enchant_randomly draws its level from, BDS's value.
const enchantRandomlyLevels = 30

// function is one loot function.
type function struct {
	Function   string          `json:"function"`
	Conditions []Condition     `json:"conditions"`
	Count      json.RawMessage `json:"count"`
	Limit      int32           `json:"limit"`
	Chance     float32         `json:"chance"`
	Damage     floatRange      `json:"damage"`
	Data       floatRange      `json:"data"`
	Values     floatRange      `json:"values"`
	Levels     floatRange      `json:"levels"`
	Treasure   bool            `json:"treasure"`
	ID         string          `json:"id"`
	Type       int32           `json:"type"`
	// Destination is exploration_map's structure.
	Destination string     `json:"destination"`
	Amplifier   floatRange `json:"amplifier"`
	Enchants    []struct {
		ID    string     `json:"id"`
		Level floatRange `json:"level"`
	} `json:"enchants"`
	// Effects are set_stew_effect's choices, each the stew's data value.
	Effects []struct {
		ID int32 `json:"id"`
	} `json:"effects"`
	// Enchantments are enchant_book_for_trading's choices, each with its level range.
	Enchantments []struct {
		Name string `json:"name"`
		Min  int32  `json:"min"`
		Max  int32  `json:"max"`
	} `json:"enchantments"`
}

// enchant gives the item an enchantment by name and level. A book becomes an enchanted book.
func (d *Drop) enchant(id string, level int32) {
	d.Enchants = append(d.Enchants, Enchant{ID: id, Level: level})
	if d.Name == itemname.Book {
		d.Name = itemname.EnchantedBook
	}
}

// apply runs the function of a table of t on d when its conditions pass.
func (f *function) apply(t *EntityTables, d *Drop, c *EntityContext) {
	if !passes(f.Conditions, c) {
		return
	}
	switch identifier.Short(f.Function) {
	case FunctionSetCount:
		// BDS: min plus a random part of the range.
		var r intRange
		if json.Unmarshal(f.Count, &r) == nil {
			d.Count = r.randomInt(c.Random)
		}
	case FunctionLootingEnchant:
		// BDS: with Looting, count + round((min + draw * (max - min)) * looting). A drop whose
		// count came out as 0 is gone by then: Looting does not bring it back.
		if c.Looting <= 0 || d.Count <= 0 {
			return
		}
		var r floatRange
		if json.Unmarshal(f.Count, &r) != nil {
			return
		}
		draw := c.Random.Float()
		d.Count += int32(math.Round(float64((draw*(r.Max-r.Min) + r.Min) * float32(c.Looting))))
		if f.Limit > 0 {
			d.Count = min(d.Count, f.Limit)
		}
	case FunctionEnchantRandomGear:
		// BDS: when chance * special beats the draw, enchant at level
		// special * random(18) + 5.
		if f.Chance*c.Special > c.Random.Float() {
			d.EnchantDraw = true
			d.EnchantLevel = int32(c.Special*float32(c.Random.Intn(18)) + 5)
		}
	case FunctionEnchantWithLevels:
		d.EnchantDraw = true
		d.EnchantLevel = randomFloatInt(f.Levels, c.Random)
		d.Treasure = f.Treasure
	case FunctionEnchantRandomly:
		// BDS: a draw at a random level under 30. Its treasure flag never lets treasure
		// enchantments in: BDS passes it as 1 extra enchantability.
		d.EnchantDraw = true
		d.EnchantLevel = c.Random.Intn(enchantRandomlyLevels)
		d.EnchantBonus = 0
		if f.Treasure {
			d.EnchantBonus = 1
		}
	case FunctionSpecificEnchants:
		for _, e := range f.Enchants {
			d.enchant(e.ID, randomFloatInt(e.Level, c.Random))
		}
	case FunctionEnchantBookForTrading:
		// One of the listed enchantments, picked evenly, at a level in its range (both
		// ends included), both drawn from the roll's random; a book becomes an enchanted
		// book. Matches BDS 1.26.70's vault rewards.
		if len(f.Enchantments) == 0 {
			return
		}
		e := f.Enchantments[c.Random.Intn(int32(len(f.Enchantments)))] //nolint:gosec // a short list
		lvl := intRange{Min: e.Min, Max: e.Max}.randomInt(c.Random)
		d.enchant(e.Name, lvl)
	case FunctionFurnaceSmelt:
		d.Smelt = true
	case FunctionSetDamage:
		// Nothing is drawn for an item without durability, such as a compass.
		if t.durable(d.Name) {
			d.Damage = f.Damage.Min + c.Random.Float()*(f.Damage.Max-f.Damage.Min)
		}
	case FunctionSetStewEffect:
		// One of the listed effects, picked evenly.
		if len(f.Effects) > 0 && d.Name == itemname.SuspiciousStew {
			d.Data = f.Effects[c.Random.Intn(int32(len(f.Effects)))].ID //nolint:gosec // a short list
		}
	case FunctionSetData:
		d.Data = randomFloatInt(f.Data, c.Random)
	case FunctionRandomAuxValue:
		d.Data = randomFloatInt(f.Values, c.Random)
	case FunctionSetDataFromColorIndex:
		d.Data = c.Color
	case FunctionSetPotion:
		d.Potion = f.ID
	case FunctionSetBannerDetails:
		d.Banner = f.Type
	case FunctionExplorationMap:
		d.Map = f.Destination
	case FunctionSetOminousBottleAmplifier:
		d.Ominous = randomFloatInt(f.Amplifier, c.Random)
	}
}

// randomFloatInt is a whole number from a range, its ends rounded down, drawn as [intRange.randomInt] does.
func randomFloatInt(r floatRange, rnd Random) int32 { return r.whole().randomInt(rnd) }

// SpecialMultiplier is BDS's level special multiplier (ServerLevel), the clamped
// regional difficulty: difficulty * (0.75 + a time part + a moon part + 0.375, 0.5 on hard,
// the moon and fixed parts halved on easy), then 2 to 4 mapped to 0 to 1. The time part
// is 0.25 once the world tick passes 1.5; the moon part is a quarter of the moon's
// brightness, at most the time part. Peaceful is 0.
func SpecialMultiplier(difficulty int32, worldTick int64, dayTime int64) float32 {
	if difficulty <= 0 {
		return 0
	}
	moon := [8]float32{1, 0.75, 0.5, 0.25, 0, 0.25, 0.5, 0.75}[daytime.MoonPhase(dayTime)]
	t := float32(worldTick) - 0.5
	timePart := max(t, 0) * 0.25
	if t > 1 {
		timePart = 0.25
	}
	extra := min(timePart, max(moon*0.25, 0))
	if difficulty == 3 {
		extra += 0.5
	} else {
		extra += 0.375
	}
	if difficulty == 1 {
		extra *= 0.5
	}
	r := float32(difficulty) * (timePart + 0.75 + extra)
	switch {
	case r < 2:
		return 0
	case r > 4:
		return 1
	}
	return (r - 2) * 0.5
}

// rename gives a drop with an old item name its current one. A name that split by data uses the
// data up.
func (d *Drop) rename(old *data.OldItemNames) {
	now, byData := old.Current(d.Name, d.Data)
	d.Name = now
	if byData {
		d.Data = -1
	}
}
