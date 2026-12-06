package mob

import "strings"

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
	short := strings.TrimPrefix(typ, "minecraft:")
	for _, p := range cfg.Projectiles {
		if strings.TrimPrefix(p, "minecraft:") != short {
			continue
		}
		num := func(expr string, def float32) float32 {
			if expr == "" {
				return def
			}
			if e, err := parseMolang(expr); err == nil {
				return e.eval(m)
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
