package projectile

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
)

const (
	// spread is what a gaussian on each axis counts for, times its uncertainty.
	spread = 0.0075
	// critFlat and critShare make up what a critical arrow may add at most.
	critFlat  = 2
	critShare = 0.5
	// powerBase and powerPerLevel multiply an arrow's damage by its bow's Power.
	powerBase     = 1.25
	powerPerLevel = 0.25
	// damagePerDifficulty is what each level of difficulty adds to a mob's shot, and damageSpread is
	// what a gaussian counts for in it.
	damagePerDifficulty = 0.11
	damageSpread        = 0.25
	// BowMinPull is the least draw that shoots, and bowPullSpan how many ticks are a second in the
	// draw's sum.
	BowMinPull  = 0.1
	bowPullSpan = 20
)

// Aim is BDS's shoot: dir made one long, off by a gaussian on each axis, times
// the speed.
func Aim(dir mgl32.Vec3, speed, uncertainty float32) mgl32.Vec3 {
	if dir.Len() < 0.001 {
		dir = mgl32.Vec3{}
	} else {
		dir = dir.Normalize()
	}
	for n := range 3 {
		dir[n] += float32(rand.NormFloat64()) * spread * uncertainty //nolint:gosec // an aim, not a secret
	}
	return dir.Mul(speed)
}

// Facing is the rotation that points along vel.
func Facing(vel mgl32.Vec3) world.Rotation {
	flat := math.Sqrt(float64(vel[0]*vel[0] + vel[2]*vel[2]))
	yaw := float32(direction.Degrees(math.Atan2(float64(vel[0]), float64(vel[2]))))
	pitch := float32(direction.Degrees(math.Atan2(float64(vel[1]), flat)))
	return world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: yaw}
}

// Start is where a shooter's projectile starts: its eyes and the definition's
// offset, turned with the shooter.
func (spec *Spec) Start(eyes mgl32.Vec3, rot world.Rotation) mgl32.Vec3 {
	yaw := -direction.Radians(float64(rot.Yaw))
	c, s := float32(math.Cos(yaw)), float32(math.Sin(yaw))
	o := spec.Offset
	return eyes.Add(mgl32.Vec3{o[0]*c + o[2]*s, o[1], o[2]*c - o[0]*s})
}

// BowPull is how far a bow is drawn after ticks, as BDS: 0 to 1.
func BowPull(ticks int32) float32 {
	s := float32(ticks) / bowPullSpan
	return min((s*s+s+s)/3, 1)
}

// DifficultyRandomization is how the level's difficulty and a gaussian change a projectile's
// damage, as its definition names it. Empty is the same as DifficultyNone.
type DifficultyRandomization string

const (
	// DifficultyNone leaves the damage alone.
	DifficultyNone DifficultyRandomization = "none"
	// DifficultyAdditive adds the change to the damage.
	DifficultyAdditive DifficultyRandomization = "additive"
	// DifficultyMultiplicative adds the change to the multiplier of the speed: a mob's bow.
	DifficultyMultiplicative DifficultyRandomization = "multiplicative"
)

// speedDamage is the damage a hit at speed blocks a tick does beside the base. difficulty is the
// level's, 0 for peaceful to 3 for hard.
func (spec *Spec) speedDamage(speed float32, difficulty int32) float32 {
	if spec.DifficultyDamage != DifficultyAdditive && spec.DifficultyDamage != DifficultyMultiplicative {
		return speed * spec.PowerMultiplier
	}
	change := float32(rand.NormFloat64())*damageSpread + float32(difficulty)*damagePerDifficulty //nolint:gosec // damage, not a secret
	if spec.DifficultyDamage == DifficultyAdditive {
		return speed*spec.PowerMultiplier + change
	}
	return speed * (spec.PowerMultiplier + change)
}

// Damage is BDS's impact damage on what it may damage: the base, its
// speed times the multiplier with the difficulty's change, the bow's Power, rounded up if the
// definition says, then a critical hit's random extra.
func (spec *Spec) Damage(speed float32, power int32, critical bool, difficulty int32) float32 {
	damage := spec.DamageMin + rand.Float32()*(spec.DamageMax-spec.DamageMin) + spec.speedDamage(speed, difficulty) //nolint:gosec // damage, not a secret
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

// XP is the experience one leaves where it hits (grant_xp), BDS's roll: the least, plus a random
// number below the difference when there is one.
func (spec *Spec) XP() int32 {
	lo, hi := spec.XPMin, spec.XPMax
	if hi > lo {
		return lo + rand.Int32N(hi-lo) //nolint:gosec // gameplay randomness
	}
	return lo
}
