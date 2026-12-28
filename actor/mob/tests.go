package mob

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/entity/sensor"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// The filter tests beyond the core ones in host.go, by what answers them: the mob itself (or
// another mob's snapshot), a player (PlayerInfo), or the world around the mob (Env). Those that
// say so match BDS; the others are written from their names and vanilla's use of them.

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
	// Equipment appends the items in the slots a filter domain names (filtername's Domain
	// words).
	Equipment(domain string, dst []string) []string
	// EquipmentEnchanted reports an item with the enchantment in the slots a filter domain
	// names.
	EquipmentEnchanted(domain, enchantment string) bool
	// ItemTags are an item's tags.
	ItemTags(item string) []string
}

// BDS's actor flag numbers only the filter tests read.
const (
	flagOnFire   = protocol.EntityDataFlagOnFire
	flagSleeping = protocol.EntityDataFlagSleeping
	// flagInvisible is an entity nobody sees, as with the invisibility effect.
	flagInvisible = protocol.EntityDataFlagInvisible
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
	case filtername.HasContainerOpen:
		// BDS 1.26.60: only a player can have one open.
		return definition.CompareBool(op, p != nil && p.ContainerOpen(), test.Bool()), true
	case filtername.HasEquipment:
		if m != nil && domainOf(test) == domainInventory {
			return definition.CompareBool(op, m.inventoryHas(test.Text(), false), true), true
		}
		if eq := mobEquip(m, s); eq != nil {
			has := slices.Contains(equipmentNames(eq, domainOf(test), nil), ns(test.Text()))
			return definition.CompareBool(op, has, true), true
		}
		return definition.CompareBool(op, t.equipped(p, test, false), true), true
	case filtername.HasEquipmentTag:
		if m != nil && domainOf(test) == domainInventory {
			return definition.CompareBool(op, m.inventoryHas(test.Text(), true), true), true
		}
		if eq := mobEquip(m, s); eq != nil {
			return definition.CompareBool(op, t.m.equipmentTagged(eq, domainOf(test), test.Text()), true), true
		}
		return definition.CompareBool(op, t.equipped(p, test, true), true), true
	case filtername.AllSlotsEmpty:
		// Matches BDS: the value names the slots, and only the operator turns the answer round.
		slots := test.Text()
		if slots == "" {
			slots = filtername.DomainAny
		}
		return definition.CompareBool(op, t.firstItem(slots, p, m, s) == "", true), true
	case filtername.IsSneakHeld, filtername.IsSneaking:
		return definition.CompareBool(op, p != nil && p.Sneaking(), test.Bool()), true
	case filtername.IsSprinting:
		return definition.CompareBool(op, p != nil && p.Sprinting(), test.Bool()), true
	case filtername.HasAbility:
		return definition.CompareBool(op, p != nil && p.HasAbility(test.Text()), true), true
	case filtername.RiderCount:
		return definition.Compare(op, int32(len(a.Riders())), rawInt(test)), true //nolint:gosec // a rider count
	case filtername.IsRiding:
		return definition.CompareBool(op, a.Vehicle() != behavior.NoID, test.Bool()), true
	case filtername.HasRangedWeapon:
		// As BDS: a bow or crossbow in the main hand.
		held := t.firstItem(filtername.DomainMainHand, p, m, s)
		ranged := held == itemname.Bow || held == itemname.Crossbow
		return definition.CompareBool(op, ranged, test.Bool()), true
	case filtername.IsOwner:
		// The subject owns the mob running the filter.
		owns := t.self != nil && a.ID() != behavior.NoID && t.self.Owner() == a.ID()
		return definition.CompareBool(op, owns, test.Bool()), true
	case filtername.HasDamagedEquipment:
		return definition.CompareBool(op, t.damagedEquipment(test, mobEquip(m, s)), true), true
	case filtername.IsRidingSelf:
		// The subject rides the mob running the filter.
		rides := t.self != nil && a.Vehicle() != behavior.NoID && a.Vehicle() == t.self.ID()
		return definition.CompareBool(op, rides, test.Bool()), true
	case filtername.IsVehicleFamily:
		// The subject rides an actor of the family (a player on a happy ghast).
		var fam []string
		if id := a.Vehicle(); id != behavior.NoID {
			if v := env.Actor(r, id); v != nil {
				fam = families(v)
			}
		}
		return definition.CompareBool(op, slices.Contains(fam, test.Text()), true), true
	case filtername.IsControllingPassengerFamily:
		// The subject's first rider, who steers it, is of the family.
		var fam []string
		if riders := a.Riders(); len(riders) > 0 {
			if c := env.Actor(r, riders[0]); c != nil {
				fam = families(c)
			}
		}
		return definition.CompareBool(op, slices.Contains(fam, test.Text()), true), true
	case filtername.InCaravan:
		c, ok := a.(behavior.CaravanMember)
		return definition.CompareBool(op, ok && c.InCaravan(), test.Bool()), true
	case filtername.IsLeashedTo:
		// The mob the filter belongs to is on a leash the subject holds.
		return definition.CompareBool(op, leashHolderOf(t.self) == a.ID(), test.Bool()), true
	case filtername.HasNametag:
		return definition.CompareBool(op, hasNameTag(a), test.Bool()), true
	case filtername.IsAvoidingMobs:
		return definition.CompareBool(op, a.Flag(behavior.FlagAvoidingMobs), test.Bool()), true
	case filtername.HasSameEquipmentInSlotAs:
		// Matches BDS: what the subject holds against what the mob the filter belongs to
		// holds; two empty slots are not the same.
		slot := domainOf(test)
		own := t.firstItem(slot, nil, t.m, nil)
		same := own != "" && own == t.firstItem(slot, p, m, s)
		return definition.CompareBool(op, same, test.Bool()), true
	case filtername.HasTradeSupply:
		return definition.CompareBool(op, m != nil && m.tradeSupply(), test.Bool()), true
	case filtername.HasDamage:
		return definition.CompareBool(op, m != nil && m.lastDamageIs(test.Text()), true), true
	case filtername.TakingFireDamage:
		last, ok := lastDamage(m)
		return definition.CompareBool(op, ok && last.Cause == CauseFire, test.Bool()), true
	case filtername.OnHotBlock:
		return definition.CompareBool(op, m != nil && m.onHotBlock, test.Bool()), true
	case filtername.IsVisible:
		return definition.CompareBool(op, !a.Flag(flagInvisible), test.Bool()), true
	case filtername.IsRaider:
		raids := m != nil && m.raider() || s != nil && s.raider
		return definition.CompareBool(op, raids, test.Bool()), true
	case filtername.HasSilkTouch:
		silk := t.enchanted(filtername.DomainMainHand, enchantname.SilkTouch, p, m, s)
		return definition.CompareBool(op, silk, test.Bool()), true
	case filtername.ActorHasItemWithEnchantmentInSlot:
		return definition.CompareBool(op, t.enchanted(domainOf(test), test.Text(), p, m, s), true), true
	case filtername.OwnerDistance:
		// Matches BDS: only a player counts as the owner.
		owner := t.m.actor(ownerOf(m))
		return owner != nil && owner.IsPlayer() && definition.Compare(op, dist(a.Pos(), owner.Pos()), test.Float()), true
	case filtername.HomeDistance:
		d, ok := m.homeDistance()
		return ok && definition.Compare(op, d, test.Float()), true
	case filtername.HasMobEffect:
		return definition.CompareBool(op, t.hasMobEffect(a, m, s, test.Text()), true), true
	case filtername.Trusts:
		return definition.CompareBool(op, trusts(t.self, a.ID()), test.Bool()), true
	case filtername.IsColor:
		c, ok := colorNumber(test.Text())
		if !ok {
			c = rawInt(test)
		}
		return definition.Compare(op, looksOf(m, s).color, c), true
	case filtername.IsVariant, filtername.IsMarkVariant, filtername.IsSkinID:
		return definition.Compare(op, looksOf(m, s).tested(test.Name), rawInt(test)), true
	case filtername.YRotation:
		yaw := float32(math.Remainder(float64(a.BodyYaw()), 360))
		return definition.Compare(op, yaw, test.Float()), true
	case filtername.IsMoving:
		moving := m != nil && m.moving()
		return definition.CompareBool(op, moving, test.Bool()), true
	case filtername.IsNavigating:
		// True while the mob's navigation follows a path.
		return definition.CompareBool(op, m != nil && m.body.Nav.Following, test.Bool()), true
	case filtername.OnFire:
		return definition.CompareBool(op, a.Flag(flagOnFire), test.Bool()), true
	case filtername.IsPanicking:
		return definition.CompareBool(op, m != nil && m.panicking, test.Bool()), true
	case filtername.IsSitting:
		return definition.CompareBool(op, a.Flag(behavior.FlagSitting), test.Bool()), true
	case filtername.IsSleeping:
		return definition.CompareBool(op, a.Flag(flagSleeping), test.Bool()), true
	case filtername.IsLeashed:
		return definition.CompareBool(op, a.Flag(behavior.FlagLeashed), test.Bool()), true
	case filtername.IsTamed:
		return definition.CompareBool(op, a.Flag(behavior.FlagTamed), test.Bool()), true
	case filtername.IsPersistent:
		return definition.CompareBool(op, m != nil && m.persistent, test.Bool()), true
	case filtername.IsMissingHealth:
		missing := m != nil && m.hp.Value() < m.hp.Max()
		return definition.CompareBool(op, missing, test.Bool()), true
	case filtername.InContactWithWater:
		// As BDS: in water or rain, or a water bottle's
		// splash (not tracked yet). Another mob's snapshot knows only water.
		wet := m != nil && m.Wet() || s != nil && s.inWater
		return definition.CompareBool(op, wet, test.Bool()), true
	case filtername.InNether:
		return definition.CompareBool(op, a.Dimension() == dimensionNether, test.Bool()), true
	case filtername.InOverworld:
		return definition.CompareBool(op, a.Dimension() == dimensionOverworld, test.Bool()), true
	case filtername.WasLastHurtBy:
		by := t.other != nil && t.other.ID() == a.LastHurtByMob()
		return definition.CompareBool(op, by, test.Bool()), true
	case filtername.RandomChance:
		n := max(rawInt(test), 1)
		return definition.CompareBool(op, t.m.rnd.NextInt(n) == 0, true), true
	case filtername.InactivityTimer:
		idle := m != nil && m.noActionTime >= rawInt(test)*ticksPerSecond
		return definition.CompareBool(op, idle, true), true
	case filtername.DistanceToNearestPlayer:
		d, ok := t.nearestPlayer(a.Pos())
		return ok && definition.Compare(op, d, test.Float()), true
	case filtername.TargetDistance:
		tg := t.m.actor(a.Target())
		return tg != nil && definition.Compare(op, dist(a.Pos(), tg.Pos()), test.Float()), true
	}
	if r == nil {
		return false, true
	}
	pos := a.Pos()
	at := cellAt(pos)
	switch test.Name {
	case filtername.HasBiomeTag:
		tags, ok := env.BiomeTags(r, at)
		return ok && definition.CompareBool(op, slices.Contains(tags, test.Text()), true), true
	case filtername.IsBiome:
		name, ok := env.BiomeName(r, at)
		return ok && definition.CompareBool(op, ns(name) == ns(test.Text()), true), true
	case filtername.IsSnowCovered:
		// BDS reads the biome at the mob's block.
		se, ok := env.(SnowEnv)
		if !ok {
			return false, true
		}
		snowy, ok := se.SnowCovered(r, at)
		return ok && definition.CompareBool(op, snowy, test.Bool()), true
	case filtername.IsTemperatureValue:
		// BDS reads the biome's temperature at the mob's block; false where none is known.
		v, ok := env.Temperature(r, at)
		return ok && definition.Compare(op, v, test.Float()), true
	case filtername.IsBoundToCreakingHeart:
		return definition.CompareBool(op, m != nil && m.boundToHeart(), test.Bool()), true
	case filtername.HourlyClockTime:
		return definition.Compare(op, env.DayTime()%dayTicks, rawInt(test)), true
	case filtername.IsGameRule:
		v, ok := env.GameRule(strings.ToLower(test.DomainText()))
		return ok && definition.CompareBool(op, v, test.Bool()), true
	case filtername.IsUnderground:
		// Matches BDS: not seeing the sky from the mob's own block, by the same height
		// map test as burns_in_daylight, in every dimension.
		return definition.CompareBool(op, !CanSeeSky(r, at), test.Bool()), true
	case filtername.IsBrightness:
		// Matches BDS: the subject's actor brightness, through the dimension's brightness ramp.
		box := a.Box()
		b, _ := goalWorld{&t.m.v}.actorBrightness(pos.X, box.Min.Y, pos.Z, box.Max.Y-box.Min.Y)
		return definition.Compare(op, b, test.Float()), true
	case filtername.IsInVillage:
		return definition.CompareBool(op, t.m.rt.villageAt(r, pos), test.Bool()), true
	case filtername.RedstoneStrengthAtPosition:
		// Matches BDS: the redstone in the block of the subject's feet and what gives power into it.
		return definition.Compare(op, float32(env.RedstonePower(r, at)), test.Float()), true
	case filtername.InBlock:
		return definition.CompareBool(op, t.boxHasBlock(a.Box(), ns(test.Text())), true), true
	case filtername.Weather, filtername.WeatherAtPosition:
		return definition.CompareBool(op, weatherIs(test.Text(), env.Rain(r), env.Thunder(r)), true), true
	}
	return t.unknown(test)
}

// unknown fails a test nothing here answers, and tells the log.
func (t tester) unknown(test *definition.Test) (pass, resolved bool) {
	t.m.rt.Log.Debug(UnknownTest, "type", t.m.typ, "test", test.Name)
	return false, true
}

// UnknownTest is the log message about a filter test the runtime has no answer for.
const UnknownTest = "mob filter test not known"

// villageAt reports a village around p. Runs: any core, read only.
func (rt *Runtime) villageAt(r *world.Region, p behavior.Vec3) bool {
	if rt.Villages == nil {
		return false
	}
	mgr := rt.Villages.Manager(r)
	if mgr == nil {
		return false
	}
	_, ok := mgr.At(p)
	return ok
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
	case filtername.IsBlock:
		id, _ := r.Block(at, 0)
		return definition.CompareBool(test.Operator, t.m.rt.Blocks.reg.Name(id) == ns(test.Text()), true), true
	case filtername.IsWaterlogged:
		// Water in the block's second layer, as BDS's.
		id, ok := r.Block(at, 1)
		wet := ok && t.m.rt.Blocks.reg.Properties(id).Material == materialWater
		return definition.CompareBool(test.Operator, wet, test.Bool()), true
	}
	return t.unknown(test)
}

// equipped is has_equipment and has_equipment_tag: an item (or an item with the tag) in the
// slots the domain names, for a player (a mob's own slots are read from its equipment).
func (t tester) equipped(p PlayerInfo, test *definition.Test, tag bool) bool {
	if p == nil {
		return false
	}
	want := test.Text()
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

// looks are the values the variant tests read: what the mob shows now, so a dyed sheep has its dye's
// colour whatever colour it appeared with.
type looks struct {
	variant, markVariant, skinID, color int32
}

// looksOf is what the mob behind a test's subject shows, all 0 for a player.
func looksOf(m *Mob, s *Snapshot) looks {
	switch {
	case m != nil:
		return looks{variant: m.Variant(), markVariant: m.MarkVariant(), skinID: m.SkinID(), color: m.Color()}
	case s != nil:
		return s.looks
	}
	return looks{}
}

// tested is the value the variant test of the name reads (is_color has words of its own).
func (l looks) tested(name string) int32 {
	switch name {
	case filtername.IsMarkVariant:
		return l.markVariant
	case filtername.IsSkinID:
		return l.skinID
	}
	return l.variant
}

// intComponent reads the "value" of a component such as minecraft:variant, 0 without it.
func intComponent(c definition.Group, name string) int32 {
	raw, ok := c[name]
	if !ok {
		return 0
	}
	var v struct {
		Value *float32 `json:"value"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Value == nil {
		return 0
	}
	return int32(*v.Value)
}

// weatherIs is the weather tests' values: clear, precipitation (rain or snow), rain, snow
// and thunderstorm. Rain and snow are not told apart by biome yet.
func weatherIs(v string, rain, thunder float32) bool {
	switch v {
	case filtername.WeatherClear:
		return rain <= 0
	case filtername.WeatherPrecipitation, filtername.WeatherRain, filtername.WeatherSnow:
		return rain > 0
	case filtername.WeatherThunderstorm:
		return thunder > 0
	}
	return false
}

// domainOf is the equipment a test looks at, by its word or its number, any when it does not say.
func domainOf(test *definition.Test) string {
	if d := test.DomainText(); d != "" {
		return d
	}
	if n, ok := test.DomainNumber(); ok {
		if d, ok := filtername.DomainNumbered(n); ok {
			return d
		}
	}
	return filtername.DomainAny
}

// firstItem is the name of the first item in the slots a domain names, of the player or the mob
// behind a test's subject; empty when they hold nothing.
func (t tester) firstItem(domain string, p PlayerInfo, m *Mob, s *Snapshot) string {
	var buf [EquipSlots]string
	items := buf[:0]
	if eq := mobEquip(m, s); eq != nil {
		items = equipmentNames(eq, domain, items)
	} else if p != nil {
		items = p.Equipment(domain, items)
	}
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

// enchanted reports an item with the enchantment in the slots a domain names, of the player or
// the mob behind a test's subject.
func (t tester) enchanted(domain, enchantment string, p PlayerInfo, m *Mob, s *Snapshot) bool {
	eq := mobEquip(m, s)
	if eq == nil {
		return p != nil && p.EquipmentEnchanted(domain, enchantment)
	}
	h, ok := t.m.hooks.(EnchantHooks)
	if !ok {
		return false
	}
	var buf [EquipSlots]int
	for _, k := range equipmentSlots(domain, buf[:0]) {
		if it := eq[k]; !it.Empty() && h.ItemEnchanted(it, enchantment) {
			return true
		}
	}
	return false
}

// lastDamage is the damage the mob's damage sensor recorded last, false without a sensor.
func lastDamage(m *Mob) (sensor.LastDamage, bool) {
	if m == nil || m.sensors == nil || m.sensors.Damage == nil {
		return sensor.LastDamage{}, false
	}
	return m.sensors.Damage.Last(), true
}

// lastDamageIs is has_damage: the damage the damage sensor deals with was enough to kill
// ([filtername.DamageFatal]) or had the cause.
func (m *Mob) lastDamageIs(what string) bool {
	last, ok := lastDamage(m)
	if !ok {
		return false
	}
	if what == filtername.DamageFatal {
		return last.Fatal
	}
	cause, known := DamageCauseNamed(what)
	return known && last.Cause == cause
}

// ownerOf is the owner of the mob, NoID for a subject that is not the mob itself.
func ownerOf(m *Mob) behavior.ID {
	if m == nil {
		return behavior.NoID
	}
	return m.owner
}

func dist(a, b behavior.Vec3) float32 {
	dx, dy, dz := a.X-b.X, a.Y-b.Y, a.Z-b.Z
	return float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
}

// rawInt reads a test's value, a number or a numeric string, as an integer.
func rawInt(test *definition.Test) int32 {
	f := test.Float()
	if f == 0 {
		if n, err := strconv.Atoi(strings.Trim(string(test.Value), `"`)); err == nil {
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
	want := ns(test.Text())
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
	id, ok := h.EffectID(identifier.Short(name))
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

// hasGroup reports a component group added and not removed since.
func (m *Mob) hasGroup(name string) bool {
	has := false
	for _, s := range m.inst.Stack() {
		if s.Group == name {
			has = s.Added
		}
	}
	return has
}

// leashHolderOf is the entity holding a's leash, NoID for none and for what is not a mob.
func leashHolderOf(a behavior.Actor) behavior.ID {
	switch o := a.(type) {
	case *Mob:
		return o.leashHolder
	case stateMob:
		return o.leashHolder
	case *Snapshot:
		return o.leashHolder
	}
	return behavior.NoID
}

// hasNameTag reports whether a has a name: a mob its name tag, a player always its own name.
func hasNameTag(a behavior.Actor) bool {
	switch o := a.(type) {
	case *Mob:
		return o.Named()
	case *Snapshot:
		return o.named
	}
	return a.IsPlayer()
}

// cellAt is the block p lies in.
func cellAt(p behavior.Vec3) cube.Pos {
	return cube.Pos{int(math.Floor(float64(p.X))), int(math.Floor(float64(p.Y))), int(math.Floor(float64(p.Z)))}
}
