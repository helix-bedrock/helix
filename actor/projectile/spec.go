// Package projectile is what a projectile is and how it is shot, without the entity: what the
// minecraft:projectile component of its definition says (Spec, Parse), where it starts, how far
// it strays, which way it points and what its hit is worth. The flying entity is
// player.Projectile, which holds its Spec and calls these.
//
// API: advanced (the component follows Minecraft versions).
package projectile

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/state"
)

// Spec is what a kind of projectile does, from the minecraft:projectile component
// of its definition. A plugin may change one for a single projectile: see player.Projectile.SetSpec.
type Spec struct {
	// ID is the entity's identifier.
	ID string
	// Group is the component group of the definition it was read from, empty for the definition's own components.
	Group string
	// Width and Height are its collision box.
	Width, Height float32
	// NoCollision is set when its minecraft:physics turns collision off (a shulker's bullet), NoGravity
	// when it turns gravity off. Both only take the flag of that name off what clients see.
	NoCollision, NoGravity bool
	// PushableByBlock is set when it has minecraft:pushable_by_block: pistons push it.
	PushableByBlock bool
	// PushableByEntity is its minecraft:pushable_by_entity, nil without one: mobs push it as
	// they push each other.
	PushableByEntity *state.PushableByEntityConfig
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
	// DifficultyDamage is how the difficulty and chance change its damage.
	DifficultyDamage DifficultyRandomization
	// CeilDamage rounds its damage up before a critical hit adds to it.
	CeilDamage bool
	// Knockback pushes what it hits.
	Knockback bool
	// Push is how it pushes what it hits instead of as a normal hit (apply_knockback_rules: an egg pushes far
	// and hardly up), nil for a normal push.
	Push *state.KnockbackPreset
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
	// DimensionBound is minecraft:dimension_bound: no end or nether portal takes it (BDS 1.26.70
	// lets every other projectile through, as any actor).
	DimensionBound bool
	// Bounce turns it back when it hits what it cannot damage.
	Bounce bool
	// HitSound is the sound it makes on hitting something, empty for none.
	HitSound string
	// HitGroundSound is the sound it makes on hitting a block instead of HitSound, empty to
	// play HitSound there too (hit_ground_sound: a trident's vibrates, its stab is for entities).
	HitGroundSound string
	// StopOnHurt stops it when it hurts what it hits (stop_on_hurt).
	StopOnHurt bool
	// SingleTarget lets it hit one entity in a flight, which ends when it lies in a block: until
	// then it falls past all others (multiple_targets false).
	SingleTarget bool
	// Homing makes it steer toward what its shooter hunts (homing).
	Homing bool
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
	// Hittable is set for the kinds other projectiles can hit (other projectiles fly
	// through the rest).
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

// HitEffect is one effect a projectile gives what it hurts, its length in ticks by difficulty.
type HitEffect struct {
	Name               string
	Amplifier          int32
	Easy, Normal, Hard int32
}

// CloudSpec is a definition's spawn_aoe_cloud on hit subcomponent.
type CloudSpec struct {
	// Duration is in ticks; Radius is where it starts, RadiusOnUse what each player it
	// touches takes from it and it changes back by over its life.
	Duration            int32
	Radius, RadiusOnUse float32
	// ReapplicationDelay is how many ticks before it touches a player again.
	ReapplicationDelay int32
	// Particle is the particle it shows, AffectOwner whether it touches who threw it.
	Particle    int32
	AffectOwner bool
	// Potion is the definition's potion, -1 for none; a thrown potion's cloud takes the
	// potion's own instead.
	Potion int16
	// InstantDelay keeps ReapplicationDelay for an instant first effect, as BDS does for the
	// dragon fireball; other clouds of an instant effect touch again at once.
	InstantDelay bool
}

// SpawnChanceSpec is a projectile's spawn_chance: the mobs a hit hatches.
type SpawnChanceSpec struct {
	FirstChance, SecondChance float32
	FirstCount, SecondCount   int32
	Baby                      bool
	Definition                string
	OnSpawn                   []EnumEvent
}

// EnumEvent is an event run when a property of the projectile has a value (an on_spawn
// entry), or an item picked so (a particle_item_name entry), in Name.
type EnumEvent struct {
	Name, Property, Value string
}
