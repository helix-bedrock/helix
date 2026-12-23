package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// End gateways as BDS 1.26.70 runs them (the research note is private).
//
// The block entity ticks in every dimension: its age counts up forever and its cooldown down
// to 0. The client draws the beam from what it is sent: the tall purple beam while the age is
// under 200, the short flash while cooling down. So the server sends the block entity again
// only when one of those two flips, and the event that starts the client's own cooldown after
// a trip. Only in the End does it take anyone: once its cooldown is over, every entity whose
// box meets the gateway's block goes to the exit, except thrown ender pearls, riders and
// entities carrying riders.
const (
	// endGatewayAgeTag is the saved age in ticks; endGatewayExitTag the exit block, x, y, z.
	endGatewayAgeTag  = "Age"
	endGatewayExitTag = "ExitPortal"
	// endGatewayCheckedTag says the exit was checked for the near-origin exits old worlds
	// saved; BDS always saves it as 1.
	endGatewayCheckedTag = "EndGatewayBadPosChecked"
	// endGatewaySpawnTicks is how long a new gateway shows its spawning beam.
	endGatewaySpawnTicks = 200
	// endGatewayCooldown is the wait after a trip before it takes anyone again, in ticks.
	endGatewayCooldown = 20
	// endGatewayBusy is the cooldown set while a trip is under way; a player the trip refuses
	// leaves it there, so the gateway waits this long.
	endGatewayBusy = 100
	// endGatewayEvent is the block event type that starts the client's cooldown flash.
	endGatewayEvent = 1
	// gatewayReach is how far from the block, in blocks, an entity's position is looked for:
	// half the widest box a mob has (the ender dragon's) and some.
	gatewayReach = 8
)

// EndGateway is an end gateway's block entity.
type EndGateway struct {
	s *Host
	// saved keeps the keys Helix does not read, so a save writes them back.
	saved map[string]any
	// age is the ticks since the gateway was made; never capped.
	age int32
	// cooldown is the ticks until it takes anyone again; not saved, as in BDS.
	cooldown int32
	// exit is the block above which those who go through land.
	exit cube.Pos
	// findExit is set when the gateway was loaded with its exit still 0, 0, 0: on its next
	// tick in the End it finds and builds a partner (LinkEndGateway). As in BDS a gateway
	// made with /setblock gets this only once its chunk was saved and loaded again.
	findExit bool
	// verify is set when the gateway was loaded with an exit: on its next tick in the End
	// the exit, and its partner's, are checked and moved to firm ground if need be
	// (VerifyEndGateway). checked is the saved endGatewayCheckedTag.
	verify, checked bool
	// found is the scratch list of entities in the gateway's chunk area.
	found []*world.Entity
	// trips are the mobs, items and projectiles sent to an exit chunk no region had loaded
	// yet: they go as soon as it has, retried each tick. BDS loads the chunk and moves
	// them at once.
	trips []gatewayTrip
	// hold keeps the exit chunk loading for trips; holdLeft is the ticks it is still kept
	// after the last trip went, so the arrival is not unloaded under it.
	hold     *world.Ticket
	holdLeft int32
}

// IsEndGateway marks the gateway for the collision boxes (block/shape): one without its block
// entity has none.
func (*EndGateway) IsEndGateway() {}

// gatewayTrip is an entity waiting for its exit chunk to load.
type gatewayTrip struct {
	// e is the entity; feet where its feet go.
	e    *world.Entity
	feet mgl32.Vec3
	// ticks is how long it has waited; it is dropped after gatewayTripTicks.
	ticks int32
}

const (
	// gatewayTripTicks is how long an entity waits for its exit chunk before the trip is
	// called off: 30 seconds.
	gatewayTripTicks = 600
	// gatewayHoldTicks is how long the exit chunk stays held after the last trip went.
	gatewayHoldTicks = 40
)

// loadEndGateway brings back a saved end gateway, or one world generation made.
func (s *Host) loadEndGateway(saved map[string]any) *EndGateway {
	g := &EndGateway{s: s, saved: maps.Clone(saved)}
	g.age, _ = saved[endGatewayAgeTag].(int32)
	// A list of ints decodes from NBT as []int32; one built in memory is []any.
	switch l := saved[endGatewayExitTag].(type) {
	case []int32:
		if len(l) == 3 {
			g.exit = cube.Pos{int(l[0]), int(l[1]), int(l[2])}
		}
	case []any:
		if len(l) == 3 {
			for i, v := range l {
				n, _ := v.(int32)
				g.exit[i] = int(n)
			}
		}
	}
	g.findExit = g.exit == cube.Pos{}
	g.verify = !g.findExit
	checked, _ := saved[endGatewayCheckedTag].(uint8)
	g.checked = checked != 0
	delete(g.saved, endGatewayCheckedTag)
	delete(g.saved, endGatewayAgeTag)
	delete(g.saved, endGatewayExitTag)
	return g
}

// SaveData is what BDS saves of a gateway: its age and its exit, written even when 0, 0, 0.
func (g *EndGateway) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(g.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityEndGateway
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[endGatewayAgeTag] = g.age
	m[endGatewayExitTag] = []any{int32(g.exit[0]), int32(g.exit[1]), int32(g.exit[2])} //nolint:gosec // block coordinates fit int32
	m[endGatewayCheckedTag] = uint8(1)
	return m
}

// NetworkData is what is saved: the client draws the beam from the age.
func (g *EndGateway) NetworkData(pos cube.Pos) map[string]any { return g.SaveData(pos) }

// Exit is the block above which those going through land; 0, 0, 0 while it has none.
func (g *EndGateway) Exit() cube.Pos { return g.exit }

// SetExit sets the block above which those going through land.
func (g *EndGateway) SetExit(r *world.Region, pos, exit cube.Pos) {
	g.exit = exit
	r.SaveBlockEntity(pos)
}

// TickBlockEntity ages the gateway, counts its cooldown down and, in the End, sends those in
// it to the exit.
func (g *EndGateway) TickBlockEntity(r *world.Region, pos cube.Pos) {
	spawning, cooling := g.age < endGatewaySpawnTicks, g.cooldown > 0
	g.age++
	if g.cooldown > 0 {
		g.cooldown--
	}
	if spawning != (g.age < endGatewaySpawnTicks) || cooling != (g.cooldown > 0) {
		r.SendBlockEntity(pos)
	}
	if r.Dimension() != g.s.end {
		return
	}
	if g.findExit {
		g.findExit = false
		g.s.LinkEndGateway(pos, false, nil)
	}
	if g.verify {
		g.verify = false
		// Old worlds saved exits near the origin for gateways near it; BDS puts those
		// out on the gateway's heading again.
		bad := !g.checked && l1(g.exit) <= gatewayBadExit && l1(pos) <= gatewayBadGateway
		g.checked = true
		g.s.VerifyEndGateway(pos, g.exit, bad)
	}
	g.retryTrips(r, pos)
	// As in BDS a gateway with no exit yet sends those in it to 0, 0, 0.
	if g.cooldown > 0 {
		return
	}
	g.teleport(r, pos)
}

// teleport sends every entity whose box meets the gateway's block to the exit, as BDS: x and z
// in the middle of the exit block, feet one block above it.
func (g *EndGateway) teleport(r *world.Region, pos cube.Pos) {
	lo := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	// Positions within gatewayReach of the block find every entity wide enough to reach in.
	g.found = r.AppendEntitiesIn(g.found[:0], lo[0]-gatewayReach, lo[2]-gatewayReach, hi[0]+gatewayReach, hi[2]+gatewayReach)
	defer clear(g.found)
	to := mgl32.Vec3{float32(g.exit[0]) + 0.5, float32(g.exit[1]) + 1, float32(g.exit[2]) + 0.5}
	for _, e := range g.found {
		if !g.s.gatewayTakes(e, lo, hi) || g.waiting(e) {
			continue
		}
		g.cooldown = endGatewayBusy
		if !g.s.gatewayMove(e, to) {
			g.wait(r, e, to)
			continue
		}
		g.went(r, pos)
	}
}

// went ends a trip as BDS: the gateway cools down and the client is told to flash it.
func (g *EndGateway) went(r *world.Region, pos cube.Pos) {
	g.cooldown = endGatewayCooldown
	r.Broadcast(pos, &packet.BlockEvent{Position: blockPos(pos), EventType: endGatewayEvent}, nil)
	r.SendBlockEntity(pos)
}

// waiting reports e waiting for its exit chunk.
func (g *EndGateway) waiting(e *world.Entity) bool {
	for _, t := range g.trips {
		if t.e == e {
			return true
		}
	}
	return false
}

// wait keeps a mob, item or projectile whose exit chunk is not loaded for a later tick
// and has the chunk loaded. Players and the dead do not wait.
func (g *EndGateway) wait(r *world.Region, e *world.Entity, feet mgl32.Vec3) {
	switch o := e.Owner().(type) {
	case *Mob:
		if o.Dead() {
			return
		}
	case *ItemActor, *Projectile:
	default:
		return
	}
	if e.Removed() {
		return
	}
	g.trips = append(g.trips, gatewayTrip{e: e, feet: feet})
	if g.hold == nil {
		g.hold = r.Dimension().KeepLoaded(world.Chunks(chunkAt(world.BlockAt(feet))), false)
	}
	g.holdLeft = gatewayHoldTicks
}

// retryTrips moves those waiting whose exit chunk has loaded, and lets the chunk go a
// while after the last one went.
func (g *EndGateway) retryTrips(r *world.Region, pos cube.Pos) {
	if len(g.trips) == 0 {
		if g.hold != nil {
			if g.holdLeft--; g.holdLeft <= 0 {
				g.hold.Release()
				g.hold = nil
			}
		}
		return
	}
	kept := g.trips[:0]
	for _, t := range g.trips {
		// One that walked into another region or went away is no longer the gateway's.
		if t.e.Removed() || t.e.Region() != r {
			continue
		}
		if g.s.gatewayMove(t.e, t.feet) {
			g.went(r, pos)
			continue
		}
		if t.ticks++; t.ticks < gatewayTripTicks {
			kept = append(kept, t)
		}
	}
	clear(g.trips[len(kept):])
	g.trips = kept
	g.holdLeft = gatewayHoldTicks
}

// gatewayTakes reports whether an end gateway between lo and hi takes e: its box meets the
// block, it is no thrown ender pearl, rides nothing and carries no one.
func (s *Host) gatewayTakes(e *world.Entity, lo, hi mgl32.Vec3) bool {
	elo, ehi, ok := s.gatewayBox(e)
	if !ok || elo[0] >= hi[0] || ehi[0] <= lo[0] || elo[1] >= hi[1] || ehi[1] <= lo[1] || elo[2] >= hi[2] || ehi[2] <= lo[2] {
		return false
	}
	if s.vehicleOf(e) != 0 {
		return false
	}
	switch o := e.Owner().(type) {
	case *Mob:
		return o.riders() == nil || len(o.riders().Riders()) == 0
	case *Projectile:
		return o.spec.ID != nameEnderPearl
	}
	return true
}

// gatewayBox is the box of an entity a gateway can send: players, mobs, dropped items and
// projectiles.
func (s *Host) gatewayBox(e *world.Entity) (lo, hi mgl32.Vec3, ok bool) {
	if t, isProjectile := e.Owner().(*Projectile); isProjectile {
		if t.gone {
			return lo, hi, false
		}
		lo, hi = t.box(e)
		return lo, hi, true
	}
	switch e.Owner().(type) {
	case *Player, *Mob, *ItemActor:
		lo, hi, _, ok = s.EntityBox(e)
		return lo, hi, ok
	}
	return lo, hi, false
}

// gatewayMove moves e's feet to feet, false if it did not go: a player that is dead, a
// spectator or changing dimension, or anything else whose exit chunk no region holds yet
// (it then waits for the chunk, EndGateway.wait). A mob
// drops its lead first, as BDS.
func (s *Host) gatewayMove(e *world.Entity, feet mgl32.Vec3) bool {
	switch o := e.Owner().(type) {
	case *Player:
		if o.dead() || o.moving != nil || o.spectating() {
			return false
		}
		o.move.velocity = mgl32.Vec3{}
		o.teleportFeet(feet, e.Rotation())
		return true
	case *Mob:
		if o.Dead() {
			return false
		}
		o.m.Unleash(true)
		o.Teleport(feet)
		return e.Position() == feet
	case *ItemActor:
		if !e.Apply(world.Movement{Pos: feet, Rot: e.Rotation()}) {
			return false
		}
		o.vel = mgl32.Vec3{}
		return true
	case *Projectile:
		return e.Apply(world.Movement{Pos: feet, Rot: e.Rotation()})
	}
	return false
}
