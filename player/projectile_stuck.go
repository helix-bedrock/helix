package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// stickIn leaves it where it hit.
func (t *Projectile) stickIn(e *world.Entity, hit projectileHit) {
	t.vel = mgl32.Vec3{}
	t.stuck, t.stuckAt, t.stuckTicks, t.shake, t.critical = true, hit.block, 0, t.spec.ShakeTicks, false
	t.stuckPoint, t.pointKnown = hit.pos, true
	t.loose = false
	t.stuckMoveDue = true
	// BDS's on ground flag is what stuck is; its moves carry it to the client.
	e.Apply(world.Movement{Pos: hit.pos, Rot: t.rot, OnGround: true, Tick: e.Tick()})
	t.sendFlags(e)
}

// tickStuck is a stuck one's tick: its block may fall away under it (stuckIn), it falls again
// when its block no longer holds it, is gone after projectileLife (a trident never is), and a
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
	if t.spec.ID == entityname.ThrownTrident {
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
	t.found = r.AppendEntitiesIn(t.found[:0], pos[0]-projectileScan, pos[2]-projectileScan, pos[0]+projectileScan, pos[2]+projectileScan)
	for _, o := range t.found {
		p, ok := o.Owner().(*Player)
		if !ok || p.dead() {
			continue
		}
		lo, hi, has := p.BlastBox()
		if has && shape.Overlaps(pos, pos, lo.Sub(arrowTouchReach), hi.Add(arrowTouchReach)) && t.pickedUpBy(r, e, p) {
			return
		}
	}
}

// insideHoney slows it once for each honey block its box is in, as BDS does for every actor
// out of water: each keeps honeyKeep of the sideways speed and holds the fall at
// honeyMaxFall. The cells are found from the box shrunk by shape.InsideShrink, so a box that only
// touches a honey block is not in it; honey's own narrower shape is not looked at, so a
// pearl flying through the rim its shape leaves free is slowed too.
func (t *Projectile) insideHoney(r *world.Region, e *world.Entity) {
	if t.wet(r, e.Position()) {
		return
	}
	lo, hi := t.box(e)
	shrink := mgl32.Vec3{shape.InsideShrink, shape.InsideShrink, shape.InsideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok || t.s.reg.Blocks.Name(b) != blockname.HoneyBlock {
					continue
				}
				t.vel[0] *= honeyKeep
				t.vel[2] *= honeyKeep
				t.vel[1] = max(honeyMaxFall, t.vel[1])
			}
		}
	}
}

// insideSlowing sets slow for each cobweb and powder snow block its box, shrunk by
// shape.InsideShrink, is in, as BDS's entity inside step does for every actor: the first sets
// its slowdown, the next lowers it to the smaller of the two on each axis.
func (t *Projectile) insideSlowing(r *world.Region, e *world.Entity) {
	lo, hi := t.box(e)
	shrink := mgl32.Vec3{shape.InsideShrink, shape.InsideShrink, shape.InsideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				var by mgl32.Vec3
				switch t.s.reg.Blocks.Name(b) {
				case blockname.Web:
					by = projectileSlowWeb
				case blockname.PowderSnow:
					by = projectileSlowPowderSnow
				default:
					continue
				}
				if t.slow == (mgl32.Vec3{}) {
					t.slow = by
					continue
				}
				t.slow = mgl32.Vec3{min(t.slow[0], by[0]), min(t.slow[1], by[1]), min(t.slow[2], by[2])}
			}
		}
	}
}

// box is its collision box as pistons move it: an actor's box, standing on its position, so
// a trident lying on the floor slides along it (BDS moves one so).
func (t *Projectile) box(e *world.Entity) (lo, hi mgl32.Vec3) {
	at, half := e.Position(), t.spec.Width/2
	return mgl32.Vec3{at[0] - half, at[1], at[2] - half}, mgl32.Vec3{at[0] + half, at[1] + t.spec.Height, at[2] + half}
}

// pistonPush moves it out of a piston's arm or a moved block, stopped by blocks, as BDS
// moves any actor with minecraft:pushable_by_block. A stuck one stays stuck to the block
// it is in: its next stuck tick lets it fly for a tick if that block (now perhaps the
// piston's arm or a block moving in) has no box where it stuck, as BDS. So it hangs on
// where a block moving in already fills its block half way, which with BDS's rounding is
// a push to the north or west (helix-bedrock/helix#10). A slowdown a cobweb or powder snow
// left on it (slow) scales the push and stops it, as BDS: a wind charge, which has no
// gravity, then hangs where the push left it, anything else falls from rest
// (helix-bedrock/helix#64).
func (t *Projectile) pistonPush(r *world.Region, e *world.Entity, by mgl32.Vec3) {
	if t.slow != (mgl32.Vec3{}) {
		by = mgl32.Vec3{by[0] * t.slow[0], by[1] * t.slow[1], by[2] * t.slow[2]}
		t.vel, t.slow = mgl32.Vec3{}, mgl32.Vec3{}
	}
	moved, ok := t.s.clipBoxMove(r, e, by)
	if !ok {
		return
	}
	e.Apply(world.Movement{Pos: e.Position().Add(moved), Rot: t.rot, OnGround: t.stuck, Tick: e.Tick()})
}

// loosen takes a stuck one off the ground for one tick of flight from rest (see loose).
func (t *Projectile) loosen() {
	t.stuck, t.stuckTicks, t.vel, t.loose, t.planned = false, 0, mgl32.Vec3{}, true, false
}

// holderAt finds a block whose collision box holds pos (faces count), looking first at the
// block it is stuck in, then at the one pos is in and those around it.
func (t *Projectile) holderAt(r *world.Region, pos mgl32.Vec3) (cube.Pos, bool) {
	if t.heldIn(r, t.stuckAt, pos) {
		return t.stuckAt, true
	}
	in := world.BlockAt(pos)
	for _, d := range holderOrder {
		if at := in.Add(d); t.heldIn(r, at, pos) {
			return at, true
		}
	}
	return cube.Pos{}, false
}

// heldBy reports whether the block it is stuck in still has a collision box where it
// stuck, as BDS: not where it is now, which a piston may have moved it from.
func (t *Projectile) heldBy(r *world.Region) bool {
	pos := t.stuckPoint
	if _, ok := r.Block(t.stuckAt, 0); !ok {
		return true
	}
	return t.heldIn(r, t.stuckAt, pos)
}

// heldIn reports whether the block at at has a collision box holding pos; false when it is
// not loaded.
func (t *Projectile) heldIn(r *world.Region, at cube.Pos, pos mgl32.Vec3) bool {
	b, ok := r.Block(at, 0)
	if !ok {
		return false
	}
	for _, box := range t.s.shapes().At(r, at, b) {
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
	switch t.pickup {
	case arrowPickupCreative:
		if !p.creative() {
			return false
		}
		pitch := int32((((rand.Float32()-rand.Float32())*popPitchSpread + 1) * popPitchScale)) //nolint:gosec // a pitch, not a secret
		levelEvent(r, world.BlockAt(e.Position()), e.Position(), packet.LevelEventSoundInfinityArrowPickup, pitch)
	default:
		item := t.item
		if item.Empty() {
			// BDS's pickup item: an arrow with the arrow's aux, so a tipped one stays tipped.
			item = ItemStack{Name: nameArrow, Meta: int16(t.aux), Count: 1}
		}
		if left := p.Give(t.s.freshStack(item)); !left.Empty() {
			return false
		}
		e.Send(&packet.TakeItemActor{ItemEntityRuntimeID: e.RuntimeID(), TakerEntityRuntimeID: p.runtimeID})
	}
	t.remove(e)
	return true
}

// stuckIn tells the block at pos that something is stuck in it this tick: a falling block
// with nothing under it falls.
func (s *Host) stuckIn(r *world.Region, pos cube.Pos) {
	if s.falling != nil {
		s.falling.Stuck(r, pos)
	}
}

// holderOrder is where holderAt looks around the block a point is in: that block, the one
// below (a projectile lying on the floor), then the sides and the one above.
var holderOrder = [...]cube.Pos{{0, 0, 0}, {0, -1, 0}, {-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1}, {0, 1, 0}}

// PistonGround sets e on or off the ground if it is a projectile whose box touches lo..hi
// (faces count), as BDS's piston sets its on ground flag. Off (a piston starting to retract):
// a stuck one flies this tick, so one lying in a mob hits it. On (a piston staying
// extended): a flying one stops, stuck where a block holds it, else it falls again on its
// next tick, as BDS's next ground check finds nothing under it. Runs: owner of the entity's
// region.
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
		at, held := t.holderAt(r, pos)
		if !held {
			at = world.BlockAt(pos)
		}
		t.stuck, t.stuckAt, t.stuckTicks, t.vel, t.planned = true, at, 0, mgl32.Vec3{}, false
		t.stuckPoint, t.pointKnown = pos, true
	} else {
		t.loosen()
	}
	e.Apply(world.Movement{Pos: pos, Rot: t.rot, OnGround: onGround, Tick: e.Tick()})
}

// arrowTouchReach is how far around a player's box it picks up arrows.
var arrowTouchReach = mgl32.Vec3{1, 0.5, 1}
