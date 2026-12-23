package player

import "github.com/go-gl/mathgl/mgl32"

// BlastBox is its box: an explosion reaches a projectile as any other actor, as on BDS.
// One that is gone is passed by.
func (t *Projectile) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if t.gone || t.entity == nil {
		return lo, hi, false
	}
	lo, hi = t.box(t.entity)
	return lo, hi, true
}

// BlastHit is BDS's hurt of a projectile by a blast: a block explosion (one with no actor
// behind it, see Explosion.actorless) takes it away; the blast of a mob, of lit TNT or of an
// owned source leaves it, and only pushes it.
func (t *Projectile) BlastHit(_ float32, src DamageSource) {
	if src.Cause == DamageBlockExplosion && !t.gone && t.entity != nil {
		t.remove(t.entity)
	}
}

// BlastPush adds the blast's push to its speed, as BDS pushes any actor without knockback
// resistance. One stuck in a block stays stuck.
func (t *Projectile) BlastPush(push mgl32.Vec3) {
	if t.gone || t.stuck {
		return
	}
	t.vel = t.vel.Add(push)
	t.planned = false
}
