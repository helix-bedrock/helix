package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Boats and minecarts taking mobs on board, as BDS's pull_in_entities does: a mob that
// touches the vehicle gets a free seat when it is a mob (never a player, an item or another
// vehicle), narrower than passenger_max_width, not riding anything and not leashed. It
// stays until the vehicle breaks, it dies or a command takes it off; then the same vehicle
// takes it again only once it has moved clear and come back.

// pullReach is how far BDS grows a box sideways when it looks for what touches it.
const pullReach = 0.2

// pullSearch is how far around the vehicle's box mobs are looked for: wide enough for the
// widest mob that still fits a seat.
const pullSearch = 2

// carryMobs is a boat's or minecart's tick for mobs: those on it that are gone or dead
// leave their seats, the rest are put in them, and a mob touching the vehicle's box lo..hi
// is pulled in while a seat is free. away are the riders of the vehicle's save whose seats
// are kept: a mob among them gets back on once it is there. Region tick of the vehicle.
func (s *Host) carryMobs(v seatOwner, lo, hi mgl32.Vec3, away *[]int64) {
	seats := v.riders()
	e := v.rideEntity()
	if seats == nil || e == nil {
		return
	}
	r := e.Region()
	if r == nil {
		return
	}
	all := seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		rm, ok := all[i].(*mob.Mob)
		if !ok {
			continue
		}
		o, isMob := s.entityByID(r, rm.ID()).(*Mob)
		switch {
		case !isMob || o.gone:
			seats.Remove(rm)
			e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), rm.RideID(), protocol.EntityLinkRemove)})
		case rm.Dead() || rm.Vehicle() != behavior.ID(e.UniqueID()):
			seats.Remove(rm)
			e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), rm.RideID(), protocol.EntityLinkRemove)})
			if rm.Vehicle() == behavior.ID(e.UniqueID()) {
				rm.StopRiding()
			}
		}
	}
	for i := len(*away) - 1; i >= 0; i-- {
		o, isMob := s.entityByID(r, behavior.ID((*away)[i])).(*Mob)
		if !isMob || o.gone || o.m == nil || o.m.Dead() || o.m.Vehicle() != behavior.NoID {
			continue
		}
		*away = append((*away)[:i], (*away)[i+1:]...)
		s.seatMob(v, o.m)
	}
	rules := seats.Rules()
	if rules.PullIn && len(seats.Riders())+len(*away) < rules.SeatCount {
		s.pullInMob(v, lo, hi)
	}
	at, yaw := e.Position(), e.Rotation().Yaw
	for _, rr := range seats.Riders() {
		if rm, ok := rr.(*mob.Mob); ok {
			seat := seats.Data(rm)
			rm.SetSeat(seat)
			rm.SeatedAt(vec(ride.Position(at, yaw, seat.Offset)))
		}
	}
}

// pullInMob seats the first mob that touches the vehicle's box and may be pulled in.
func (s *Host) pullInMob(v seatOwner, lo, hi mgl32.Vec3) {
	seats := v.riders()
	e := v.rideEntity()
	r := e.Region()
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, lo[0]-pullSearch, lo[2]-pullSearch, hi[0]+pullSearch, hi[2]+pullSearch)
	for _, o := range sc.list {
		om, ok := o.Owner().(*Mob)
		if !ok || om.gone || om.m == nil || om.m.Dead() {
			continue
		}
		rm := om.m
		if rm.Vehicle() != behavior.NoID || rm.Flag(behavior.FlagLeashed) || !seats.Fits(rm) || !seats.CanAdd(rm) {
			continue
		}
		b := rm.Box()
		if b.Min.X-pullReach >= hi[0] || b.Max.X+pullReach <= lo[0] || b.Min.Y >= hi[1] || b.Max.Y <= lo[1] ||
			b.Min.Z-pullReach >= hi[2] || b.Max.Z+pullReach <= lo[2] {
			if om.putOff == e.UniqueID() {
				om.putOff = 0
			}
			continue
		}
		if om.putOff == e.UniqueID() {
			continue
		}
		if s.seatMob(v, rm) {
			return
		}
	}
}

// seatMob gives the mob a seat on the vehicle and tells the clients who rides it.
func (s *Host) seatMob(v seatOwner, rm *mob.Mob) bool {
	seats := v.riders()
	e := v.rideEntity()
	if !seats.Add(rm) {
		return false
	}
	if !rm.RideVehicle(behavior.ID(e.UniqueID())) {
		seats.Remove(rm)
		return false
	}
	for i, rr := range seats.Riders() {
		e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), rr.RideID(), ride.LinkKind(i))})
	}
	return true
}
