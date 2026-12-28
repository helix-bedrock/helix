package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/dragon"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// flightPlan is one tick of flight as far as it is known before anything else moved.
type flightPlan struct {
	// from and to are the ends of the flight.
	from, to mgl32.Vec3
	// writes is the region's count of blocks set when the blocks were searched
	// (Region.BlockWrites): once it changed they are searched again.
	writes uint64
	// hit and kind are the nearest block in the way, if any, and at how far along the
	// flight it is, 0 to 1; 2 for none.
	hit  projectileHit
	kind projectileHitKind
	at   float64
}

// projectileOwnerGrace is how many ticks of flight a projectile passes through who shot
// it (BDS 1.21.3's projectile component; not re-read in 1.26.60).
const projectileOwnerGrace = 5

// ownerGrace reports that the projectile is still in its first ticks of flight, when it
// passes through its owner or shooter. The search runs with this tick already counted.
func (t *Projectile) ownerGrace() bool { return t.age <= projectileOwnerGrace }

func minVec(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{min(a[0], b[0]), min(a[1], b[1]), min(a[2], b[2])}
}

func maxVec(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{max(a[0], b[0]), max(a[1], b[1]), max(a[2], b[2])}
}

// projectileHitKind is what a projectile hit.
type projectileHitKind uint8

// projectileHit is where a flight hit something.
type projectileHit struct {
	pos    mgl32.Vec3
	block  cube.Pos
	player *Player
	// mob is the mob hit, when a mob and not a player was hit.
	mob *Mob
	// part is the part hit, when mob is an ender dragon.
	part dragon.Part
	// crystal is the end crystal hit, when one was.
	crystal *EndCrystal
	// vehicle is the boat or minecart hit, when one was.
	vehicle hitVehicle
	// projectile is the projectile hit, when one was.
	projectile *Projectile
	// falling is set when a falling block was hit.
	falling bool
	// entity is the entity hit.
	entity *world.Entity
	// normal is the hit block face's outward direction, zero if not worked out.
	normal mgl32.Vec3
}

// planFlight finds the block nearest along from to to, and in found the entities by its
// path that it may hit. It reads only which chunk entities are listed in, which stays the
// same while entities tick, never where they are.
func (t *Projectile) planFlight(r *world.Region, from, to mgl32.Vec3) {
	t.plan = flightPlan{from: from, to: to, writes: r.BlockWrites(), at: 2}
	shapes := t.s.shapes().ForRay
	if t.spec.ID == nameEnderPearl {
		shapes = t.s.shapes().ForPearl
	}
	if at, block, lo, hi, ok := shape.Ray(r, from, to, projectileClipLimit, shapes, t.s.shapes()); ok {
		pos := shape.Clamp(from.Add(to.Sub(from).Mul(float32(at))), lo, hi)
		t.plan.hit = projectileHit{pos: pos, block: block, normal: shape.Side(pos, lo, hi, to.Sub(from))}
		t.plan.kind, t.plan.at = projectileHitBlock, at
	}
	lo, hi := minVec(from, to), maxVec(from, to)
	t.found = r.AppendTargetsIn(t.found[:0], lo[0]-projectileScan, lo[2]-projectileScan, hi[0]+projectileScan, hi[2]+projectileScan)
	near := t.found[:0]
	for _, o := range t.found {
		if t.mayHit(o) {
			near = append(near, o)
		}
	}
	clear(t.found[len(near):])
	t.found = near
}

// mayHit reports whether it can hit o now: o is of a kind projectiles hit (targetKind, the
// kinds planFlight's search lists) and not one this projectile flies through.
func (t *Projectile) mayHit(o *world.Entity) bool {
	if t.spec.SingleTarget && t.struck {
		return false
	}
	if !targetKind(o.Owner()) {
		return false
	}
	switch target := o.Owner().(type) {
	case *EndCrystal:
		return !slices.Contains(t.spec.Ignores, entityname.EnderCrystal)
	case *Projectile:
		return target != t && !slices.Contains(t.spec.Ignores, target.spec.ID)
	}
	return true
}

// targetKind reports whether a projectile may hit things like owner at all, which sets
// world.EntityConfig.Target. Measured on BDS 1.26.70: of the projectiles only wind charges,
// ghast fireballs, wither skulls, shulker bullets and llama spit are hit by others; arrows,
// tridents, pearls, potions, eggs, snowballs, small and dragon fireballs, items, orbs, TNT and
// rockets are flown through.
func targetKind(owner any) bool {
	switch o := owner.(type) {
	case *Player, *Mob, *FallingBlock, *Boat, *Minecart, *EndCrystal:
		return true
	case *Projectile:
		return o.spec.Hittable
	}
	return false
}

// reach is how much a target's box grows for the projectile in this tick of its flight.
func (t *Projectile) reach() float32 {
	return min(max((float32(t.age)-projectileReachFrom)*projectileReachStep, 0), projectileReachMax)
}

// nearestHit is the first thing planFlight's flight hits, with the entities where they are now.
func (t *Projectile) nearestHit() (projectileHit, projectileHitKind) {
	from, to := t.plan.from, t.plan.to
	best, kind, limit := t.plan.hit, t.plan.kind, t.plan.at
	reach := t.reach()
	for _, o := range t.found {
		if t.wasPierced(o) {
			continue
		}
		hit := projectileHit{entity: o}
		var boxLo, boxHi mgl32.Vec3
		near := reach
		switch target := o.Owner().(type) {
		case *Player:
			if target.dead() || target == t.owner && t.ownerGrace() || target.spectating() {
				continue
			}
			hit.player = target
		case *Mob:
			if target.Dead() || target == t.shooter && t.ownerGrace() {
				continue
			}
			hit.mob = target
		case *EndCrystal:
			hit.crystal = target
		case hitVehicle:
			if t.ridesIn(target) {
				continue
			}
			hit.vehicle = target
		case *Projectile:
			if target.gone {
				continue
			}
			hit.projectile = target
		case *FallingBlock:
			// BDS 1.26.70 stops arrows and snowballs on a block falling through the air. A
			// trident let go by its falling sand was measured to fall free of it.
			if t.spec.ID == entityname.ThrownTrident {
				continue
			}
			var solid bool
			if boxLo, boxHi, solid = target.BuildBox(); !solid {
				continue
			}
			hit.falling, near = true, fallingReach
		default:
			continue
		}
		has := true
		switch {
		case hit.falling:
		case hit.projectile != nil:
			c, hw := o.Position(), hit.projectile.spec.Width/2
			boxLo, boxHi = c.Sub(mgl32.Vec3{hw, 0, hw}), c.Add(mgl32.Vec3{hw, hit.projectile.spec.Height, hw})
		default:
			boxLo, boxHi, has = o.Owner().(Blastable).BlastBox()
		}
		if !has {
			continue
		}
		grow := mgl32.Vec3{near, near, near}
		at, hits := shape.Enters(from, to, boxLo.Sub(grow), boxHi.Add(grow))
		if hit.mob != nil && hit.mob.isDragon() {
			hit.part, at, hits = hit.mob.partHit(from, to, grow)
		}
		if hits && at == 0 && hit.projectile != nil && leaves(from, to, boxLo, boxHi) {
			// It bounced off this one and leaves from its side.
			continue
		}
		if hits && at < limit {
			limit, kind = at, projectileHitEntity
			hit.pos = from.Add(to.Sub(from).Mul(float32(at)))
			best = hit
		}
	}
	return best, kind
}

// leaves reports whether a flight from from to to starts on a side of the box lo to hi, or past
// it, and goes away from it.
func leaves(from, to, lo, hi mgl32.Vec3) bool {
	for a := range 3 {
		if from[a] <= lo[a] && to[a] < from[a] || from[a] >= hi[a] && to[a] > from[a] {
			return true
		}
	}
	return false
}

// clipBlocks walks the blocks from from to to, and says how far along it first enters a
// block's collision box, which block and which box. A block not loaded stops it.
func (s *Host) clipBlocks(r *world.Region, from, to mgl32.Vec3) (float64, cube.Pos, mgl32.Vec3, mgl32.Vec3, bool) {
	return shape.Ray(r, from, to, projectileClipLimit, s.shapes().At, s.shapes())
}
