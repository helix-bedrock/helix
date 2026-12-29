package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
)

// boatPushScan is how far to look for players that push a boat.
const boatPushScan = 2

// think works out a boat's move with nobody steering it (see thought): players and the current pushing
// it, friction, the collision and floating.
func (b *Boat) think(e *world.Entity) {
	r := e.Region()
	if r == nil || b.gone || b.Driver() != nil {
		return
	}
	b.next = b.plan(r, e)
}

// physics moves a boat with nobody steering it as its think step worked out.
func (b *Boat) physics(r *world.Region, e *world.Entity) {
	if !b.next.ok {
		b.next = b.plan(r, e)
	}
	st := b.next
	b.next = thought{}
	if st.rest || st.hitY {
		pos := e.Position()
		if !st.rest {
			pos = st.pos
		}
		lo, _ := vehicle.BoatBox(pos)
		b.s.restOnOre(r, pos, lo[1])
	}
	if st.rest {
		if !e.OnGround() {
			// At rest on the ground it was loaded on: take the flag over.
			e.Apply(world.Movement{Pos: e.Position(), Rot: e.Rotation(), OnGround: true, Tick: e.Tick()})
		}
		return
	}
	// hitY carries whether it landed.
	if !e.Apply(world.Movement{Pos: st.pos, Rot: e.Rotation(), OnGround: st.hitY, Tick: e.Tick()}) {
		b.motion.Vel = mgl32.Vec3{}
	}
}

// pushedByPlayers matches BDS 1.26.60 from each player's side
// against an empty boat: a player whose box, grown by 0.2 on x and z, touches the boat
// pushes it away along the line between them. A sneaking
// player does not push, nor one riding, nor the one who just got off it until they part.
// The push is added to the boat's speed before its own movement; where
// PushActorsSystem runs against the boat's buoyancy systems is not read yet. Region tick.
func (b *Boat) pushedByPlayers(r *world.Region, e *world.Entity, pos mgl32.Vec3) {
	lo, hi := vehicle.BoatBox(pos)
	grow := mgl32.Vec3{vehicle.BoatPushReach, 0, vehicle.BoatPushReach}
	b.near = r.AppendEntitiesIn(b.near[:0], pos[0]-boatPushScan, pos[2]-boatPushScan, pos[0]+boatPushScan, pos[2]+boatPushScan)
	for _, o := range b.near {
		p, ok := o.Owner().(*Player)
		if !ok || p.vehicle != nil || p.dead() || p.spectating() {
			continue
		}
		pLo, pHi, _, ok := b.s.EntityBox(o)
		if !ok {
			continue
		}
		if !shape.Overlaps(lo, hi, pLo.Sub(grow), pHi.Add(grow)) {
			if p.leftVehicle == e {
				p.leftVehicle = nil
			}
			continue
		}
		if p.leftVehicle == e || p.Moving(MoveSneaking) {
			continue
		}
		b.motion.PushedByWalker(pos, o.Position())
	}
}

// plan is the boat's move from the blocks, the players that push it and the other
// stackable entities (boats and minecarts) it lands on or runs into.
func (b *Boat) plan(r *world.Region, e *world.Entity) thought {
	pos := e.Position()
	if b.enters {
		b.enters = false
		if at := b.motion.Enter(b.s.vehicles(), r, pos); at != pos {
			return thought{pos: at, hitY: true, ok: true}
		}
	}
	ground := e.OnGround() || b.savedGround
	b.savedGround = false
	b.pushedByPlayers(r, e, pos)
	w := b.s.vehicles()
	if !b.motion.Drift(w, r, pos, ground) {
		return thought{ok: true, rest: true}
	}
	lo, hi := vehicle.BoatBox(pos)
	b.near, b.stacked = appendStacked(r, e, b.near, b.stacked, lo, hi)
	pos, onGround := b.motion.Move(w, r, e.ThinkRand(), pos, ground, b.stacked)
	return thought{pos: pos, hitY: onGround, ok: true}
}
