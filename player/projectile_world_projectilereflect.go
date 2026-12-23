package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// reflectedBy is minecraft:reflect_projectiles: a mob that reflects this kind of projectile
// turns its flight by the mob's angles, keeps the mob's share of its speed and plays the
// mob's sound; the hit does nothing else. It then flies through that mob untouched.
func (t *Projectile) reflectedBy(target *Mob) bool {
	azimuth, elevation, scale, sound, ok := target.m.ReflectProjectile(t.spec.ID)
	if !ok {
		return false
	}
	speed := float64(t.vel.Len()) * float64(scale)
	rot := flightRotation(t.vel)
	yaw := float64(rot.Yaw-azimuth) * math.Pi / 180
	pitch := float64(rot.Pitch-elevation) * math.Pi / 180
	flat := math.Cos(pitch) * speed
	t.vel = mgl32.Vec3{float32(math.Sin(yaw) * flat), float32(math.Sin(pitch) * speed), float32(math.Cos(yaw) * flat)}
	t.rot = flightRotation(t.vel)
	t.reflector = target
	target.m.PlaySoundAt(sound, target.m.Pos())
	return true
}
