package player

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// An empty boat's own movement, as BDS 1.26.60's systems run it for a boat no client
// steers, each tick in this order:
//   - IncreaseBuoyancyTimer: the wave timer.
//   - CheckAndAddBuoyancyFloatRequest: whether it floats or must come up.
//   - BuoyancyGravity: apply_gravity pulls it down.
//   - BuoyancyFloat: the water lifts it to its waterline, rocking on the timer.
//   - BoatMoveFriction: water, the ground under it or nothing slows it.
//
// Then it moves through the blocks' collision boxes. The numbers of the buoyant component
// are entities/boat.json's: base_buoyancy 1, movement_type waves, big_wave_probability 0.03,
// big_wave_speed 10, liquid_blocks water. Which way BDS orders the friction system against
// the move is not read yet; Helix slows it before moving, as Java's boat did.
const (
	boatBuoyancy     = 1.0
	boatBigWaveOdds  = 0.03
	boatBigWaveSpeed = 10
	// The timer grows by (horizontal speed * 30 + 1) * 0.05 a tick.
	boatTimerSpeed = 30
	boatTimerStep  = 0.05
	// Gravity: (vy - 0.04) * 0.98.
	boatGravity     = 0.04
	boatGravityDrag = 0.98
	// The float: how far under its waterline it is, scaled 0.9 and lifted 0.1, the waves'
	// (sin(timer) + 1) * 0.035, and the climb (submerged - waves - 0.1) * 0.15 at most
	// vy * 0.7 + 0.05.
	boatFloatScale  = 0.9
	boatFloatLift   = 0.1
	boatWaveHeight  = 0.035
	boatFloatRate   = 0.15
	boatFloatKeep   = 0.7
	boatFloatSpeed  = 0.05
	boatWaterDrag   = 0.9
	boatStillSpeed2 = 1e-8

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

// boatBuoyancyData is the boat's buoyant component as BDS 1.26.60 hands it to clients in
// actor data 121 (BuoyancyComponent setup, written by with JsonCpp's
// FastWriter: keys in order, no spaces, a closing newline). The client floats a boat it
// steers, and shows one it does not, by these; without them a boat sinks.
var boatBuoyancyData = `{"apply_gravity":true,"base_buoyancy":1.0,"big_wave_probability":0.029999999329447746,` +
	`"big_wave_speed":10.0,"can_auto_step_from_liquid":false,"drag_down_on_buoyancy_removed":0.0,` +
	`"liquid_blocks":["minecraft:water","minecraft:flowing_water"],"movement_type":"waves"}` + newline

// newline ends JsonCpp's FastWriter output.
const newline = "\n"

// boatMotion is what moves an empty boat: its velocity (StateVectorComponent's position
// delta) and the buoyancy timer.
type boatMotion struct {
	vel   mgl32.Vec3
	timer float64
}

// physics is one tick of an empty boat's movement. Region tick.
// think works out a boat's move with nobody steering it (see thought): players pushing it,
// floating, friction and the collision.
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
	if st.rest {
		if !e.OnGround() {
			// At rest on the ground it was loaded on: take the flag over.
			e.Apply(world.Movement{Pos: e.Position(), Rot: e.Rotation(), OnGround: true, Tick: e.Tick()})
		}
		return
	}
	// hitY carries whether it landed.
	if !e.Apply(world.Movement{Pos: st.pos, Rot: e.Rotation(), OnGround: st.hitY, Tick: e.Tick()}) {
		b.motion.vel = mgl32.Vec3{}
	}
}

// plan is the boat's move from the blocks, the players that push it and the other
// stackable entities (boats and minecarts) it lands on or runs into.
func (b *Boat) plan(r *world.Region, e *world.Entity) thought {
	m := &b.motion
	pos := e.Position()
	ground := e.OnGround() || b.savedGround
	b.savedGround = false
	b.pushedByPlayers(r, e, pos)
	m.timer += float64((float32(math.Sqrt(float64(m.vel[0]*m.vel[0]+m.vel[2]*m.vel[2])))*boatTimerSpeed + 1) * b.bigWave() * boatTimerStep)
	at := world.BlockAt(pos)
	floats, resurface := b.s.boatFloat(r, at, pos[1])
	buoyant, waving := b.groups.buoyant()
	if !buoyant {
		// Sunk: no buoyant component, so nothing floats it and, as BDS, nothing pulls it
		// down either: its gravity is the buoyant one's. It keeps whatever up or down speed
		// it has (the drag down kick of a live sink) until it hits something.
		floats, resurface = false, false
	} else {
		m.vel[1] = (m.vel[1] - boatGravity) * boatGravityDrag
	}
	if floats || resurface {
		sub, waves := float32(1), float32(0)
		if floats {
			sub = min(max((boatBuoyancy-(pos[1]-float32(math.Floor(float64(pos[1])))))*boatFloatScale+boatFloatLift, 0), 1)
			if waving {
				// movement_type waves; a column group's none floats it flat.
				waves = float32(math.Sin(m.timer)+1) * boatWaveHeight
			}
		}
		if sub != 0 {
			m.vel[1] = min((sub-waves-boatFloatLift)*boatFloatRate, m.vel[1]*boatFloatKeep+boatFloatSpeed)
		}
	}
	f := b.s.boatFriction(r, at, floats || resurface, ground)
	m.vel[0] *= f
	m.vel[2] *= f
	if m.vel.LenSqr() < boatStillSpeed2 && ground {
		m.vel = mgl32.Vec3{}
		return thought{ok: true, rest: true}
	}
	lo, hi := boatBox(pos)
	hitY := false
	b.near, b.stacked = appendStacked(r, e, b.near, b.stacked, lo, hi)
	for _, axis := range [...]int{1, 0, 2} {
		d := b.s.shapes().Sweep(r, lo, hi, axis, m.vel[axis])
		for _, o := range b.stacked {
			d = shape.Clip(lo, hi, o.at, o.box, axis, d)
		}
		if d != m.vel[axis] {
			hitY = hitY || axis == 1
			if axis != 1 {
				m.vel[axis] = 0
			}
		}
		lo[axis] += d
		hi[axis] += d
		pos[axis] += d
	}
	// As BDS: a downward move that hits lands it, and a move with no up or down part keeps
	// what it was, so a sunk boat (no gravity) resting on the ground stays on it.
	onGround := hitY && m.vel[1] < 0 || m.vel[1] == 0 && ground
	if hitY {
		m.vel[1] = b.s.shapes().Bounce(r, mgl32.Vec3{pos[0], lo[1], pos[2]}, m.vel[1])
	}
	// The entity inside system after the move: the bubble column cells under a column's
	// top push the boat as they push anything else.
	m.vel[1], _ = b.s.shapes().BubblePushCells(r, lo, hi, m.vel[1], true)
	return thought{pos: pos, hitY: onGround, ok: true}
}

// pushedByPlayers matches BDS 1.26.60 from each player's side
// against an empty boat: a player whose box, grown by 0.2 on x and z, touches the boat
// pushes it away along the line between them with the legacy_boat push,
// min(1, 1/d) * 0.1 * 0.5 over the unit direction, d at least 0.55. A sneaking
// player does not push, nor one riding, nor the one who just got off it until they part.
// The push is added to the boat's speed before its own movement; where
// PushActorsSystem runs against the boat's buoyancy systems is not read yet. Region tick.
func (b *Boat) pushedByPlayers(r *world.Region, e *world.Entity, pos mgl32.Vec3) {
	lo, hi := boatBox(pos)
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
		b.motion.vel[0] -= dx * g
		b.motion.vel[2] -= dz * g
	}
}

// bigWave is big_wave_speed when BDS's draw falls under big_wave_probability, else 1.
func (b *Boat) bigWave() float32 {
	if rand.Float32() <= boatBigWaveOdds { //nolint:gosec // gameplay odds
		return boatBigWaveSpeed
	}
	return 1
}

// boatFloat is BuoyancyComponent's canFloat and needToResurface for a boat whose feet are
// at y in block at: it floats when the water there reaches above its feet with no water
// over it, and comes up when water is over it too.
func (s *Host) boatFloat(r *world.Region, at cube.Pos, y float32) (floats, resurface bool) {
	if !s.boatWater(r, at) {
		return false, false
	}
	if s.boatWater(r, at.Add(cube.Pos{0, 1, 0})) {
		return false, true
	}
	return s.liquidHeight(r, at) > y, false
}

// liquidHeight matches BDS of the liquid at
// pos: the top of the block less a ninth per level of depth, a source and falling liquid
// (depth 8 and up) reaching the top. It is higher than liquidTop by a ninth.
func (s *Host) liquidHeight(r *world.Region, pos cube.Pos) float32 {
	depth := int32(0)
	if b, ok := r.Block(pos, 0); ok {
		depth, _ = s.reg.Blocks.States(b)[statename.LiquidDepth].(int32)
	}
	if depth >= liquidFalling {
		depth = 0
	}
	return float32(pos[1]) + 1 - float32(depth)/liquidLevels
}

// boatWater reports whether the block at pos is one of the boat's liquid_blocks: water.
func (s *Host) boatWater(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && s.reg.Blocks.Properties(b).Material == registry.MaterialWater
}

// boatFriction is BoatMoveFrictionSystem's slow down: 0.9 floating or coming up; in any
// other block, water 0.9 or on the ground the friction of what it rests on; in air, on
// the ground the friction of the block below, over water 0.9, else none.
func (s *Host) boatFriction(r *world.Region, at cube.Pos, inWater, onGround bool) float32 {
	if inWater {
		return boatWaterDrag
	}
	b, ok := r.Block(at, 0)
	if !ok {
		return 1
	}
	below := at.Add(cube.Pos{0, -1, 0})
	if b != s.reg.Blocks.Air() {
		switch {
		case s.reg.Blocks.Properties(b).Material == registry.MaterialWater:
			return boatWaterDrag
		case onGround:
			// As BDS: the block's own friction,
			// or the one below when it has no collision box.
			if len(s.reg.Blocks.Properties(b).Collision) == 0 {
				return s.frictionOf(r, below)
			}
			return s.reg.Blocks.Properties(b).Friction
		}
		return 1
	}
	if onGround {
		return s.frictionOf(r, below)
	}
	if s.boatWater(r, below) {
		return boatWaterDrag
	}
	return 1
}

// frictionOf is the friction of the block at pos, air's when it is not loaded.
func (s *Host) frictionOf(r *world.Region, pos cube.Pos) float32 {
	b, ok := r.Block(pos, 0)
	if !ok {
		b = s.reg.Blocks.Air()
	}
	return s.reg.Blocks.Properties(b).Friction
}
