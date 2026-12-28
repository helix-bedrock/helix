package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// What /ride does to its targets, and the entities /summon and /ride make that are no mobs:
// boats and minecarts.

// boatSinkEvent is the boat's event that takes its buoyancy and its seats away.
const boatSinkEvent = "minecraft:sink"

// rideOf is what a command's target gives its riders: a boat, minecart, cushion or mob with
// seats; false for one that has none, or had them taken away.
func rideOf(t command.Target) (seatOwner, bool) {
	e, _ := t.(EntityTarget)
	owner := ownerOf(e)
	if b, isBoat := owner.(*Boat); isBoat && b.motion.Columns.NoRide {
		return nil, false
	}
	v, ok := owner.(seatOwner)
	if !ok || v.riders() == nil || v.rideEntity() == nil {
		return nil, false
	}
	return v, true
}

// ownerOf is who a target's entity belongs to, nil for no entity.
func ownerOf(t EntityTarget) any {
	if t.e == nil || t.seen != nil {
		return nil
	}
	return t.e.Owner()
}

// TargetSeats is how many a command's target can carry and how many it does; ok is false for
// one that cannot be ridden. A player has seats on its shoulders, for parrots. Runs: the
// target's region.
func TargetSeats(t command.Target) (seats, taken int, ok bool) {
	if p, isPlayer := t.(*Player); isPlayer {
		if p.shoulder.seats == nil {
			return 1, 0, true
		}
		return p.shoulder.seats.Rules().SeatCount, len(p.shoulder.seats.Riders()), true
	}
	v, ok := rideOf(t)
	if !ok {
		return 0, 0, false
	}
	return v.riders().Rules().SeatCount, len(v.riders().Riders()), true
}

// TargetVehicle is the unique ID of what a command's target rides; false when it rides
// nothing. Runs: the target's region.
func TargetVehicle(t command.Target) (int64, bool) {
	switch t := t.(type) {
	case *Player:
		if t.vehicle != nil {
			return t.vehicle.rideEntity().UniqueID(), true
		}
	case EntityTarget:
		if m, ok := ownerOf(t).(*Mob); ok && m.m.Vehicle() != behavior.NoID {
			return int64(m.m.Vehicle()), true
		}
	}
	return 0, false
}

// StartRiding seats a command's target on another, off what it rode before, as /ride does:
// sneaking does not keep a player off. With moveRide the ride goes to the rider first, else the
// rider goes to its seat. False when the ride does not take the rider, and for a rider on
// another region or one that can ride nothing (Helix seats only players and mobs). Runs: the
// ride's region.
func StartRiding(rider, on command.Target, moveRide bool) bool {
	if p, isPlayer := on.(*Player); isPlayer {
		// Only a parrot gets on a player.
		e, _ := rider.(EntityTarget)
		m, isMob := ownerOf(e).(*Mob)
		return isMob && p.State().Region == e.e.Region() && m.m.Vehicle() == behavior.NoID && m.m.RidePlayer(behavior.ID(p.uniqueID))
	}
	v, ok := rideOf(on)
	if !ok {
		return false
	}
	r := v.rideEntity().Region()
	switch t := rider.(type) {
	case *Player:
		if t.entity == nil || r == nil || t.State().Region != r || t.dead() || !v.riders().CanAdd(t) {
			return false
		}
		if o, isMob := v.(*Mob); isMob && !o.m.CanAddRider(t, actorOf(t.entity)) {
			return false
		}
		if !t.mountAllowed(v) {
			return false
		}
		if moveRide {
			EntityTarget{e: v.rideEntity()}.Teleport(t.s, nil, t.State().Position, v.rideEntity().Rotation())
		}
		t.leaveVehicle()
		return t.sit(v)
	case EntityTarget:
		m, isMob := ownerOf(t).(*Mob)
		if !isMob || m.gone || m.m.Dead() || t.e.Region() != r {
			return false
		}
		if moveRide {
			EntityTarget{e: v.rideEntity()}.Teleport(m.s, nil, t.feet(), v.rideEntity().Rotation())
		}
		return m.s.mountMobOn(m.m, v)
	}
	return false
}

// rideTries is how many ticks a rider and its ride have to come onto one region.
const rideTries = 100

// CanRide reports whether a command's target is of a kind that can ride. Runs: anywhere.
func CanRide(t command.Target) bool {
	switch t := t.(type) {
	case *Player:
		return true
	case EntityTarget:
		if t.seen != nil {
			d := t.detail()
			return d != nil && d.def != nil
		}
		_, isMob := ownerOf(t).(*Mob)
		return isMob
	}
	return false
}

// RideFromAfar is StartRiding for a rider on another region: the rider is moved to the ride, or
// with moveRide the ride to it, and seated at the first tick that has both on one region. False
// for a ride that takes nobody from afar: a player. Runs: the ride's region.
func (s *Host) RideFromAfar(rider, on command.Target, moveRide bool) bool {
	v, ok := rideOf(on)
	if !ok {
		return false
	}
	e := v.rideEntity()
	id, to := behavior.ID(e.UniqueID()), EntityTarget{e: e}
	if !moveRide {
		d, at := e.Dimension(), to.feet()
		RunOnTarget(rider, func(t command.Target) {
			switch t := t.(type) {
			case *Player:
				if t.dead() || !t.Teleport(d, at, t.entity.Rotation()) {
					return
				}
				d.CheckEntityChunks()
			case EntityTarget:
				if !t.Teleport(s, d, at, t.Rotation()) {
					return
				}
				d.CheckEntityChunks()
			}
			s.seatWhenNear(t, id, rideTries)
		})
		return true
	}
	RunOnTarget(rider, func(t command.Target) {
		feet, _, d, ok := TargetPosition(t)
		if !ok {
			return
		}
		RunOnTarget(to, func(on command.Target) {
			if on, ok := on.(EntityTarget); ok && on.Teleport(s, d, feet, on.Rotation()) {
				d.CheckEntityChunks()
			}
		})
		s.seatWhenNear(t, id, rideTries)
	})
	return true
}

// seatWhenNear seats a command's target on the entity with the given ID once both are on one
// region, asked anew each tick for at most tries ticks.
func (s *Host) seatWhenNear(rider command.Target, on behavior.ID, tries int) {
	RunOnTarget(rider, func(t command.Target) {
		var r *world.Region
		switch t := t.(type) {
		case *Player:
			r = t.State().Region
		case EntityTarget:
			r = t.e.Region()
		}
		if r != nil {
			if v, ok := s.entityByID(r, on).(seatOwner); ok && v.rideEntity() != nil {
				StartRiding(t, EntityTarget{e: v.rideEntity()}, false)
				return
			}
		}
		if tries > 0 {
			s.seatWhenNear(t, on, tries-1)
		}
	})
}

// mountMobOn seats the mob on v, off what it rode before; false, and nothing changed, when v
// does not take it. Runs: the region of both.
func (s *Host) mountMobOn(rm *mob.Mob, v seatOwner) bool {
	if o, ok := v.(*Mob); ok {
		return rm.Ride(o.m)
	}
	if !v.riders().CanAdd(rm) {
		return false
	}
	rm.StopRiding()
	return s.seatMob(v, rm)
}

// sit puts the player in a seat of v, whatever the player is doing. False when v has none for
// it. Runs: the player's region, which is v's.
func (p *Player) sit(v seatOwner) bool {
	if o, ok := v.(*Mob); ok {
		if !o.m.AddRider(p, actorOf(p.entity)) {
			return false
		}
	} else if !v.riders().Add(p) {
		return false
	}
	p.vehicle = v
	p.move.fall = 0
	e := v.rideEntity()
	p.s.mounted(e)
	e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), p.uniqueID, protocol.EntityLinkRider)})
	p.showSeat(true)
	return true
}

// mounted plays the sound and posts the game event of something getting on what it now rides, before
// its link is sent.
func (s *Host) mounted(e *world.Entity) {
	s.postEntityGameEvent(e.Region(), gameevent.EntityMount, e.Position(), e.Owner())
	at := e.Position()
	playSound(e.Region(), world.BlockAt(at), soundEvent{name: packet.SoundEventMount, pos: at, extra: -1, entity: EntityTarget{e: e}.entityType(), actor: e.UniqueID()}, nil)
}

// StopRiding takes a command's target off what it rides and lands it beside; false when it
// rode nothing. Runs: the target's region.
func StopRiding(t command.Target) bool {
	switch t := t.(type) {
	case *Player:
		if t.vehicle == nil {
			return false
		}
		t.leaveVehicle()
		return true
	case EntityTarget:
		m, ok := ownerOf(t).(*Mob)
		if !ok || m.m.Vehicle() == behavior.NoID {
			return false
		}
		m.s.mobOff(t.e.Region(), m.m)
		return true
	}
	return false
}

// mobOff takes the mob off what it rides and lands it beside. A mob or player that carries it
// lands it itself; a boat or minecart lands it here. Runs: r, the region of both.
func (s *Host) mobOff(r *world.Region, rm *mob.Mob) {
	v, ok := s.entityByID(r, rm.Vehicle()).(seatOwner)
	seat := mglVec(rm.Body().Pos)
	rm.GetOff()
	if !ok {
		return
	}
	if _, isMob := v.(*Mob); isMob {
		return
	}
	e := v.rideEntity()
	if o, isMob := s.entityByID(r, rm.ID()).(*Mob); isMob {
		o.putOff = e.UniqueID()
	}
	rm.Teleport(vec(ride.Exit(rideBlocks{s, s.reg.Blocks, r}, rm.RideBody(), e.Position(), v.rideMoved(), seat, v.rideTop())))
}

// EvictRiders takes everyone off a command's target, last first; false when nobody rode it.
// Runs: the target's region.
func (s *Host) EvictRiders(t command.Target) bool {
	if p, ok := t.(*Player); ok {
		if p.shoulder.seats == nil || len(p.shoulder.seats.Riders()) == 0 {
			return false
		}
		for _, r := range slices.Backward(slices.Clone(p.shoulder.seats.Riders())) {
			if rm, isMob := r.(*mob.Mob); isMob {
				rm.GetOff()
			}
		}
		return true
	}
	v, ok := rideOf(t)
	if !ok || len(v.riders().Riders()) == 0 {
		return false
	}
	for _, r := range slices.Backward(slices.Clone(v.riders().Riders())) {
		switch r := r.(type) {
		case *Player:
			letOff(v, r)
		case *mob.Mob:
			s.mobOff(v.rideEntity().Region(), r)
		}
	}
	return true
}

// SummonAt adds what /ride summons where t is, named name when it is not empty, on t's region
// at once so it can be ridden or ride in the same tick. False when it cannot be made there. A
// projectile, a fang or an actor of its own (see summonActors) is added too, but its target can neither ride nor be ridden. Runs: t's
// region.
func (s *Host) SummonAt(t command.Target, typ, event, name string) (command.Target, bool) {
	var r *world.Region
	var pos mgl32.Vec3
	var yaw float32
	switch t := t.(type) {
	case *Player:
		st := t.State()
		r, pos, yaw = st.Region, st.Position, st.Rotation.Yaw
	case EntityTarget:
		if t.seen != nil {
			return nil, false
		}
		r, pos, yaw = t.e.Region(), t.e.Position(), t.e.Rotation().Yaw
	}
	if r == nil {
		return nil, false
	}
	if conf, placed, ok := s.summonedVehicle(typ, pos, yaw, event); ok {
		e, added := r.AddEntityNow(conf)
		if !added {
			return nil, false
		}
		placed(e)
		return EntityTarget{e: e}, true
	}
	if summonActors[typ] != nil || !s.CanSpawnMob(typ) {
		return EntityTarget{}, s.Summon(r, typ, pos, yaw, event, name)
	}
	o, ok := s.newMob(presentMob(typ), pos, yaw, summonMethod(event), event)
	if !ok {
		return nil, false
	}
	// Its components are read now, so seats can test its size and families.
	o.m.Ready(r)
	if name != "" {
		o.m.SummonNamed(name)
	}
	if !o.spawnNow(r, SpawnCommand) {
		return nil, false
	}
	return EntityTarget{e: o.entity}, true
}

// summonMethod is how a summoned mob's definition starts: with the event given, if any, in
// place of minecraft:entity_spawned.
func summonMethod(event string) definition.InitMethod {
	if event != "" {
		return definition.InitEvent
	}
	return definition.InitSpawned
}

// isVehicle reports an entity type that summonedVehicle makes.
func isVehicle(typ string) bool {
	return mob.IsBoat(typ) || cartSpecs[typ] != nil
}

// summonedVehicle makes the boat or minecart of a type, not in the world yet: conf adds it there with
// a cart's box, or a boat's position, at feet, and placed is then told its entity. Of the events of a boat
// only sink does anything. It has no name: only a mob takes the one /summon gives. False for any other
// type.
func (s *Host) summonedVehicle(typ string, feet mgl32.Vec3, yaw float32, event string) (conf world.EntityConfig, placed func(e *world.Entity), ok bool) {
	if !isVehicle(typ) {
		return world.EntityConfig{}, nil, false
	}
	id, rid, rot := s.newUniqueID(), s.runtimeIDs.Add(1), world.Rotation{Yaw: yaw, HeadYaw: yaw}
	if m := s.newCart(typ); m != nil {
		return m.config(id, rid, feet.Add(mgl32.Vec3{0, vehicle.CartOffset, 0}), rot), func(e *world.Entity) {
			m.entity = e
			if event == eventPrime {
				m.light(CartTNTFuse)
			}
		}, true
	}
	b := s.newBoat(0, typ == entityname.ChestBoat)
	if event == boatSinkEvent {
		b.motion.Columns.NoFloat, b.motion.Columns.NoRide = true, true
	}
	b.enters = true
	// BDS puts a summoned boat by its middle, a cart by its feet.
	return b.config(id, rid, feet, rot), func(e *world.Entity) { b.entity = e }, true
}
