package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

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
// owned source leaves it, and only pushes it. One whose type refuses hurt stays (unhurtProjectiles).
func (t *Projectile) BlastHit(_ float32, src DamageSource) {
	if src.Cause == DamageBlockExplosion && !t.gone && t.entity != nil && !unhurtProjectiles[t.spec.ID] {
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

// projectileFireSeconds is how long a burning projectile's hit leaves its target on fire.
const projectileFireSeconds = 5

// burningProjectiles are the fireballs that burn all the way: each tick they light themselves
// for a second, so they show flames and their hit sets fire.
var burningProjectiles = map[string]bool{
	entityname.SmallFireball: true,
	entityname.Fireball:      true,
}

// unhurtProjectiles refuse every hurt, as their type does on BDS: a hit never turns the blaze's
// small fireball back (whatever its definition's reflect_on_hurt says) and no blast takes it away.
var unhurtProjectiles = map[string]bool{
	entityname.SmallFireball: true,
}

// reflects reports whether a hit now turns it back: its definition reflects on hurt, it has flown
// its reflect immunity, and its type takes hurt at all.
func (t *Projectile) reflects() bool {
	return t.spec.ReflectOnHurt && t.age >= t.spec.ReflectTicks && !unhurtProjectiles[t.spec.ID]
}

// hitStandOff is how far before the face it hit a fireball that ends there counts as being.
const hitStandOff = 0.01

// burning reports whether it is on fire. A fireball lights itself at the end of each tick it
// flies, so it is not yet burning on its first.
func (t *Projectile) burning() bool {
	return t.fireTicks > 0 || burningProjectiles[t.spec.ID] && t.ticked
}

// lightTNT lights the TNT at pos that the projectile hit while burning, as measured on BDS
// 1.26.70: a fire charge from a dispenser two blocks away lights it, one from a dispenser
// against it does not.
func (t *Projectile) lightTNT(r *world.Region, pos cube.Pos) {
	if !t.burning() {
		return
	}
	if b, ok := r.Block(pos, 0); ok && t.s.reg.Blocks.Name(b) == nameTNT {
		t.s.PrimeBlock(r, pos, t.owner)
	}
}

// hitFire is the fire part of a hit (catch_fire): the entity hit is set alight, or fire is lit
// in the air against the block face hit. A creative player, a player whose shield stops
// the hit and a fire immune mob stay unlit;
// a mob's projectile lights no block while mobs may not change blocks, where its definition
// says griefing counts.
func (t *Projectile) hitFire(r *world.Region, hit projectileHit, kind projectileHitKind) {
	burning := burningProjectiles[t.spec.ID] && t.spec.ImpactFire
	if !t.spec.CatchFire && !burning {
		return
	}
	if kind == projectileHitEntity {
		switch {
		case hit.mob != nil:
			hit.mob.SetOnFire(projectileFireSeconds)
		case hit.player != nil && !hit.player.creative():
			// A shield that stops the hit stops the fire with it.
			if from := hit.pos.Sub(t.vel); !hit.player.blocksFrom(causeProjectile, &from) {
				hit.player.SetOnFire(projectileFireSeconds)
			}
		}
		return
	}
	if !t.spec.CatchFire || (t.shooter != nil && t.spec.FireGriefing && !t.s.rules().MobGriefing) {
		return
	}
	n := hit.fireSide
	pos := hit.block.Add(cube.Pos{int(n[0]), int(n[1]), int(n[2])})
	blocks := t.s.reg.Blocks
	if b, ok := r.Block(pos, 0); !ok || b != blocks.Air() || pos == hit.block {
		return
	}
	if !t.s.igniteAllowed(r, pos, IgniteProjectile, hit.block, nil) {
		return
	}
	if fire, ok := blocks.Block(blockname.Fire); ok && r.SetBlock(pos, 0, fire) {
		r.UpdateNeighbours(pos)
	}
}

// flowPush is the current of the flowing water or lava its box is in, as BDS pushes every
// actor, a projectile too: lava's push when its box is in lava, else water's (liquid.Push). The
// cells are found from the box shrunk by shape.InsideShrink, as for honey. BDS adds it where the
// tick starts, before the move and the drag, so it moves the whole push that tick and keeps
// 0.6 of it in water.
func (t *Projectile) flowPush(r *world.Region, e *world.Entity) mgl32.Vec3 {
	lo, hi := t.box(e)
	from, to := shape.CellsIn(lo, hi)
	a := liquid.Area{Min: from, Max: to}
	return liquid.Push(t.s.reg.Blocks, r, a, a)
}

// reflectedBy is minecraft:reflect_projectiles: a mob that reflects this kind of projectile
// turns its flight by the mob's angles, keeps the mob's share of its speed and plays the
// mob's sound; the hit does nothing else. It then flies through that mob untouched.
func (t *Projectile) reflectedBy(target *Mob) bool {
	azimuth, elevation, scale, sound, ok := target.m.ReflectProjectile(t.spec.ID)
	if !ok {
		return false
	}
	speed := float64(t.vel.Len()) * float64(scale)
	rot := projectile.Facing(t.vel)
	yaw := radians(float64(rot.Yaw - azimuth))
	pitch := radians(float64(rot.Pitch - elevation))
	flat := math.Cos(pitch) * speed
	t.vel = mgl32.Vec3{float32(math.Sin(yaw) * flat), float32(math.Sin(pitch) * speed), float32(math.Cos(yaw) * flat)}
	t.rot = projectile.Facing(t.vel)
	t.reflector = target
	target.m.PlaySoundAt(sound, target.m.Pos())
	return true
}
