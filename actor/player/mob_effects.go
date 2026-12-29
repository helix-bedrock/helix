package player

import (
	"math"
	"slices"

	"github.com/helix-bedrock/entity/attribute"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Mob effects. The list is the mob's (mob.Mob.Effects); this file gives, ticks and shows
// them with the same registered effects players have, through each effect's mob hooks
// (MobTick, MobApply). BDS 1.26.60 sends MobEffect packets only for players
// (onEffectUpdated sends it only when the actor's category has the player bit);
// those who see a mob learn its effects from the visible effects actor data (131), and
// Invisibility sets its invisible flag.

// effectDef is the registered effect with the ID.
func (o *Mob) effectDef(id int32) (*Effect, bool) {
	def, ok := o.s.game.effects.Get()[id]
	return def, ok
}

// Effect implements Living.
func (o *Mob) Effect(id int32) (int32, bool) { return o.m.Effects().Amplifier(id) }

// EffectID implements mob.EffectHooks.
func (o *Mob) EffectID(name string) (int32, bool) {
	e, ok := o.s.EffectNamed(name)
	return e.ID, ok
}

// GiveEffect implements mob.EffectHooks: a player target through Player.GiveEffect, a mob
// through giveEffect.
func (o *Mob) GiveEffect(_ *mob.Mob, target behavior.ID, e effect.Instance) {
	switch t := o.effectTarget(target).(type) {
	case *Player:
		t.GiveEffect(e)
	case *Mob:
		t.giveEffect(e)
	}
}

// RemoveEffect implements mob.EffectHooks.
func (o *Mob) RemoveEffect(_ *mob.Mob, target behavior.ID, id int32) {
	switch t := o.effectTarget(target).(type) {
	case *Player:
		t.RemoveEffect(id)
	case *Mob:
		t.removeEffect(id)
	}
}

// ClearEffects implements mob.EffectHooks.
func (o *Mob) ClearEffects(*mob.Mob) {
	for len(*o.m.Effects()) > 0 {
		o.removeEffect((*o.m.Effects())[0].ID)
	}
}

// EffectTicks implements mob.EffectHooks.
func (o *Mob) EffectTicks(_ *mob.Mob, target behavior.ID, id int32) int32 {
	var l effect.List
	switch t := o.effectTarget(target).(type) {
	case *Player:
		l = t.effects
	case *Mob:
		l = *t.m.Effects()
	}
	if e, ok := l.Get(id); ok {
		return e.Duration
	}
	return 0
}

// CanReceiveEffect implements mob.EffectHooks: a living player not in creative or
// spectator, or a living mob. BDS's other checks (invulnerability among them) are not
// read yet.
func (o *Mob) CanReceiveEffect(_ *mob.Mob, target, _ behavior.ID) bool {
	switch t := o.effectTarget(target).(type) {
	case *Player:
		return !t.dead() && !t.creative() && !t.spectating()
	case *Mob:
		return !t.m.Dead()
	}
	return false
}

// MeleeEffect implements mob.EffectHooks: a mob or a player whose shield does not stop the
// hit gets the effect.
func (o *Mob) MeleeEffect(_ *mob.Mob, target behavior.ID, e effect.Instance) {
	switch t := o.effectTarget(target).(type) {
	case *Player:
		if o.entity == nil || t.dead() {
			return
		}
		at := o.entity.Position()
		if t.blocksFrom(DamageEntityAttack, &at) {
			return
		}
		t.GiveEffect(e)
	case *Mob:
		if t != o {
			t.giveEffect(e)
		}
	}
}

// effectTarget is the player or mob with the unique ID in the mob's region.
func (o *Mob) effectTarget(id behavior.ID) any {
	if o.entity == nil {
		return nil
	}
	if id == behavior.ID(o.entity.UniqueID()) {
		return o
	}
	r := o.entity.Region()
	if r == nil {
		return nil
	}
	return o.s.entityByID(r, id)
}

// giveEffect gives the mob an effect, as BDS: an instant one works at once,
// others are merged into its list and shown.
func (o *Mob) giveEffect(e effect.Instance) {
	if o.m.Dead() {
		return
	}
	if !o.canBeAffected(e.ID) {
		return
	}
	def, ok := o.effectDef(e.ID)
	if ok && def.Instant {
		if def.MobApply != nil {
			def.MobApply(o, e.Amplifier, 1)
		}
		return
	}
	if ok && def.NoParticles {
		e.Hidden = true
	}
	now, _ := o.m.Effects().Give(e)
	o.effectAdded(now, def, ok)
}

// effectAdded runs the effect's MobAdded hook, as BDS's onEffectUpdated runs applyEffects on
// every add, merge and comeback, and shows the change.
func (o *Mob) effectAdded(e effect.Instance, def *Effect, known bool) {
	if known && def.MobAdded != nil {
		def.MobAdded(o, e.Amplifier)
	}
	o.effectsChanged()
}

// removeEffect takes effect id away from the mob.
func (o *Mob) removeEffect(id int32) {
	if !o.m.Effects().Remove(id) {
		return
	}
	if def, ok := o.effectDef(id); ok && def.MobRemoved != nil {
		def.MobRemoved(o)
	}
	o.effectsChanged()
}

// effectsRedefined is Player.effectsRedefined for the mob.
func (o *Mob) effectsRedefined(old, now *map[int32]*Effect) {
	o.effectTable = now
	if old == nil || len(*o.m.Effects()) == 0 {
		return
	}
	for _, e := range o.m.Effects().Clone() {
		was, is := (*old)[e.ID], (*now)[e.ID]
		if was == nil || sameEntry(was, is) {
			continue
		}
		if was.MobRemoved != nil {
			was.MobRemoved(o)
		}
		if mod, ok := speedModifierOf(was); ok {
			o.m.SetEffectSpeed(mod.ID, mod.Name, 0)
		}
		if a := o.m.AttributeInstance(mob.AttrAttackDamage); a != nil {
			putAttackModifiers(a, was, 0, false)
		}
		if is == nil {
			o.removeEffect(e.ID)
			continue
		}
		o.effectAdded(e, is, true)
	}
}

// tickEffects runs each of the mob's effects' MobTick and counts it down, as the player's
// tickEffects. Runs: the mob's apply.
func (o *Mob) tickEffects() {
	if now := o.s.game.effects.Table(); now != o.effectTable {
		o.effectsRedefined(o.effectTable, now)
	}
	l := o.m.Effects()
	for i := 0; i < len(*l); {
		e := &(*l)[i]
		id := e.ID
		left := e.Left()
		if def, ok := o.effectDef(id); ok && def.MobTick != nil {
			def.MobTick(o, e.Amplifier, left)
		}
		// A tick may have killed the mob and cleared its effects.
		if i >= len(*l) || (*l)[i].ID != id {
			continue
		}
		switch (*l)[i].Countdown() {
		case effect.Gone:
			o.removeEffect(id)
			continue
		case effect.Restored:
			def, ok := o.effectDef(id)
			o.effectAdded((*l)[i], def, ok)
		}
		i++
	}
}

// effectsChanged puts the effects' movement modifiers and Invisibility on the mob and
// shows its particles to those who see it.
func (o *Mob) effectsChanged() {
	l := *o.m.Effects()
	for _, def := range o.s.game.effects.Get() {
		if mod, ok := speedModifierOf(def); ok {
			o.m.SetEffectSpeed(mod.ID, mod.Name, mobSpeedModifier(def, l))
		}
	}
	o.m.SetHealthBoost(mobHealthBoost(o.s.game.effects.Get(), l))
	o.effectAttackModifiers(l)
	_, invisible := l.Get(EffectInvisibility)
	if was := o.m.Flag(protocol.EntityDataFlagInvisible); invisible != was {
		sound := packet.SoundEventReappeared
		if invisible {
			sound = packet.SoundEventDisappeared
		}
		o.soundNamed(sound, o.m.AttachPos(state.AttachBody))
		o.m.SetFlag(protocol.EntityDataFlagInvisible, invisible)
	}
	o.FlagsChanged(o.m)
}

// mobHealthBoost is the additions the effects in l make to the health maximum (Health
// Boost), each by its amount times the level, as BDS's modifier value.
func mobHealthBoost(effects map[int32]*Effect, l effect.List) float32 {
	var v float32
	for _, e := range l {
		def, ok := effects[e.ID]
		if !ok {
			continue
		}
		for _, mod := range def.Modifiers {
			if mod.Attribute == attrHealthName && mod.OnMax && mod.Operation == ModifierAdd {
				v += mod.Amount * float32(e.Amplifier+1)
			}
		}
	}
	return v
}

// putAttackModifiers puts def's attack damage modifiers on a at amplifier amp while on, or
// takes them off. A modifier already there as it should be is left alone.
func putAttackModifiers(a *attribute.Instance, def *Effect, amp int32, on bool) {
	for k, mod := range def.Modifiers {
		if mod.Attribute != attrAttackDamageName {
			continue
		}
		if on {
			a.PutModifier(effectAttributeModifier(def, k, amp))
		} else {
			a.RemoveModifier(effectModifierID(def, k))
		}
	}
}

// speedModifierOf is the effect's first modifier on the movement value, with its ID made
// when the effect gives none; false when the effect does not change movement.
func speedModifierOf(def *Effect) (EffectModifier, bool) {
	for i, mod := range def.Modifiers {
		if mod.Attribute == attrMovementName && !mod.OnMax {
			mod.ID = effectModifierID(def, i)
			return mod, true
		}
	}
	return EffectModifier{}, false
}

// effectModifierID is the UUID of def's i-th modifier: its own, else one made from the
// effect's ID and i under Helix's prefix, so a plugin's effect gets a stable one per
// modifier.
func effectModifierID(def *Effect, i int) attribute.UUID {
	if id := def.Modifiers[i].ID; id != (attribute.UUID{}) {
		return id
	}
	id := attribute.MustUUID("48454C49-5800-4000-8001-000000000000")
	id[10], id[11], id[12], id[13] = byte(def.ID>>24), byte(def.ID>>16), byte(def.ID>>8), byte(def.ID)
	id[15] = byte(i)
	return id
}

// mobSpeedModifier is the effect's multiply total movement modifier while the mob has
// it, 0 when it does not. Other operations and attributes are not applied to mobs yet.
func mobSpeedModifier(def *Effect, l effect.List) float32 {
	amp, ok := l.Amplifier(def.ID)
	if !ok {
		return 0
	}
	var v float32
	for _, mod := range def.Modifiers {
		if mod.Attribute == attrMovementName && !mod.OnMax && mod.Operation == ModifierMultiplyTotal {
			v += mod.Amount * float32(amp+1)
		}
	}
	return v
}

// visibleEffects is the mob's visible effects actor data.
func (o *Mob) visibleEffects() int64 { return o.m.Effects().Visible() }

// saveEffects and loadEffects keep the mob's effects as BDS saves an actor's.
func (o *Mob) saveEffects(data map[string]any) { o.m.Effects().Save(data) }
func (o *Mob) loadEffects(data map[string]any) {
	*o.m.Effects() = effect.Load(data)
	l := *o.m.Effects()
	for _, def := range o.s.game.effects.Get() {
		if mod, ok := speedModifierOf(def); ok {
			if amount := mobSpeedModifier(def, l); amount != 0 {
				o.m.SetEffectSpeed(mod.ID, mod.Name, amount)
			}
		}
	}
	o.m.SetHealthBoost(mobHealthBoost(o.s.game.effects.Get(), l))
	o.effectAttackModifiers(l)
	if _, ok := l.Get(EffectInvisibility); ok {
		o.m.SetFlag(protocol.EntityDataFlagInvisible, true)
	}
}

// --- what effects do to mobs ---

// mobHeal heals the mob, or hurts an undead one with magic, as BDS's health delegate swaps
// the heal and harm buffs for undead.
func mobHeal(o *Mob, amount float32) {
	if o.m.Dead() {
		return
	}
	if o.undead() {
		o.magicHurt(amount)
		return
	}
	o.m.SetHealth(o.m.HealthValue() + amount)
}

// mobHarm is the opposite of mobHeal.
func mobHarm(o *Mob, amount float32) {
	if o.m.Dead() {
		return
	}
	if o.undead() {
		o.m.SetHealth(o.m.HealthValue() + amount)
		return
	}
	o.magicHurt(amount)
}

// Actor types whose class overrides BDS's effect check, by runtime ID (the actor type's low
// byte), from BDS 1.26.60's actor factory.
const (
	typeSpider     = 35
	typeCaveSpider = 40
	typeNpc        = 51
	typeWither     = 52
	typeDragon     = 53
	typeAgent      = 56
	// skeletonWitherVariant is the variant whose Skeleton is kept from Wither.
	skeletonWitherVariant = 1
)

// canBeAffected matches BDS's effect check, with its class overrides: the wither takes only Instant Health and Instant Damage,
// the ender dragon, NPCs and agents nothing, spiders no Poison and
// a Skeleton of variant 1 no Wither. Otherwise the mob must be alive, of a type
// with the Mob bit, not undead by family for Regeneration and Poison, and not immune by
// minecraft:mob_effect_immunity.
func (o *Mob) canBeAffected(id int32) bool {
	t, known := o.s.reg.EntityTypes.ByName(o.m.Type())
	switch t.RuntimeID {
	case typeWither:
		return id == EffectInstantHealth || id == EffectInstantDamage
	case typeDragon, typeNpc, typeAgent:
		return false
	case typeSpider, typeCaveSpider:
		if id == EffectPoison {
			return false
		}
	case 34, 46, 48, 144, 151: // the Skeleton class: skeleton, stray, wither skeleton, bogged, parched
		if id == EffectWither && o.m.Variant() == skeletonWitherVariant {
			return false
		}
	}
	if o.m.Dead() || known && !mobActorType(t.RuntimeID) {
		return false
	}
	if (id == EffectRegeneration || id == EffectPoison) && slices.Contains(o.m.Families(), familyUndead) {
		return false
	}
	def, ok := o.effectDef(id)
	return !ok || !o.m.EffectImmune(def.Name)
}

// familyUndead is the family BDS keeps from Regeneration and Poison.
const familyUndead = "undead"

// mobActorType reports whether the actor type with the runtime ID has BDS 1.26.60's Mob bit
// (0x100): every type but these.
func mobActorType(id int32) bool {
	switch id {
	case 1, 64, 65, 66, 67, 68, 69, 70, 71, 72, 73, 76, 77, 78, 79, 80, 81, 82, 83, 84, 85, 86, 87, 88, 89,
		90, 91, 93, 94, 95, 96, 97, 98, 99, 100, 101, 102, 103, 106, 107, 117, 119, 141, 143, 145, 154, 156, 218:
		return false
	}
	return true
}

// undead reports whether heal and harm swap on the mob: BDS asks its actor type for the Mob
// and UndeadMob bits (0x10100), not its families.
func (o *Mob) undead() bool {
	t, ok := o.s.reg.EntityTypes.ByName(o.m.Type())
	return ok && undeadType(t.RuntimeID)
}

// undeadType reports whether the actor type with the runtime ID (the ActorType's low byte)
// has the undead bits in BDS 1.26.60's ActorType enum.
func undeadType(id int32) bool {
	switch id {
	case 26, 27, // skeleton and zombie horse
		32, 34, 36, // zombie, skeleton, zombie pigman
		44, 46, 47, 48, // zombie villager, stray, husk, wither skeleton
		52, 58, // wither, phantom
		110, 116, 126, // drowned, zombie villager v2, zoglin
		144, 150, 151, 152, 155: // bogged, zombie nautilus, parched, camel husk, frostbite
		return true
	}
	return false
}

// mobAbsorptionMax is the absorption attribute's maximum BDS gives every mob.
const mobAbsorptionMax = 16

// mobAbsorptionAdded is Absorption on a mob:
// the absorption starts over at 0, then a living mob gets the effect's amount, up to the
// attribute's maximum.
func mobAbsorptionAdded(o *Mob, amplifier int32) {
	o.absorption = 0
	if !o.m.Dead() {
		o.absorption = min(float32(amplifier+1)*absorptionPerLevel, mobAbsorptionMax)
	}
}

// mobAbsorptionRemoved takes what is left of Absorption away.
func mobAbsorptionRemoved(o *Mob) { o.absorption = 0 }

// absorb takes damage of the cause off the mob's absorption first, as BDS's health delegate
// does after Resistance; self-destruct damage goes past it. It returns the
// damage left and what was taken.
func (o *Mob) absorb(v float32, c DamageCause) (left, absorbed float32) {
	if v <= 0 || o.absorption <= 0 || c == DamageSelfDestruct {
		return v, 0
	}
	used := min(o.absorption, v)
	o.absorption -= used
	return v - used, used
}

// effectsHurt runs the Hurt hooks of the mob's effects after a hurt landed.
func (o *Mob) effectsHurt(c DamageCause) {
	for _, e := range *o.m.Effects() {
		if def, ok := o.effectDef(e.ID); ok && def.MobHurt != nil {
			def.MobHurt(o, e.Amplifier, c)
		}
	}
}

// effectsDied runs the Died hooks of the effects a dying mob has.
func (o *Mob) effectsDied() {
	for _, e := range *o.m.Effects() {
		if def, ok := o.effectDef(e.ID); ok && def.MobDied != nil {
			def.MobDied(o, e.Amplifier)
		}
	}
}

// siteOf is the mob's effectSite: its feet, its height and the way its body faces.
func (o *Mob) siteOf() (effectSite, bool) {
	if o.entity == nil || o.entity.Region() == nil {
		return effectSite{}, false
	}
	_, h := o.m.Size()
	pitch, yaw, _, _ := o.m.Rotation()
	return effectSite{s: o.s, r: o.entity.Region(), feet: o.entity.Position(), height: h, view: world.LookVector(yaw, pitch), rng: rolls{o.entity.Region().Rand()}, source: o.entity}, true
}

// mobDied runs a death effect's work at a dying mob.
func mobDied(work func(effectSite)) func(o *Mob, amplifier int32) {
	return func(o *Mob, _ int32) {
		if at, ok := o.siteOf(); ok {
			work(at)
		}
	}
}

// mobInfestedHurt is Infested on a hurt mob.
func mobInfestedHurt(o *Mob, _ int32, _ DamageCause) {
	if at, ok := o.siteOf(); ok {
		at.infest()
	}
}

// mobRegenerationTick is Regeneration on a mob.
func mobRegenerationTick(o *Mob, amplifier, left int32) {
	if spaced(regenerationBase, amplifier, left) && !o.m.Dead() {
		o.m.SetHealth(o.m.HealthValue() + effectHealthStep)
	}
}

// mobPoisonTick is Poison and Fatal Poison on a mob: magic damage at each spaced tick; a
// Poison hit only lands if it leaves at least poisonFloor health.
func mobPoisonTick(fatal bool) func(o *Mob, amplifier, left int32) {
	return func(o *Mob, amplifier, left int32) {
		if !spaced(poisonBase, amplifier, left) || o.m.Dead() || !fatal && o.m.HealthValue()-effectHealthStep < poisonFloor {
			return
		}
		o.hurtBy(effectHealthStep, behavior.NoID, DamageMagic)
	}
}

// mobWitherTick is Wither on a mob.
func mobWitherTick(o *Mob, amplifier, left int32) {
	if spaced(witherBase, amplifier, left) && !o.m.Dead() {
		o.hurtBy(effectHealthStep, behavior.NoID, DamageWither)
	}
}

// mobInstantHealth and mobInstantDamage are the instant effects on a mob.
func mobInstantHealth(o *Mob, amplifier int32, scale float32) {
	mobHeal(o, instantAmount(instantHealthBase, amplifier, scale))
}

func mobInstantDamage(o *Mob, amplifier int32, scale float32) {
	mobHarm(o, instantAmount(instantDamageBase, amplifier, scale))
}

// effectResist is the mob's effects' Resist hooks (Resistance) on damage of the cause, after
// armour and protection, as a player's hit takes them.
func (o *Mob) effectResist(v float32, c DamageCause) float32 {
	if !resisted(c) {
		return v
	}
	for _, e := range *o.m.Effects() {
		if def, ok := o.effectDef(e.ID); ok && def.Resist != nil {
			v = def.Resist(e.Amplifier, v)
		}
	}
	return v
}

// meleeDamage is the mob's hit on target, as BDS works out a mob's attack damage
// (helix-memory research note attributes-modifiers, section 6.2): its attack damage
// attribute's value, then its effects' Attack hooks (Strength, then Weakness), then, with a
// held item, the item's attack damage and its melee enchantments summed and rounded down.
// The item comes after the effects, unlike a player's hit. BDS does not wear the held item
// when a mob hits: it wears a copy and keeps the item as it was.
func (o *Mob) meleeDamage(target Living) float32 {
	v := o.effectAttack(o.m.MeleeDamage())
	if held := o.items.stacks[mob.EquipMainhand]; !held.Empty() && o.s.game != nil {
		g := o.s.game
		var melee float32
		held.EachEnchant(func(id, level int16) {
			if e, ok := g.enchant(id); ok && e.Melee != nil {
				melee += e.Melee(nil, level, target)
			}
		})
		v += float32(math.Floor(float64(melee + float32(g.combat.damage[held.Name]))))
	}
	return v
}

// effectAttack runs the Attack hooks of the mob's effects on v: Strength first, then
// Weakness, as BDS runs them, then any other effect with one in the mob's list order.
func (o *Mob) effectAttack(v float32) float32 {
	l := o.m.Effects()
	for _, id := range [...]int32{EffectStrength, EffectWeakness} {
		if amp, ok := l.Amplifier(id); ok {
			if def, ok := o.effectDef(id); ok && def.Attack != nil {
				v = def.Attack(amp, v)
			}
		}
	}
	for _, e := range *l {
		if e.ID == EffectStrength || e.ID == EffectWeakness {
			continue
		}
		if def, ok := o.effectDef(e.ID); ok && def.Attack != nil {
			v = def.Attack(e.Amplifier, v)
		}
	}
	return v
}

// effectAttackModifiers puts the attack damage modifiers of the effects in l on the mob's
// attack damage and takes off those of effects it does not have, as BDS adds Strength's and
// Weakness's to a mob's attack damage. A mob without the attack component has none.
func (o *Mob) effectAttackModifiers(l effect.List) {
	a := o.m.AttributeInstance(mob.AttrAttackDamage)
	if a == nil {
		return
	}
	for _, def := range o.s.game.effects.Get() {
		amp, on := l.Amplifier(def.ID)
		putAttackModifiers(a, def, amp, on)
	}
}

// --- mob.PotionHooks ---

// UseDuration implements mob.PotionHooks: a potion takes potionUseTicks to drink, milk bucketUseTicks and a
// crossbow loads in 25 ticks less 5 per Quick Charge level.
// Other items' use durations are not known to mobs yet.
func (o *Mob) UseDuration(_ *mob.Mob, it behavior.Item) int32 {
	switch it.Name {
	case itemname.Potion:
		return potionUseTicks
	case itemname.MilkBucket:
		return bucketUseTicks
	case itemname.Crossbow:
		st, _ := it.Data.(ItemStack)
		return crossbowLoadTime(st)
	}
	return 0
}

// DrinkPotion implements mob.PotionHooks: every effect of the potion at its full duration,
// as a player's drink (the goal itself sends ActorEvent 29).
func (o *Mob) DrinkPotion(_ *mob.Mob, aux int16) {
	pot, ok := o.s.Potion(int32(aux))
	if !ok {
		return
	}
	for _, e := range pot.Effects {
		if e.ID != 0 {
			o.giveEffect(effect.Instance{ID: e.ID, Amplifier: e.Amplifier, Duration: e.Duration})
		}
	}
}

var (
	_ mob.EffectHooks = (*Mob)(nil)
	_ mob.PotionHooks = (*Mob)(nil)
)

// effectTaker is a player or mob a splash potion or a lingering cloud gives effects to.
type effectTaker interface {
	// canTakeEffects is false for the dead, spectators and armour stands.
	canTakeEffects() bool
	takeEffect(e ActiveEffect)
	// takeInstant does an instant effect's work at scale; by is who is behind it.
	takeInstant(id, amplifier int32, scale float32, by DamageSource)
	// takeWater puts a water bottle's water on it: it touches water for one tick.
	takeWater()
	BlastBox() (lo, hi mgl32.Vec3, ok bool)
}

func (p *Player) canTakeEffects() bool      { return !p.dead() && !p.spectating() }
func (p *Player) takeEffect(e ActiveEffect) { p.GiveEffect(e) }
func (p *Player) takeInstant(id, amplifier int32, scale float32, by DamageSource) {
	p.effectBy = by
	p.ApplyInstantEffect(id, amplifier, scale)
	p.effectBy = DamageSource{}
}
func (p *Player) takeWater() { p.burn.splashed = true }

func (o *Mob) canTakeEffects() bool      { return !o.m.Dead() && o.stand == nil && !o.gone }
func (o *Mob) takeEffect(e ActiveEffect) { o.giveEffect(e) }
func (o *Mob) takeWater()                { o.m.Splash() }
func (o *Mob) takeInstant(id, amplifier int32, scale float32, by DamageSource) {
	if def, ok := o.effectDef(id); ok && def.Instant && def.MobApply != nil && o.canBeAffected(id) {
		o.effectBy = by
		def.MobApply(o, amplifier, scale)
		o.effectBy = DamageSource{}
	}
}

// magicHurt is an instant effect's damage to the mob, dealt by whoever is behind the effect.
func (o *Mob) magicHurt(amount float32) {
	switch by := o.effectBy; {
	case by.Attacker != nil:
		o.hurt(amount, by.Attacker, DamageMagic)
	case by.By != nil:
		o.hurtFrom(o.entity.Region(), by.By, amount, DamageMagic)
	default:
		o.hurtBy(amount, behavior.NoID, DamageMagic)
	}
}

// effectTakerOf is the player or mob that owns the entity, false for others.
func effectTakerOf(e *world.Entity) (effectTaker, bool) {
	t, ok := e.Owner().(effectTaker)
	if !ok || !t.canTakeEffects() {
		return nil, false
	}
	return t, true
}
