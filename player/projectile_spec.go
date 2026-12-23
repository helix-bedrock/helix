package player

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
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

// projectileBandwidth is the part of a definition that says how often far players get moves.
type projectileBandwidth struct {
	Default struct {
		Dropped int32   `json:"max_dropped_ticks"`
		Far     float32 `json:"max_optimized_distance"`
	} `json:"default_values"`
}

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
