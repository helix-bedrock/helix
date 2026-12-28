package player

import (
	"maps"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/statename"
)

// playerFamily is the player's type_family that family_types test.
const playerFamily = "player"

// PlayerRidingOffset is what BDS's player constructor gives its riding offset component: how far
// above its seat it sits.
const PlayerRidingOffset = -0.4

// rideExitUp lifts a landing a little, as ride.Exit does.
const rideExitUp = 0.001

// seatOwner is what a player can sit on: anything that keeps riders in the ride package and
// is an entity. Minecarts are the first; mobs will be the same.
type seatOwner interface {
	// riders is who sits on it.
	riders() *ride.Vehicle
	// rideEntity is the entity riders are linked to.
	rideEntity() *world.Entity
	// rideMoved is how far it went in its last tick.
	rideMoved() mgl32.Vec3
	// rideTop is the height of the top of its box.
	rideTop() float32
}

// RideID is the player's unique ID, for links.
func (p *Player) RideID() int64 { return p.uniqueID }

// RideBody is the player's size for riding.
func (p *Player) RideBody() ride.Body {
	return ride.Body{
		HeightOffset: posHeight, RidingOffset: PlayerRidingOffset, Width: playerWidth, Height: playerHeight,
		Families: []string{playerFamily},
	}
}

// seatPosition is where the player's seat puts it. The server decides this, not the client.
func (p *Player) seatPosition() mgl32.Vec3 {
	e := p.vehicle.rideEntity()
	return ride.Position(e.Position(), e.Rotation().Yaw, p.vehicle.riders().SeatOffset(p))
}

// mount seats a player, as RideableComponent's interaction does, if it can.
func mount(v seatOwner, p *Player) {
	seats := v.riders()
	if p.entity == nil || p.vehicle != nil {
		return
	}
	if seats.Rules().CrouchingSkipInteract && p.Moving(MoveSneaking) {
		return
	}
	if !seats.CanAdd(p) || !p.mountAllowed(v) {
		return
	}
	p.sit(v)
}

// getOff is the player asking to get off what it rides, as its client does for the sneak key or the leave
// button. Holding the key alone, as a client whose dismounting is locked does, leaves it seated, as on BDS. A
// listener may refuse it: the client, which got off by itself, is told it still rides. Asked apart from the
// vehicle, it waits until the two are together again. Runs: owner.
func (p *Player) getOff() {
	v := p.vehicle
	if v == nil {
		return
	}
	if apart(v, p) {
		p.Run((*Player).getOff)
		return
	}
	if p.dismountAllowed(v) {
		letOff(v, p)
		return
	}
	e := v.rideEntity()
	p.send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), p.uniqueID, protocol.EntityLinkRider)})
	p.showSeat(true)
}

// leaveVehicle takes the player off what it rides, if anything, as something that moves or throws it off does.
// Apart from the vehicle it only stops riding, where it is: the vehicle's own region frees the seat (settleRiders).
// Runs: owner.
func (p *Player) leaveVehicle() {
	v := p.vehicle
	if v == nil {
		return
	}
	if apart(v, p) {
		p.stopRiding(v)
		return
	}
	letOff(v, p)
}

// stopRiding is the player's own half of getting off v while the two are apart: it no longer rides and lands
// nowhere. Nothing happens if it rides something else by now. Runs: owner.
func (p *Player) stopRiding(v seatOwner) {
	if p.vehicle != v {
		return
	}
	e := v.rideEntity()
	p.vehicle, p.leftVehicle, p.move.forward = nil, e, 0
	if p.entity == nil {
		p.riding = false
		return
	}
	p.send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), p.uniqueID, protocol.EntityLinkRemove)})
	p.showSeat(false)
}

// freeSeat is the vehicle's own half of a player getting off v: its seat is free and those who see v are told.
// Runs: the vehicle's region.
func freeSeat(v seatOwner, p *Player) {
	removeRider(v, p)
	e := v.rideEntity()
	e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), p.uniqueID, protocol.EntityLinkRemove)})
}

// letOff takes a player off v and lands it beside, as BDS does. A player in another region, about to
// follow v or to be followed by it, is not touched from here: it stops riding in its own tick.
// Runs: the vehicle's region.
func letOff(v seatOwner, p *Player) {
	seats := v.riders()
	if !seats.Has(p) {
		return
	}
	if apart(v, p) {
		freeSeat(v, p)
		p.Run(func(p *Player) { p.stopRiding(v) })
		return
	}
	e := v.rideEntity()
	var seat mgl32.Vec3
	if p.entity != nil {
		seat = p.seatPosition()
	}
	freeSeat(v, p)
	p.vehicle = nil
	p.leftVehicle = e
	p.move.forward = 0
	if p.entity == nil {
		p.riding = false
		return
	}
	p.showSeat(false)
	r := e.Region()
	if r == nil {
		return
	}
	at := ride.Exit(rideBlocks{p.s, p.s.reg.Blocks, r}, p.RideBody(), e.Position(), v.rideMoved(), seat, v.rideTop())
	if seats.Rules().ExitAbove {
		at = ride.ExitAbove(rideBlocks{p.s, p.s.reg.Blocks, r}, p.RideBody(), seat, v.rideTop())
	}
	if seats.Rules().Dismount == ride.DismountOnTopCenter {
		pos := e.Position()
		at = mgl32.Vec3{pos[0], v.rideTop() + p.RideBody().HeightOffset + rideExitUp, pos[2]}
	}
	applyMovement(p, moveTo(at, p.entity.Rotation(), p.entity.Tick()))
}

// letOffAll takes everyone off, last rider first as BDS's ejectAllPassengers does.
func letOffAll(v seatOwner) {
	seats := v.riders()
	if seats == nil {
		return
	}
	all := seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		if p, ok := all[i].(*Player); ok {
			letOff(v, p)
			continue
		}
		// A mob a boat or minecart pulled in gets off where it sits.
		if rm, ok := all[i].(*mob.Mob); ok {
			if _, isMob := v.(*Mob); !isMob {
				rm.StopRiding()
			}
		}
	}
}

// moveVehicle moves a vehicle's entity. One that leaves for another region takes the players on it along: each goes
// there on its own, up to a tick later, and settleRiders keeps their seats until then. False if it could not move.
// Runs: the vehicle's region.
func moveVehicle(v seatOwner, m world.Movement) bool {
	e := v.rideEntity()
	if !e.Apply(m) {
		return false
	}
	r, seats := e.Region(), v.riders()
	if seats == nil || len(seats.Riders()) == 0 {
		return true
	}
	at := world.BlockAt(m.Pos)
	if _, here := r.ChunkTicked(world.ChunkPos(int32(at[0]), int32(at[2]))); here { //nolint:gosec // block coordinates fit int32
		return true
	}
	for _, o := range seats.Riders() {
		if p, ok := o.(*Player); ok && p.vehicle == v && p.entity != nil && p.entity.Region() == r && !p.dead() {
			applyMovement(p, moveTo(p.seatPosition(), p.entity.Rotation(), p.entity.Tick()))
			p.takeAlong()
		}
	}
	return true
}

// apart reports whether v and its rider p are in different regions, one of them still crossing to the other's:
// neither is the other's to read or change then. Runs: the region of either.
func apart(v seatOwner, p *Player) bool {
	if p.entity == nil {
		return false
	}
	e := v.rideEntity()
	return e.Region() != p.entity.Region() && !e.Removed()
}

// apartFromVehicle reports whether the player rides something it is apart from. Runs: owner.
func (p *Player) apartFromVehicle() bool { return p.vehicle != nil && apart(p.vehicle, p) }

// settleRiders lets go of riders who have left, died or gone away. They do not land: they
// are not there. A vehicle that keeps seats (seatKeeper) holds the one of a rider who left the
// game. A rider in no region who is not leaving crosses to another one, often this vehicle's own,
// which it entered first: it keeps its seat until it is somewhere. So does one the vehicle took along
// (moveVehicle) whose old region has not let it go yet. A rider here who stopped riding while the two were
// apart (leaveVehicle) loses the seat. Runs: the vehicle's region.
func settleRiders(v seatOwner) {
	seats := v.riders()
	e := v.rideEntity()
	all := seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		p, ok := all[i].(*Player)
		if !ok {
			continue
		}
		out := p.entity == nil || p.entity.Region() == nil
		here := !out && p.entity.Region() == e.Region()
		if !out && !here {
			// Another region's tick may be changing the player: whether it died is seen once it is here.
			if !p.isTakenAlong() {
				letOff(v, p)
			}
			continue
		}
		if !p.dead() && (out && !p.isLeaving() || here && p.vehicle == v) {
			continue
		}
		if p.vehicle != v {
			freeSeat(v, p)
			continue
		}
		removeRider(v, p)
		p.vehicle, p.riding = nil, false
		if k, ok := v.(seatKeeper); ok && out && !p.dead() {
			if !slices.Contains(*k.away(), p.uniqueID) {
				*k.away() = append(*k.away(), p.uniqueID)
			}
			continue
		}
		e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), p.uniqueID, protocol.EntityLinkRemove)})
	}
}

// checkRidden asks for the world-wide check of every entity's chunk while v carries a rider,
// as BDS's placing of passengers on their vehicle does each tick (world.Dimension.CheckEntityChunks).
func checkRidden(v seatOwner, r *world.Region) {
	if s := v.riders(); s != nil && len(s.Riders()) != 0 {
		r.Dimension().CheckEntityChunks()
	}
}

// showSeat tells everyone the player sits or no longer does, with where.
func (p *Player) showSeat(on bool) {
	p.riding = on
	meta := protocol.EntityMetadata{protocol.EntityDataKeyFlags: p.actorFlags()}
	if on {
		maps.Copy(meta, p.vehicle.riders().Metadata(p))
	}
	pk := actorData(p.entity.RuntimeID(), meta)
	p.entity.Send(pk)
	// A player with no connection has no client to tell.
	if p.conn != nil {
		p.send(pk)
		p.flush()
	}
}

// rideBlocks is the world for the search for a place to land.
type rideBlocks struct {
	s      *Host
	blocks *registry.Blocks
	r      *world.Region
}

// Boxes returns a block's collision boxes. A block not loaded is no place to land.
func (b rideBlocks) Boxes(pos cube.Pos) []registry.Box {
	s, ok := b.r.Block(pos, 0)
	if !ok {
		return []registry.Box{{0, 0, 0, 1, 1, 1}}
	}
	return b.s.shapes().At(b.r, pos, s)
}

// PassThrough is ignoredExitCollisionBlock: open doors, trapdoors and gates, scaffolding
// and powder snow. BDS also passes a block property it tests by bit, not yet identified.
func (b rideBlocks) PassThrough(pos cube.Pos) bool {
	s, ok := b.r.Block(pos, 0)
	if !ok {
		return false
	}
	name := b.blocks.Name(s)
	if isWadedName(name) {
		return true
	}
	if !(attach.Door | attach.Trapdoor | attach.FenceGate).Of(b.blocks, s) {
		return false
	}
	open, _ := b.blocks.States(s)[statename.OpenBit].(uint8)
	return open != 0
}
