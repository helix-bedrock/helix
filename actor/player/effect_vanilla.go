package player

import (
	"math"

	"github.com/helix-bedrock/helix/game/effect"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/effectname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/messagekey"
)

// BDS 1.26.60's effects, with the attribute modifiers, buffs and amplifiers BDS gives
// them at startup. Every effect BDS
// has is registered, with its ID, name, harmfulness and colour; what each does is in its
// hooks. Effects whose engine part Helix lacks (raids, the client's own
// movement and screen effects) are registered with no hooks, so they can be given, saved,
// shown and cleared, and do what the client does with them.

// Effect is a status effect's entry. Vanilla's carry BDS's numbers. Each hook may be nil.
type Effect struct {
	// ID is BDS's effect ID, sent in MobEffect and saved; Name its name without the
	// "minecraft:" prefix being needed by commands.
	ID   int32
	Name string
	// Description is the translation key of its name, as /effect prints it.
	Description string
	// Harmful marks the bad effects. Color is the colour of its particles, 0xRRGGBB.
	Harmful bool
	Color   uint32
	// Instant effects do their work once, as Apply, when given and are never kept.
	Instant bool
	// NoParticles is BDS's effect visibility flag turned off (Darkness): the effect never
	// shows particles, whatever it is given with.
	NoParticles bool
	// Modifiers change the player's attributes while it has the effect, each by its
	// Amount times the level (amplifier + 1), as BDS's getAttributeModifierValue.
	Modifiers []EffectModifier
	// BreakSpeed changes the break speed while a player has the effect at
	// amplifier (0 is level I).
	BreakSpeed func(b *BreakInfo, amplifier int32, speed float32) float32
	// BreakRate changes the progress a tick, applied after BreakSpeed. No
	// vanilla effect sets it: BDS 1.26.70 applies Haste, Conduit Power and
	// Mining Fatigue to the break speed only.
	BreakRate func(b *BreakInfo, amplifier int32, rate float32) float32
	// Attack changes the damage of the player's hits.
	Attack func(amplifier int32, damage float32) float32
	// Resist changes the damage the player takes, for causes it applies to.
	Resist func(amplifier int32, damage float32) float32
	// Added runs when the player gets the effect, Removed when it loses it, and Tick
	// each tick it has it, with the ticks left before this one counts (for an endless
	// effect, minus the ticks it has had).
	Added   func(p *Player, amplifier int32)
	Removed func(p *Player)
	Tick    func(p *Player, amplifier, left int32)
	// Expired runs after Removed when the effect ran out on a living player, not when it was
	// taken away.
	Expired func(p *Player)
	// Apply is an instant effect's work; scale is how much of it lands (1 drunk, less
	// for a splash further away).
	Apply func(p *Player, amplifier int32, scale float32)
	// Died runs when a player with the effect dies (BDS's MobEffect slot 5), Hurt when
	// it is hurt.
	Died func(p *Player, amplifier int32)
	Hurt func(p *Player, amplifier int32, src DamageSource)
	// MobTick, MobApply, MobAdded, MobRemoved, MobDied and MobHurt are those hooks on a mob
	// (actor/player/mob_effects.go).
	MobTick    func(m *Mob, amplifier, left int32)
	MobApply   func(m *Mob, amplifier int32, scale float32)
	MobAdded   func(m *Mob, amplifier int32)
	MobRemoved func(m *Mob)
	MobDied    func(m *Mob, amplifier int32)
	MobHurt    func(m *Mob, amplifier int32, cause DamageCause)
}

// EffectModifier is one attribute change of an effect, BDS's AttributeModifier.
type EffectModifier struct {
	// Attribute is the attribute's name, such as "minecraft:movement".
	Attribute string
	// Amount is the change at level I.
	Amount float32
	// Operation is how the change is made; OnMax changes the attribute's maximum
	// instead of its value (BDS's operand).
	Operation ModifierOperation
	OnMax     bool
	// ID is the modifier's UUID on the attribute, BDS's for vanilla's; the zero UUID gets one
	// made from the effect's ID (effectModifierID). Name is BDS's label for it, saved with
	// the attribute.
	ID   attribute.UUID
	Name string
}

// ModifierOperation is BDS's AttributeModifierOperation.
type ModifierOperation int32

// BDS's attribute modifier operations.
const (
	// ModifierAdd adds the amount.
	ModifierAdd ModifierOperation = iota
	// ModifierMultiplyBase adds amount times the base.
	ModifierMultiplyBase
	// ModifierMultiplyTotal multiplies the total by 1 + amount.
	ModifierMultiplyTotal
)

// Vanilla effect IDs (BDS 1.26.60's initEffects).
const (
	EffectSpeed               = effect.Speed
	EffectSlowness            = effect.Slowness
	EffectHaste               = effect.Haste
	EffectMiningFatigue       = effect.MiningFatigue
	EffectStrength            = effect.Strength
	EffectInstantHealth       = effect.InstantHealth
	EffectInstantDamage       = effect.InstantDamage
	EffectJumpBoost           = effect.JumpBoost
	EffectNausea              = effect.Nausea
	EffectRegeneration        = effect.Regeneration
	EffectResistance          = effect.Resistance
	EffectFireResistance      = effect.FireResistance
	EffectWaterBreathing      = effect.WaterBreathing
	EffectInvisibility        = effect.Invisibility
	EffectBlindness           = effect.Blindness
	EffectNightVision         = effect.NightVision
	EffectHunger              = effect.Hunger
	EffectWeakness            = effect.Weakness
	EffectPoison              = effect.Poison
	EffectWither              = effect.Wither
	EffectHealthBoost         = effect.HealthBoost
	EffectAbsorption          = effect.Absorption
	EffectSaturation          = effect.Saturation
	EffectLevitation          = effect.Levitation
	EffectFatalPoison         = effect.FatalPoison
	EffectConduitPower        = effect.ConduitPower
	EffectSlowFalling         = effect.SlowFalling
	EffectBadOmen             = effect.BadOmen
	EffectVillageHero         = effect.VillageHero
	EffectDarkness            = effect.Darkness
	EffectTrialOmen           = effect.TrialOmen
	EffectWindCharged         = effect.WindCharged
	EffectWeaving             = effect.Weaving
	EffectOozing              = effect.Oozing
	EffectInfested            = effect.Infested
	EffectRaidOmen            = effect.RaidOmen
	EffectBreathOfTheNautilus = effect.BreathOfTheNautilus
	EffectFreezing            = effect.Freezing
)

// The UUIDs of BDS's effect modifiers (helix-memory research note attributes-modifiers).
var (
	// speedModifierID is Speed's "MovementSpeed" on movement.
	speedModifierID = attribute.MustUUID("91AEAA56-376B-4498-935B-2F7F68070635")
	// slownessModifierID is Slowness's "MovementSlowdown" on movement.
	slownessModifierID = attribute.MustUUID("7107DE5E-7CE8-4030-940E-514C1F160890")
	// healthBoostModifierID is Health Boost's "HealthBoost" on health's maximum.
	healthBoostModifierID = attribute.MustUUID("5D6F0BA2-1186-46AC-B896-C61C5CEE99CC")
	// strengthModifierID is Strength's "DamageBoost" on attack damage.
	strengthModifierID = attribute.MustUUID("648D7064-6A60-4F59-8ABE-C2C23A6DD7A9")
	// weaknessModifierID is Weakness's "Weakness" on attack damage.
	weaknessModifierID = attribute.MustUUID("22653B89-116E-49DC-9B6B-9971489B5BE5")
)

// Numbers of BDS 1.26.60's effects.
const (
	// speedAmount and slownessAmount are the movement modifiers a level (multiply total).
	// healthBoostAmount is Health Boost's added maximum health a level (add, on the
	// maximum). Their UUIDs are speedModifierID and the rest.
	speedAmount       = 0.2
	slownessAmount    = -0.15
	healthBoostAmount = 4
	// strengthModifierAmount is Strength's attack damage modifier a level (multiply total)
	// and weaknessModifierAmount Weakness's (add). BDS puts both on attack damage while the
	// effect lasts, but reads the damage through the Attack hooks (strengthAttack,
	// weaknessAttack): attack damage's range is a single value on players and mobs, so the
	// modifiers never change it.
	strengthModifierAmount = 1.3
	weaknessModifierAmount = -0.5
	// regenerationBase, poisonBase and witherBase are shifted down by the level for the
	// ticks between their health changes (BDS's spaced amplifiers 50, 25 and 40).
	regenerationBase = 50
	poisonBase       = 25
	witherBase       = 40
	// effectHealthStep is what one of those changes heals or hurts.
	effectHealthStep = 1
	// poisonFloor is the least health a Poison hit may leave (the health attribute
	// delegate's check for buff type 7); Fatal Poison has no floor.
	poisonFloor = 1
	// absorptionPerLevel is the extra health Absorption gives per level.
	absorptionPerLevel = 4
	// hungerExhaustion is Hunger's exhaustion a tick, per level: measured on BDS
	// 1.26.70, 0.005 at level I and 0.05 at level X.
	hungerExhaustion = 0.005
	// instantHealthBase and instantDamageBase are shifted up by the level for what the
	// instant effects heal and hurt (BDS's instantaneous amplifiers 4 and 6).
	instantHealthBase = 4
	instantDamageBase = 6
	// saturationHunger is what Saturation adds to minecraft:player.hunger a level (its
	// instant "Saturation" buff with a linear amplifier of 1; the hunger delegate takes it
	// as it is, so saturation itself is untouched).
	saturationHunger = 1
)

// Numbers of the effects that act when a player dies or is hurt (BDS 1.26.60).
const (
	// windChargedRadius + rand * windChargedSpread is the death burst's power;
	// windChargedKnockback its knockback.
	windChargedRadius    = 3
	windChargedSpread    = 2
	windChargedKnockback = 1
	// weavingMin + rand(weavingExtra) cobwebs, in at most weavingTries spots.
	weavingMin   = 2
	weavingExtra = 2
	weavingTries = 15
	// oozingSlimes medium slimes come out of the dead,
	// oozingLift above the feet.
	oozingSlimes = 2
	oozingLift   = 0.5
	oozingEvent  = "minecraft:slime_medium"
	// infestedChance is the odds a hurt lets out 1 + rand(infestedExtra) silverfish,
	// thrown at infestedSpeed along the player's
	// view, turned by up to a quarter turn either way, infestedLift times faster upward.
	infestedChance = 0.1
	infestedExtra  = 2
	infestedSpeed  = 0.3
	infestedLift   = 1.5

	nameSlime = "minecraft:slime"
)

// Damage causes of the effects (BDS's ActorDamageCause, from its buff type table:
// Harm, Poison and Fatal Poison are magic, Wither is wither).
const (
	DamageMagic  DamageCause = mob.CauseMagic
	DamageWither DamageCause = mob.CauseWither
)

// The names of the attribute modifiers effects give, which clients are sent and players are saved with.
const (
	speedModifierName       = "MovementSpeed"
	slownessModifierName    = "MovementSlowdown"
	strengthModifierName    = "DamageBoost"
	weaknessModifierName    = "Weakness"
	healthBoostModifierName = "HealthBoost"
)

// vanillaEffects are BDS's effects. Haste and Conduit Power do not add up for breaking:
// the higher one counts (Haste on a tie).
func vanillaEffects() []Effect {
	speed := []EffectModifier{{Attribute: attrMovementName, Amount: speedAmount, Operation: ModifierMultiplyTotal, ID: speedModifierID, Name: speedModifierName}}
	slow := []EffectModifier{{Attribute: attrMovementName, Amount: slownessAmount, Operation: ModifierMultiplyTotal, ID: slownessModifierID, Name: slownessModifierName}}
	strength := []EffectModifier{{Attribute: attrAttackDamageName, Amount: strengthModifierAmount, Operation: ModifierMultiplyTotal, ID: strengthModifierID, Name: strengthModifierName}}
	weakness := []EffectModifier{{Attribute: attrAttackDamageName, Amount: weaknessModifierAmount, Operation: ModifierAdd, ID: weaknessModifierID, Name: weaknessModifierName}}
	boost := []EffectModifier{{Attribute: attrHealthName, Amount: healthBoostAmount, Operation: ModifierAdd, OnMax: true, ID: healthBoostModifierID, Name: healthBoostModifierName}}
	return []Effect{
		{ID: EffectSpeed, Name: effectname.Speed, Description: messagekey.PotionMoveSpeed, Color: 0x33EBFF, Modifiers: speed},
		{ID: EffectSlowness, Name: effectname.Slowness, Description: messagekey.PotionMoveSlowdown, Harmful: true, Color: 0x8BAFE0, Modifiers: slow},
		{ID: EffectHaste, Name: effectname.Haste, Description: messagekey.PotionDigSpeed, Color: 0xD9C043, BreakSpeed: hasteSpeed(EffectHaste)},
		{ID: EffectMiningFatigue, Name: effectname.MiningFatigue, Description: messagekey.PotionDigSlowDown, Harmful: true, Color: 0x4A4217, BreakSpeed: fatigueSpeed},
		{ID: EffectStrength, Name: effectname.Strength, Description: messagekey.PotionDamageBoost, Color: 0xFFC700, Attack: strengthAttack, Modifiers: strength},
		{ID: EffectInstantHealth, Name: effectname.InstantHealth, Description: messagekey.PotionHeal, Color: 0xF82423, Instant: true, Apply: instantHealth, MobApply: mobInstantHealth},
		{ID: EffectInstantDamage, Name: effectname.InstantDamage, Description: messagekey.PotionHarm, Harmful: true, Color: 0xA9656A, Instant: true, Apply: instantDamage, MobApply: mobInstantDamage},
		// Jump Boost and Levitation move the player on its own client; the fall reads Jump Boost.
		{ID: EffectJumpBoost, Name: effectname.JumpBoost, Description: messagekey.PotionJump, Color: 0xFDFF84},
		{ID: EffectNausea, Name: effectname.Nausea, Description: messagekey.PotionConfusion, Harmful: true, Color: 0x551D4A},
		{ID: EffectRegeneration, Name: effectname.Regeneration, Description: messagekey.PotionRegeneration, Color: 0xCD5CAB, Tick: regenerationTick, MobTick: mobRegenerationTick},
		{ID: EffectResistance, Name: effectname.Resistance, Description: messagekey.PotionResistance, Color: 0x9146F0, Resist: resistanceDamage},
		{ID: EffectFireResistance, Name: effectname.FireResistance, Description: messagekey.PotionFireResistance, Color: 0xFF9900},
		{ID: EffectWaterBreathing, Name: effectname.WaterBreathing, Description: messagekey.PotionWaterBreathing, Color: 0x98DAC0},
		{ID: EffectInvisibility, Name: effectname.Invisibility, Description: messagekey.PotionInvisibility, Color: 0xF6F6F6, Added: flagsChanged, Removed: flagsGone},
		{ID: EffectBlindness, Name: effectname.Blindness, Description: messagekey.PotionBlindness, Harmful: true, Color: 0x1F1F23},
		{ID: EffectNightVision, Name: effectname.NightVision, Description: messagekey.PotionNightVision, Color: 0xC2FF66},
		{ID: EffectHunger, Name: effectname.Hunger, Description: messagekey.PotionHunger, Harmful: true, Color: 0x587653, Tick: hungerTick},
		{ID: EffectWeakness, Name: effectname.Weakness, Description: messagekey.PotionWeakness, Harmful: true, Color: 0x484D48, Attack: weaknessAttack, Modifiers: weakness},
		{ID: EffectPoison, Name: effectname.Poison, Description: messagekey.PotionPoison, Harmful: true, Color: 0x87A363, Tick: poisonTick(false), MobTick: mobPoisonTick(false)},
		{ID: EffectWither, Name: effectname.Wither, Description: messagekey.PotionWither, Harmful: true, Color: 0x736156, Tick: witherTick, MobTick: mobWitherTick},
		{ID: EffectHealthBoost, Name: effectname.HealthBoost, Description: messagekey.PotionHealthBoost, Color: 0xF87D23, Modifiers: boost},
		{ID: EffectAbsorption, Name: effectname.Absorption, Description: messagekey.PotionAbsorption, Color: 0x2552A5, Added: absorptionAdded, Removed: absorptionRemoved, MobAdded: mobAbsorptionAdded, MobRemoved: mobAbsorptionRemoved},
		{ID: EffectSaturation, Name: effectname.Saturation, Description: messagekey.PotionSaturation, Color: 0xF82423, Instant: true, Apply: saturationApply},
		{ID: EffectLevitation, Name: effectname.Levitation, Description: messagekey.PotionLevitation, Harmful: true, Color: 0xCEFFFF},
		{ID: EffectFatalPoison, Name: effectname.FatalPoison, Description: messagekey.PotionPoison, Harmful: true, Color: 0x4E9331, Tick: poisonTick(true), MobTick: mobPoisonTick(true)},
		{ID: EffectConduitPower, Name: effectname.ConduitPower, Description: messagekey.PotionConduitPower, Color: 0x1DC2D1, BreakSpeed: hasteSpeed(EffectConduitPower)},
		{ID: EffectSlowFalling, Name: effectname.SlowFalling, Description: messagekey.PotionSlowFalling, Color: 0xF3CFB9},
		// Bad Omen and Trial Omen are read by trial spawners (block_trial_spawner.go); the raid omens
		// and Hero of the Village wait for raids and trading.
		{ID: EffectBadOmen, Name: effectname.BadOmen, Description: messagekey.EffectBadOmen, Color: 0x0B6138, Tick: badOmenTick},
		{ID: EffectVillageHero, Name: effectname.VillageHero, Description: messagekey.EffectVillageHero, Color: 0x44FF44},
		{ID: EffectDarkness, Name: effectname.Darkness, Description: messagekey.EffectDarkness, Harmful: true, Color: 0x44FF44, NoParticles: true},
		{ID: EffectTrialOmen, Name: effectname.TrialOmen, Description: messagekey.EffectTrialOmen, Color: 0x16A6A6},
		{ID: EffectWindCharged, Name: effectname.WindCharged, Description: messagekey.EffectWindCharged, Harmful: true, Color: 0xBDC9FF, Died: windChargedDied, MobDied: mobDied(effectSite.windBurst)},
		{ID: EffectWeaving, Name: effectname.Weaving, Description: messagekey.EffectWeaving, Harmful: true, Color: 0x78695A, Died: weavingDied, MobDied: mobDied(effectSite.weave)},
		{ID: EffectOozing, Name: effectname.Oozing, Description: messagekey.EffectOozing, Harmful: true, Color: 0x99FFA3, Died: oozingDied, MobDied: mobDied(effectSite.ooze)},
		{ID: EffectInfested, Name: effectname.Infested, Description: messagekey.EffectInfested, Harmful: true, Color: 0x8C9B8C, Hurt: infestedHurt, MobHurt: mobInfestedHurt},
		{ID: EffectRaidOmen, Name: effectname.RaidOmen, Description: messagekey.EffectRaidOmen, Color: 0xDE4058, Tick: raidOmenTick, Expired: raidOmenExpired},
		{ID: EffectBreathOfTheNautilus, Name: effectname.BreathOfTheNautilus, Description: messagekey.EffectCustomNautilus, Color: 0x00FFEE},
		// Freezing makes freezing hurt more (actor/player/player_freeze.go).
		{ID: EffectFreezing, Name: effectname.Freezing, Description: messagekey.EffectFreezing, Color: 0x9FFFFF},
	}
}

// spaced is BDS's spaced amplifier: an effect acts when the ticks left divide by base
// halved once per level, at least 1. An endless effect acts every tick, whatever its level: measured on
// BDS 1.26.70.
func spaced(base, amplifier, left int32) bool {
	if left < 0 {
		return true
	}
	every := max(base>>min(amplifier, 31), 1)
	return left%every == 0
}

// regenerationTick is BDS's Regeneration: a heal at each of its spaced ticks.
func regenerationTick(p *Player, amplifier, left int32) {
	if spaced(regenerationBase, amplifier, left) && !p.dead() {
		p.heal(effectHealthStep, HealRegeneration)
	}
}

// poisonTick is BDS's Poison ("Poison" buff) and Fatal Poison ("FatalPoison"): magic
// damage at each spaced tick (buff types 7 and 8 both map to cause 14 in BDS's table).
// A Poison hit only lands if it leaves at least poisonFloor health.
func poisonTick(fatal bool) func(p *Player, amplifier, left int32) {
	return func(p *Player, amplifier, left int32) {
		if !spaced(poisonBase, amplifier, left) || p.dead() || !fatal && p.Health()-effectHealthStep < poisonFloor {
			return
		}
		p.TakeDamage(effectHealthStep, DamageSource{Cause: DamageMagic})
	}
}

// witherTick is BDS's Wither: wither damage at each spaced tick.
func witherTick(p *Player, amplifier, left int32) {
	if spaced(witherBase, amplifier, left) && !p.dead() {
		p.TakeDamage(effectHealthStep, DamageSource{Cause: DamageWither})
	}
}

// hungerTick is BDS's Hunger: exhaustion every tick (its duration amplifier is 1).
func hungerTick(p *Player, amplifier, _ int32) {
	p.s.game.sys.Exhaust(p, hungerExhaustion*float32(amplifier+1))
}

// instantAmount is BDS's instantaneous amplifier: base shifted up once per level, scaled
// and rounded.
func instantAmount(base, amplifier int32, scale float32) float32 {
	return float32(math.Floor(float64(scale*float32(int64(base)<<min(amplifier, 32))) + 0.5))
}

// instantHealth is BDS's Instant Health ("Heal" buff).
func instantHealth(p *Player, amplifier int32, scale float32) {
	if !p.dead() {
		p.heal(instantAmount(instantHealthBase, amplifier, scale), HealInstant)
	}
}

// instantDamage is BDS's Instant Damage ("Harm" buff): magic damage.
func instantDamage(p *Player, amplifier int32, scale float32) {
	src := p.effectBy
	src.Cause, src.Potion = DamageMagic, true
	amount := instantAmount(instantDamageBase, amplifier, scale)
	if !p.TakeDamage(amount, src) || src.By == nil || src.By.gone {
		return
	}
	// A mob's harm knocks back from the mob, as its melee does.
	if r := p.entity.Region(); r != nil {
		src.By.knockPlayer(r, p, amount)
	}
}

// saturationApply is BDS's Saturation: hunger goes up by the level, up to its maximum.
func saturationApply(p *Player, amplifier int32, _ float32) {
	f := p.Food()
	f.Hunger = min(f.Hunger+float32(amplifier+1)*saturationHunger, p.attributes.maximum(attrHunger))
	p.SetFood(f)
}

// absorptionAdded is BDS's Absorption: what the player has of it starts over at the
// effect's amount.
func absorptionAdded(p *Player, amplifier int32) {
	p.setAttributes(attrAbsorption, float32(amplifier+1)*absorptionPerLevel)
}

// absorptionRemoved takes what is left of Absorption away.
func absorptionRemoved(p *Player) { p.setAttributes(attrAbsorption, float32(0)) }

// flagsChanged and flagsGone show Invisibility to those who see the player.
func flagsChanged(p *Player, _ int32) { p.sendActorFlags() }
func flagsGone(p *Player)             { p.sendActorFlags() }

// effectSite is where a dying or hurt player or mob is, for the effects that act then:
// BDS runs them on any actor (MobEffect slots 5 and 6), from its position, height and view.
type effectSite struct {
	s      *Host
	r      *world.Region
	feet   mgl32.Vec3
	height float32
	view   mgl32.Vec3
	rng    effectRand
	source *world.Entity
}

// effectRand is the random a death or hurt effect rolls with.
type effectRand interface {
	Float32() float32
	IntN(n int) int
}

// siteOf is the player's effectSite, false when it is in no region.
func (p *Player) siteOf() (effectSite, bool) {
	if p.entity == nil || p.entity.Region() == nil {
		return effectSite{}, false
	}
	return effectSite{s: p.s, r: p.entity.Region(), feet: p.feet(), height: playerHeight, view: p.viewVector(), rng: p.rng, source: p.entity}, true
}

// windChargedDied is BDS's Wind Charged: a wind burst halfway up the dead, of power 3 to
// 5, that hurts nothing, toggles blocks and takes away fall damage.
func windChargedDied(p *Player, _ int32) {
	if at, ok := p.siteOf(); ok {
		at.windBurst()
	}
}

// windBurst is Wind Charged's burst at the site.
func (at effectSite) windBurst() {
	at.s.Explode(at.r, &Explosion{
		Pos: at.feet.Add(mgl32.Vec3{0, at.height / 2, 0}), Radius: windChargedRadius + at.rng.Float32()*windChargedSpread, Kind: ExplosionWindCharge,
		Source: at.source, AllowUnderwater: true, MaxResistance: noResistance, KnockbackScale: windChargedKnockback,
		Cause: DamageEntityExplosion, Particle: packet.LevelEventParticlesWindExplosion, Sound: packet.SoundEventWindChargeBurst,
		ToggleBlocks: true, NegatesFallDamage: true,
	})
}

// weavingDied is BDS's Weaving: with mobgriefing on, 2 or 3 cobwebs in the blocks around
// the dead, each in a block that can be built over, above a block whose top holds things,
// each with the cobweb animation.
func weavingDied(p *Player, _ int32) {
	if at, ok := p.siteOf(); ok {
		at.weave()
	}
}

// weave is Weaving's cobwebs around the site.
func (at effectSite) weave() {
	s, r := at.s, at.r
	web, ok := s.reg.Blocks.Block(blockname.Web)
	if !ok || !s.rules().MobGriefing {
		return
	}
	base := world.BlockAt(at.feet)
	want := weavingMin + at.rng.IntN(weavingExtra)
	placed := 0
	for range weavingTries {
		if placed >= want {
			break
		}
		pos := base.Add(cube.Pos{at.rng.IntN(3) - 1, at.rng.IntN(3) - 1, at.rng.IntN(3) - 1})
		b, ok := r.Block(pos, 0)
		if !ok || b == web {
			continue
		}
		below, ok := r.Block(pos.Side(cube.FaceDown), 0)
		if !ok || !s.attach.Supports(below, cube.FaceUp) || !s.game.replaceableIn(s, r, pos, b, web) {
			continue
		}
		if r.SetBlock(pos, 0, web) {
			levelEvent(r, pos, mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}, packet.LevelEventAnimationSpawnCobweb, 0)
			placed++
		}
	}
}

// oozingDied is BDS's Oozing: two medium slimes half a block above the dead, each facing
// a random way.
func oozingDied(p *Player, _ int32) {
	if at, ok := p.siteOf(); ok {
		at.ooze()
	}
}

// ooze is Oozing's slimes at the site.
func (at effectSite) ooze() {
	from := at.feet.Add(mgl32.Vec3{0, oozingLift, 0})
	for range oozingSlimes {
		if m, ok := at.s.spawnMobFor(at.r, nameSlime, from, at.rng.Float32()*360, SpawnEffect); ok {
			m.m.RunEvent(oozingEvent)
		}
	}
}

// infestedHurt is BDS's Infested: one hurt in ten lets out one or two silverfish halfway
// up the player, thrown out in front of it.
func infestedHurt(p *Player, _ int32, _ DamageSource) {
	if at, ok := p.siteOf(); ok {
		at.infest()
	}
}

// infest is Infested's roll and silverfish at the site.
func (at effectSite) infest() {
	if at.rng.Float32() > infestedChance {
		return
	}
	n := 1 + at.rng.IntN(infestedExtra)
	from := at.feet.Add(mgl32.Vec3{0, at.height / 2, 0})
	for range n {
		yaw := at.rng.Float32() * 360
		turn := float64(at.rng.Float32())*math.Pi - math.Pi/2
		m, ok := at.s.spawnMobFor(at.r, entityname.Silverfish, from, yaw, SpawnEffect)
		if !ok {
			continue
		}
		cos, sin := float32(math.Cos(turn)), float32(math.Sin(turn))
		x, z := at.view[0]*infestedSpeed, at.view[2]*infestedSpeed
		m.SetVelocity(mgl32.Vec3{x*cos + z*sin, at.view[1] * infestedSpeed * infestedLift, z*cos - x*sin})
	}
}

// viewVector is the way the player looks, BDS's getViewVector.
func (p *Player) viewVector() mgl32.Vec3 {
	rot := p.entity.Rotation()
	return world.LookVector(rot.Yaw, rot.Pitch)
}
