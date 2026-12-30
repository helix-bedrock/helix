package projectile

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/helix-data/identifier"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/particle"
)

// MoveDropped and MoveFar are BDS's defaults for a definition's conditional bandwidth
// optimization, which says how seldom far players get an entity's moves.
const (
	MoveDropped = 10
	MoveFar     = 80
)

// BDS's defaults of minecraft:explode where a definition does not say.
const (
	explodeDefaultPower = 3
	explodeDefaultScale = 1
)

// Defaults of the component when a definition does not say, read from its constructor.
const (
	// power is its speed at the shot, gravity what each tick takes off its upward speed:
	// the fishing hook names neither.
	power   = 1.3
	gravity = 0.05
	// Inertia is what is left of a projectile's speed each tick in the air.
	Inertia       = 0.99
	liquidInertia = 0.6
	// splashRange is its splash_range.
	splashRange = 4
	// cloudRadiusOnUse is spawn_aoe_cloud's default radius_on_use.
	cloudRadiusOnUse = -1
	// cloudNoPotion is spawn_aoe_cloud's default potion: none, so no cloud.
	cloudNoPotion = -1
)

// ticksPerShakeSecond turns a definition's shake time into ticks.
const ticksPerShakeSecond = 20

// bounceNoDamage names should_bounce's value that turns it back.
const bounceNoDamage = "if_no_damage_dealt"

const (
	// cloudTicksPerSecond turns spawn_aoe_cloud's duration, in seconds, into ticks.
	cloudTicksPerSecond = 20
	// cloudParticleDefault is spawn_aoe_cloud's particle when the definition gives none.
	// Not 35 (mobspellinstantaneous), which shows the instant potion's square sparkles
	// instead of the lingering swirl.
	cloudParticleDefault = "mobspellambient"
)

// testEnumProperty is the one filter test on_spawn and particle_item_name use in vanilla.
const testEnumProperty = "enum_property"

// reflectTicksPerSecond turns reflect_immunity into ticks, as BDS's floor(seconds * 20).
const reflectTicksPerSecond = 20

// hittable are the kinds of projectile that other projectiles hit; the rest are flown
// through. Measured on BDS 1.26.70.
var hittable = map[string]bool{
	entityname.WindChargeProjectile: true, entityname.BreezeWindChargeProjectile: true,
	entityname.Fireball: true, entityname.WitherSkull: true, entityname.WitherSkullDangerous: true,
	entityname.ShulkerBullet: true, entityname.LlamaSpit: true,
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

// definition is the part of a definition this reads.
type definition struct {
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

// component is the minecraft:projectile component.
type projectileComponent struct {
	Power           *float32 `json:"power"`
	Gravity         *float32 `json:"gravity"`
	Inertia         *float32 `json:"inertia"`
	LiquidInertia   *float32 `json:"liquid_inertia"`
	UncertaintyBase float32  `json:"uncertainty_base"`
	UncertaintyMult float32  `json:"uncertainty_multiplier"`
	HitSound        string   `json:"hit_sound"`
	HitGroundSound  string   `json:"hit_ground_sound"`
	ShouldBounce    string   `json:"should_bounce"`
	StopOnHurt      bool     `json:"stop_on_hurt"`
	// MultipleTargets is multiple_targets, true when left out.
	MultipleTargets *bool     `json:"multiple_targets"`
	Homing          bool      `json:"homing"`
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
			// Difficulty is how the difficulty and chance change the damage.
			Difficulty DifficultyRandomization `json:"difficulty_randomization"`
			Ceil       bool                    `json:"ceil_pre_critical_damage"`
			Knockback  bool                    `json:"knockback"`
			Destroy    bool                    `json:"destroy_on_hit"`
			CatchFire  bool                    `json:"catch_fire"`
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

// collisionBox is the minecraft:collision_box component.
type collisionBox struct {
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

// bandwidth is the part of a definition that says how often far players get moves.
type bandwidth struct {
	Default struct {
		Dropped int32   `json:"max_dropped_ticks"`
		Far     float32 `json:"max_optimized_distance"`
	} `json:"default_values"`
}

// physics is minecraft:physics; both are on when left out.
type physics struct {
	HasCollision bool `json:"has_collision"`
	HasGravity   bool `json:"has_gravity"`
}

// ErrNone is Parse's error for a definition without the projectile
// component: the type is something else, such as a mob.
var ErrNone = errors.New("no projectile component")

// anchorMiddle is the anchor of a projectile that leaves the middle of its shooter, not its eyes.
const anchorMiddle = "middle"

// Parse reads a spec from a definition. group is the component group that
// holds the component, empty for the definition's own components.
func Parse(id, group string, data []byte) (Spec, error) {
	var d definition
	if err := json.Unmarshal(data, &d); err != nil {
		return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
	}
	raw, ok := d.Entity.Components[componentname.Projectile]
	if group != "" {
		raw, ok = d.Entity.Groups[group][componentname.Projectile]
	}
	if !ok {
		return Spec{}, fmt.Errorf("projectile %s: group %q: %w", id, group, ErrNone)
	}
	var c projectileComponent
	if err := json.Unmarshal(raw, &c); err != nil {
		return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
	}
	var box collisionBox
	if rawBox, has := d.Entity.Components[componentname.CollisionBox]; has {
		if err := json.Unmarshal(rawBox, &box); err != nil {
			return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
		}
	}
	band := bandwidth{}
	band.Default.Dropped, band.Default.Far = MoveDropped, MoveFar
	if rawBand, has := d.Entity.Components[componentname.ConditionalBandwidthOptimization]; has {
		if err := json.Unmarshal(rawBand, &band); err != nil {
			return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
		}
	}
	s := Spec{
		MoveDroppedTicks: band.Default.Dropped, MoveFarDistance: band.Default.Far,
		ID: id, Group: group, Width: box.Width, Height: box.Height, Power: power, Gravity: gravity,
		Inertia: Inertia, LiquidInertia: liquidInertia,
		UncertaintyBase: c.UncertaintyBase, UncertaintyPerDifficulty: c.UncertaintyMult,
		HitSound: c.HitSound, HitGroundSound: c.HitGroundSound, Bounce: c.ShouldBounce == bounceNoDamage, StopOnHurt: c.StopOnHurt, SingleTarget: c.MultipleTargets != nil && !*c.MultipleTargets, Homing: c.Homing,
		RemoveOnHit: c.OnHit.Remove != nil, TeleportOwner: c.OnHit.Teleport != nil,
		AngleOffset: c.AngleOffset, SplashPotion: c.OnHit.Thrown != nil, SplashRange: splashRange,
		DouseFire: c.OnHit.Douse != nil,
	}
	_, s.DimensionBound = d.Entity.Components[componentname.DimensionBound]
	if _, inGroup := d.Entity.Groups[group][componentname.DimensionBound]; group != "" && inGroup {
		s.DimensionBound = true
	}
	if rawPhysics, has := d.Entity.Components[componentname.Physics]; has {
		on := physics{HasCollision: true, HasGravity: true}
		if err := json.Unmarshal(rawPhysics, &on); err != nil {
			return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
		}
		s.NoCollision, s.NoGravity = !on.HasCollision, !on.HasGravity
	}
	_, s.PushableByBlock = d.Entity.Components[componentname.PushableByBlock]
	if raw, has := d.Entity.Components[component.PushableByEntityName]; has {
		obj, err := component.ParseObject(raw)
		if err != nil {
			return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
		}
		p := (&component.Context{}).PushableByEntityConfig(obj)
		s.PushableByEntity = &p
	}
	if me := c.OnHit.MobEffect; me != nil {
		for _, e := range me.Effects {
			s.HitEffects = append(s.HitEffects, HitEffect{Name: e.Effect, Amplifier: e.Amplifier, Easy: e.Easy, Normal: e.Normal, Hard: e.Hard})
		}
	}
	if a := c.OnHit.Cloud; a != nil {
		cs := &CloudSpec{
			Duration: max(a.Duration, 0) * cloudTicksPerSecond, Radius: a.Radius, RadiusOnUse: cloudRadiusOnUse,
			ReapplicationDelay: a.Reapply, Particle: CloudParticle(a.Particle), AffectOwner: true,
			Potion: cloudNoPotion, InstantDelay: id == entityname.DragonFireball,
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
	if c.Power != nil {
		s.Power = *c.Power
	}
	if c.Gravity != nil {
		s.Gravity = *c.Gravity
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
		s.ImpactFire, s.DifficultyDamage = i.CatchFire, i.Difficulty
	}
	if rawRules, has := d.Entity.Components[component.KnockbackRulesName]; has {
		obj, err := component.ParseObject(rawRules)
		if err != nil {
			return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
		}
		// A preset with a filter asks what is hit, which no projectile's does.
		rules := (&component.Context{}).KnockbackRulesConfig(obj)
		if i := slices.IndexFunc(rules.Presets, func(k state.KnockbackPreset) bool { return k.Filter == nil }); i >= 0 {
			s.Push = &rules.Presets[i]
		}
	}
	if f := c.OnHit.CatchFire; f != nil {
		s.CatchFire, s.FireGriefing = true, f.Griefing
	}
	if st := c.OnHit.Stick; st != nil {
		s.Stick, s.ShakeTicks = true, int32(st.ShakeTime*ticksPerShakeSecond)
	}
	s.ReflectOnHurt = c.ReflectOnHurt
	for _, name := range c.Ignored {
		s.Ignores = append(s.Ignores, identifier.Full(name))
	}
	s.Hittable = hittable[id]
	s.FromBody = c.Anchor == anchorMiddle
	s.ReflectTicks = int32(math.Floor(float64(c.ReflectImmunity * reflectTicksPerSecond)))
	if p := c.OnHit.Particle; p != nil {
		s.Particle, s.ParticleCount, s.ParticleOnEntity, s.ParticleOnOther = p.Type, max(p.Count, 1), p.OnEntity, p.OnOther
		s.ParticleItems = particleItems(p.Items)
	}
	if h := c.OnHit.SpawnChance; h != nil {
		s.Hatch = h.spec()
	}
	if len(c.OnHit.GrantXP) > 0 {
		lo, hi, err := parseGrantXP(c.OnHit.GrantXP)
		if err != nil {
			return Spec{}, fmt.Errorf("projectile %s: grant_xp: %w", id, err)
		}
		s.GrantXP, s.XPMin, s.XPMax = true, lo, hi
	}
	if a := c.OnHit.Arrow; a != nil {
		s.ArrowEffect, s.ArrowEffectOnBlocking = true, a.OnBlocking
	}
	if c.OnHit.WindBurst != nil {
		s.WindBurst = true
		var ex explodeComponent
		if raw, has := d.Entity.Components[componentname.Explode]; has {
			if err := json.Unmarshal(raw, &ex); err != nil {
				return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
			}
		}
		s.Burst = ex.spec()
	}
	if ev := c.OnHit.Event; ev != nil {
		for _, g := range d.Entity.Events[ev.Trigger.Event].Add.Groups {
			raw, has := d.Entity.Groups[g][componentname.Explode]
			if !has {
				continue
			}
			var ex explodeComponent
			if err := json.Unmarshal(raw, &ex); err != nil {
				return Spec{}, fmt.Errorf("projectile %s: %w", id, err)
			}
			s.HitExplodes, s.Blast = true, ex.spec()
		}
	}
	return s, nil
}

// spawnChanceComponent is on_hit's spawn_chance as written.
type spawnChanceComponent struct {
	FirstChance  float32 `json:"first_spawn_chance"`
	FirstCount   int32   `json:"first_spawn_count"`
	SecondChance float32 `json:"second_spawn_chance"`
	SecondCount  int32   `json:"second_spawn_count"`
	Baby         bool    `json:"spawn_baby"`
	Definition   string  `json:"spawn_definition"`
	OnSpawn      []struct {
		Event   string       `json:"event"`
		Filters enumProperty `json:"filters"`
	} `json:"on_spawn"`
}

// enumProperty is an enum_property filter.
type enumProperty struct {
	Test   string `json:"test"`
	Domain string `json:"domain"`
	Value  string `json:"value"`
}

// spec is the component read. Filters other than enum_property are not read: an entry
// with one never runs.
func (c spawnChanceComponent) spec() *SpawnChanceSpec {
	s := &SpawnChanceSpec{
		FirstChance: c.FirstChance, FirstCount: c.FirstCount, SecondChance: c.SecondChance, SecondCount: c.SecondCount,
		Baby: c.Baby, Definition: c.Definition,
	}
	for _, o := range c.OnSpawn {
		if o.Filters.Test == testEnumProperty {
			s.OnSpawn = append(s.OnSpawn, EnumEvent{Name: o.Event, Property: o.Filters.Domain, Value: o.Filters.Value})
		}
	}
	return s
}

// particleItems reads particle_item_name.
func particleItems(m map[string]enumProperty) []EnumEvent {
	var out []EnumEvent
	for item, f := range m {
		if f.Test == testEnumProperty {
			out = append(out, EnumEvent{Name: item, Property: f.Domain, Value: f.Value})
		}
	}
	return out
}

// CloudParticle is a spawn_aoe_cloud's particle number: its definition's particle, or
// mobspellambient when it names none. A name BDS does not know is 0, none, as its lookup
// gives after logging it.
func CloudParticle(name string) int32 {
	if name == "" {
		name = cloudParticleDefault
	}
	id, _ := particle.TypeID(name)
	return id
}

// grantXPRange is grant_xp's minXP and maxXP.
type grantXPRange struct {
	Min int32 `json:"minXP"`
	Max int32 `json:"maxXP"`
}

// grantXPComponent is grant_xp as BDS reads it: xp as one number, xp holding the range, or
// the range itself.
type grantXPComponent struct {
	grantXPRange
	XP json.RawMessage `json:"xp"`
}

// parseGrantXP reads grant_xp's range.
func parseGrantXP(raw json.RawMessage) (lo, hi int32, err error) {
	var c grantXPComponent
	if err := json.Unmarshal(raw, &c); err != nil {
		return 0, 0, err
	}
	if len(c.XP) == 0 {
		return c.Min, c.Max, nil
	}
	var one int32
	if json.Unmarshal(c.XP, &one) == nil {
		return one, one, nil
	}
	var r grantXPRange
	if err := json.Unmarshal(c.XP, &r); err != nil {
		return 0, 0, err
	}
	return r.Min, r.Max, nil
}
