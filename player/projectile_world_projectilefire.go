package player

import (
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/world"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
)

// projectileFireSeconds is how long a burning projectile's hit leaves its target on fire.
const projectileFireSeconds = 5

// burningProjectiles are the fireballs that burn all the way: each tick they light themselves
// for a second, so they show flames and their hit sets fire.
var burningProjectiles = map[string]bool{
	entityname.SmallFireball: true,
	entityname.Fireball:      true,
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
	n := hit.normal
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
