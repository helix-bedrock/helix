package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
)

// Players pushing a boat no client steers (its own movement is actor/vehicle's).
const (
	// The legacy_boat preset of entities/boat.json's pushable_by_entity: strength_multiplier
	// 0.1, min_distance 0.55 and push_scale_self 0.5 (the player has no pushable_by_entity,
	// so push_scale_other never pushes it back). boatPushReach is how far BDS
	// grows the pusher's box on x and z; boatPushScan how far to look for pushers.
	boatPushStrength = 0.1
	boatPushMin      = 0.55
	boatPushSelf     = 0.5
	boatPushReach    = 0.2
	boatPushScan     = 2
)

// BoatBuoyancyData is the boat's buoyant component as BDS 1.26.60 hands it to clients in
// actor data 121 (BuoyancyComponent setup, written by with JsonCpp's
// FastWriter: keys in order, no spaces, a closing newline). The client floats a boat it
// steers, and shows one it does not, by these; without them a boat sinks.
const BoatBuoyancyData = `{"apply_gravity":true,"base_buoyancy":1.0,"big_wave_probability":0.029999999329447746,` +
	`"big_wave_speed":10.0,"can_auto_step_from_liquid":false,"drag_down_on_buoyancy_removed":0.0,` +
	`"liquid_blocks":["minecraft:water","minecraft:flowing_water"],"movement_type":"waves"}` + newline

// newline ends JsonCpp's FastWriter output.
const newline = "\n"

// physics is one tick of an empty boat's movement. Region tick.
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
// pushes it away along the line between them with the legacy_boat push,
// min(1, 1/d) * 0.1 * 0.5 over the unit direction, d at least 0.55. A sneaking
// player does not push, nor one riding, nor the one who just got off it until they part.
// The push is added to the boat's speed before its own movement; where
// PushActorsSystem runs against the boat's buoyancy systems is not read yet. Region tick.
func (b *Boat) pushedByPlayers(r *world.Region, e *world.Entity, pos mgl32.Vec3) {
	lo, hi := vehicle.BoatBox(pos)
	grow := mgl32.Vec3{boatPushReach, 0, boatPushReach}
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
		at := o.Position()
		dx, dz := at[0]-pos[0], at[2]-pos[2]
		d := float32(math.Sqrt(float64(dx*dx + dz*dz)))
		if d < boatPushMin {
			continue
		}
		g := min(1, 1/d) * boatPushStrength * boatPushSelf / d
		b.motion.Vel[0] -= dx * g
		b.motion.Vel[2] -= dz * g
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
	pos, onGround := b.motion.Move(w, r, pos, ground, b.stacked)
	return thought{pos: pos, hitY: onGround, ok: true}
}
