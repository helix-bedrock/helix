package player

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// Projectiles, from BDS 1.26.60's ProjectileSystem, ProjectileComponent and the
// on hit subcomponents. What differs between them is read from each one's definition.
const (
	nameSnowball   = "minecraft:snowball"
	nameEgg        = "minecraft:egg"
	nameEnderPearl = "minecraft:ender_pearl"
	nameArrow      = "minecraft:arrow"
	// nameIceBall is both the item and the projectile it throws. Everything it does comes from
	// its definitions, as it does on BDS: no freezing, no family it hurts more, no cooldown.
	nameIceBall = "minecraft:ice_ball"

	// arrowGroupPlayer is the part of the arrow's definition a player's bow gives it.
	arrowGroupPlayer = "minecraft:player_arrow"

	// projectileLife is how many ticks one stuck in a block lasts; tridents stay.
	projectileLife = 1200
	// projectileSpread is what a gaussian on each axis counts for, times its uncertainty.
	projectileSpread = 0.0075
	// projectileReachMax and projectileReachStep make a target's box grow with the
	// projectile's age: nothing for projectileReachFrom ticks, then up to the most. Measured
	// on BDS 1.26.70: 0.05 on the 4th tick of flight, 0.3 from the 9th.
	projectileReachMax  = 0.3
	projectileReachStep = 0.05
	projectileReachFrom = 3
	// fallingReach is how much a falling block's box grows for a projectile: with it both ones
	// shot at a falling block on BDS 1.26.70 stop on the tick they did there.
	fallingReach = 0.3
	// projectileScan is how far around its path to look for what it may hit.
	projectileScan = 3
	// projectileClipLimit is how many blocks one tick's flight walks at most, BDS's 200.
	projectileClipLimit = 200
	// projectileMoveDropped and projectileMoveFar are BDS's defaults for a definition's
	// conditional bandwidth optimization.
	projectileMoveDropped = actorMoveDropped
	projectileMoveFar     = actorMoveFar
	// projectileTurn is how much of a turn its rotation makes each tick.
	projectileTurn = 0.2
	// projectileBounce is what is left of its speed, turned round, when it does no damage.
	projectileBounce = -0.1
	// pearlDamage is the fall damage of arriving by ender pearl,.
	pearlDamage = 5
	// pearlCooldown is how many ticks a player must wait between pearls.
	pearlCooldown = 20

	// critFlat and critShare make up what a critical arrow may add at most.
	critFlat  = 2
	critShare = 0.5
	// powerBase and powerPerLevel multiply an arrow's damage by its bow's Power.
	powerBase     = 1.25
	powerPerLevel = 0.25
	// punchPerLevel is what each level of its bow's Punch adds to its knockback.
	punchPerLevel = 1.6
	// bowUseTicks is how long a bow can be held drawn, its use duration. bowMinPull is the
	// least draw that shoots, and bowPullSpan how many ticks are a second in the draw's sum.
	bowUseTicks = 72000
	bowMinPull  = 0.1
	bowPullSpan = 20

	// The enchantments a bow reads, by BDS's IDs.
	enchantPower    = int16(19)
	enchantPunch    = int16(20)
	enchantInfinity = int16(22)
	// enchantFlame is BDS's Flame enchantment ID; flameArrowTicks how long its arrow burns
	// (BDS sets it on fire for 5 seconds as it is made, whatever the level).
	enchantFlame    = int16(21)
	flameArrowTicks = 5 * ticksPerSec

	// dispenseProjectilePitch is the data of that sound, BDS's.
	dispenseProjectilePitch = 78642
	// dispenseLift is how far up a dispenser aims above its front.
	dispenseLift = 0.1
	// dispenseChargeSpread is how far a dispensed fire charge strays from straight ahead, on
	// each axis.
	dispenseChargeSpread = 0.05
	// popPitchSpread and popPitchScale make the random pitch of packet.LevelEventSoundInfinityArrowPickup.
	popPitchSpread = 0.7
	popPitchScale  = 2000

	projectileFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision

	// projectileKeyStuckTo is the block a stuck one is in, as BDS saves it; only while stuck.
	projectileKeyStuckTo = "StuckToBlockPos"
	// projectileKeyPlayer is BDS's "a player shot it" byte; projectileKeyCreative its
	// "only creative players may take it" byte.
	projectileKeyPlayer   = "player"
	projectileKeyCreative = "isCreative"
	// projectileKeyInGround, projectileKeyPickup and projectileKeyStuckAt are what Helix
	// saved before it wrote BDS's keys: still read, never written.
	projectileKeyInGround = "inGround"
	projectileKeyPickup   = "pickup"
	projectileKeyStuckAt  = "stuckAt"
	projectileKeyPotion   = "PotionId"
	projectileKeyAux      = "auxValue"
)

// arrowPickup says who may pick up a stuck arrow.
type arrowPickup uint8

const (
	// The zero value gives an arrow to whoever touches it.
	_ arrowPickup = iota
	// arrowPickupCreative only lets players in creative clear it, for nothing.
	arrowPickupCreative
)

// ProjectileSpec is what a kind of projectile does, from the minecraft:projectile component
// of its definition. A plugin may change one for a single projectile: see [Projectile.Spec].
type ProjectileSpec struct {
	// ID is the entity's identifier.
	ID string
	// Width and Height are its collision box.
	Width, Height float32
	// PushableByBlock is set when it has minecraft:pushable_by_block: pistons push it.
	PushableByBlock bool
	// Power is its speed when shot, in blocks a tick. Gravity is what it loses each tick;
	// Inertia what is left of its speed each tick, LiquidInertia the same in water.
	Power, Gravity, Inertia, LiquidInertia float32
	// UncertaintyBase less UncertaintyPerDifficulty for each level of difficulty is how far
	// off it may fly.
	UncertaintyBase, UncertaintyPerDifficulty float32
	// DamageMin and DamageMax bound its base damage, and PowerMultiplier adds its speed
	// times this. DamageOnly names the only family it damages, empty for all.
	DamageMin, DamageMax, PowerMultiplier float32
	DamageOnly                            string
	// CeilDamage rounds its damage up before a critical hit adds to it.
	CeilDamage bool
	// Knockback pushes what it hits.
	Knockback bool
	// RemoveOnHit removes it after any hit, and DestroyOnHit after hitting an entity.
	RemoveOnHit, DestroyOnHit bool
	// MoveDroppedTicks and MoveFarDistance say how seldom far players get its moves.
	MoveDroppedTicks int32
	MoveFarDistance  float32
	// Stick leaves it in the block it hits, shaking for ShakeTicks.
	Stick      bool
	ShakeTicks int32
	// TeleportOwner moves who threw it to where it lands.
	TeleportOwner bool
	// Bounce turns it back when it hits what it cannot damage.
	Bounce bool
	// HitSound is the sound it makes on hitting something, empty for none.
	HitSound string
	// HitGroundSound is the sound it makes on hitting a block instead of HitSound, empty to
	// play HitSound there too (hit_ground_sound: a trident's vibrates, its stab is for entities).
	HitGroundSound string
	// StopOnHurt stops it when it hurts what it hits (stop_on_hurt).
	StopOnHurt bool
	// Offset is how far from its shooter's eyes it starts, turned with the shooter.
	Offset mgl32.Vec3
	// ReflectOnHurt turns it back along its attacker's view when hit, once it has flown
	// ReflectTicks (reflect_on_hurt, reflect_immunity).
	ReflectOnHurt bool
	// FromBody is anchor "middle": a mob shoots it from its body attach point, not its eyes.
	FromBody     bool
	ReflectTicks int32
	// Ignores are the entities it flies through (ignored_entities), by ID.
	Ignores []string
	// Hittable is set for the kinds other projectiles can hit (hittableProjectiles).
	Hittable bool
	// WindBurst explodes it with Burst where it hits, then removes it (wind_burst_on_hit).
	WindBurst bool
	// Burst is its minecraft:explode component.
	Burst ExplodeSpec
	// HitExplodes blows it up with Blast where it hits, then removes it: an on hit
	// definition_event whose event adds a group with minecraft:explode (a wither skull, a
	// fireball).
	HitExplodes bool
	Blast       ExplodeSpec
	// Particle is the particle_on_hit particle, empty for none, shown when it hits an
	// entity (ParticleOnEntity) or anything else (ParticleOnOther).
	Particle                          string
	ParticleCount                     int32
	ParticleOnEntity, ParticleOnOther bool
	// HitEffects are the effects it gives what it hurts (mob_effect).
	HitEffects []HitEffect
	// AngleOffset turns its thrower's aim up (negative) or down, in degrees (angle_offset).
	AngleOffset float32
	// SplashPotion splashes its potion's effects within SplashRange where it hits
	// (thrown_potion_effect); Cloud leaves its potion's cloud there (spawn_aoe_cloud).
	SplashPotion bool
	SplashRange  float32
	Cloud        *CloudSpec
	// CatchFire is the fire a hit sets (on_hit catch_fire), FireGriefing whether its block fire
	// counts as a mob changing blocks; ImpactFire is impact_damage's catch_fire: a burning
	// projectile's hit sets its target alight.
	CatchFire, FireGriefing, ImpactFire bool
	// DouseFire puts fires out where a water potion hits a block (douse_fire).
	DouseFire bool
	// GrantXP leaves experience worth XPMin up to XPMax less one where it hits (grant_xp).
	GrantXP      bool
	XPMin, XPMax int32
	// ArrowEffect gives what it hits the effects of its potion, the arrow's aux value less
	// one (arrow_effect); ArrowEffectOnBlocking also when a shield stops it.
	ArrowEffect, ArrowEffectOnBlocking bool
	// Hatch is its spawn_chance (an egg's chicks), nil for none.
	Hatch *SpawnChanceSpec
	// ParticleItems pick the item of its iconcrack particles (particle_item_name).
	ParticleItems []EnumEvent
}

// ExplodeSpec is a definition's minecraft:explode component.
type ExplodeSpec struct {
	Power, DamageScale, KnockbackScale        float32
	BreaksBlocks, CausesFire, AllowUnderwater bool
	TogglesBlocks, NegatesFallDamage          bool
	ParticleEffect, SoundEffect               string
	// MaxResistance caps what a block takes from the blast, 0 for no cap. Griefing has
	// blocks break only with mob griefing on.
	MaxResistance float32
	Griefing      bool
}

// explodeComponent is the minecraft:explode component, with BDS's defaults.
type explodeComponent struct {
	Power           *float32 `json:"power"`
	DamageScale     *float32 `json:"damage_scaling"`
	KnockbackScale  *float32 `json:"knockback_scaling"`
	BreaksBlocks    *bool    `json:"breaks_blocks"`
	CausesFire      bool     `json:"causes_fire"`
	AllowUnderwater bool     `json:"allow_underwater"`
	TogglesBlocks   bool     `json:"toggles_blocks"`
	NegatesFall     bool     `json:"negates_fall_damage"`
	Particle        string   `json:"particle_effect"`
	Sound           string   `json:"sound_effect"`
	MaxResistance   float32  `json:"max_resistance"`
	Griefing        bool     `json:"destroy_affected_by_griefing"`
}

// BDS's defaults of minecraft:explode where a definition does not say.
const (
	explodeDefaultPower = 3
	explodeDefaultScale = 1
)

// spec is the component read with its defaults.
func (c explodeComponent) spec() ExplodeSpec {
	s := ExplodeSpec{
		Power: explodeDefaultPower, DamageScale: explodeDefaultScale, KnockbackScale: explodeDefaultScale, BreaksBlocks: true,
		CausesFire: c.CausesFire, AllowUnderwater: c.AllowUnderwater, TogglesBlocks: c.TogglesBlocks,
		NegatesFallDamage: c.NegatesFall, ParticleEffect: c.Particle, SoundEffect: c.Sound,
		MaxResistance: c.MaxResistance, Griefing: c.Griefing,
	}
	if c.Power != nil {
		s.Power = *c.Power
	}
	if c.DamageScale != nil {
		s.DamageScale = *c.DamageScale
	}
	if c.KnockbackScale != nil {
		s.KnockbackScale = *c.KnockbackScale
	}
	if c.BreaksBlocks != nil {
		s.BreaksBlocks = *c.BreaksBlocks
	}
	return s
}

// projectileDefinition is the part of a definition this reads.
type projectileDefinition struct {
	Entity struct {
		Components map[string]json.RawMessage            `json:"components"`
		Groups     map[string]map[string]json.RawMessage `json:"component_groups"`
		Events     map[string]struct {
			Add struct {
				Groups []string `json:"component_groups"`
			} `json:"add"`
		} `json:"events"`
	} `json:"minecraft:entity"`
}

// projectileComponent is the minecraft:projectile component.
type projectileComponent struct {
	Power           float32   `json:"power"`
	Gravity         float32   `json:"gravity"`
	Inertia         *float32  `json:"inertia"`
	LiquidInertia   *float32  `json:"liquid_inertia"`
	UncertaintyBase float32   `json:"uncertainty_base"`
	UncertaintyMult float32   `json:"uncertainty_multiplier"`
	HitSound        string    `json:"hit_sound"`
	HitGroundSound  string    `json:"hit_ground_sound"`
	ShouldBounce    string    `json:"should_bounce"`
	StopOnHurt      bool      `json:"stop_on_hurt"`
	ReflectOnHurt   bool      `json:"reflect_on_hurt"`
	Anchor          string    `json:"anchor"`
	ReflectImmunity float32   `json:"reflect_immunity"`
	Ignored         []string  `json:"ignored_entities"`
	Offset          []float32 `json:"offset"`
	AngleOffset     float32   `json:"angle_offset"`
	OnHit           struct {
		Event *struct {
			Trigger struct {
				Event string `json:"event"`
			} `json:"event_trigger"`
		} `json:"definition_event"`
		MobEffect *struct {
			Effects []struct {
				Effect    string `json:"effect"`
				Amplifier int32  `json:"amplifier"`
				Easy      int32  `json:"durationeasy"`
				Normal    int32  `json:"durationnormal"`
				Hard      int32  `json:"durationhard"`
			} `json:"effects"`
		} `json:"mob_effect"`
		Impact *struct {
			Damage struct {
				Min float32 `json:"min"`
				Max float32 `json:"max"`
			} `json:"damage"`
			Filter          string  `json:"filter"`
			PowerMultiplier float32 `json:"power_multiplier"`
			Ceil            bool    `json:"ceil_pre_critical_damage"`
			Knockback       bool    `json:"knockback"`
			Destroy         bool    `json:"destroy_on_hit"`
			CatchFire       bool    `json:"catch_fire"`
		} `json:"impact_damage"`
		CatchFire *struct {
			Griefing bool `json:"fire_affected_by_griefing"`
		} `json:"catch_fire"`
		Remove *struct{} `json:"remove_on_hit"`
		Stick  *struct {
			ShakeTime float32 `json:"shake_time"`
		} `json:"stick_in_ground"`
		Teleport *struct{} `json:"teleport_owner"`
		Thrown   *struct{} `json:"thrown_potion_effect"`
		Douse    *struct{} `json:"douse_fire"`
		Cloud    *struct {
			Duration    int32    `json:"duration"`
			Radius      float32  `json:"radius"`
			RadiusOnUse *float32 `json:"radius_on_use"`
			Reapply     int32    `json:"reapplication_delay"`
			AffectOwner *bool    `json:"affect_owner"`
			Particle    string   `json:"particle"`
			Potion      *int16   `json:"potion"`
		} `json:"spawn_aoe_cloud"`
		WindBurst *struct{} `json:"wind_burst_on_hit"`
		Arrow     *struct {
			OnBlocking bool `json:"apply_effect_to_blocking_targets"`
		} `json:"arrow_effect"`
		GrantXP     json.RawMessage       `json:"grant_xp"`
		SpawnChance *spawnChanceComponent `json:"spawn_chance"`
		Particle    *struct {
			Type     string                  `json:"particle_type"`
			Items    map[string]enumProperty `json:"particle_item_name"`
			Count    int32                   `json:"num_particles"`
			OnEntity bool                    `json:"on_entity_hit"`
			OnOther  bool                    `json:"on_other_hit"`
		} `json:"particle_on_hit"`
	} `json:"on_hit"`
}

// projectileBox is the minecraft:collision_box component.
type projectileBox struct {
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

// Defaults of the component when a definition does not say, read from its constructor
const (
	projectileInertia       = 0.99
	projectileLiquidInertia = 0.6
	// projectileSplashRange is its splash_range.
	projectileSplashRange = 4
	// cloudRadiusOnUse is spawn_aoe_cloud's default radius_on_use.
	cloudRadiusOnUse = -1
	// cloudNoPotion is spawn_aoe_cloud's default potion: none, so no cloud.
	cloudNoPotion = -1
)

// projectileBandwidth is the part of a definition that says how often far players get moves.
type projectileBandwidth struct {
	Default struct {
		Dropped int32   `json:"max_dropped_ticks"`
		Far     float32 `json:"max_optimized_distance"`
	} `json:"default_values"`
}

// ticksPerShakeSecond turns a definition's shake time into ticks.
const ticksPerShakeSecond = 20

// projectileBounceAlways names should_bounce's value that turns it back.
const projectileBounceNoDamage = "if_no_damage_dealt"

// errNoProjectile is parseProjectileSpec's error for a definition without the projectile
// component: the type is something else, such as a mob.
var errNoProjectile = errors.New("no projectile component")

// parseProjectileSpec reads a spec from a definition. group is the component group that
// holds the component, empty for the definition's own components.
func parseProjectileSpec(id, group string, definition []byte) (ProjectileSpec, error) {
	var d projectileDefinition
	if err := json.Unmarshal(definition, &d); err != nil {
		return ProjectileSpec{}, fmt.Errorf("player: projectile %s: %w", id, err)
	}
	raw, ok := d.Entity.Components["minecraft:projectile"]
	if group != "" {
		raw, ok = d.Entity.Groups[group]["minecraft:projectile"]
	}
	if !ok {
		return ProjectileSpec{}, fmt.Errorf("player: projectile %s: group %q: %w", id, group, errNoProjectile)
	}
	var c projectileComponent
	if err := json.Unmarshal(raw, &c); err != nil {
		return ProjectileSpec{}, fmt.Errorf("player: projectile %s: %w", id, err)
	}
	var box projectileBox
	if rawBox, has := d.Entity.Components["minecraft:collision_box"]; has {
		if err := json.Unmarshal(rawBox, &box); err != nil {
			return ProjectileSpec{}, fmt.Errorf("player: projectile %s: %w", id, err)
		}
	}
	band := projectileBandwidth{}
	band.Default.Dropped, band.Default.Far = projectileMoveDropped, projectileMoveFar
	if rawBand, has := d.Entity.Components["minecraft:conditional_bandwidth_optimization"]; has {
		if err := json.Unmarshal(rawBand, &band); err != nil {
			return ProjectileSpec{}, fmt.Errorf("player: projectile %s: %w", id, err)
		}
	}
	s := ProjectileSpec{
		MoveDroppedTicks: band.Default.Dropped, MoveFarDistance: band.Default.Far,
		ID: id, Width: box.Width, Height: box.Height, Power: c.Power, Gravity: c.Gravity,
		Inertia: projectileInertia, LiquidInertia: projectileLiquidInertia,
		UncertaintyBase: c.UncertaintyBase, UncertaintyPerDifficulty: c.UncertaintyMult,
		HitSound: c.HitSound, HitGroundSound: c.HitGroundSound, Bounce: c.ShouldBounce == projectileBounceNoDamage, StopOnHurt: c.StopOnHurt,
		RemoveOnHit: c.OnHit.Remove != nil, TeleportOwner: c.OnHit.Teleport != nil,
		AngleOffset: c.AngleOffset, SplashPotion: c.OnHit.Thrown != nil, SplashRange: projectileSplashRange,
		DouseFire: c.OnHit.Douse != nil,
	}
	_, s.PushableByBlock = d.Entity.Components["minecraft:pushable_by_block"]
	if me := c.OnHit.MobEffect; me != nil {
		for _, e := range me.Effects {
			s.HitEffects = append(s.HitEffects, HitEffect{Name: e.Effect, Amplifier: e.Amplifier, Easy: e.Easy, Normal: e.Normal, Hard: e.Hard})
		}
	}
	if a := c.OnHit.Cloud; a != nil {
		cs := &CloudSpec{
			Duration: max(a.Duration, 0) * cloudTicksPerSecond, Radius: a.Radius, RadiusOnUse: cloudRadiusOnUse,
			ReapplicationDelay: a.Reapply, Particle: cloudParticle(a.Particle), AffectOwner: true,
			Potion: cloudNoPotion, InstantDelay: id == entityname.DragonFireball,
		}
		if cs.Duration > 0 {
			cs.RadiusPerTick = -cs.Radius / float32(cs.Duration)
		}
		if a.Potion != nil {
			cs.Potion = *a.Potion
		}
		if a.RadiusOnUse != nil {
			cs.RadiusOnUse = *a.RadiusOnUse
		}
		if a.AffectOwner != nil {
			cs.AffectOwner = *a.AffectOwner
		}
		s.Cloud = cs
	}
	if len(c.Offset) == 3 {
		s.Offset = mgl32.Vec3{c.Offset[0], c.Offset[1], c.Offset[2]}
	}
	if c.Inertia != nil {
		s.Inertia = *c.Inertia
	}
	if c.LiquidInertia != nil {
		s.LiquidInertia = *c.LiquidInertia
	}
	if i := c.OnHit.Impact; i != nil {
		s.DamageMin, s.DamageMax, s.PowerMultiplier = i.Damage.Min, i.Damage.Max, i.PowerMultiplier
		s.DamageOnly, s.CeilDamage, s.Knockback, s.DestroyOnHit = i.Filter, i.Ceil, i.Knockback, i.Destroy
		s.ImpactFire = i.CatchFire
	}
	if f := c.OnHit.CatchFire; f != nil {
		s.CatchFire, s.FireGriefing = true, f.Griefing
	}
	if st := c.OnHit.Stick; st != nil {
		s.Stick, s.ShakeTicks = true, int32(st.ShakeTime*ticksPerShakeSecond)
	}
	s.ReflectOnHurt = c.ReflectOnHurt
	for _, name := range c.Ignored {
		if !strings.Contains(name, ":") {
			name = "minecraft:" + name
		}
		s.Ignores = append(s.Ignores, name)
	}
	s.Hittable = hittableProjectiles[id]
	s.FromBody = c.Anchor == "middle"
	s.ReflectTicks = int32(math.Floor(float64(c.ReflectImmunity * reflectTicksPerSecond)))
	if p := c.OnHit.Particle; p != nil {
		s.Particle, s.ParticleCount, s.ParticleOnEntity, s.ParticleOnOther = p.Type, p.Count, p.OnEntity, p.OnOther
		s.ParticleItems = particleItems(p.Items)
	}
	if h := c.OnHit.SpawnChance; h != nil {
		s.Hatch = h.spec()
	}
	if len(c.OnHit.GrantXP) > 0 {
		lo, hi, err := parseGrantXP(c.OnHit.GrantXP)
		if err != nil {
			return ProjectileSpec{}, fmt.Errorf("player: projectile %s: grant_xp: %w", id, err)
		}
		s.GrantXP, s.XPMin, s.XPMax = true, lo, hi
	}
	if a := c.OnHit.Arrow; a != nil {
		s.ArrowEffect, s.ArrowEffectOnBlocking = true, a.OnBlocking
	}
	if c.OnHit.WindBurst != nil {
		s.WindBurst = true
		var ex explodeComponent
		if raw, has := d.Entity.Components["minecraft:explode"]; has {
			if err := json.Unmarshal(raw, &ex); err != nil {
				return ProjectileSpec{}, fmt.Errorf("player: projectile %s: %w", id, err)
			}
		}
		s.Burst = ex.spec()
	}
	if ev := c.OnHit.Event; ev != nil {
		for _, g := range d.Entity.Events[ev.Trigger.Event].Add.Groups {
			raw, has := d.Entity.Groups[g]["minecraft:explode"]
			if !has {
				continue
			}
			var ex explodeComponent
			if err := json.Unmarshal(raw, &ex); err != nil {
				return ProjectileSpec{}, fmt.Errorf("player: projectile %s: %w", id, err)
			}
			s.HitExplodes, s.Blast = true, ex.spec()
		}
	}
	return s, nil
}

// ProjectileSpec is the spec of the entity type id's projectile, read from its definition,
// for SpawnProjectile; false if the type has none. Runs: anywhere.
func (s *Host) ProjectileSpec(id string) (ProjectileSpec, bool) { return s.projectileSpec(id, "") }

// projectileSpecKey names a spec in the Host's cache.
type projectileSpecKey struct{ id, group string }

// projectileSpec is the spec of a kind of projectile, read once. False if the kind has none.
func (s *Host) projectileSpec(id, group string) (ProjectileSpec, bool) {
	key := projectileSpecKey{id, group}
	if v, ok := s.projectileSpecs.Load(key); ok {
		spec, isSpec := v.(ProjectileSpec)
		return spec, isSpec
	}
	t, ok := s.reg.EntityTypes.ByName(id)
	if !ok {
		return ProjectileSpec{}, false
	}
	spec, err := parseProjectileSpec(id, group, t.Definition)
	if errors.Is(err, errNoProjectile) {
		// Not a projectile: remembered too, as isProjectile asks for every mob that loads.
		s.projectileSpecs.Store(key, nil)
		return ProjectileSpec{}, false
	}
	if err != nil {
		s.log.Warn("no projectile", "err", err)
		return ProjectileSpec{}, false
	}
	s.projectileSpecs.Store(key, spec)
	return spec, true
}

// Projectile is anything flying as a projectile. Runs: owner of its entity.
type Projectile struct {
	s      *Host
	spec   ProjectileSpec
	entity *world.Entity
	vel    mgl32.Vec3
	rot    world.Rotation
	// reflector is the mob that last reflected it (reflect_projectiles), which it then passes
	// through.
	reflector *Mob
	// start is where it starts, kept for its launch before it is in the world.
	start mgl32.Vec3

	// plan is what its think step found of this tick's flight, when planned: the block in
	// its way. What it may hit of the entities is in found.
	plan    flightPlan
	planned bool

	// owner is who shot it, if anyone. It passes through its owner for its first
	// projectileOwnerGrace ticks of flight, as BDS does.
	owner *Player
	// shooter is the mob that shot it (a skeleton's arrow), nil for none. Like an owner,
	// it is passed through for the first ticks of flight. It is not an attacker yet.
	shooter *Mob
	// global is set for a global actor, as in BDS: one a player shot or threw, or one loaded
	// with the IsGlobal flag. It ticks every tick wherever it is, not only in a player's
	// simulation zone.
	global bool

	// age is how many ticks it has flown; stuckTicks how long it has been stuck.
	age, stuckTicks int32
	stuck           bool
	stuckAt         cube.Pos
	// stuckPoint is where it was when it stuck, set while pointKnown. As BDS, it stays stuck
	// while the block at stuckAt has a box there, even after a piston pushed it away from
	// that block (helix-bedrock/helix#10). pointKnown is false for one loaded from disk until
	// its first stuck tick, which takes where it is.
	stuckPoint mgl32.Vec3
	pointKnown bool
	shake      int32
	// loose is set for the one tick a stuck one flies after a piston pushed it or knocked it
	// loose: it hits what it is in, then lies down again where a block holds it, with no
	// landing (no shake or sound), as BDS's move puts its on ground flag back.
	loose bool
	// slow is the slowdown a cobweb or powder snow it flew through left on it, zero for none.
	// As on BDS, its own flight neither uses nor clears it: the next push (a piston's) is
	// scaled by it and stops it (helix-bedrock/helix#64).
	slow mgl32.Vec3

	// homing is set for a homing bullet, homeState where it is heading.
	homing    bool
	homeState homingState

	// critical, power, punch and pickup are from the bow that shot it.
	critical bool
	power    int32
	punch    float32
	// fireTicks is how long it still burns, in ticks: an arrow from a Flame bow starts at
	// flameArrowTicks, one through fire or lava catches fire for burnSeconds, and water or
	// rain puts it out. What a burning projectile hurts burns for projectileFireSeconds.
	fireTicks int32
	pickup    arrowPickup
	item      ItemStack
	// pierce is how many more entities it may fly through (a crossbow's Piercing), and
	// pierced those it already went through, which it does not hit again.
	pierce  int32
	pierced []*world.Entity
	// trident is set for a thrown trident.
	trident *tridentState
	// climate is a thrown egg's climate variant, empty for temperate.
	climate string
	// potion is a thrown potion's ID, the item's meta.
	potion int16
	// aux is an arrow's aux value, the arrow item's meta: its potion's ID plus one, 0 for a
	// plain arrow. BDS keeps it as actor data 36 and saves it as auxValue.
	aux uint8

	// moves is what those who see it were last told of its movement.
	moves actorMoves
	// stuckMoveDue is the move BDS always sends on the tick after it sticks.
	stuckMoveDue bool
	// ticked and shown count off its start: BDS makes every projectile invisible when it is
	// made and visible at the end of its second tick.
	ticked, shown bool

	gone  bool
	saved map[string]any
	found []*world.Entity
}

// Entity returns its entity.
func (t *Projectile) Entity() *world.Entity { return t.entity }

// Spec returns what it does.
func (t *Projectile) Spec() ProjectileSpec { return t.spec }

// SetSpec changes what it does from now on.
func (t *Projectile) SetSpec(spec ProjectileSpec) { t.spec = spec }

// Velocity returns its speed in blocks a tick.
func (t *Projectile) Velocity() mgl32.Vec3 { return t.vel }

// SetVelocity changes its speed.
func (t *Projectile) SetVelocity(vel mgl32.Vec3) { t.vel = vel }

// aim is BDS's shoot: dir made one long, off by a gaussian on each axis, times
// the speed.
func aim(dir mgl32.Vec3, speed, uncertainty float32) mgl32.Vec3 {
	if dir.Len() < 0.001 {
		dir = mgl32.Vec3{}
	} else {
		dir = dir.Normalize()
	}
	for n := range 3 {
		dir[n] += float32(rand.NormFloat64()) * projectileSpread * uncertainty //nolint:gosec // an aim, not a secret
	}
	return dir.Mul(speed)
}

// flightRotation is the rotation that points along vel.
func flightRotation(vel mgl32.Vec3) world.Rotation {
	flat := math.Sqrt(float64(vel[0]*vel[0] + vel[2]*vel[2]))
	yaw := float32(math.Atan2(float64(vel[0]), float64(vel[2])) * 180 / math.Pi)
	pitch := float32(math.Atan2(float64(vel[1]), flat) * 180 / math.Pi)
	return world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: yaw}
}

// SpawnProjectile adds spec's projectile at pos, flying along dir at speed. owner is who
// shot it, or nil. It fires no ProjectileLaunchEvent.
func (s *Host) SpawnProjectile(d *world.Dimension, spec ProjectileSpec, pos, dir mgl32.Vec3, speed float32, owner *Player) *Projectile {
	t := s.newProjectile(spec, pos, dir, speed, owner)
	t.add(d)
	return t
}

// newProjectile is a projectile of spec at pos flying along dir at speed, shot by owner (nil
// for none). It is not in the world yet: what is set on it before launch or add puts it there
// reaches its first AddActor (a thrown potion's type, its shooter).
func (s *Host) newProjectile(spec ProjectileSpec, pos, dir mgl32.Vec3, speed float32, owner *Player) *Projectile {
	uncertainty := max(spec.UncertaintyBase-spec.UncertaintyPerDifficulty*float32(s.Difficulty()), 0)
	t := &Projectile{s: s, spec: spec, owner: owner, global: owner != nil, vel: aim(dir, speed, uncertainty), start: pos}
	t.rot = flightRotation(t.vel)
	return t
}

// add puts the projectile from newProjectile in d, turned along its velocity.
func (t *Projectile) add(d *world.Dimension) {
	t.rot = flightRotation(t.vel)
	// Set before the entity goes live: its region may tick it before Add returns.
	t.entity = d.NewEntity(t.config(t.s.newUniqueID(), t.s.runtimeIDs.Add(1), t.start, t.rot))
	d.Add(t.entity)
}

func (t *Projectile) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	t.moves.start(pos, rot, t.spec.MoveDroppedTicks, t.spec.MoveFarDistance)
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: t, Spawn: t.spawnPackets, Move: t.movePacket, Think: t.think, Flight: t.tick, Save: t.saveEntity,
		TickAnywhere: t.global,
	}
}

// spawnPackets show it to a player. Not yet compared with what BDS sends.
func (t *Projectile) spawnPackets(e *world.Entity) []packet.Packet {
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: t.flags(), protocol.EntityDataKeyWidth: t.spec.Width,
		protocol.EntityDataKeyHeight: t.spec.Height, protocol.EntityDataKeyScale: float32(1),
	}
	if t.owner != nil && t.owner.entity != nil {
		meta[protocol.EntityDataKeyOwner] = t.owner.entity.UniqueID()
	} else if t.shooter != nil && t.shooter.entity != nil {
		meta[protocol.EntityDataKeyOwner] = t.shooter.entity.UniqueID()
	}
	if t.isPotion() {
		meta[protocol.EntityDataKeyAuxValueData] = t.potion
	} else if t.spec.ID == nameArrow {
		meta[protocol.EntityDataKeyAuxValueData] = t.aux
	}
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: t.spec.ID,
		Position: e.Position(), Velocity: t.vel, Pitch: t.rot.Pitch, Yaw: t.rot.Yaw, HeadYaw: t.rot.HeadYaw,
		EntityMetadata: meta, EntityProperties: t.entityProperties(),
	}}
}

func (t *Projectile) flags() int64 {
	f := int64(projectileFlags)
	if t.shown {
		f |= 1 << protocol.EntityDataFlagShowName
	} else {
		f |= 1 << protocol.EntityDataFlagInvisible
	}
	if t.critical {
		f |= 1 << protocol.EntityDataFlagCritical
	}
	if t.trident != nil && t.trident.returning {
		f |= 1 << protocol.EntityDataFlagReturnTrident
	}
	if burningProjectiles[t.spec.ID] || t.fireTicks > 0 {
		f |= 1 << protocol.EntityDataFlagOnFire
	}
	if t.spec.ID == nameLingeringPotion {
		f |= 1 << protocol.EntityDataFlagLingering
	}
	return f
}

// rotationByte is a rotation as BDS keeps it for a move: a signed byte, 256 to the turn.
func rotationByte(deg float32) int8 {
	wrapped := math.Mod(float64(deg)+180, 360)
	if wrapped < 0 {
		wrapped += 360
	}
	return int8(int32((wrapped - 180) / 360 * 256))
}

// movePacket sends its move as BDS's actor movement sync does. Nil: the sync sends its own.
func (t *Projectile) movePacket(e *world.Entity) packet.Packet {
	t.moves.update(e, t.vel)
	return nil
}

// moveTicks is BDS's count for a player dist away.
func (s ProjectileSpec) moveTicks(dist float32) int64 {
	return moveTicks(s.MoveDroppedTicks, s.MoveFarDistance, dist)
}

// tick is BDS's projectile tick: if stuck, whether the block still holds it; if not, what
// lies along this tick's flight, in order, then the move, the turn, slowing and gravity.
func (t *Projectile) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone {
		return
	}
	if t.s.checkVoid(e); t.gone {
		return
	}
	t.fly(r, e)
	if t.gone {
		return
	}
	t.tickFire(r, e)
	if !t.ticked {
		t.ticked = true
	} else if !t.shown {
		t.shown = true
		t.sendFlags(e)
	}
}

// tickFire is BDS's burning for a projectile other than the fireballs (which burn all the
// way): fire, soul fire or lava where it is lights it for burnSeconds unless it is in water
// or rain; water or rain puts it out with a fizz; else it burns down a tick. Those who see
// it are told when it starts or stops burning.
func (t *Projectile) tickFire(r *world.Region, e *world.Entity) {
	if burningProjectiles[t.spec.ID] {
		t.lightInside(r, e.Position())
		return
	}
	was := t.fireTicks > 0
	pos := e.Position()
	wet := t.s.inWater(r, pos) || t.s.inRain(r, pos)
	switch {
	case !wet && t.inFire(r, pos):
		t.fireTicks = max(t.fireTicks, burnSeconds*ticksPerSec)
	case t.fireTicks > 0 && wet:
		t.fireTicks = 0
		h := mgl32.Vec3{0.25, 0.25, 0.25}
		fizzOut(r, pos.Sub(h), pos.Add(h))
	case t.fireTicks > 0:
		t.fireTicks--
	}
	if (t.fireTicks > 0) != was && t.shown {
		t.sendFlags(e)
	}
	if t.fireTicks > 0 {
		t.lightInside(r, pos)
	}
}

// lightInside matches BDS's campfires and candles for something burning inside them: a burning
// projectile in the block of an unlit campfire, candle or candle cake lights it.
func (t *Projectile) lightInside(r *world.Region, pos mgl32.Vec3) {
	if t.s.fire == nil {
		return
	}
	at := floorBlock(pos)
	b, ok := r.Block(at, 0)
	if !ok {
		return
	}
	if t.s.fire.IsCandle(b) {
		t.s.fire.LightCandle(r, at)
		return
	}
	switch t.s.reg.Blocks.Name(b) {
	case blockname.Campfire, blockname.SoulCampfire:
		var c campfireTouch
		t.s.touchCampfire(&c, at, b)
		if c.unlit {
			t.s.fire.LightCampfire(r, at)
		}
	}
}

// inFire reports fire, soul fire or lava in the block at pos.
func (t *Projectile) inFire(r *world.Region, pos mgl32.Vec3) bool {
	b, ok := r.Block(floorBlock(pos), 0)
	if !ok {
		return false
	}
	switch t.s.reg.Blocks.Name(b) {
	case blockname.Fire, blockname.SoulFire, blockname.Lava, blockname.FlowingLava:
		return true
	}
	return false
}

// fly is one tick of what it does. BDS tells clients only where it is: they fly it themselves
// from the velocity in AddActor, and BDS never sends one its velocity after that.
func (t *Projectile) fly(r *world.Region, e *world.Entity) {
	if t.stuckMoveDue {
		t.stuckMoveDue = false
		t.moves.sendNow(e)
	}
	if t.shake > 0 {
		e.Send(actorEventData(e.RuntimeID(), packet.ActorEventShake, t.shake))
		t.shake = 0
	}
	if t.tridentReturns(r, e) {
		t.planned = false
		return
	}
	if t.stuck {
		t.planned = false
		t.tickStuck(r, e)
		return
	}
	t.age++
	from := e.Position()
	// A cobweb or powder snow it is in leaves its slowdown before it moves, so the one it is
	// fired from inside counts too.
	t.insideSlowing(r, e)
	// A current pushes it before it moves, as BDS's actor tick does before its flight.
	t.vel = t.vel.Add(t.flowPush(r, e))
	t.homing = t.home(r, from)
	to := from.Add(t.vel)
	if !t.planned || t.plan.from != from || t.plan.to != to || t.plan.writes != r.BlockWrites() {
		t.planFlight(r, from, to)
	}
	hit, kind := t.nearestHit()
	t.planned = false
	pos := to
	if kind != projectileHitNone {
		pos = hit.pos
		took := t.apply(r, e, hit, kind)
		if t.gone || t.stuck {
			return
		}
		// A refused hit, or an entity it flew through, leaves the flight as it was.
		if !took || kind == projectileHitEntity && t.wasPierced(hit.entity) {
			pos = to
		}
	}
	rot := t.rot
	t.turn()
	// The next chunk is not loaded yet: it waits with its speed, and flies on once it is.
	if !e.Apply(world.Movement{Pos: pos, Rot: t.rot, Tick: e.Tick()}) {
		t.rot = rot
		t.age--
		return
	}
	// Its drag is that of where the tick began: one flying into water keeps its speed for the
	// move that brings it there, as on BDS.
	inertia := t.spec.Inertia
	if t.wet(r, from) {
		inertia = t.spec.LiquidInertia
	}
	if t.homing {
		// A homing bullet keeps the speed and way its steering gave it.
		t.homeAfter(r, pos)
		return
	}
	t.vel = t.vel.Mul(inertia)
	t.vel[1] -= t.spec.Gravity
	lo, hi := t.box(e)
	t.vel[1], _ = t.s.bubblePush(r, lo, hi, t.vel[1])
	t.insideHoney(r, e)
	if t.loose {
		t.loose = false
		if at, held := t.holderAt(r, pos); held {
			t.stuck, t.stuckAt, t.stuckTicks, t.vel = true, at, 0, mgl32.Vec3{}
			t.stuckPoint, t.pointKnown = pos, true
			e.Apply(world.Movement{Pos: pos, Rot: t.rot, OnGround: true, Tick: e.Tick()})
		}
	}
}

// sendFlags tells those who see it its flags.
func (t *Projectile) sendFlags(e *world.Entity) {
	e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyFlags: t.flags()}))
}

// projectileEyes is where a shooter's projectile starts: its eyes and the definition's
// offset, turned with the shooter.
func projectileEyes(spec ProjectileSpec, eyes mgl32.Vec3, rot world.Rotation) mgl32.Vec3 {
	yaw := float64(rot.Yaw) * -math.Pi / 180
	c, s := float32(math.Cos(yaw)), float32(math.Sin(yaw))
	o := spec.Offset
	return eyes.Add(mgl32.Vec3{o[0]*c + o[2]*s, o[1], o[2]*c - o[0]*s})
}

// turn moves its rotation a part of the way to where it now flies.
func (t *Projectile) turn() {
	to := flightRotation(t.vel)
	t.rot.Pitch += wrapDegrees(to.Pitch-t.rot.Pitch) * projectileTurn
	t.rot.Yaw += wrapDegrees(to.Yaw-t.rot.Yaw) * projectileTurn
	t.rot.HeadYaw = t.rot.Yaw
}

// wet reports whether it counts as in water standing at pos: BDS looks at the middle of its
// box, so one whose box only dips into the top of a water block is still dry.
func (t *Projectile) wet(r *world.Region, pos mgl32.Vec3) bool {
	return t.s.inWater(r, pos.Add(mgl32.Vec3{0, t.spec.Height / 2, 0}))
}

// inWater reports whether the block at pos holds water; a bubble column counts, as on BDS,
// where a projectile in one drags as in water.
func (s *Host) inWater(r *world.Region, pos mgl32.Vec3) bool {
	b, ok := r.Block(world.BlockAt(pos), 0)
	if !ok {
		return false
	}
	if _, column := s.bubbleColumn(b); column {
		return true
	}
	return s.reg.Blocks.Name(b) == blockname.Water || s.reg.Blocks.Name(b) == blockname.FlowingWater
}

// checkSeparated is BDS's look for its owner: once its path grown by a block holds no part
// of its owner, it may hit its owner.
// think does the costly part of finding what this tick's flight hits: the search through
// blocks, and which entities near its path it may hit at all (see think.go). Which of those
// it hits is decided in its Flight, where the others are by then.
func (t *Projectile) think(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone || t.stuck {
		return
	}
	from := e.Position()
	t.planFlight(r, from, from.Add(t.vel))
	t.planned = true
}

// flightPlan is one tick of flight as far as it is known before anything else moved.
type flightPlan struct {
	// from and to are the ends of the flight.
	from, to mgl32.Vec3
	// writes is the region's count of blocks set when the blocks were searched
	// (Region.BlockWrites): once it changed they are searched again.
	writes uint64
	// hit and kind are the nearest block in the way, if any, and at how far along the
	// flight it is, 0 to 1; 2 for none.
	hit  projectileHit
	kind projectileHitKind
	at   float64
}

// projectileOwnerGrace is how many ticks of flight a projectile passes through who shot
// it (BDS 1.21.3's projectile component; not re-read in 1.26.60).
const projectileOwnerGrace = 5

// ownerGrace reports that the projectile is still in its first ticks of flight, when it
// passes through its owner or shooter. The search runs with this tick already counted.
func (t *Projectile) ownerGrace() bool { return t.age <= projectileOwnerGrace }

func minVec(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{min(a[0], b[0]), min(a[1], b[1]), min(a[2], b[2])}
}

func maxVec(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{max(a[0], b[0]), max(a[1], b[1]), max(a[2], b[2])}
}

// projectileHitKind is what a projectile hit.
type projectileHitKind uint8

const (
	projectileHitNone projectileHitKind = iota
	projectileHitBlock
	projectileHitEntity
)

// projectileHit is where a flight hit something.
type projectileHit struct {
	pos    mgl32.Vec3
	block  cube.Pos
	player *Player
	// mob is the mob hit, when a mob and not a player was hit.
	mob *Mob
	// crystal is the end crystal hit, when one was.
	crystal *EndCrystal
	// projectile is the projectile hit, when one was.
	projectile *Projectile
	// falling is set when a falling block was hit.
	falling bool
	// entity is the entity hit.
	entity *world.Entity
	// normal is the hit block face's outward direction, zero if not worked out.
	normal mgl32.Vec3
}

// faceNormal is the face of the box lo to hi that a flight along vel entered at pos.
func faceNormal(pos, lo, hi, vel mgl32.Vec3) mgl32.Vec3 {
	const edge = 1e-4
	var n mgl32.Vec3
	for a := range 3 {
		switch {
		case vel[a] > 0 && pos[a]-lo[a] < edge:
			n[a] = -1
			return n
		case vel[a] < 0 && hi[a]-pos[a] < edge:
			n[a] = 1
			return n
		}
	}
	return n
}

// planFlight finds the block nearest along from to to, and in found the entities by its
// path that it may hit. It reads only which chunk entities are listed in, which stays the
// same while entities tick, never where they are.
func (t *Projectile) planFlight(r *world.Region, from, to mgl32.Vec3) {
	t.plan = flightPlan{from: from, to: to, writes: r.BlockWrites(), at: 2}
	shapes := t.s.boxesAt
	if t.spec.ID == nameEnderPearl {
		shapes = t.s.pearlBoxesAt
	}
	if at, block, lo, hi, ok := clipShapes(r, from, to, projectileClipLimit, shapes); ok {
		pos := clampToBox(from.Add(to.Sub(from).Mul(float32(at))), lo, hi)
		t.plan.hit = projectileHit{pos: pos, block: block, normal: faceNormal(pos, lo, hi, to.Sub(from))}
		t.plan.kind, t.plan.at = projectileHitBlock, at
	}
	lo, hi := minVec(from, to), maxVec(from, to)
	t.found = r.AppendEntitiesIn(t.found[:0], lo[0]-projectileScan, lo[2]-projectileScan, hi[0]+projectileScan, hi[2]+projectileScan)
	near := t.found[:0]
	for _, o := range t.found {
		if t.mayHit(o) {
			near = append(near, o)
		}
	}
	clear(t.found[len(near):])
	t.found = near
}

// mayHit reports whether it can hit a thing of o's kind at all. Measured on BDS 1.26.70: of the
// projectiles only wind charges, ghast fireballs, wither skulls, shulker bullets and llama spit
// are hit by others; arrows, tridents, pearls, potions, eggs, snowballs, small and dragon
// fireballs, items, orbs, TNT and rockets are flown through.
func (t *Projectile) mayHit(o *world.Entity) bool {
	switch target := o.Owner().(type) {
	case *Player, *Mob, *FallingBlock:
		return true
	case *EndCrystal:
		return !slices.Contains(t.spec.Ignores, entityname.EnderCrystal)
	case *Projectile:
		return target != t && target.spec.Hittable && !slices.Contains(t.spec.Ignores, target.spec.ID)
	}
	return false
}

// reach is how much a target's box grows for the projectile in this tick of its flight.
func (t *Projectile) reach() float32 {
	return min(max((float32(t.age)-projectileReachFrom)*projectileReachStep, 0), projectileReachMax)
}

// nearestHit is the first thing planFlight's flight hits, with the entities where they are now.
func (t *Projectile) nearestHit() (projectileHit, projectileHitKind) {
	from, to := t.plan.from, t.plan.to
	best, kind, limit := t.plan.hit, t.plan.kind, t.plan.at
	reach := t.reach()
	for _, o := range t.found {
		if t.wasPierced(o) {
			continue
		}
		hit := projectileHit{entity: o}
		var boxLo, boxHi mgl32.Vec3
		near := reach
		switch target := o.Owner().(type) {
		case *Player:
			if target.dead() || target == t.owner && t.ownerGrace() || target.spectating() {
				continue
			}
			hit.player = target
		case *Mob:
			if target.Dead() || target == t.shooter && t.ownerGrace() {
				continue
			}
			hit.mob = target
		case *EndCrystal:
			hit.crystal = target
		case *Projectile:
			if target.gone {
				continue
			}
			hit.projectile = target
		case *FallingBlock:
			// BDS 1.26.70 stops arrows and snowballs on a block falling through the air. A
			// trident let go by its falling sand was measured to fall free of it.
			if t.spec.ID == entityname.ThrownTrident {
				continue
			}
			var solid bool
			if boxLo, boxHi, solid = target.BuildBox(); !solid {
				continue
			}
			hit.falling, near = true, fallingReach
		default:
			continue
		}
		has := true
		switch {
		case hit.falling:
		case hit.projectile != nil:
			c, hw := o.Position(), hit.projectile.spec.Width/2
			boxLo, boxHi = c.Sub(mgl32.Vec3{hw, 0, hw}), c.Add(mgl32.Vec3{hw, hit.projectile.spec.Height, hw})
		default:
			boxLo, boxHi, has = o.Owner().(Blastable).BlastBox()
		}
		if !has {
			continue
		}
		grow := mgl32.Vec3{near, near, near}
		at, hits := segmentEntersBox(from, to, boxLo.Sub(grow), boxHi.Add(grow))
		if hits && at == 0 && hit.projectile != nil && leaves(from, to, boxLo, boxHi) {
			// It bounced off this one and leaves from its side.
			continue
		}
		if hits && at < limit {
			limit, kind = at, projectileHitEntity
			hit.pos = from.Add(to.Sub(from).Mul(float32(at)))
			best = hit
		}
	}
	return best, kind
}

// leaves reports whether a flight from from to to starts on a side of the box lo to hi, or past
// it, and goes away from it.
func leaves(from, to, lo, hi mgl32.Vec3) bool {
	for a := range 3 {
		if from[a] <= lo[a] && to[a] < from[a] || from[a] >= hi[a] && to[a] > from[a] {
			return true
		}
	}
	return false
}

// segmentEntersBox is how far along from to to it enters the box, 0 to 1.
func segmentEntersBox(from, to, lo, hi mgl32.Vec3) (float64, bool) {
	t0, t1 := 0.0, 1.0
	for n := range 3 {
		a, d := float64(from[n]), float64(to[n]-from[n])
		l, h := float64(lo[n]), float64(hi[n])
		if d == 0 {
			if a < l || a > h {
				return 0, false
			}
			continue
		}
		e0, e1 := (l-a)/d, (h-a)/d
		if e0 > e1 {
			e0, e1 = e1, e0
		}
		t0, t1 = max(t0, e0), min(t1, e1)
		if t0 > t1 {
			return 0, false
		}
	}
	return t0, true
}

// clampToBox keeps a point on the box it hit: rounding can leave it just outside, and a stuck
// projectile must still count as in its block.
func clampToBox(p, lo, hi mgl32.Vec3) mgl32.Vec3 {
	for n := range 3 {
		p[n] = min(max(p[n], lo[n]), hi[n])
	}
	return p
}

// insideBox is BDS's test of whether a stuck projectile's block still holds it: the
// faces count, since that is where it hit.
func insideBox(p, lo, hi mgl32.Vec3) bool {
	for n := range 3 {
		if p[n] < lo[n] || p[n] > hi[n] {
			return false
		}
	}
	return true
}

// clipBlocks walks the blocks from from to to, and says how far along it first enters a
// block's collision box, which block and which box. A block not loaded stops it.
func (s *Host) clipBlocks(r *world.Region, from, to mgl32.Vec3) (float64, cube.Pos, mgl32.Vec3, mgl32.Vec3, bool) {
	return clipShapes(r, from, to, projectileClipLimit, s.boxesAt)
}

// clipShapes walks at most limit blocks from from to to, and says how far along it first
// enters one of the boxes shapes gives, which block and which box. A block not loaded stops
// it.
func clipShapes(r *world.Region, from, to mgl32.Vec3, limit int, shapes blockShapes) (float64, cube.Pos, mgl32.Vec3, mgl32.Vec3, bool) {
	var pos, end, step [3]int
	var next, delta [3]float64
	for n := range 3 {
		a, d := float64(from[n]), float64(to[n]-from[n])
		pos[n], end[n] = itemFloor(from[n]), itemFloor(to[n])
		switch {
		case d > 0:
			step[n], delta[n], next[n] = 1, 1/d, (float64(pos[n]+1)-a)/d
		case d < 0:
			step[n], delta[n], next[n] = -1, -1/d, (float64(pos[n])-a)/d
		default:
			next[n] = math.Inf(1)
		}
	}
	for range limit {
		at := cube.Pos{pos[0], pos[1], pos[2]}
		b, ok := r.Block(at, 0)
		if !ok {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		best, found := 2.0, false
		var bestLo, bestHi mgl32.Vec3
		for _, box := range shapes(r, at, b) {
			lo := mgl32.Vec3{float32(at[0]) + box[0], float32(at[1]) + box[1], float32(at[2]) + box[2]}
			hi := mgl32.Vec3{float32(at[0]) + box[3], float32(at[1]) + box[4], float32(at[2]) + box[5]}
			if v, hits := segmentEntersBox(from, to, lo, hi); hits && v < best {
				best, found, bestLo, bestHi = v, true, lo, hi
			}
		}
		if found {
			return best, at, bestLo, bestHi, true
		}
		if pos == end {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		n := 0
		if next[1] < next[n] {
			n = 1
		}
		if next[2] < next[n] {
			n = 2
		}
		if next[n] > 1 {
			return 0, at, mgl32.Vec3{}, mgl32.Vec3{}, false
		}
		pos[n] += step[n]
		next[n] += delta[n]
	}
	return 0, cube.Pos{}, mgl32.Vec3{}, mgl32.Vec3{}, false
}

// amethystChimes are the blocks that chime when a projectile hits them.
var amethystChimes = map[string]bool{
	blockname.AmethystBlock:     true,
	blockname.BuddingAmethyst:   true,
	blockname.AmethystCluster:   true,
	blockname.LargeAmethystBud:  true,
	blockname.MediumAmethystBud: true,
	blockname.SmallAmethystBud:  true,
}

// projectileHitBlock is what the block at pos does when anything BDS flies as a projectile
// hits it at at, BDS's onProjectileHit: a target gives power, a bell rings the way it faces
// (not for a wind charge, whose burst rings it), amethyst, its clusters and buds play their
// hit sound and the chime at the block's corner, a big dripleaf tilts, a chorus flower and
// a decorated pot break. arrow is set for what sticks in blocks, by is the player who sent the
// projectile, nil for none, and kind the projectile's type. A block that is not loaded
// here does nothing.
func (s *Host) projectileHitBlock(r *world.Region, pos cube.Pos, at mgl32.Vec3, arrow, wind bool, by *Player, kind string) {
	power, rang := s.HitTarget(r, pos, at, arrow), false
	if b, ok := r.Block(pos, 0); ok {
		name := s.reg.Blocks.Name(b)
		switch {
		case name == blockname.Bell:
			if ring := s.circuits.HitBell; ring != nil && !wind {
				rang = ring(r, pos, b)
			}
		case amethystChimes[name]:
			playSound(r, pos, s.blockSound(packet.SoundEventHit, blockVec(pos), b), nil)
			playSound(r, pos, soundEvent{name: packet.SoundEventAmethystBlockChime, pos: blockVec(pos), extra: -1}, nil)
		}
	}
	s.projectileFacts(r, by, kind, power, rang)
	if f := s.farm; f != nil {
		f.ProjectileHitDripleaf(r, pos)
		f.ProjectileHitChorus(r, pos, s.rules().ProjectilesCanBreakBlocks)
	}
	s.ProjectileHitPot(r, pos)
}

// hitBlockAt is projectileHitBlock for this projectile, and a trident's own: a lightning
// rod takes a channeling one, pointed dripstone breaks under one.
func (t *Projectile) hitBlockAt(r *world.Region, pos cube.Pos, at mgl32.Vec3) {
	t.s.projectileHitBlock(r, pos, at, t.spec.Stick, t.spec.WindBurst, t.owner, t.spec.ID)
	t.tridentOnRod(r, pos)
	t.tridentBreaksDripstone(r, pos)
}

// apply is what a hit does, BDS's on hit subcomponents as far as built.
func (t *Projectile) apply(r *world.Region, e *world.Entity, hit projectileHit, kind projectileHitKind) bool {
	if !t.hitAllowed(r, hit, kind) {
		return false
	}
	if kind == projectileHitEntity {
		// BDS tells the block of every hit that a projectile hit it, and a hit on an entity
		// names no block, which leaves the one at 0 0 0: a target there gives power, a bell
		// there rings and a pot there breaks whenever a projectile hits an entity, if that block is loaded here.
		t.hitBlockAt(r, cube.Pos{}, hit.pos)
	}
	if kind == projectileHitEntity && hit.mob != nil {
		if t.reflector == hit.mob {
			return false
		}
		if t.reflectedBy(hit.mob) {
			return true
		}
	}
	if kind == projectileHitEntity && hit.mob != nil && hit.mob.m.DodgeProjectile() {
		// An enderman teleported away: BDS's onHit stops before any of the hit's effects.
		return true
	}
	t.hitSound(r, hit.pos, kind)
	if kind == projectileHitEntity && hit.projectile != nil && t.spec.ID == entityname.ShulkerBullet && hit.projectile.spec.ID == entityname.ShulkerBullet {
		// Shulker bullets that hit each other are both destroyed.
		if be := hit.projectile.entity; be != nil {
			hit.projectile.remove(be)
		}
		t.remove(e)
		return true
	}
	if kind == projectileHitEntity {
		switch {
		case hit.crystal != nil:
			hit.crystal.Hurt(t.spec.DamageMax, t.owner)
		case hit.mob != nil:
			t.hitMob(hit.mob)
		case hit.projectile != nil:
			t.hitProjectile(hit.projectile)
		case hit.falling:
			// A falling block takes no harm.
		default:
			t.hitPlayer(hit.player)
		}
		t.hitFire(r, hit, kind)
		t.arrowEffects(e, hit)
		// BDS's Piercing (gives the arrow the level and level + 1 hits): it flies
		// on through the entity.
		if t.pierce > 0 {
			t.pierce--
			t.pierced = append(t.pierced, hit.entity)
			return true
		}
		if t.spec.DestroyOnHit {
			t.remove(e)
		}
	} else {
		t.hitBlockAt(r, hit.block, hit.pos)
		t.lightTNT(r, hit.block)
		t.hitFire(r, hit, kind)
		if burningProjectiles[t.spec.ID] {
			// It ends here, so what it burns inside of is lit now: the block the flight came
			// through, not the one whose face it hit.
			t.lightInside(r, hit.pos.Add(hit.normal.Mul(hitStandOff)))
		}
		if t.spec.Stick {
			t.stickIn(e, hit)
			return true
		}
	}
	t.hatch(r, hit.pos)
	t.hitParticles(r, hit.pos, kind)
	if t.isPotion() {
		t.potionHit(r, e, hit, kind)
	} else {
		t.effectCloud(r, e)
	}
	if t.spec.GrantXP {
		t.grantXP(r, hit.pos)
	}
	if t.spec.WindBurst {
		t.windBurst(r, hit, kind)
		t.remove(e)
		return true
	}
	if t.spec.HitExplodes {
		t.hitExplode(r, hit.pos)
		t.remove(e)
		return true
	}
	if t.spec.TeleportOwner {
		t.teleportOwner(r, hit.pos)
	}
	if t.spec.RemoveOnHit {
		t.remove(e)
	}
	return true
}

// hitSound plays its sound of hitting something: on a block its ground sound, if it has one.
func (t *Projectile) hitSound(r *world.Region, at mgl32.Vec3, kind projectileHitKind) {
	name := t.spec.HitSound
	if kind != projectileHitEntity && t.spec.HitGroundSound != "" {
		name = t.spec.HitGroundSound
	}
	if name != "" {
		playSound(r, world.BlockAt(at), soundEvent{name: name, pos: at, extra: -1, entity: t.spec.ID}, nil)
	}
}

// remove takes it out of the world.
func (t *Projectile) remove(e *world.Entity) {
	t.gone = true
	e.Remove()
}

// stickIn leaves it where it hit.
func (t *Projectile) stickIn(e *world.Entity, hit projectileHit) {
	t.vel = mgl32.Vec3{}
	t.stuck, t.stuckAt, t.stuckTicks, t.shake, t.critical = true, hit.block, 0, t.spec.ShakeTicks, false
	t.stuckPoint, t.pointKnown = hit.pos, true
	t.loose = false
	t.stuckMoveDue = true
	// BDS's on ground flag is what stuck is; its moves carry it to the client.
	e.Apply(world.Movement{Pos: hit.pos, Rot: t.rot, OnGround: true, Tick: e.Tick()})
	t.sendFlags(e)
}

// stuckIn tells the block at pos that something is stuck in it this tick: a falling block
// with nothing under it falls.
func (s *Host) stuckIn(r *world.Region, pos cube.Pos) {
	if s.falling != nil {
		s.falling.Stuck(r, pos)
	}
}

// tickStuck is a stuck one's tick: its block may fall away under it (stuckIn), it falls again
// when its block no longer holds it, is gone after projectileLife (a trident never is), and a
// player touching it may pick it up.
func (t *Projectile) tickStuck(r *world.Region, e *world.Entity) {
	pos := e.Position()
	if !t.pointKnown {
		t.stuckPoint, t.pointKnown = pos, true
	}
	t.s.stuckIn(r, t.stuckAt)
	if !t.heldBy(r) {
		// Its block no longer holds it, or a piston took it from there: it flies from
		// rest (see loose).
		t.loosen()
		e.Apply(world.Movement{Pos: pos, Rot: t.rot, Tick: e.Tick()})
		return
	}
	if t.spec.ID == entityname.ThrownTrident {
		// Measured on BDS 1.26.70: a stuck trident was still there after 1430 ticks, where an
		// arrow goes after projectileLife. The count stops at the limit so it cannot wrap.
		t.stuckTicks = min(t.stuckTicks+1, projectileLife)
	} else if t.stuckTicks++; t.stuckTicks >= projectileLife {
		t.s.entityRemoved(e, RemoveDespawned)
		t.remove(e)
		return
	}
	if t.stuckTicks < t.spec.ShakeTicks {
		return
	}
	t.found = r.AppendEntitiesIn(t.found[:0], pos[0]-projectileScan, pos[2]-projectileScan, pos[0]+projectileScan, pos[2]+projectileScan)
	for _, o := range t.found {
		p, ok := o.Owner().(*Player)
		if !ok || p.dead() {
			continue
		}
		lo, hi, has := p.BlastBox()
		if has && overlaps(pos, pos, lo.Sub(arrowTouchReach), hi.Add(arrowTouchReach)) && t.pickedUpBy(r, e, p) {
			return
		}
	}
}

// insideHoney slows it once for each honey block its box is in, as BDS does for every actor
// out of water: each keeps honeyKeep of the sideways speed and holds the fall at
// honeyMaxFall. The cells are found from the box shrunk by insideShrink, so a box that only
// touches a honey block is not in it; honey's own narrower shape is not looked at, so a
// pearl flying through the rim its shape leaves free is slowed too.
func (t *Projectile) insideHoney(r *world.Region, e *world.Entity) {
	if t.wet(r, e.Position()) {
		return
	}
	lo, hi := t.box(e)
	shrink := mgl32.Vec3{insideShrink, insideShrink, insideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok || t.s.reg.Blocks.Name(b) != blockname.HoneyBlock {
					continue
				}
				t.vel[0] *= honeyKeep
				t.vel[2] *= honeyKeep
				t.vel[1] = max(honeyMaxFall, t.vel[1])
			}
		}
	}
}

// insideSlowing sets slow for each cobweb and powder snow block its box, shrunk by
// insideShrink, is in, as BDS's entity inside step does for every actor: the first sets
// its slowdown, the next lowers it to the smaller of the two on each axis.
func (t *Projectile) insideSlowing(r *world.Region, e *world.Entity) {
	lo, hi := t.box(e)
	shrink := mgl32.Vec3{insideShrink, insideShrink, insideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				var by mgl32.Vec3
				switch t.s.reg.Blocks.Name(b) {
				case blockname.Web:
					by = projectileSlowWeb
				case blockname.PowderSnow:
					by = projectileSlowPowderSnow
				default:
					continue
				}
				if t.slow == (mgl32.Vec3{}) {
					t.slow = by
					continue
				}
				t.slow = mgl32.Vec3{min(t.slow[0], by[0]), min(t.slow[1], by[1]), min(t.slow[2], by[2])}
			}
		}
	}
}

// projectileSlowWeb and projectileSlowPowderSnow are the slowdowns a cobweb and powder snow
// leave on what is inside them, per axis, as BDS.
var (
	projectileSlowWeb        = mgl32.Vec3{0.25, 0.05, 0.25}
	projectileSlowPowderSnow = mgl32.Vec3{0.9, 1.5, 0.9}
)

// box is its collision box as pistons move it: an actor's box, standing on its position, so
// a trident lying on the floor slides along it (BDS moves one so).
func (t *Projectile) box(e *world.Entity) (lo, hi mgl32.Vec3) {
	at, half := e.Position(), t.spec.Width/2
	return mgl32.Vec3{at[0] - half, at[1], at[2] - half}, mgl32.Vec3{at[0] + half, at[1] + t.spec.Height, at[2] + half}
}

// pistonPush moves it out of a piston's arm or a moved block, stopped by blocks, as BDS
// moves any actor with minecraft:pushable_by_block. A stuck one stays stuck to the block
// it is in: its next stuck tick lets it fly for a tick if that block (now perhaps the
// piston's arm or a block moving in) has no box where it stuck, as BDS. So it hangs on
// where a block moving in already fills its block half way, which with BDS's rounding is
// a push to the north or west (helix-bedrock/helix#10). A slowdown a cobweb or powder snow
// left on it (slow) scales the push and stops it, as BDS: a wind charge, which has no
// gravity, then hangs where the push left it, anything else falls from rest
// (helix-bedrock/helix#64).
func (t *Projectile) pistonPush(r *world.Region, e *world.Entity, by mgl32.Vec3) {
	if t.slow != (mgl32.Vec3{}) {
		by = mgl32.Vec3{by[0] * t.slow[0], by[1] * t.slow[1], by[2] * t.slow[2]}
		t.vel, t.slow = mgl32.Vec3{}, mgl32.Vec3{}
	}
	moved, ok := t.s.clipBoxMove(r, e, by)
	if !ok {
		return
	}
	e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: t.rot, OnGround: t.stuck, Tick: e.Tick()})
}

// loosen takes a stuck one off the ground for one tick of flight from rest (see loose).
func (t *Projectile) loosen() {
	t.stuck, t.stuckTicks, t.vel, t.loose, t.planned = false, 0, mgl32.Vec3{}, true, false
}

// holderAt finds a block whose collision box holds pos (faces count), looking first at the
// block it is stuck in, then at the one pos is in and those around it.
func (t *Projectile) holderAt(r *world.Region, pos mgl32.Vec3) (cube.Pos, bool) {
	if t.heldIn(r, t.stuckAt, pos) {
		return t.stuckAt, true
	}
	in := world.BlockAt(pos)
	for _, d := range holderOrder {
		if at := in.Add(d); t.heldIn(r, at, pos) {
			return at, true
		}
	}
	return cube.Pos{}, false
}

// holderOrder is where holderAt looks around the block a point is in: that block, the one
// below (a projectile lying on the floor), then the sides and the one above.
var holderOrder = [...]cube.Pos{{0, 0, 0}, {0, -1, 0}, {-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1}, {0, 1, 0}}

// PistonGround sets e on or off the ground if it is a projectile whose box touches lo..hi
// (faces count), as BDS's piston sets its on ground flag. Off (a piston starting to retract):
// a stuck one flies this tick, so one lying in a mob hits it. On (a piston staying
// extended): a flying one stops, stuck where a block holds it, else it falls again on its
// next tick, as BDS's next ground check finds nothing under it. Runs: owner of the entity's
// region.
func (s *Host) PistonGround(r *world.Region, e *world.Entity, lo, hi mgl32.Vec3, onGround bool) {
	t, ok := e.Owner().(*Projectile)
	if !ok || t.gone || t.stuck == onGround {
		return
	}
	eLo, eHi := t.box(e)
	if eHi[0] < lo[0] || eLo[0] > hi[0] || eHi[1] < lo[1] || eLo[1] > hi[1] || eHi[2] < lo[2] || eLo[2] > hi[2] {
		return
	}
	pos := e.Position()
	if onGround {
		at, held := t.holderAt(r, pos)
		if !held {
			at = world.BlockAt(pos)
		}
		t.stuck, t.stuckAt, t.stuckTicks, t.vel, t.planned = true, at, 0, mgl32.Vec3{}, false
		t.stuckPoint, t.pointKnown = pos, true
	} else {
		t.loosen()
	}
	e.Apply(world.Movement{Pos: pos, Rot: t.rot, OnGround: onGround, Tick: e.Tick()})
}

// arrowTouchReach is how far around a player's box it picks up arrows.
var arrowTouchReach = mgl32.Vec3{1, 0.5, 1}

// heldBy reports whether the block it is stuck in still has a collision box where it
// stuck, as BDS: not where it is now, which a piston may have moved it from.
func (t *Projectile) heldBy(r *world.Region) bool {
	pos := t.stuckPoint
	if _, ok := r.Block(t.stuckAt, 0); !ok {
		return true
	}
	return t.heldIn(r, t.stuckAt, pos)
}

// heldIn reports whether the block at at has a collision box holding pos; false when it is
// not loaded.
func (t *Projectile) heldIn(r *world.Region, at cube.Pos, pos mgl32.Vec3) bool {
	b, ok := r.Block(at, 0)
	if !ok {
		return false
	}
	for _, box := range t.s.boxesAt(r, at, b) {
		lo := mgl32.Vec3{float32(at[0]) + box[0], float32(at[1]) + box[1], float32(at[2]) + box[2]}
		hi := mgl32.Vec3{float32(at[0]) + box[3], float32(at[1]) + box[4], float32(at[2]) + box[5]}
		if insideBox(pos, lo, hi) {
			return true
		}
	}
	return false
}

// pickedUpBy is a player touching a stuck one; true if it is gone.
func (t *Projectile) pickedUpBy(r *world.Region, e *world.Entity, p *Player) bool {
	switch t.pickup {
	case arrowPickupCreative:
		if !p.creative() {
			return false
		}
		pitch := int32((((rand.Float32()-rand.Float32())*popPitchSpread + 1) * popPitchScale)) //nolint:gosec // a pitch, not a secret
		levelEvent(r, world.BlockAt(e.Position()), e.Position(), packet.LevelEventSoundInfinityArrowPickup, pitch)
	default:
		item := t.item
		if item.Empty() {
			// BDS's pickup item: an arrow with the arrow's aux, so a tipped one stays tipped.
			item = ItemStack{Name: nameArrow, Meta: int16(t.aux), Count: 1}
		}
		if left := p.Give(t.s.freshStack(item)); !left.Empty() {
			return false
		}
		e.Send(&packet.TakeItemActor{ItemEntityRuntimeID: e.RuntimeID(), TakerEntityRuntimeID: p.runtimeID})
	}
	t.remove(e)
	return true
}

// projectileDamage is BDS's impact damage on what it may damage: the base, its
// speed times the multiplier, the bow's Power, rounded up if the definition says, then a
// critical hit's random extra.
func projectileDamage(spec ProjectileSpec, speed float32, power int32, critical bool) float32 {
	damage := spec.DamageMin + rand.Float32()*(spec.DamageMax-spec.DamageMin) + speed*spec.PowerMultiplier //nolint:gosec // damage, not a secret
	if power > 0 {
		damage *= float32(power)*powerPerLevel + powerBase
	}
	if spec.CeilDamage {
		damage = float32(math.Ceil(float64(damage)))
	}
	if critical {
		damage += rand.Float32() * (critShare*damage + critFlat) //nolint:gosec // damage, not a secret
	}
	return damage
}

// source is who the projectile hurts as: its owner, or the mob that shot it ("fireballed by
// Ghast"), with no cause set.
func (t *Projectile) source() DamageSource {
	src := DamageSource{Attacker: t.owner}
	if t.owner == nil && t.shooter != nil && !t.shooter.gone {
		src.Mob, src.By, src.Name = t.shooter.m.Type(), t.shooter, t.shooter.displayName()
	}
	return src
}

// hitPlayer hurts and pushes a player. A definition that damages only one family, as a
// snowball does blazes, does no damage to a player but still pushes. The push is the first
// push of a melee hit along its flight, with Punch's extra; BDS's knockback for this was
// not read line by line. A hit in a game with no pvp does nothing to a player shot by one.
func (t *Projectile) hitPlayer(target *Player) {
	if t.owner != nil && t.owner != target && !t.s.rules().PVP {
		return
	}
	var damage float32
	if t.spec.DamageOnly == "" {
		damage = projectileDamage(t.spec, t.vel.Len(), t.power, t.critical)
	}
	if r := target.entity.Region(); r != nil && damage > 0 {
		damage += t.tridentHit(r, target, target.entity.Position())
	}
	g := t.s.game
	src := t.source()
	src.Cause, src.Projectile = causeProjectile, t.spec.ID
	hurt := damage > 0 && g.sys.Hurt(target, damage, src)
	if hurt {
		t.giveHitEffects(target.GiveEffect)
		if !target.creative() {
			t.hitFireFlame(target)
		}
	}
	if hurt && t.spec.StopOnHurt {
		t.tridentHurt()
	}
	if damage > 0 && !hurt && t.spec.Bounce {
		t.vel = t.vel.Mul(projectileBounce)
		t.spec.DestroyOnHit = false
		return
	}
	if (hurt || damage <= 0) && t.spec.Knockback {
		target.projectileKnockback(t.vel, t.punch)
	}
}

// Homing, as BDS's projectile homing: the bullet flies at homingSpeed along one axis at a time
// towards its target, easing homingTurn of the way to that each tick; it picks the next way
// when the steps run out, it reaches the target's row on that axis, or the way is blocked.
const (
	homingTurn     = 0.2
	homingSpeed    = 0.15
	homingGrow     = 1.025
	homingFall     = 0.04
	homingNear     = 4
	homingRetries  = 5
	homingStepTick = 10
	homingStepMax  = 5
)

// homingState is where a homing bullet is heading.
type homingState struct {
	started bool
	dir     mgl32.Vec3
	steps   int32
	axis    int32 // 0 x, 1 y, 2 z, -1 none
}

// homingFaces are the six faces as BDS numbers them: down, up, north, south, west, east.
var homingFaces = [6]cube.Pos{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

// homeTarget is the bullet's target: its shooter's target, nil if gone.
func (t *Projectile) homeTarget(r *world.Region) (feet mgl32.Vec3, w, h float32, ok bool) {
	if t.shooter == nil || t.shooter.gone {
		return
	}
	switch o := t.s.entityByID(r, t.shooter.m.Target()).(type) {
	case *Player:
		if o.entity == nil || o.dead() || o.spectating() {
			return
		}
		return o.feet(), 0.6, 1.8, true
	case *Mob:
		if o.gone || o.m.Dead() {
			return
		}
		ww, hh := o.m.Size()
		return mglVec(o.m.Pos()), ww, hh, true
	}
	return
}

// home is the homing bullet's velocity for this tick; it reports false for any other
// projectile.
func (t *Projectile) home(r *world.Region, from mgl32.Vec3) bool {
	if t.spec.ID != entityname.ShulkerBullet {
		return false
	}
	h := &t.homeState
	if !h.started {
		h.started, h.axis = true, -1
		t.homeSelect(r, from, 1)
	}
	if _, _, _, ok := t.homeTarget(r); ok {
		for i := range 3 {
			h.dir[i] = min(max(h.dir[i]*homingGrow, -1), 1)
			t.vel[i] += (h.dir[i] - t.vel[i]) * homingTurn
		}
	} else {
		t.vel[1] -= homingFall
	}
	return true
}

// homeAfter picks the next way after the bullet moved to pos.
func (t *Projectile) homeAfter(r *world.Region, pos mgl32.Vec3) {
	h := &t.homeState
	feet, _, _, ok := t.homeTarget(r)
	if !ok {
		return
	}
	if h.steps > 0 {
		if h.steps--; h.steps == 0 {
			t.homeSelect(r, pos, h.axis)
		}
	}
	if h.axis < 0 {
		return
	}
	bp := floorBlock(pos)
	if t.s.solidAt(r, bp.Add(homingFaces[h.axis])) {
		t.homeSelect(r, pos, h.axis)
		return
	}
	if bp[h.axis] == floorBlock(feet)[h.axis] {
		t.homeSelect(r, pos, h.axis)
	}
}

// homingAxisFaces are the faces down and up each axis.
var homingAxisFaces = [3][2]int{{4, 5}, {0, 1}, {2, 3}}

// floorBlock is the block holding v.
func floorBlock(v mgl32.Vec3) cube.Pos {
	return cube.Pos{int(math.Floor(float64(v[0]))), int(math.Floor(float64(v[1]))), int(math.Floor(float64(v[2])))}
}

// homeHalf is BDS's aim height on a target of width w and height h.
func homeHalf(w, h float32) float32 { return float32(math.Sqrt(float64(w*w+h*h))) * 0.5 }

// homeSelect picks the bullet's next way, not along axis.
func (t *Projectile) homeSelect(r *world.Region, pos mgl32.Vec3, axis int32) {
	h := &t.homeState
	half := float32(0.5)
	var b cube.Pos
	if feet, w, hh, ok := t.homeTarget(r); ok {
		half = homeHalf(w, hh)
		b = floorBlock(feet.Add(mgl32.Vec3{0, half, 0}))
	} else {
		b = floorBlock(pos).Sub(cube.Pos{0, 1, 0})
	}
	goal := mgl32.Vec3{float32(b[0]) + 0.5, float32(b[1]) + half, float32(b[2]) + 0.5}
	face := rand.IntN(6) //nolint:gosec // gameplay randomness
	c := mgl32.Vec3{float32(b[0]) + 0.5, float32(b[1]) + 0.5, float32(b[2]) + 0.5}.Sub(pos)
	if c.Dot(c) >= homingNear {
		cur := floorBlock(pos)
		empty := func(p cube.Pos) bool { bl, ok := r.Block(p, 0); return ok && bl == t.s.reg.Blocks.Air() }
		var faces []int
		for ax := range 3 {
			if int32(ax) == axis {
				continue
			}
			lo, hi := homingAxisFaces[ax][0], homingAxisFaces[ax][1]
			if cur[ax] < b[ax] && empty(cur.Add(homingFaces[hi])) {
				faces = append(faces, hi)
			}
			if cur[ax] > b[ax] && empty(cur.Add(homingFaces[lo])) {
				faces = append(faces, lo)
			}
		}
		if len(faces) == 0 {
			for i := homingRetries; i > 0 && !empty(cur.Add(homingFaces[face])); i-- {
				face = rand.IntN(6) //nolint:gosec // gameplay randomness
			}
		} else {
			face = faces[rand.IntN(len(faces))] //nolint:gosec // gameplay randomness
		}
		d := homingFaces[face]
		goal = pos.Add(mgl32.Vec3{float32(d[0]), float32(d[1]), float32(d[2])})
	}
	switch {
	case face >= 4:
		h.axis = 0
	case face < 2:
		h.axis = 1
	default:
		h.axis = 2
	}
	h.dir = mgl32.Vec3{}
	if way := goal.Sub(pos); way.Len() != 0 {
		h.dir = way.Normalize().Mul(homingSpeed)
	}
	h.steps = homingStepTick * int32(rand.IntN(homingStepMax)+1) //nolint:gosec // gameplay randomness
}

// HitEffect is one effect a projectile gives what it hurts, its length in ticks by difficulty.
type HitEffect struct {
	Name               string
	Amplifier          int32
	Easy, Normal, Hard int32
}

// giveHitEffects gives target the projectile's hit effects.
func (t *Projectile) giveHitEffects(give func(ActiveEffect)) {
	for _, h := range t.spec.HitEffects {
		e, ok := t.s.EffectNamed(h.Name)
		if !ok {
			continue
		}
		d := h.Normal
		switch t.s.level.Difficulty {
		case 1: // easy
			d = h.Easy
		case 3: // hard
			d = h.Hard
		}
		give(ActiveEffect{ID: e.ID, Amplifier: h.Amplifier, Duration: d})
	}
}

// hitMob hurts a mob as hitPlayer hurts a player: the projectile's damage (a definition that
// damages only one family damages only mobs of that family), with its shooter as the
// attacker, which also pushes the mob away from the shooter. BDS's knockback along the flight
// was not read; the hit's push stands in. Punch adds its extra push along the flight.
func (t *Projectile) hitMob(target *Mob) {
	var damage float32
	if t.spec.DamageOnly == "" || target.hasFamily(t.spec.DamageOnly) {
		damage = projectileDamage(t.spec, t.vel.Len(), t.power, t.critical)
	}
	if r := target.entity.Region(); r != nil && damage > 0 {
		damage += t.tridentHit(r, target, target.entity.Position())
	}
	var hurt bool
	target.struckBy = t.spec.ID
	defer func() { target.struckBy = "" }()
	switch {
	case damage <= 0:
	case t.owner == nil && t.shooter != nil && !t.shooter.gone:
		// A mob's projectile hurts as that mob, so the kill is its (a creeper's music disc).
		hurt = target.hurtBy(damage, t.shooter.m.ID(), causeProjectile) > 0
	default:
		hurt = target.TakeDamage(damage, DamageSource{Cause: causeProjectile, Attacker: t.owner})
	}
	if hurt && t.spec.StopOnHurt {
		t.tridentHurt()
	}
	if hurt {
		t.giveHitEffects(target.giveEffect)
		t.hitFireFlame(target)
	}
	if hurt && t.punch > 0 {
		// Punch, as BDS: the extra push of 1.6 a level, along the arrow's flight.
		target.pushExtra(float32(math.Atan2(float64(-t.vel[0]), float64(t.vel[2])))*180/math.Pi, t.punch)
	}
	if hurt && t.spec.ID == entityname.ShulkerBullet {
		target.m.ShulkerBulletHit()
	}
	if damage > 0 && !hurt && t.spec.Bounce {
		t.vel = t.vel.Mul(projectileBounce)
		t.spec.DestroyOnHit = false
	}
}

// hittableProjectiles are the kinds of projectile that other projectiles hit; the rest are flown
// through. Measured on BDS 1.26.70.
var hittableProjectiles = map[string]bool{
	entityname.WindChargeProjectile: true, entityname.BreezeWindChargeProjectile: true,
	entityname.Fireball: true, entityname.WitherSkull: true, entityname.WitherSkullDangerous: true,
	entityname.ShulkerBullet: true, entityname.LlamaSpit: true,
}

// hitProjectile is hitting another projectile. As measured on BDS 1.26.70 that takes no damage, so
// an arrow bounces off it and lives; what a player shot turns one that reflects on hurt to
// fly along that player's view, as the player's own hit does (useOnProjectile), unless it
// only harms some family, as a snowball does. One nobody shot leaves it as it is.
func (t *Projectile) hitProjectile(target *Projectile) {
	if t.owner != nil && t.owner.entity != nil && t.spec.DamageOnly == "" && target.spec.ReflectOnHurt && target.age >= target.spec.ReflectTicks {
		target.deflect(t.owner.entity.Rotation().Direction(), t.owner)
	}
	if t.spec.Bounce {
		t.vel = t.vel.Mul(projectileBounce)
		t.spec.DestroyOnHit = false
	}
	if t.spec.StopOnHurt {
		t.tridentHurt()
	}
}

// hitFireFlame sets what a burning arrow (Flame, or lit by fire or lava) hurt on fire for
// projectileFireSeconds, as BDS lights an entity a burning arrow hurts. A target in water
// or rain is not lit (SetOnFire).
func (t *Projectile) hitFireFlame(target Living) {
	if t.fireTicks > 0 {
		target.SetOnFire(projectileFireSeconds)
	}
}

// projectileKnockback pushes the player along a flight.
func (p *Player) projectileKnockback(flight mgl32.Vec3, punch float32) {
	if p.entity == nil {
		return
	}
	resist := max(1-p.attributes.get(attrKnockbackResistance), 0) * p.Tuning(TuneKnockbackTakenScale)
	vel := p.knockbackStep(p.move.velocity, flight[0], flight[2], p.Tuning(TuneKnockbackPush)*resist, p.Tuning(TuneKnockbackLift)*resist)
	if punch > 0 {
		vel = p.knockbackStep(vel, flight[0], flight[2], punch*p.Tuning(TuneKnockbackExtraPush)*resist, punch*p.Tuning(TuneKnockbackExtraLift)*resist)
	}
	p.move.velocity = vel
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
	p.flush()
}

// teleportOwner moves who threw it to where it landed, with BDS's fall damage. A thrower in
// another region by now stays where it is.
func (t *Projectile) teleportOwner(r *world.Region, at mgl32.Vec3) {
	p := t.owner
	if p == nil || p.dead() || p.entity == nil || p.entity.Region() != r {
		return
	}
	eyes := at.Add(mgl32.Vec3{0, eyeHeight, 0})
	rot := p.entity.Rotation()
	from := p.entity.Position()
	if !p.entity.Apply(world.Movement{Pos: eyes, Rot: rot, Tick: p.entity.Tick()}) {
		return
	}
	p.move.fall = 0
	p.send(&packet.MovePlayer{
		EntityRuntimeID: p.runtimeID, Position: eyes, Pitch: rot.Pitch, Yaw: rot.Yaw, HeadYaw: rot.HeadYaw,
		Mode: packet.MoveModeTeleport, Tick: p.entity.Tick(),
		// The client disconnects on a teleport without its cause (see teleportFeet). BDS's
		// projectile teleport sends cause Projectile with the projectile's
		// actor type as the source; that number is not looked up yet, so the source is 0.
		TeleportData: protocol.Option(protocol.TeleportData{TeleportCause: packet.TeleportCauseProjectile}),
	})
	// BDS's projectile teleport plays the pearl's sound, LevelEvent 1032, where
	// the player left and where they arrived. Both go after the teleport, so the client hears
	// the arrival where it now is; the player gets the arrival themselves, as the chunk they
	// landed in may not be in their view yet.
	levelEvent(r, world.BlockAt(from), from, packet.LevelEventSoundTeleportEnderPearl, 0)
	arrive := &packet.LevelEvent{EventType: packet.LevelEventSoundTeleportEnderPearl, Position: eyes}
	r.Broadcast(world.BlockAt(eyes), arrive, p.viewer)
	p.send(arrive)
	p.flush()
	if p.s.fallHurts() {
		p.s.game.sys.Hurt(p, pearlDamage, DamageSource{Cause: DamageFall})
	}
}

func (t *Projectile) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if t.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(t.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos := e.Position()
	data[nbtkey.Identifier] = t.spec.ID
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{t.vel[0], t.vel[1], t.vel[2]}
	data[nbtkey.Rotation] = []float32{t.rot.Yaw, t.rot.Pitch}
	data[actorKeyIsGlobal] = boolByte(t.global)
	delete(data, projectileKeyInGround)
	delete(data, projectileKeyPickup)
	delete(data, projectileKeyStuckAt)
	delete(data, projectileKeyStuckTo)
	if t.stuck {
		data[projectileKeyStuckTo] = []int32{int32(t.stuckAt[0]), int32(t.stuckAt[1]), int32(t.stuckAt[2])} //nolint:gosec // block positions fit
	}
	if t.owner != nil {
		data[projectileKeyPlayer] = uint8(1)
	} else if _, ok := data[projectileKeyPlayer]; !ok {
		data[projectileKeyPlayer] = uint8(0)
	}
	data[projectileKeyCreative] = flagByte(t.pickup == arrowPickupCreative)
	t.saveTrident(data)
	if t.isPotion() {
		data[projectileKeyPotion] = t.potion
	} else if t.spec.ID == nameArrow {
		data[projectileKeyAux] = t.aux
	}
	if t.climate != "" {
		data[mobKeyProperties] = map[string]any{propClimate: t.climate}
	}
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// savedCubePos reads a saved block position: a list of three ints, or an int array.
func savedCubePos(v any) (cube.Pos, bool) {
	switch l := v.(type) {
	case []int32:
		if len(l) == 3 {
			return cube.Pos{int(l[0]), int(l[1]), int(l[2])}, true
		}
	case [3]int32:
		return cube.Pos{int(l[0]), int(l[1]), int(l[2])}, true
	}
	return cube.Pos{}, false
}

// isProjectile reports whether the entity type id is a projectile: its definition has the
// projectile component. Such a type is never a mob, so nothing can target or hurt it as one.
// Runs: anywhere.
func (s *Host) isProjectile(id string) bool {
	_, ok := s.projectileSpec(id, "")
	return ok
}

// savedAsMob reports a projectile's save that has a health attribute, which only mobs have.
// Helix used to load skulls, fireballs and other projectiles it did not list as mobs, and
// saved them back as ones.
func savedAsMob(data map[string]any) bool {
	l, _ := data[nbtkey.Attributes].([]any)
	for _, a := range l {
		if m, ok := a.(map[string]any); ok && m[nbtkey.Name] == attrHealthName {
			return true
		}
	}
	return false
}

// isPotion reports a thrown potion.
func (t *Projectile) isPotion() bool {
	return t.spec.ID == nameSplashPotion || t.spec.ID == nameLingeringPotion
}

// loadProjectile brings back a saved one. Who shot it is not kept, so a bow's enchantments
// and owner are gone, as they are for a pearl that lands after a restart. One that was saved
// as a mob is dropped: its flight is lost, and it would hang where it is or go off there.
func (s *Host) loadProjectile(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity, id string) bool {
	if savedAsMob(saved.Data) {
		return true
	}
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	group := ""
	if id == nameArrow {
		group = arrowGroupPlayer
	}
	spec, ok := s.projectileSpec(id, group)
	if !ok {
		return false
	}
	t := &Projectile{s: s, spec: spec, saved: saved.Data, global: savedGlobal(saved.Data)}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		t.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		t.rot = world.Rotation{Yaw: v[0], HeadYaw: v[0], Pitch: v[1]}
	}
	// BDS's keys: the block it is stuck in, and who may take it.
	if at, ok := savedCubePos(saved.Data[projectileKeyStuckTo]); ok {
		t.stuck, t.stuckAt = true, at
	}
	if v, isByte := saved.Data[projectileKeyCreative].(uint8); isByte && v != 0 {
		t.pickup = arrowPickupCreative
	}
	// What Helix saved before.
	if v, isByte := saved.Data[projectileKeyInGround].(uint8); isByte {
		t.stuck = v != 0
	}
	if v, isByte := saved.Data[projectileKeyPickup].(uint8); isByte {
		t.pickup = arrowPickup(v)
	}
	if at, ok := savedCubePos(saved.Data[projectileKeyStuckAt]); ok {
		t.stuckAt = at
	}
	t.loadTrident(saved.Data)
	if v, isShort := saved.Data[projectileKeyPotion].(int16); isShort {
		t.potion = v
	}
	if v, isByte := saved.Data[projectileKeyAux].(uint8); isByte {
		t.aux = v
	}
	if props, isMap := saved.Data[mobKeyProperties].(map[string]any); isMap {
		t.climate, _ = props[propClimate].(string)
	}
	t.entity = r.AddLoadedEntity(at, t.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, t.rot))
	return true
}

// throwable is the projectile a held item throws, empty if it is none.
func throwable(item string) string {
	switch item {
	case nameSnowball, nameEgg, nameEnderPearl, nameIceBall:
		return item
	case itemname.BrownEgg, itemname.BlueEgg:
		return nameEgg
	case itemname.WindCharge:
		return entityname.WindChargeProjectile
	case itemname.ExperienceBottle:
		return entityname.XpBottle
	case nameSplashPotion, nameLingeringPotion:
		return item
	}
	return ""
}

// The height of a player's eyes above its feet in each pose, matching BDS 1.26.70. A
// player's position stays at the standing eye height (eyeStandHeight) in every pose; only
// where it looks from moves.
const (
	// eyeStandHeight is the eye height standing, walking or sprinting, where the position is.
	eyeStandHeight = 1.62001
	// eyeSneakHeight is the eye height sneaking, 0.35 lower; sneaking wins over swimming,
	// crawling and gliding.
	eyeSneakHeight = 1.27001
	// eyeLowHeight is the eye height swimming, crawling or gliding.
	eyeLowHeight = 0.2
	// eyeSleepHeight is the eye height asleep in a bed.
	eyeSleepHeight = 0.4
)

// throwEyes is where a thrown item starts: the player's eyes in its current pose, as BDS
// works them out. Asleep comes first, then sneaking, then swimming, crawling or gliding;
// otherwise it is the position itself. The pose counts from the tick it starts, with no
// easing. Runs: the player's region.
func (p *Player) throwEyes() mgl32.Vec3 {
	eyes := p.entity.Position()
	var h float32
	switch {
	case p.Sleeping():
		h = eyeSleepHeight
	case p.Moving(MoveSneaking):
		h = eyeSneakHeight
	case p.Moving(MoveSwimming), p.Moving(MoveCrawling), p.Gliding():
		h = eyeLowHeight
	default:
		return eyes
	}
	eyes[1] += h - eyeStandHeight
	return eyes
}

// throwItem is throwing what is held: the projectile from the player's eyes, the sound and
// one item gone unless in creative. False if the item is not one, or a pearl too soon after
// the last. A throw a ProjectileLaunchEvent listener refuses keeps the item and starts no
// cooldown.
func (p *Player) throwItem(held ItemStack) bool {
	id := throwable(held.Name)
	if id == "" || p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	now := r.CurrentTick()
	// A click on a block and a click on the air may both arrive for one throw.
	if now == p.thrownAt {
		return true
	}
	if id == nameEnderPearl && now < p.pearlReady {
		return false
	}
	category, ticks, cools := throwableCooldown(held.Name)
	if cools && p.Cooldown(category) > 0 {
		return false
	}
	spec, ok := p.s.projectileSpec(id, "")
	if !ok {
		return false
	}
	p.thrownAt = now
	eyes, rot := p.throwEyes(), p.entity.Rotation()
	t := p.s.newProjectile(spec, projectileEyes(spec, eyes, rot), aimRotation(rot, spec.AngleOffset).Direction(), spec.Power, p)
	t.potion = held.Meta
	t.climate = eggClimate(held.Name)
	if !t.launch(r) {
		// The client took the item already.
		p.sendHeld()
		return true
	}
	if id == nameEnderPearl {
		p.pearlReady = now + pearlCooldown
	}
	if cools {
		p.StartCooldown(category, ticks)
	}
	// BDS's throwable items (the like) play it at the drop attach point.
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventThrow, pos: p.AttachPos(AttachDrop), extra: -1, entity: entityname.Player}, nil)
	if !p.creative() {
		p.useHeld()
	}
	return true
}

// bowPull is how far a bow is drawn after ticks, as BDS: 0 to 1.
func bowPull(ticks int32) float32 {
	s := float32(ticks) / bowPullSpan
	return min((s*s+s+s)/3, 1)
}

// arrowSlot is where the arrows a bow would use are: the offhand first, then the inventory
// in order. -1 for the offhand, and false with none.
func (inv *playerItems) arrowSlot() (int, bool) {
	if inv.offhand[0].Name == nameArrow && inv.offhand[0].Count > 0 {
		return -1, true
	}
	for i := range inv.main {
		if inv.main[i].Name == nameArrow && inv.main[i].Count > 0 {
			return i, true
		}
	}
	return 0, false
}

// arrowAt is the stack arrowSlot names.
func (inv *playerItems) arrowAt(slot int) ItemStack {
	if slot < 0 {
		return inv.offhand[0]
	}
	return inv.main[slot]
}

// arrowAux is the aux value an arrow shot from s carries: its meta, which for a tipped
// arrow is its potion's ID plus one, as BDS's arrow item gives the arrow it makes.
func arrowAux(s ItemStack) uint8 {
	if s.Meta < 0 || s.Meta > math.MaxUint8 {
		return 0
	}
	return uint8(s.Meta)
}

// mayDrawBow is BDS's rule: anyone in creative, with Infinity, or with arrows.
func (p *Player) mayDrawBow(held ItemStack) bool {
	if p.creative() || heldEnchant(held, enchantInfinity) > 0 {
		return true
	}
	_, ok := p.inventory.arrowSlot()
	return ok
}

// heldEnchant is the level of an enchantment on a stack.
func heldEnchant(s ItemStack, id int16) int32 {
	var level int32
	enchantLevels(s, func(e, l int16) {
		if e == id {
			level = int32(l)
		}
	})
	return level
}

// releaseBow is letting go of a drawn bow, as BDS: too short a draw does nothing;
// else the arrow takes the draw's speed and the bow's enchantments, the bow wears, and one
// arrow goes, unless the shooter has Infinity or is in creative. An arrow a
// ProjectileLaunchEvent listener refuses costs nothing.
func (p *Player) releaseBow(held ItemStack, pulled int32) {
	pull := bowPull(pulled)
	if pull < bowMinPull || p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	spec, ok := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	if !ok {
		return
	}
	infinity := heldEnchant(held, enchantInfinity) > 0
	creative := p.creative()
	slot, hasArrow := p.inventory.arrowSlot()
	if !hasArrow && !creative && !infinity {
		return
	}
	eyes, rot := p.entity.Position(), p.entity.Rotation()
	t := p.s.newProjectile(spec, projectileEyes(spec, eyes, rot), rot.Direction(), spec.Power*pull, p)
	t.critical = pull == 1
	if hasArrow {
		t.aux = arrowAux(p.inventory.arrowAt(slot))
	}
	t.power = heldEnchant(held, enchantPower)
	t.punch = float32(heldEnchant(held, enchantPunch)) * punchPerLevel
	if heldEnchant(held, enchantFlame) > 0 {
		t.fireTicks = flameArrowTicks
	}
	if infinity || creative {
		t.pickup = arrowPickupCreative
	}
	if !t.launch(r) {
		p.sendHeld()
		return
	}
	// BDS's bow plays it at the weapon attach point.
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventBow, pos: p.AttachPos(AttachWeapon), extra: -1, entity: entityname.Player}, nil)
	if creative {
		return
	}
	p.hurtHeld(1)
	if !hasArrow || infinity {
		return
	}
	if slot < 0 {
		p.inventory.offhand[0].Count--
		if p.inventory.offhand[0].Count <= 0 {
			p.inventory.offhand[0] = ItemStack{}
		}
		p.sendOffhand()
		p.sendEquipment()
	} else {
		s := &p.inventory.main[slot]
		s.Count--
		if s.Count <= 0 {
			*s = ItemStack{}
		}
		p.sendSlot(slot)
	}
	p.flush()
}

// dispensedProjectile is the projectile item a dispenser shoots, "" for an item it does not.
func dispensedProjectile(item string) string {
	id := throwable(item)
	if item == nameArrow {
		id = nameArrow
	}
	switch item {
	case itemname.FireCharge:
		return entityname.SmallFireball
	case itemname.Trident:
		return entityname.ThrownTrident
	}
	// Dispensed potions wait: this is not given the item's meta, the potion's ID.
	if id == nameEnderPearl || id == nameSplashPotion || id == nameLingeringPotion {
		return ""
	}
	return id
}

// dispenseProjectile is a dispenser shooting what a dispenser shoots: from at, along its
// face and a little up, with what the item's definition says. A fire charge is a small fireball
// shot straight ahead, but for a small spread, with the ghast's shot as its sound. Who shot it is no one, so an
// arrow may be picked up. False if the item has no definition or a ProjectileLaunchEvent
// listener refused it, and then the dispenser keeps it.
func (s *Host) dispenseProjectile(r *world.Region, pos cube.Pos, at, dir mgl32.Vec3, it ItemStack) bool {
	id := dispensedProjectile(it.Name)
	spec, ok := s.projectileSpec(id, "")
	if !ok {
		return false
	}
	aim, sound := dir.Add(mgl32.Vec3{0, dispenseLift, 0}), int32(packet.LevelEventSoundLaunch)
	if it.Name == itemname.FireCharge {
		aim, sound = dir, packet.LevelEventSoundGhastFireball
		for n := range 3 {
			aim[n] += float32(rand.NormFloat64()) * dispenseChargeSpread //nolint:gosec // an aim, not a secret
		}
	}
	t := s.newProjectile(spec, at, aim, spec.Power, nil)
	if id == nameArrow {
		t.aux = arrowAux(it)
	}
	if id == entityname.ThrownTrident {
		t.carryTrident(it)
	}
	t.climate = eggClimate(it.Name)
	if !t.launch(r) {
		return false
	}
	levelEvent(r, pos, at, sound, dispenseProjectilePitch)
	if id == nameArrow || id == entityname.WindChargeProjectile || id == entityname.ThrownTrident {
		// As measured on BDS 1.26.70: snowballs, eggs and bottles make no click.
		playSound(r, pos, soundEvent{name: packet.SoundEventBlockClick, pos: at, extra: -1}, nil)
	}
	return true
}

// wasPierced is whether it already flew through o.
func (t *Projectile) wasPierced(o *world.Entity) bool {
	for _, p := range t.pierced {
		if p == o {
			return true
		}
	}
	return false
}

// hitExplode blows the projectile up where it hit, as the minecraft:explode its hit event
// adds does: the blast is its shooter's.
func (t *Projectile) hitExplode(r *world.Region, at mgl32.Vec3) {
	b := t.spec.Blast
	ex := &Explosion{
		Pos: at, Radius: b.Power, Kind: ExplosionPlugin, Attacker: t.owner, Shooter: t.shooter,
		Fire: b.CausesFire, BreaksBlocks: b.BreaksBlocks && (!b.Griefing || t.s.MobGriefing()), AllowUnderwater: b.AllowUnderwater,
		MaxResistance: noResistance, DamageScale: b.DamageScale, KnockbackScale: b.KnockbackScale,
		Cause: DamageEntityExplosion, Particle: burstParticle(b.ParticleEffect), Sound: b.SoundEffect,
		ToggleBlocks: b.TogglesBlocks, NegatesFallDamage: b.NegatesFallDamage, launches: true, byProjectile: true,
	}
	if b.MaxResistance > 0 {
		// BDS's blast source is the projectile, so its cap applies.
		ex.MaxResistance, ex.CapResistance = b.MaxResistance, true
	}
	if t.spec.ID == entityname.WitherSkull || t.spec.ID == entityname.WitherSkullDangerous {
		// A wither skull's blast never breaks the blocks a wither never breaks.
		ex.Spares = witherSpares
	}
	if ex.Sound == "" {
		ex.Sound = packet.SoundEventExplode
	}
	t.s.Explode(r, ex)
}
