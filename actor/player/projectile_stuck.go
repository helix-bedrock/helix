package player

import (
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// stickIn leaves it where it hit.
func (t *Projectile) stickIn(e *world.Entity, hit projectileHit) {
	t.lie(hit.block, hit.pos)
	t.shake, t.critical, t.loose = t.spec.ShakeTicks, false, false
	t.stuckMoveDue = true
	// BDS's on ground flag is what stuck is; its moves carry it to the client.
	e.Apply(world.Movement{Pos: hit.pos, Rot: t.rot, OnGround: true, Tick: e.Tick()})
	t.sendFlags(e)
}

// lie ends its flight: it lies still at pos, stuck in the block at. Its next flight may hit an
// entity again: on BDS a trident a piston knocks loose hits one mob each time.
func (t *Projectile) lie(at cube.Pos, pos mgl32.Vec3) {
	t.stuck, t.stuckAt, t.stuckTicks, t.vel, t.planned, t.struck = true, at, 0, mgl32.Vec3{}, false, false
	t.stuckPoint, t.pointKnown = pos, true
}

// ground stops it on the ground as BDS's piston does: unlike lie it keeps the place it last
// stuck in, which only a hit that sticks it writes.
func (t *Projectile) ground() {
	t.stuck, t.vel, t.planned, t.struck = true, mgl32.Vec3{}, false, false
}

// tickStuck is a stuck one's tick: its block may fall away under it (stuckIn), it falls again
// when its block no longer holds it, is gone after projectileLife (see staysStuck), and a
// player touching it may pick it up.
func (t *Projectile) tickStuck(r *world.Region, e *world.Entity) {
	pos := e.Position()
	if !t.pointKnown {
		t.stuckPoint, t.pointKnown = pos, true
	}
	t.s.stuckIn(r, t.stuckAt)
	if !t.heldBy(r) {
		// Its block no longer holds it, or a piston took it from there: it flies from
		// rest (see loose).
		t.loosen()
		e.Apply(world.Movement{Pos: pos, Rot: t.rot, Tick: e.Tick()})
		return
	}
	if t.staysStuck() {
		// Measured on BDS 1.26.70: a stuck trident was still there after 1430 ticks, where an
		// arrow goes after projectileLife. The count stops at the limit so it cannot wrap.
		t.stuckTicks = min(t.stuckTicks+1, projectileLife)
	} else if t.stuckTicks++; t.stuckTicks >= projectileLife {
		t.s.entityRemoved(e, RemoveDespawned)
		t.remove(e)
		return
	}
	if t.stuckTicks < t.spec.ShakeTicks {
		return
	}
	// Only a player may pick it up, and the region's players are few where its entities may be
	// thousands: when none touches it there is nothing to look for near it.
	t.found = r.AppendPlayers(t.found[:0])
	touched := slices.ContainsFunc(t.found, func(o *world.Entity) bool {
		p, ok := o.Owner().(*Player)
		return ok && t.touchedBy(pos, p)
	})
	if !touched {
		clear(t.found)
		return
	}
	// The players touching it try in the order its neighbourhood lists them.
	t.found = r.AppendEntitiesIn(t.found[:0], pos[0]-projectileScan, pos[2]-projectileScan, pos[0]+projectileScan, pos[2]+projectileScan)
	defer clear(t.found)
	for _, o := range t.found {
		if p, ok := o.Owner().(*Player); ok && t.touchedBy(pos, p) && t.pickedUpBy(r, e, p) {
			return
		}
	}
}

// touchedBy reports whether player p's box, grown by arrowTouchReach, holds pos, where it lies.
func (t *Projectile) touchedBy(pos mgl32.Vec3, p *Player) bool {
	lo, hi, has := p.BlastBox()
	return has && shape.Overlaps(pos, pos, lo.Sub(arrowTouchReach), hi.Add(arrowTouchReach))
}

// insideHoney slows it by the honey blocks its box is in, unless it is in water.
func (t *Projectile) insideHoney(r *world.Region, e *world.Entity) {
	if t.wet(r, e.Position()) {
		return
	}
	lo, hi := t.box(e)
	t.vel = t.s.shapes().InHoney(r, lo, hi, t.vel)
}

// box is its collision box as pistons move it: an actor's box, standing on its position, so
// a trident lying on the floor slides along it (BDS moves one so).
func (t *Projectile) box(e *world.Entity) (lo, hi mgl32.Vec3) {
	at, half := e.Position(), t.spec.Width/2
	return mgl32.Vec3{at[0] - half, at[1], at[2] - half}, mgl32.Vec3{at[0] + half, at[1] + t.spec.Height, at[2] + half}
}

// pistonPush moves it out of a piston's arm or a moved block, stopped by blocks, as BDS
// moves any actor with minecraft:pushable_by_block. A level push leaves a stuck one stuck to
// its block, a push up, or down into nothing, takes it off the ground, and a push down that
// a block stops sets a flying one on the ground with no speed, as BDS's move does (see
// clipBoxMoveGround). Its next stuck tick lets it fly for a tick if that block (now perhaps the
// piston's arm or a block moving in) has no box where it stuck, as BDS. So it hangs on
// where a block moving in already fills its block half way, which with BDS's rounding is
// a push to the north or west (helix-bedrock/helix#10). A slowdown a cobweb or powder snow
// left on it (slow) scales the push and stops it, as BDS: a wind charge, which has no
// gravity, then hangs where the push left it, anything else falls from rest
// (helix-bedrock/helix#64). Slime throws it as it throws any actor: one a piston knocked
// loose flies on with throw, so pulled to the side of a block it sticks in that side
// (helix-bedrock/helix#70); a stuck one's next stuck tick drops it again.
func (t *Projectile) pistonPush(r *world.Region, e *world.Entity, by, throw mgl32.Vec3, thrown bool) {
	if thrown {
		t.vel = throw
	}
	var stops bool
	if by, stops = t.slow.Take(by); stops {
		t.vel = mgl32.Vec3{}
	}
	t.moveBy(r, e, by)
}

// moveBy is BDS's generic actor move by by, which pushes its box out of the blocks it is in
// (shape.Push) and may take it off the ground or set it on.
func (t *Projectile) moveBy(r *world.Region, e *world.Entity, by mgl32.Vec3) {
	moved, ground, ok := t.s.clipBoxMoveGround(r, e, by, t.stuck)
	switch {
	case t.stuck && !ground:
		// BDS's move took it off the ground, as a push up does: it flies on from its next
		// tick with the speed it has (a slime's throw), and its stuck block no longer
		// counts (helix-bedrock/helix#70).
		t.unstick()
	case !t.stuck && ground:
		// BDS's move set it on the ground: it stops there as a piston staying extended
		// stops it (see PistonGround), and lies on the block that stopped it until that is
		// gone (helix-bedrock/helix#70).
		t.ground()
	}
	if !ok {
		return
	}
	e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: t.rot, OnGround: t.stuck, Tick: e.Tick()})
}

// loosen takes a stuck one off the ground for one tick of flight from rest (see loose).
func (t *Projectile) loosen() {
	t.unstick()
	t.vel = mgl32.Vec3{}
}

// unstick takes it off the ground with the speed it has; its next flight lies it down again
// only where it rests (see loose).
func (t *Projectile) unstick() {
	t.stuck, t.stuckTicks, t.loose, t.planned = false, 0, true, false
}

// restsOn finds the block the ray of its next move, from pos, meets at once: false if that
// move leaves pos freely.
func (t *Projectile) restsOn(r *world.Region, pos mgl32.Vec3) (cube.Pos, bool) {
	at, block, _, _, hit := shape.Ray(r, pos, pos.Add(t.vel), projectileClipLimit, t.s.shapes().ForRay, t.s.shapes())
	return block, hit && at == 0
}

// heldBy reports whether the block it is stuck in still has a collision box where it
// stuck, as BDS: not where it is now, which a piston may have moved it from.
func (t *Projectile) heldBy(r *world.Region) bool {
	// One never stuck in a block has BDS's default place, the block at the world origin and
	// its corner. A place not loaded holds nothing, as BDS reads air there; the chunk is
	// never loaded for it.
	return t.heldIn(r, t.stuckAt, t.stuckPoint)
}

// heldIn reports whether the block at at has a collision box holding pos, as the block
// answers a projectile (shape.ForProjectile); false when it is not loaded.
func (t *Projectile) heldIn(r *world.Region, at cube.Pos, pos mgl32.Vec3) bool {
	b, ok := r.Block(at, 0)
	if !ok {
		return false
	}
	for _, box := range t.s.shapes().ForProjectile(r, at, b) {
		lo := mgl32.Vec3{float32(at[0]) + box[0], float32(at[1]) + box[1], float32(at[2]) + box[2]}
		hi := mgl32.Vec3{float32(at[0]) + box[3], float32(at[1]) + box[4], float32(at[2]) + box[5]}
		if shape.Contains(pos, lo, hi) {
			return true
		}
	}
	return false
}

// pickedUpBy is a player touching a stuck one; true if it is gone.
func (t *Projectile) pickedUpBy(r *world.Region, e *world.Entity, p *Player) bool {
	if !t.mayPickUp(p) {
		return false
	}
	switch t.pickup {
	case arrowPickupCreative, arrowPickupInfinity:
		pitch := int32((((rand.Float32()-rand.Float32())*popPitchSpread + 1) * popPitchScale)) //nolint:gosec // a pitch, not a secret
		levelEvent(r, world.BlockAt(e.Position()), e.Position(), packet.LevelEventSoundInfinityArrowPickup, pitch)
	default:
		item := t.item
		if item.Empty() {
			// BDS's pickup item: an arrow with the arrow's aux, so a tipped one stays tipped.
			item = ItemStack{Name: nameArrow, Meta: int16(t.aux), Count: 1}
		}
		if left := p.giveTrident(t.s.freshStack(item), t.slot); !left.Empty() {
			return false
		}
		e.Send(&packet.TakeItemActor{ItemEntityRuntimeID: e.RuntimeID(), TakerEntityRuntimeID: p.runtimeID})
	}
	t.remove(e)
	return true
}

// stuckIn tells the block at pos that something is stuck in it this tick: a falling block
// with nothing under it falls, and redstone ore lights, from its side too (measured on BDS
// 1.26.70 with arrows).
func (s *Host) stuckIn(r *world.Region, pos cube.Pos) {
	s.ores.Light(r, pos)
	if s.falling != nil {
		s.falling.Stuck(r, pos)
	}
}

// PistonGround sets e on or off the ground if it is a projectile whose box touches lo..hi
// (faces count), as BDS's piston sets its on ground flag. Off (a piston starting to retract):
// a stuck one flies this tick, so one lying in a mob hits it. On (a piston staying
// extended): a flying one stops and stays where its stuck place still holds it (see heldBy),
// else it falls again on its next tick, as BDS. Runs: owner of the entity's region.
func (s *Host) PistonGround(r *world.Region, e *world.Entity, lo, hi mgl32.Vec3, onGround bool) {
	t, ok := e.Owner().(*Projectile)
	if !ok || t.gone || t.stuck == onGround {
		return
	}
	eLo, eHi := t.box(e)
	if eHi[0] < lo[0] || eLo[0] > hi[0] || eHi[1] < lo[1] || eLo[1] > hi[1] || eHi[2] < lo[2] || eLo[2] > hi[2] {
		return
	}
	pos := e.Position()
	if onGround {
		t.ground()
	} else {
		t.loosen()
	}
	e.Apply(world.Movement{Pos: pos, Rot: t.rot, OnGround: onGround, Tick: e.Tick()})
}

// arrowTouchReach is how far around a player's box it picks up arrows.
var arrowTouchReach = mgl32.Vec3{1, 0.5, 1}

// projectileActor is a projectile as a mob's push sees it (mob.PushedActor): mobs push the
// projectiles whose definition has minecraft:pushable_by_entity as they push each other, as BDS
// 1.26.70 does (a ghast pushes the fireball it just shot out of its body).
type projectileActor struct {
	mob.Thing
	t *Projectile
}

// pushedActor is the projectile in entity e as a mob's push sees it, kept in the projectile so
// a push allocates nothing.
func (t *Projectile) pushedActor(e *world.Entity) *projectileActor {
	lo, hi := t.box(e)
	t.pushedAs = projectileActor{mob.Thing{UID: behavior.ID(e.UniqueID()), At: vec(e.Position()),
		Bounds: behavior.Box{Min: vec(lo), Max: vec(hi)}, Kind: t.spec.ID, Hurtable: true}, t}
	return &t.pushedAs
}

// PushableByEntity is its component, nil when its spec has none or it is gone.
func (a *projectileActor) PushableByEntity() *state.PushableByEntity {
	c := a.t.spec.PushableByEntity
	if c == nil || a.t.gone {
		return nil
	}
	a.t.pushable.SetConfig(*c)
	return &a.t.pushable
}

// Velocity is its speed in blocks a tick; SetVelocity sets it, it flies by it on its next tick.
func (a *projectileActor) Velocity() behavior.Vec3     { return vec(a.t.vel) }
func (a *projectileActor) SetVelocity(v behavior.Vec3) { a.t.vel = mglVec(v) }

var _ mob.PushedActor = (*projectileActor)(nil)
