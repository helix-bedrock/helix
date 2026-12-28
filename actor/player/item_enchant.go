package player

import (
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/game/enchant"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol/packet"
)

// BDS 1.26.60's enchantment numbers.
const (
	breachPerLevel  = 0.15
	thornsPerLevel  = 0.15
	thornsFixedFrom = 11
	thornsFixedBase = 10
	thornsRandom    = 4
	// thornsWear is the wear a worn piece takes when its Thorns strikes back.
	thornsWear      = 3
	smiteLikeDamage = 2.5
	// fireAspectSeconds is how long Fire Aspect sets the target on fire, per level.
	fireAspectSeconds = 4
	// baneSlowTicks and baneSlowPerLevel make up Bane of Arthropods' Slowness: 20 ticks
	// plus a random part under 10 per level, at amplifier 0.
	baneSlowTicks    = 20
	baneSlowPerLevel = 10
	// familyArthropod is the mob family Bane of Arthropods acts on (Smite's is familyUndead).
	familyArthropod = "arthropod"
	densityPerFall  = 0.5
	damageThorns    = DamageCause(mob.CauseThorns)
)

// Enchantment is an enchantment's entry. Vanilla's carry BDS 1.26.60's numbers, on
// this same struct; plugins change them or add their own, before the server starts
// through Setup, or while it runs through Host.EditEnchantment.
type Enchantment struct {
	// ID is the ID saved in an item's "ench" list.
	ID   int16
	Name string
	// Translation is the key of the name the client shows.
	Translation string
	// Frequency is how often it comes up: BDS's are 1, 3, 10 and 30. It sets the weight
	// in a table's draw and the anvil's price.
	Frequency int32
	// Lootable lets it be picked for a random enchanted book.
	Lootable bool
	// Slots and SecondarySlots are the item kinds it goes on, as bits.
	Slots, SecondarySlots uint32
	// Group is the set it excludes itself from; 0 is none.
	Group int32
	// Activation is which of an item's three lists it is kept in.
	Activation uint8
	// MinLevel and MaxLevel bound a level from a table. A higher level on an item still
	// counts wherever a level is read.
	MinLevel, MaxLevel int32
	// MinCost and MaxCost are the enchanting power a level takes. A table's draw reads
	// MinCost, as BDS does; grindstones pay it back.
	MinCost, MaxCost func(level int32) int32
	// Compatible reports whether it may share an item with other. Nil is the group rule.
	Compatible func(self, other *Enchantment) bool
	// Treasure keeps it off tables unless asked for; Discoverable false always does.
	Treasure, Discoverable bool
	// Disabled takes it out of every draw.
	Disabled bool

	// ToolSpeed changes the held tool's speed when the enchantment is on it
	// at level. Nil changes nothing.
	ToolSpeed func(b *BreakInfo, level int16, speed float32) float32
	// Underwater, on the worn helmet, lifts the under-water slowdown.
	Underwater bool
	// DamageChance is the percent chance, at level, that an item with the
	// enchantment takes damage when it would (Unbreaking). Nil always
	// takes it.
	DamageChance func(level int16) int32
	// Melee is the damage the enchantment adds to attacker's hit on target. Nil adds none.
	// attacker is nil for a mob's hit; target is the player or mob hit.
	Melee func(attacker *Player, level int16, target Living) float32
	// Protection is what the enchantment, on worn armour, counts for against
	// damage of cause. Nil counts for nothing.
	Protection func(level int16, cause DamageCause) int32
	// Breach changes the share of a hit the target's armour takes off, for an
	// enchantment on the attacker's held item. Nil changes nothing.
	Breach func(level int16, share float32) float32
	// AfterHurt runs for each worn piece with the enchantment when attacker (a player or a
	// mob) hits wearer (a player or a mob). It returns the wear the piece then takes, 0 for
	// none (Thorns: 3 when it struck back).
	AfterHurt func(wearer, attacker Living, level int16) (wear int32)
	// AfterAttack runs on target after a melee hit by an item with the enchantment hurt it,
	// whether a player or a mob held the item (Fire Aspect, Bane of Arthropods).
	AfterAttack func(target Living, level int16)
	// Mends lets an item with it drink experience as it is picked up.
	Mends bool
	// Knockback makes its level count toward a hit's extra knockback.
	Knockback bool
	// SilkTouch and Fortune make its level count in what a broken block drops.
	SilkTouch, Fortune bool
	// Looting makes its level, on the killer's held item, count in what a mob drops.
	Looting bool
	// StaysWorn keeps armour with it on a player out of creative.
	StaysWorn bool
	// VanishesOnDeath destroys an item with it when the player dies and loses its items.
	VanishesOnDeath bool
	// Curse stays on through a blockname.Grindstone and pays nothing back.
	Curse bool
}

// compatibleWith is the enchantment's rule against other.
func (e *Enchantment) compatibleWith(other *Enchantment) bool {
	if e.Compatible != nil {
		return e.Compatible(e, other)
	}
	return groupCompatible(e, other)
}

// groupCompatible is BDS's base rule: no group, or not the same one.
func groupCompatible(e, other *Enchantment) bool { return e.Group == 0 || e.Group != other.Group }

// enchantOrder is the enchantments in ID order, for a draw.
func enchantOrder(all map[int16]*Enchantment) []*Enchantment {
	out := slices.Collect(maps.Values(all))
	slices.SortFunc(out, func(a, b *Enchantment) int { return int(a.ID) - int(b.ID) })
	return out
}

// itemHas reports whether an enchantment on s is registered and passes want. A removed
// enchantment counts for nothing.
func (g *gameplay) itemHas(s ItemStack, want func(e *Enchantment) bool) bool {
	found := false
	s.EachEnchant(func(id, _ int16) {
		if e, ok := g.enchant(id); ok && want(e) {
			found = true
		}
	})
	return found
}

// knownEnchants are the registered enchantments as [enchant.Book] asks for them.
type knownEnchants map[int16]*Enchantment

// kind is what the enchanting rules read of the enchantment.
func (e *Enchantment) kind() enchant.Kind {
	return enchant.Kind{
		ID: e.ID, Frequency: e.Frequency, Slots: e.Slots, SecondarySlots: e.SecondarySlots, Group: e.Group, Activation: e.Activation,
		MinLevel: e.MinLevel, MaxLevel: e.MaxLevel, MinCost: e.MinCost,
		Treasure: e.Treasure, Discoverable: e.Discoverable, Disabled: e.Disabled, Curse: e.Curse,
	}
}

// Kind is the enchantment with id, false for one that is not registered.
func (k knownEnchants) Kind(id int16) (enchant.Kind, bool) {
	e, ok := k[id]
	if !ok {
		return enchant.Kind{}, false
	}
	return e.kind(), true
}

// Kinds are all of them, in ID order.
func (k knownEnchants) Kinds() []enchant.Kind {
	order := enchantOrder(k)
	out := make([]enchant.Kind, len(order))
	for i, e := range order {
		out[i] = e.kind()
	}
	return out
}

// Fits asks the enchantment with id about one with the ID other and its group.
func (k knownEnchants) Fits(id, other int16, group int32) bool {
	return k[id].compatibleWith(&Enchantment{ID: other, Group: group})
}

// book is the enchantments and enchanting's rules as they are now. Runs: anywhere.
func (g *gameplay) book() enchant.Book {
	return enchant.Book{Known: knownEnchants(g.enchants.Get()), Rules: g.rules()}
}

// rules is what enchanting reads about items and blocks. Runs: anywhere.
func (g *gameplay) rules() *enchant.Rules {
	if g.enchantRules == nil {
		return enchant.NewRules()
	}
	return g.enchantRules.Load()
}

// enchant returns the enchantment with id. Runs: anywhere.
func (g *gameplay) enchant(id int16) (*Enchantment, bool) {
	e, ok := g.enchants.Get()[id]
	return e, ok
}

// Enchantment returns a copy of the enchantment with id as it is now. Runs: anywhere.
func (s *Host) Enchantment(id int16) (Enchantment, bool) {
	e, ok := s.game.enchant(id)
	if !ok {
		return Enchantment{}, false
	}
	return *e, true
}

// Enchantments returns a copy of every registered enchantment, in ID order. Runs: anywhere.
func (s *Host) Enchantments() []Enchantment {
	order := enchantOrder(s.game.enchants.Get())
	out := make([]Enchantment, len(order))
	for i, e := range order {
		out[i] = *e
	}
	return out
}

// EditEnchantment changes the enchantment with id while the server runs. fn gets a
// copy, and may run more than once if others edit at the same time. by is the plugin that
// asks, nil for the server: a plugin's changes go when it is disabled. Runs: anywhere.
func (s *Host) EditEnchantment(by *plugin.Owner, id int16, fn func(e *Enchantment)) bool {
	return editEntry(s.game.enchants, by, id, func(e *Enchantment) { fn(e); e.ID = id }, enchantOver)
}

// SetEnchantment adds an enchantment or replaces the one with its ID while the server
// runs. by is as for EditEnchantment. Runs: anywhere.
func (s *Host) SetEnchantment(by *plugin.Owner, e Enchantment) {
	setEntry(s.game.enchants, by, e.ID, e)
}

// RemoveEnchantment takes the enchantment with id out while the server runs. Items
// keep it saved, where nothing reads it. by is as for EditEnchantment. Runs: anywhere.
func (s *Host) RemoveEnchantment(by *plugin.Owner, id int16) {
	removeEntry(s.game.enchants, by, id)
}

// rulesChanges are the rules plugins change.
func rulesChanges(r *enchant.Rules) *plugin.Changes[enchant.Rules] {
	return plugin.NewChanges(r, (*enchant.Rules).Clone)
}

// The rules a plugin can change, for what a change replaces.
type (
	itemRule  string
	mendRule  string
	pathRule  string
	shelfRule struct{}
	lapisRule struct{}
)

// SetItemEnchantable is Setup.SetItemEnchantable while running. by is the plugin that asks,
// nil for the server, here and below. Runs: anywhere.
func (s *Host) SetItemEnchantable(by *plugin.Owner, item string, slot uint32, value int32) {
	s.game.enchantRules.Set(by, itemRule(item), func(r *enchant.Rules) { r.SetItem(item, slot, value) })
}

// SetItemRepair is Setup.SetItemRepair while running. Runs: anywhere.
func (s *Host) SetItemRepair(by *plugin.Owner, item string, materials ...string) {
	s.game.enchantRules.Set(by, mendRule(item), func(r *enchant.Rules) { r.SetRepair(item, materials) })
}

// SetEnchantPathBlock is Setup.SetEnchantPathBlock while running. Runs: anywhere.
func (s *Host) SetEnchantPathBlock(by *plugin.Owner, block string, passes bool) {
	s.game.enchantRules.Set(by, pathRule(block), func(r *enchant.Rules) { r.SetPath(block, passes) })
}

// SetEnchantBookshelf is Setup.SetEnchantBookshelf while running. Runs: anywhere.
func (s *Host) SetEnchantBookshelf(by *plugin.Owner, block string) {
	s.game.enchantRules.Set(by, shelfRule{}, func(r *enchant.Rules) { r.Bookshelf = block })
}

// SetEnchantMaterial is Setup.SetEnchantMaterial while running. Runs: anywhere.
func (s *Host) SetEnchantMaterial(by *plugin.Owner, item string) {
	s.game.enchantRules.Set(by, lapisRule{}, func(r *enchant.Rules) { r.Material = item })
}

// RemoveEnchantment takes a registered enchantment out, vanilla's too: no table offers
// it, and on items it counts for nothing. Not usable after the Setup froze.
func (s *Setup) RemoveEnchantment(id int16) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	removeEntry(s.h.game.enchants, s.by(), id)
	return nil
}

// SetEnchantBookshelf sets the block that powers an enchanting table. Not usable after
// the Setup froze.
func (s *Setup) SetEnchantBookshelf(block string) error {
	return s.editRules(shelfRule{}, func(r *enchant.Rules) { r.Bookshelf = block })
}

// SetEnchantMaterial sets the item a table's lapis slot takes; "" takes anything. Not
// usable after the Setup froze.
func (s *Setup) SetEnchantMaterial(item string) error {
	return s.editRules(lapisRule{}, func(r *enchant.Rules) { r.Material = item })
}

// SetItemEnchantable sets which enchantments an item takes (a bit set of slots) and how
// well (a table's power rises with value). Zero for both takes it off tables. Not
// usable after the Setup froze.
func (s *Setup) SetItemEnchantable(item string, slot uint32, value int32) error {
	return s.editRules(itemRule(item), func(r *enchant.Rules) { r.SetItem(item, slot, value) })
}

// SetItemRepair sets what repairs an item on an anvil. Not usable after the Setup froze.
func (s *Setup) SetItemRepair(item string, materials ...string) error {
	return s.editRules(mendRule(item), func(r *enchant.Rules) { r.SetRepair(item, materials) })
}

// SetEnchantPathBlock sets whether bookshelf power passes through a block on its way to
// an enchanting table. Not usable after the Setup froze.
func (s *Setup) SetEnchantPathBlock(block string, passes bool) error {
	return s.editRules(pathRule(block), func(r *enchant.Rules) { r.SetPath(block, passes) })
}

// editRules changes one rule of enchanting.
func (s *Setup) editRules(key any, fn func(r *enchant.Rules)) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	s.h.game.enchantRules.Set(s.by(), key, fn)
	return nil
}

// vanillaEnchanting registers BDS's enchantments from helix-data and what they do.
func vanillaEnchanting(s *Setup) error {
	d, err := data.EnchantingData()
	if err != nil {
		return err
	}
	rules, err := enchant.LoadRules(d)
	if err != nil {
		return err
	}
	s.h.game.enchantRules = rulesChanges(rules)
	for _, v := range d.Enchantments {
		e := enchantmentFromData(v)
		vanillaEnchantHooks(&e)
		if err := s.RegisterEnchantment(e); err != nil {
			return err
		}
	}
	return nil
}

// enchantmentFromData builds an entry from BDS's table.
func enchantmentFromData(v data.Enchantment) Enchantment {
	return Enchantment{
		ID: v.ID, Name: v.Name, Translation: v.Translation, Frequency: v.Frequency, Lootable: v.Lootable,
		Slots: v.Primary, SecondarySlots: v.Secondary, Group: v.Group, Activation: v.Activation,
		MinLevel: 1, MaxLevel: v.MaxLevel, MinCost: linearCost(v.MinCost), MaxCost: linearCost(v.MaxCost),
		Treasure: v.Treasure, Discoverable: v.Discoverable,
	}
}

// linearCost is a cost of a + b*level.
func linearCost(c [2]int32) func(level int32) int32 {
	return func(level int32) int32 { return c[0] + c[1]*level }
}

// vanillaEnchantHooks gives BDS's enchantments what they do. Those of systems not built
// yet (bows, tridents, burning, swimming...) keep their numbers and do nothing until
// those systems read them.
func vanillaEnchantHooks(e *Enchantment) {
	switch e.ID {
	case item.EnchantProtection:
		e.Protection = protectionKind(protectAll)
	case item.EnchantFireProtection:
		e.Protection = protectionKind(protectFire)
	case item.EnchantFeatherFalling:
		e.Protection = protectionKind(protectFall)
	case item.EnchantBlastProtection:
		e.Protection = protectionKind(protectBlast)
	case item.EnchantProjectileProtection:
		e.Protection = protectionKind(protectProjectile)
	case item.EnchantThorns:
		e.AfterHurt = thornsAfterHurt
	case item.EnchantAquaAffinity:
		e.Underwater = true
	case item.EnchantSharpness:
		e.Melee = sharpnessDamage
	case item.EnchantSmite:
		e.Melee = familyDamage(familyUndead)
	case item.EnchantBane:
		e.Melee = familyDamage(familyArthropod)
		e.AfterAttack = baneAfterAttack
	case item.EnchantFireAspect:
		e.AfterAttack = fireAspectAfterAttack
	case item.EnchantEfficiency:
		e.ToolSpeed = efficiencySpeed
	case item.EnchantUnbreaking:
		e.DamageChance = unbreakingChance
	case item.EnchantMending:
		e.Mends = true
	case item.EnchantKnockback:
		e.Knockback = true
	case item.EnchantSilkTouch:
		e.SilkTouch = true
	case item.EnchantFortune:
		e.Fortune = true
	case item.EnchantLooting:
		e.Looting = true
	case item.EnchantBinding:
		e.StaysWorn, e.Curse = true, true
	case item.EnchantVanishing:
		e.VanishesOnDeath, e.Curse = true, true
	case item.EnchantImpaling:
		e.Melee = impalingDamage
	case item.EnchantDensity:
		e.Melee = densityDamage
	case item.EnchantBreach:
		e.Breach = breachShare
	case item.EnchantRiptide:
		e.Compatible = excludes(item.EnchantChanneling)
	case item.EnchantChanneling:
		e.Compatible = excludes(item.EnchantRiptide)
	case item.EnchantMultishot:
		e.Compatible = excludes(item.EnchantPiercing)
	case item.EnchantPiercing:
		e.Compatible = excludes(item.EnchantMultishot)
	}
}

// excludes is BDS's group rule plus one more enchantment that cannot share an item.
func excludes(id int16) func(self, other *Enchantment) bool {
	return func(self, other *Enchantment) bool { return groupCompatible(self, other) && other.ID != id }
}

// impalingDamage is BDS's Impaling on a target in water or rain.
func impalingDamage(_ *Player, level int16, target Living) float32 {
	if target == nil || !target.Wet() {
		return 0
	}
	return float32(level) * smiteLikeDamage
}

// densityDamage is BDS's Density: more the further the attacker has fallen.
func densityDamage(attacker *Player, level int16, _ Living) float32 {
	if attacker == nil {
		return 0
	}
	return float32(level) * attacker.FallDistance() * densityPerFall
}

// familyDamage is BDS's Smite and Bane of Arthropods: 2.5 a level against a mob of the
// family, nothing against anything else.
func familyDamage(family string) func(*Player, int16, Living) float32 {
	return func(_ *Player, level int16, target Living) float32 {
		if !hasFamily(target, family) {
			return 0
		}
		return float32(level) * smiteLikeDamage
	}
}

// hasFamily reports target a mob of the family; players are in none of the ones asked.
func hasFamily(target Living, family string) bool {
	m, ok := target.(*Mob)
	return ok && m != nil && slices.Contains(m.m.Families(), family)
}

// baneAfterAttack is BDS's Bane of Arthropods after a hit: an arthropod gets Slowness at
// amplifier 0 for 20 ticks plus a random part under 10 a level.
func baneAfterAttack(target Living, level int16) {
	m, ok := target.(*Mob)
	if !ok || m == nil || level <= 0 || !hasFamily(target, familyArthropod) {
		return
	}
	d := baneSlowTicks + rand.Int32N(baneSlowPerLevel*int32(level)) //nolint:gosec // gameplay randomness
	m.giveEffect(effect.Instance{ID: EffectSlowness, Duration: d})
}

// fireAspectAfterAttack is BDS's Fire Aspect after a hit: the target burns for 4 seconds a
// level (its own cuts, such as Fire Protection, apply). A player in creative does not.
func fireAspectAfterAttack(target Living, level int16) {
	if p, ok := target.(*Player); ok && (p == nil || p.creative()) {
		return
	}
	target.SetOnFire(int32(level) * fireAspectSeconds)
}

// breachShare is BDS's Breach: armour's share falls by its level.
func breachShare(level int16, share float32) float32 {
	return max(min(share-breachPerLevel*float32(level), 1), 0)
}

// thornsAfterHurt is BDS's Thorns, on a player's or a mob's armour: a 15% chance a level
// to hurt the attacker, player or mob, by 1 to 4 (level - 10 from level 11 on); the piece
// then takes thornsWear.
func thornsAfterHurt(wearer, attacker Living, level int16) int32 {
	if attacker == wearer {
		return 0
	}
	var rng thornsRoll
	switch w := wearer.(type) {
	case *Player:
		if w.rng == nil {
			return 0
		}
		rng = w.rng
	case *Mob:
		rng = globalRoll{}
	default:
		return 0
	}
	if rng.Float32() >= thornsPerLevel*float32(level) {
		return 0
	}
	damage := int32(level) - thornsFixedBase
	if level < thornsFixedFrom {
		damage = rng.Int32N(thornsRandom) + 1
	}
	src := DamageSource{Cause: damageThorns}
	switch w := wearer.(type) {
	case *Player:
		src.Attacker = w
	case *Mob:
		src.Mob, src.By = w.m.Type(), w
	}
	switch a := attacker.(type) {
	case *Player:
		// Its arrow may have landed after it went to another region.
		a.runFrom(livingRegion(wearer), func(a *Player) {
			if a.s.game.sys.Hurt(a, float32(damage), src) && a.entity != nil {
				a.playSound(packet.SoundEventThorns)
			}
		})
	case *Mob:
		if a.TakeDamage(float32(damage), src) && a.entity != nil {
			if r := a.entity.Region(); r != nil {
				pos := a.entity.Position()
				playSound(r, floorBlock(pos), soundEvent{name: packet.SoundEventThorns, pos: pos, extra: -1}, nil)
			}
		}
	}
	return thornsWear
}

// thornsRoll is the random Thorns draws from.
type thornsRoll interface {
	Float32() float32
	Int32N(n int32) int32
}

// globalRoll is thornsRoll from the shared random source, for mobs.
type globalRoll struct{}

// Float32 is a number in [0, 1).
func (globalRoll) Float32() float32 { return rand.Float32() } //nolint:gosec // gameplay randomness

// Int32N is a number in [0, n).
func (globalRoll) Int32N(n int32) int32 { return rand.Int32N(n) } //nolint:gosec // gameplay randomness

// AddEnchant adds an enchantment by the rules a table's own go by, and reports whether
// it went on. A book becomes an enchanted book. Runs: anywhere.
func (s *Host) AddEnchant(it ItemStack, id, level int16) (ItemStack, bool) {
	var one enchant.List
	one.Lists[0] = []EnchantLevel{{ID: id, Level: level}}
	before := it.Enchants()
	it = s.game.book().Apply(it, one)
	return it, !slices.Equal(before, it.Enchants())
}
