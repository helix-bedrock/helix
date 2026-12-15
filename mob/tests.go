package mob

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/world/cube"
)

// The filter tests beyond the core ones in host.go, by what answers them: the mob itself (or
// another mob's snapshot), a player (PlayerInfo), or the world around the mob (Env). Written
// from the test names and vanilla's use of them, not yet checked against BDS 1.26.60's filter
// test classes one by one. Mobs have no equipment, riders, owners, effects or name tags yet,
// so those tests answer as BDS would for a mob without them.

// PlayerInfo is what the filter tests ask about a player beyond behavior.Actor. The player
// package's actor implements it. Its methods only read and may run while mobs think.
type PlayerInfo interface {
	// Sneaking reports the player sneaking.
	Sneaking() bool
	// Sprinting reports the player sprinting.
	Sprinting() bool
	// ContainerOpen reports that the player has a plain container window (a chest's
	// type) open, for has_container_open.
	ContainerOpen() bool
	// HasAbility reports one of the player's abilities by its filter name (instabuild,
	// invulnerable, flying, mayfly and the rest).
	HasAbility(name string) bool
	// Equipment appends the items in the slots a filter domain names ("hand", "main_hand",
	// "offhand", "head", "torso", "leg", "feet", "armor", "inventory", "any").
	Equipment(domain string, dst []string) []string
	// ItemTags are an item's tags.
	ItemTags(item string) []string
}

// BDS's actor flag numbers only the filter tests read.
const (
	flagOnFire   = 0
	flagSleeping = 76
)

const (
	// dayTicks is a day's length, for hourly_clock_time.
	dayTicks = 24000
	// ticksPerSecond turns the seconds in filter values into ticks.
	ticksPerSecond = 20
)

// moving reports the mob moving this tick.
func (m *Mob) moving() bool {
	dx, dy, dz := m.body.Pos.X-m.body.PrevPos.X, m.body.Pos.Y-m.body.PrevPos.Y, m.body.Pos.Z-m.body.PrevPos.Z
	return dx*dx+dy*dy+dz*dz > 1e-7
}

// more runs the tests that are not in host.go. a is the subject, m or s the mob behind it.
func (t tester) more(test *definition.Test, a behavior.Actor, m *Mob, s *Snapshot) (pass, resolved bool) {
	op := test.Operator
	p, _ := a.(PlayerInfo)
	env, r := t.m.rt.Env, t.m.v.r
	switch test.Name {
	case "has_container_open":
		// BDS 1.26.60: only a player can have one open.
		return definition.CompareBool(op, p != nil && p.ContainerOpen(), rawBool(test.Value)), true
	case "has_equipment":
		if m != nil && domainOf(test) == domainInventory {
			return definition.CompareBool(op, m.inventoryHas(rawString(test.Value), false), true), true
		}
		if eq := mobEquip(m, s); eq != nil {
			has := slices.Contains(equipmentNames(eq, domainOf(test), nil), ns(rawString(test.Value)))
			return definition.CompareBool(op, has, true), true
		}
		return definition.CompareBool(op, t.equipped(p, test, false), true), true
	case "has_equipment_tag":
		if m != nil && domainOf(test) == domainInventory {
			return definition.CompareBool(op, m.inventoryHas(rawString(test.Value), true), true), true
		}
		if eq := mobEquip(m, s); eq != nil {
			return definition.CompareBool(op, t.m.equipmentTagged(eq, domainOf(test), rawString(test.Value)), true), true
		}
		return definition.CompareBool(op, t.equipped(p, test, true), true), true
	case "all_slots_empty":
		var empty bool
		if eq := mobEquip(m, s); eq != nil {
			empty = len(equipmentNames(eq, domainOf(test), nil)) == 0
		} else {
			empty = p == nil || len(p.Equipment(domainOf(test), nil)) == 0
		}
		return definition.CompareBool(op, empty, rawBool(test.Value)), true
	case "is_sneak_held", "is_sneaking":
		return definition.CompareBool(op, p != nil && p.Sneaking(), rawBool(test.Value)), true
	case "is_sprinting":
		return definition.CompareBool(op, p != nil && p.Sprinting(), rawBool(test.Value)), true
	case "has_ability":
		return definition.CompareBool(op, p != nil && p.HasAbility(rawString(test.Value)), true), true
	case "rider_count":
		return definition.Compare(op, int32(len(a.Riders())), rawInt(test.Value)), true //nolint:gosec // a rider count
	case "is_riding":
		return definition.CompareBool(op, a.Vehicle() != behavior.NoID, rawBool(test.Value)), true
	case "has_ranged_weapon":
		// As BDS: a bow or crossbow in the main hand.
		var hand []string
		if eq := mobEquip(m, s); eq != nil {
			hand = equipmentNames(eq, "hand", nil)
		} else if p != nil {
			hand = p.Equipment("hand", nil)
		}
		ranged := slices.ContainsFunc(hand, func(n string) bool { return n == itemname.Bow || n == itemname.Crossbow })
		return definition.CompareBool(op, ranged, rawBool(test.Value)), true
	case "is_owner":
		// The subject owns the mob running the filter.
		owns := t.self != nil && a.ID() != behavior.NoID && t.self.Owner() == a.ID()
		return definition.CompareBool(op, owns, rawBool(test.Value)), true
	case "has_damaged_equipment":
		return definition.CompareBool(op, t.damagedEquipment(test, mobEquip(m, s)), true), true
	case "is_riding_self":
		// The subject rides the mob running the filter.
		rides := t.self != nil && a.Vehicle() != behavior.NoID && a.Vehicle() == t.self.ID()
		return definition.CompareBool(op, rides, rawBool(test.Value)), true
	case "is_vehicle_family":
		// The subject rides an actor of the family (a player on a happy ghast).
		var fam []string
		if id := a.Vehicle(); id != behavior.NoID {
			if v := env.Actor(r, id); v != nil {
				fam = families(v)
			}
		}
		return definition.CompareBool(op, slices.Contains(fam, rawString(test.Value)), true), true
	case "is_controlling_passenger_family":
		// The subject's first rider, who steers it, is of the family.
		var fam []string
		if riders := a.Riders(); len(riders) > 0 {
			if c := env.Actor(r, riders[0]); c != nil {
				fam = families(c)
			}
		}
		return definition.CompareBool(op, slices.Contains(fam, rawString(test.Value)), true), true
	case "in_caravan", "is_leashed_to",
		"has_nametag", "is_avoiding_mobs",
		"has_same_equipment_in_slot_as", "has_trade_supply":
		// Nothing a mob or player can have yet: caravans, leash targets, name tags, avoiding
		// and trades are not hooked up.
		return definition.CompareBool(op, false, rawBool(test.Value)), true
	case "has_mob_effect":
		return definition.CompareBool(op, t.hasMobEffect(a, m, s, rawString(test.Value)), true), true
	case "trusts":
		return definition.CompareBool(op, trusts(t.self, a.ID()), rawBool(test.Value)), true
	case "is_variant", "is_mark_variant", "is_skin_id", "is_color":
		v, ok := intComponent(comps(m, s), variantComponents[test.Name])
		return ok && definition.Compare(op, v, rawInt(test.Value)), true
	case "y_rotation":
		yaw := float32(math.Remainder(float64(a.BodyYaw()), 360))
		return definition.Compare(op, yaw, rawFloat(test.Value)), true
	case "is_moving":
		moving := m != nil && m.moving()
		return definition.CompareBool(op, moving, rawBool(test.Value)), true
	case "is_navigating":
		// True while the mob's navigation follows a path.
		return definition.CompareBool(op, m != nil && m.body.Nav.Following, rawBool(test.Value)), true
	case "on_fire":
		return definition.CompareBool(op, a.Flag(flagOnFire), rawBool(test.Value)), true
	case "is_panicking":
		return definition.CompareBool(op, m != nil && m.panicking, rawBool(test.Value)), true
	case "is_sitting":
		return definition.CompareBool(op, a.Flag(behavior.FlagSitting), rawBool(test.Value)), true
	case "is_sleeping":
		return definition.CompareBool(op, a.Flag(flagSleeping), rawBool(test.Value)), true
	case "is_leashed":
		return definition.CompareBool(op, a.Flag(behavior.FlagLeashed), rawBool(test.Value)), true
	case "is_tamed":
		return definition.CompareBool(op, a.Flag(behavior.FlagTamed), rawBool(test.Value)), true
	case "is_persistent":
		return definition.CompareBool(op, m != nil && m.persistent, rawBool(test.Value)), true
	case "is_missing_health":
		missing := m != nil && m.hp.Value() < m.hp.Max()
		return definition.CompareBool(op, missing, rawBool(test.Value)), true
	case "in_contact_with_water":
		// As BDS: in water or rain, or a water bottle's
		// splash (not tracked yet). Another mob's snapshot knows only water.
		wet := m != nil && m.Wet() || s != nil && s.inWater
		return definition.CompareBool(op, wet, rawBool(test.Value)), true
	case "in_nether":
		return definition.CompareBool(op, a.Dimension() == 1, rawBool(test.Value)), true
	case "was_last_hurt_by":
		by := t.other != nil && t.other.ID() == a.LastHurtByMob()
		return definition.CompareBool(op, by, rawBool(test.Value)), true
	case "random_chance":
		n := max(rawInt(test.Value), 1)
		return definition.CompareBool(op, t.m.rnd.NextInt(n) == 0, true), true
	case "inactivity_timer":
		idle := m != nil && m.noActionTime >= rawInt(test.Value)*ticksPerSecond
		return definition.CompareBool(op, idle, true), true
	case "distance_to_nearest_player":
		d, ok := t.nearestPlayer(a.Pos())
		return ok && definition.Compare(op, d, rawFloat(test.Value)), true
	case "target_distance":
		tg := t.m.actor(a.Target())
		return tg != nil && definition.Compare(op, dist(a.Pos(), tg.Pos()), rawFloat(test.Value)), true
	}
	if r == nil {
		return false, true
	}
	pos := a.Pos()
	at := cube.Pos{int(math.Floor(float64(pos.X))), int(math.Floor(float64(pos.Y))), int(math.Floor(float64(pos.Z)))}
	switch test.Name {
	case "has_biome_tag":
		tags, ok := env.BiomeTags(r, at)
		return ok && definition.CompareBool(op, slices.Contains(tags, rawString(test.Value)), true), true
	case "is_biome":
		name, ok := env.BiomeName(r, at)
		return ok && definition.CompareBool(op, strings.TrimPrefix(name, "minecraft:") == strings.TrimPrefix(rawString(test.Value), "minecraft:"), true), true
	case "is_snow_covered":
		// BDS reads the biome at the mob's block.
		se, ok := env.(SnowEnv)
		if !ok {
			return false, true
		}
		snowy, ok := se.SnowCovered(r, at)
		return ok && definition.CompareBool(op, snowy, rawBool(test.Value)), true
	case "is_temperature_value":
		// BDS reads the biome's temperature at the mob's block; false where none is known.
		v, ok := env.Temperature(r, at)
		return ok && definition.Compare(op, v, rawFloat(test.Value)), true
	case "is_bound_to_creaking_heart":
		return definition.CompareBool(op, m != nil && m.boundToHeart(), rawBool(test.Value)), true
	case "hourly_clock_time":
		return definition.Compare(op, env.DayTime()%dayTicks, rawInt(test.Value)), true
	case "is_game_rule":
		v, ok := env.GameRule(strings.ToLower(rawString(test.Domain)))
		return ok && definition.CompareBool(op, v, rawBool(test.Value)), true
	case "is_underground":
		// Matches BDS: not seeing the sky from the mob's own block, by the same height
		// map test as burns_in_daylight, in every dimension.
		return definition.CompareBool(op, !canSeeSky(r, at), rawBool(test.Value)), true
	case "is_brightness":
		b := float32(r.Brightness(at.Add(cube.Pos{0, 1, 0}), uint8(min(max(env.SkyDarken(r), 0), 15)))) / 15 //nolint:gosec // clamped
		return definition.Compare(op, b, rawFloat(test.Value)), true
	case "in_block":
		return definition.CompareBool(op, t.boxHasBlock(a.Box(), ns(rawString(test.Value))), true), true
	case "weather", "weather_at_position":
		return definition.CompareBool(op, weatherIs(rawString(test.Value), env.Rain(r), env.Thunder(r)), true), true
	}
	return false, true
}

// boxHasBlock is in_block for an actor, matching BDS: the named block in either layer of any
// block the box covers, its corners floored and both ends included. Only the block's type is
// compared, not its state.
func (t tester) boxHasBlock(b behavior.Box, name string) bool {
	r, reg := t.m.v.r, t.m.rt.Blocks.reg
	for x := floor32(b.Min.X); x <= floor32(b.Max.X); x++ {
		for y := floor32(b.Min.Y); y <= floor32(b.Max.Y); y++ {
			for z := floor32(b.Min.Z); z <= floor32(b.Max.Z); z++ {
				at := cube.Pos{int(x), int(y), int(z)}
				for layer := range uint8(2) {
					if id, ok := r.Block(at, layer); ok && reg.Name(id) == name {
						return true
					}
				}
			}
		}
	}
	return false
}

// blockTest runs a test on the block subject.
func (t tester) blockTest(test *definition.Test) (pass, resolved bool) {
	r := t.m.v.r
	if !t.hasPos || r == nil {
		return false, false
	}
	at := cube.Pos{int(t.pos.X), int(t.pos.Y), int(t.pos.Z)}
	switch test.Name {
	case "is_block":
		id, _ := r.Block(at, 0)
		return definition.CompareBool(test.Operator, t.m.rt.Blocks.reg.Name(id) == ns(rawString(test.Value)), true), true
	case "is_waterlogged":
		// Water in the block's second layer, as BDS's.
		id, ok := r.Block(at, 1)
		wet := ok && t.m.rt.Blocks.reg.Properties(id).Material == materialWater
		return definition.CompareBool(test.Operator, wet, rawBool(test.Value)), true
	}
	return false, true
}

// equipped is has_equipment and has_equipment_tag: an item (or an item with the tag) in the
// slots the domain names, for a player (a mob's own slots are read from its equipment).
func (t tester) equipped(p PlayerInfo, test *definition.Test, tag bool) bool {
	if p == nil {
		return false
	}
	want := rawString(test.Value)
	if !tag {
		name, ok := itemWithoutAux(want)
		if !ok {
			return false
		}
		want = ns(name)
	}
	for _, item := range p.Equipment(domainOf(test), nil) {
		if !tag && item == want || tag && slices.Contains(p.ItemTags(item), want) {
			return true
		}
	}
	return false
}

// itemWithoutAux reads a filter's item named the old way, "name:aux" ("bucket:0" is an empty
// bucket): the name, and false for an aux value other than 0, which only old item numberings
// used and nothing in the slots carries now.
func itemWithoutAux(v string) (string, bool) {
	i := strings.LastIndexByte(v, ':')
	if i < 0 {
		return v, true
	}
	aux, err := strconv.Atoi(v[i+1:])
	if err != nil {
		return v, true
	}
	return v[:i], aux == 0
}

// nearestPlayer is the distance to the nearest player of the region.
func (t tester) nearestPlayer(p behavior.Vec3) (float32, bool) {
	r := t.m.v.r
	if r == nil {
		return 0, false
	}
	best, found := float32(math.MaxFloat32), false
	for _, pl := range t.m.rt.Env.Players(r, nil) {
		if d := dist(p, pl.Pos()); d < best {
			best, found = d, true
		}
	}
	return best, found
}

// mobEquip is the equipment of the mob behind a test's subject, nil for a player.
func mobEquip(m *Mob, s *Snapshot) *[EquipSlots]behavior.Item {
	switch {
	case m != nil:
		return &m.equip
	case s != nil:
		return &s.equip
	}
	return nil
}

// variantComponents are the components the variant tests read their value from.
var variantComponents = map[string]string{
	"is_variant": "minecraft:variant", "is_mark_variant": "minecraft:mark_variant",
	"is_skin_id": "minecraft:skin_id", "is_color": "minecraft:color",
}

func comps(m *Mob, s *Snapshot) definition.Group {
	switch {
	case m != nil:
		return m.inst.Components()
	case s != nil:
		return s.comps
	}
	return nil
}

// intComponent reads the "value" of a component such as minecraft:variant.
func intComponent(c definition.Group, name string) (int32, bool) {
	raw, ok := c[name]
	if !ok {
		return 0, false
	}
	var v struct {
		Value *float32 `json:"value"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Value == nil {
		return 0, false
	}
	return int32(*v.Value), true
}

// weatherIs is the weather tests' values: clear, precipitation (rain or snow), rain, snow
// and thunderstorm. Rain and snow are not told apart by biome yet.
func weatherIs(v string, rain, thunder float32) bool {
	switch v {
	case "clear":
		return rain <= 0
	case "precipitation", "rain", "snow":
		return rain > 0
	case "thunderstorm":
		return thunder > 0
	}
	return false
}

// domainOf is the equipment a test looks at, any when it does not say.
func domainOf(test *definition.Test) string {
	if d := rawString(test.Domain); d != "" {
		return d
	}
	return "any"
}

func dist(a, b behavior.Vec3) float32 {
	dx, dy, dz := a.X-b.X, a.Y-b.Y, a.Z-b.Z
	return float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
}

// rawInt reads a number or a numeric string as an integer.
func rawInt(raw []byte) int32 {
	f := rawFloat(raw)
	if f == 0 {
		if n, err := strconv.Atoi(strings.Trim(string(raw), `"`)); err == nil {
			return int32(n) //nolint:gosec // a filter value
		}
	}
	return int32(f)
}

// domainInventory is the has_equipment domain of the mob's minecraft:inventory slots.
const domainInventory = "inventory"

// inventoryHas reports an item in the mob's inventory slots: the one a name means, or with
// tag, one carrying that item tag.
func (m *Mob) inventoryHas(want string, tag bool) bool {
	if m.items.Inventory == nil || m.rt.ItemRules == nil {
		return false
	}
	d := want
	if tag {
		d = `{"tags":"q.any_tag('` + want + `')"}`
	}
	for _, it := range m.inv.slots {
		if !it.Empty() && (m.rt.ItemRules.Matches(d, it) || !tag && HeldItem{Name: it.Name}.Matches(want)) {
			return true
		}
	}
	return false
}

// equipmentTagged is has_equipment_tag on a mob: an item with the tag in a slot the domain
// names, as a zombie in leather armour (minecraft:leather_tier) does not turn into a frostbite.
func (m *Mob) equipmentTagged(eq *[EquipSlots]behavior.Item, domain, tag string) bool {
	if m.rt.ItemRules == nil {
		return false
	}
	var buf [EquipSlots]int
	desc := ""
	for _, k := range equipmentSlots(domain, buf[:0]) {
		it := eq[k]
		if it.Empty() {
			continue
		}
		// Built only once something is worn, so a bare mob tests without allocating.
		if desc == "" {
			desc = `{"tags":"q.any_tag('` + tag + `')"}`
		}
		if m.rt.ItemRules.Matches(desc, it) {
			return true
		}
	}
	return false
}

// damagedEquipment is has_damaged_equipment: the item named in a slot of the domain, with
// damage taken. Only a mob's worn equipment answers; the engine says what is damaged.
func (t tester) damagedEquipment(test *definition.Test, eq *[EquipSlots]behavior.Item) bool {
	h, ok := t.m.hooks.(DamageHooks)
	if eq == nil || !ok {
		return false
	}
	want := ns(rawString(test.Value))
	var buf [EquipSlots]int
	for _, k := range equipmentSlots(domainOf(test), buf[:0]) {
		if it := eq[k]; !it.Empty() && it.Name == want && h.ItemDamaged(it) {
			return true
		}
	}
	return false
}

// healthActor is a non-mob subject that knows its health: a player.
type healthActor interface{ Health() float32 }

// moveActor is a non-mob subject that knows where it is standing: a player, whose
// in_water decides whether a drowned hunts it by day.
type moveActor interface {
	InWater() bool
	OnGround() bool
}

// playerInWater is in_water for a subject that is not a mob.
func playerInWater(a behavior.Actor, m *Mob, s *Snapshot) bool {
	p, ok := a.(moveActor)
	return ok && m == nil && s == nil && p.InWater()
}

// playerOnGround is on_ground for a subject that is not a mob.
func playerOnGround(a behavior.Actor, m *Mob, s *Snapshot) bool {
	p, ok := a.(moveActor)
	return ok && m == nil && s == nil && p.OnGround()
}

// effectActor is a non-mob subject that knows its effects: a player.
type effectActor interface{ HasEffect(id int32) bool }

// hasMobEffect is has_mob_effect: the subject has the named effect, or with no name any
// effect, as BDS's test (an empty value asks whether it has any effect at all).
func (t tester) hasMobEffect(a behavior.Actor, m *Mob, s *Snapshot, name string) bool {
	if name == "" {
		switch {
		case m != nil:
			return len(m.effects) > 0
		case s != nil:
			return len(s.effects) > 0
		}
		return false
	}
	h, ok := t.m.effectHooks()
	if !ok {
		return false
	}
	id, ok := h.EffectID(strings.TrimPrefix(name, "minecraft:"))
	if !ok {
		return false
	}
	switch {
	case m != nil:
		return m.HasEffect(int(id))
	case s != nil:
		return slices.Contains(s.effects, id)
	}
	if e, ok := a.(effectActor); ok {
		return e.HasEffect(id)
	}
	return false
}
