package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/actor/mob/molang"
)

// The flying and shooting goals' hooks: circle_around_anchor (behavior.Circler) and
// swoop_attack (behavior.Swooper) of the phantom, fire_at_target (behavior.Firer) of the
// breeze. In BDS 1.26.60 the swoop reads a was-hurt flag, which the mob's tick sets from
// the hurt-this-tick byte and then clears.

// ProjectileHooks is what an engine that spawns a mob's aimed projectiles implements on
// its Hooks.
type ProjectileHooks interface {
	// ShootAlong spawns the projectile definition at from, flying along dir at the
	// projectile's own power, with the mob as its owner. It runs in the mob's Apply.
	ShootAlong(m *Mob, def string, from, dir behavior.Vec3)
}

// SpawnProjectile implements behavior.Firer: the projectile spawns at Apply.
func (m *Mob) SpawnProjectile(def string, from, dir behavior.Vec3) {
	m.do(op{kind: opSpawnProjectile, name: def, at: from, dir: dir})
}

// reflectSound names the sound a reflecting mob plays when its definition names none.
const reflectSound = "reflect"

// ReflectProjectile is minecraft:reflect_projectiles for a projectile of the type that hit
// the mob: the angles in degrees its flight is turned by, what is left of its speed and the
// sound to play. ok is false for a mob that lets it hit.
func (m *Mob) ReflectProjectile(typ string) (azimuth, elevation, scale float32, sound int, ok bool) {
	if m.states == nil || m.states.ReflectProjectiles == nil || m.Dead() {
		return 0, 0, 0, 0, false
	}
	cfg := m.states.ReflectProjectiles
	short := identifier.Short(typ)
	for _, p := range cfg.Projectiles {
		if identifier.Short(p) != short {
			continue
		}
		num := func(expr string, def float32) float32 {
			if expr == "" {
				return def
			}
			if e, err := molang.Parse(expr); err == nil {
				return m.EvalMolang(e)
			}
			return def
		}
		sound = cfg.Sound
		if sound == 0 {
			sound = resolver{m}.Sound(reflectSound)
		}
		return num(cfg.AzimuthAngle, 0), num(cfg.ElevationAngle, 0), num(cfg.ReflectionScale, 1), sound, true
	}
	return 0, 0, 0, 0, false
}
