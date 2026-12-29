package player

import (
	"math"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
)

// DamageCause is why a player is hurt, as BDS's ActorDamageCause numbers
// it.
type DamageCause int32

// The damage causes Helix deals so far, and those BDS's damage rules name.
const (
	DamageNone         DamageCause = mob.CauseOverride
	DamageEntityAttack DamageCause = mob.CauseEntityAttack
	DamageProjectile   DamageCause = mob.CauseProjectile
	DamageFall         DamageCause = mob.CauseFall
	DamageVoid         DamageCause = mob.CauseVoid
	DamageSelfDestruct DamageCause = mob.CauseSelfDestruct
	DamageStarve       DamageCause = mob.CauseStarve
)

// DamageSource is where a hurt comes from.
type DamageSource struct {
	Cause DamageCause
	// Attacker is the player behind it, if any.
	Attacker *Player
	// Knockback pushes the player away from Attacker; Extra adds to the push.
	Knockback bool
	Extra     float32
	// NoPush keeps a mob where it is, which a hit by an Attacker otherwise pushes: a fireball's hit does not push.
	NoPush bool
	// Blast is the entity's explosion that knocks a player or mob back from where that entity was; nil for
	// anything else, a blast of no entity and one with an Attacker.
	Blast *Explosion
	// Block is the name of the block that hurt, for contact damage.
	Block string
	// IgnoreHurtTime turns the hit's hurt time part off, as BDS's hurt cooldown bypass
	// does for a guardian's magic hit.
	IgnoreHurtTime bool
	// Mob is the type of the mob behind it (minecraft:zombie), empty for none. A mob's
	// hurt of a player scales with the difficulty.
	Mob string
	// By is the mob itself, nil when there is none: a shield stops its hit only from in front,
	// and is told it was blocked.
	By *Mob
	// Projectile is the type of the projectile that hit (minecraft:arrow), empty for none.
	Projectile string
	// Potion marks the hurt of a potion's effect, which is the same on every difficulty.
	Potion bool
	// Name is what the death message calls the mob or other actor behind it: its name tag, or
	// its type's name as a "%entity.evocation_illager.name" translation.
	Name string
	// MobPowered is that the mob behind it has the powered flag: a charged creeper, whose
	// kills drop the victim's head.
	MobPowered bool
	// Smash is that Attacker hit with a mace after a fall of 1.5 blocks or more, which has a
	// death message of its own.
	Smash bool
	// blastBy is the type of what blew up, for a blast's hurt: the projectile for a projectile's
	// blast, else the mob that exploded; "" for none.
	blastBy string
}

// dealer is the type of the entity that dealt the hurt itself, BDS's damaging entity: the projectile
// that hit, else what blew up, else the mob behind it; "" for none.
func (s DamageSource) dealer() string {
	switch {
	case s.Projectile != "":
		return s.Projectile
	case s.blastBy != "":
		return s.blastBy
	}
	return s.Mob
}

// fallBigDamage is the damage from which BDS plays the big fall sound; fallFree is
// how far a fall costs nothing.
const (
	fallBigDamage = 5
	fallFree      = 3
)

// vanillaFall is BDS's fall distance (with the resets of climbing, gliding, slow falling and
// flying that BDS's movement does before it): in water it is cleared; on landing the FallDamage
// system runs with the distance fallen, then it is cleared; it grows while the player moves down
// and is cleared when it does not.
func vanillaFall(p *Player, m *MoveInfo) {
	if p.vehicle != nil {
		p.move.fall = 0
		return
	}
	dy := m.To[1] - m.From[1]
	if p.fallCleared(m, dy) {
		p.move.fall = 0
	}
	switch {
	case m.InWater:
		p.move.fall = 0
	case m.OnGround:
		if p.move.fall > 0 {
			p.s.game.sys.FallDamage(p, p.move.fall)
		}
		p.move.fall = 0
	case dy < 0:
		p.move.fall -= dy
	default:
		p.move.fall = 0
	}
	p.honeySlidePlayer(m)
}

// fallCleared reports whether a movement of dy blocks up clears the fall distance before it is
// used: climbing, gliding, falling with Slow Falling, or flying. BDS's server player fall system
// sets the distance to 0 every tick the player has the flying ability, so a flight down never
// hurts on landing; the may-fly ability alone does not.
func (p *Player) fallCleared(m *MoveInfo, dy float32) bool {
	_, slow := p.Effect(EffectSlowFalling)
	return m.Climbing || p.Moving(MoveGliding) || slow && dy < 0 || p.abilities.Flag(AbilityFlying)
}

// fallBoost is how many blocks farther l falls unhurt with Jump Boost: one a level.
func fallBoost(l Living) float32 {
	if amplifier, ok := l.Effect(EffectJumpBoost); ok {
		return float32(amplifier + 1)
	}
	return 0
}

// vanillaFallDamage is BDS's landing (the block's fall-on, then the
// player's causeFallDamage): damage ceil(distance - 3 - jump boost level),
// a big or small fall sound when it hurts, then the fall or land sound of
// the block below. Slime, honey, beds and hay change the distance first
// (fallOnDistance).
func vanillaFallDamage(p *Player, distance float32) {
	r := p.entity.Region()
	if r == nil {
		return
	}
	feet := p.feet()
	pos := world.BlockAt(feet)
	distance = p.s.fallOnDistance(r, feet, distance)
	scale, cause := float32(1), DamageFall
	if p.s.onStalagmiteTip(r, pos) {
		distance += stalagmiteExtraFall
		scale, cause = stalagmiteScale, causeStalagmite
	}
	damage := float32(math.Ceil(float64(scale*(distance-p.Tuning(TuneFallFree)-fallBoost(p))))) * p.Tuning(TuneFallDamageScale)
	if !p.s.fallHurts() {
		damage = 0
	}
	p.trample(r, feet, distance)
	p.s.landOnEggs(r, feet, playerVolume, entityname.Player, p.abilities.Flag(AbilityMine))
	if damage > 0 && !p.invulnerable() {
		sound := packet.SoundEventFallSmall
		if damage >= fallBigDamage {
			sound = packet.SoundEventFallBig
		}
		playSound(r, pos, soundEvent{name: sound, pos: feet, extra: -1, entity: entityname.Player}, p.viewer)
		p.s.game.sys.Hurt(p, damage, DamageSource{Cause: cause})
	}
	sound := packet.SoundEventLand
	if damage > 0 {
		sound = packet.SoundEventFall
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok {
		return
	}
	playSound(r, pos, p.s.blockSound(sound, feet, below).by(entityname.Player), p.viewer)
}
