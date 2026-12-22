package commands

import (
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
)

// /ride as BDS 1.26.70 has it: messages and order checked on the running server. A rider that
// already rides what it is told to, one with nothing to get off and a ride with nobody on it
// are passed over without a word. BDS lets boats and minecarts ride too; Helix seats only
// players and mobs, and answers that the others failed.

var rideSpec = command.Spec{
	Name: "ride", Description: "commands.ride.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{rideStart{}, rideStop{}, rideEvict{}, rideSummonRider{}, rideSummonRide{}},
}

// teleportRules is which of the two goes to the other when a rider gets on.
type teleportRules string

// Of the two teleport rules, teleport_rider is the default.
const teleportRide teleportRules = "teleport_ride"

// Type is the enum's name in BDS.
func (teleportRules) Type() string { return "TeleportRules" }

// Options are the rules, in BDS's order.
func (teleportRules) Options(command.Source) []string {
	return []string{"teleport_rider", "teleport_ride"}
}

// fillType is what /ride start_riding does with more riders than seats.
type fillType string

// Of the two fill types, until_full is the default.
const fillIfGroupFits fillType = "if_group_fits"

// Type is the enum's name in BDS.
func (fillType) Type() string { return "FillType" }

// Options are the fill types, in BDS's order.
func (fillType) Options(command.Source) []string { return []string{"until_full", "if_group_fits"} }

// rideRules is which targets of /ride summon_ride keep what they ride.
type rideRules string

// The ride rules; with none given every target gets a new ride.
const (
	rideReassign rideRules = "reassign_rides"
	rideSkip     rideRules = "skip_riders"
	rideNoChange rideRules = "no_ride_change"
)

// Type is the enum's name in BDS.
func (rideRules) Type() string { return "RideRules" }

// Options are the ride rules, in BDS's order.
func (rideRules) Options(command.Source) []string {
	return []string{string(rideNoChange), string(rideReassign), string(rideSkip)}
}

// rideStart is /ride <riders> start_riding <ride> [teleportRules] [howToFill].
type rideStart struct {
	Riders        command.Targets
	Mode          command.Literal `cmd:"start_riding"`
	Ride          command.Targets
	TeleportRules command.Optional[teleportRules]
	HowToFill     command.Optional[fillType]
}

// rideStop is /ride <riders> stop_riding.
type rideStop struct {
	Riders command.Targets
	Mode   command.Literal `cmd:"stop_riding"`
}

// rideEvict is /ride <rides> evict_riders.
type rideEvict struct {
	Rides command.Targets
	Mode  command.Literal `cmd:"evict_riders"`
}

// rideSummonRider is /ride <rides> summon_rider <entityType> [spawnEvent] [nameTag].
type rideSummonRider struct {
	Rides      command.Targets
	Mode       command.Literal `cmd:"summon_rider"`
	EntityType command.EntityType
	SpawnEvent command.Optional[string]
	NameTag    command.Optional[string]
}

// rideSummonRide is /ride <riders> summon_ride <entityType> [rideRules] [spawnEvent] [nameTag].
type rideSummonRide struct {
	Riders     command.Targets
	Mode       command.Literal `cmd:"summon_ride"`
	EntityType command.EntityType
	RideRules  command.Optional[rideRules]
	SpawnEvent command.Optional[string]
	NameTag    command.Optional[string]
}

// rideNames are the targets a /ride line names.
type rideNames []string

// tell adds the line for the targets, if there are any.
func (n rideNames) tell(out *command.Output, key string, ok bool) {
	if len(n) > 0 {
		verdict{key: key, ok: ok}.tell(out, n)
	}
}

// Run seats the riders on the ride in turn until it is full.
func (c rideStart) Run(_ command.Source, out *command.Output) {
	riders := c.Riders.List
	switch {
	case len(riders) == 0 || len(c.Ride.List) == 0:
		out.Fail(keyNoTarget)
		return
	case len(c.Ride.List) > 1:
		out.Fail("commands.ride.startRiding.tooManyRides")
		return
	}
	move := c.TeleportRules.Value == teleportRide
	if move && len(riders) > 1 {
		out.Fail("commands.ride.startRiding.tooManyRiders")
		return
	}
	on := c.Ride.List[0]
	seats, taken, ok := player.TargetSeats(on)
	switch {
	case !ok:
		out.Fail("commands.ride.startRiding.notRideable")
		return
	case taken >= seats:
		out.Fail("commands.ride.startRiding.rideFull")
		return
	case c.HowToFill.Value == fillIfGroupFits && seats < len(riders):
		out.Fail("commands.ride.startRiding.groupDoesntFit")
		return
	}
	var seated, failed rideNames
	full := false
	for _, r := range riders {
		if r == on || rides(r, on) {
			continue
		}
		if _, taken, _ = player.TargetSeats(on); taken >= seats {
			full = true
			break
		}
		if player.StartRiding(r, on, move) {
			seated = append(seated, r.Name())
		} else {
			failed = append(failed, r.Name())
		}
	}
	seated.tell(out, "commands.ride.startRiding.success", true)
	failed.tell(out, "commands.ride.startRiding.failure", false)
	if full {
		out.Fail("commands.ride.startRiding.rideFullRidersLeft")
	}
}

// rides reports whether the rider sits on the ride already.
func rides(rider, on command.Target) bool {
	id, ok := player.TargetVehicle(rider)
	if !ok {
		return false
	}
	switch t := on.(type) {
	case *player.Player:
		return t.RideID() == id
	case player.EntityTarget:
		return t.Entity().UniqueID() == id
	}
	return false
}

// eachDone runs fn on every target and names those it reports true for. A player on another
// region runs there at its next tick and is named.
func eachDone(src command.Source, targets []command.Target, fn func(t command.Target) bool) rideNames {
	var done rideNames
	for _, t := range targets {
		if p, ok := t.(*player.Player); ok && p.State().Region != player.SourceRegion(src) {
			p.Run(func(p *player.Player) { fn(p) })
			done = append(done, p.Name())
			continue
		}
		if fn(t) {
			done = append(done, t.Name())
		}
	}
	return done
}

// Run takes the riders off what they ride; nothing is told when none rode.
func (c rideStop) Run(src command.Source, out *command.Output) {
	eachDone(src, c.Riders.List, player.StopRiding).tell(out, "commands.ride.stopRiding.success", true)
}

// Run takes everyone off the rides; nothing is told when nobody rode them.
func (c rideEvict) Run(src command.Source, out *command.Output) {
	h, ok := player.SourceHost(src)
	if !ok {
		out.Fail(keyNoTarget)
		return
	}
	eachDone(src, c.Rides.List, h.EvictRiders).tell(out, "commands.ride.evictRiders.success", true)
}

// summonable is the host and full name of an entity type /ride can summon; false, after the
// failure is told, when it cannot be.
func summonable(src command.Source, out *command.Output, typ command.EntityType) (*player.Host, string, bool) {
	name := string(typ)
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	h, ok := player.SourceHost(src)
	if !ok || !h.CanSummon(name) {
		out.Fail("commands.summon.failed")
		return nil, "", false
	}
	return h, name, true
}

// Run summons a rider for each ride. The answers name the rides.
func (c rideSummonRider) Run(src command.Source, out *command.Output) {
	h, typ, ok := summonable(src, out, c.EntityType)
	if !ok {
		return
	}
	var done, failed, full, none rideNames
	for _, t := range c.Rides.List {
		name := t.Name()
		seats, taken, rideable := player.TargetSeats(t)
		if !rideable {
			none = append(none, name)
			continue
		}
		if taken >= seats {
			full = append(full, name)
			continue
		}
		rider, made := h.SummonAt(t, typ, c.SpawnEvent.Value, c.NameTag.Value)
		switch {
		case !made:
			out.Fail("commands.summon.failed")
			return
		case player.StartRiding(rider, t, false):
			done = append(done, name)
		default:
			failed = append(failed, name)
		}
	}
	done.tell(out, "commands.ride.summonRider.success", true)
	failed.tell(out, "commands.ride.summonRider.failed", false)
	full.tell(out, "commands.ride.summonRider.fullRides", false)
	none.tell(out, "commands.ride.summonRider.ridesWithNoRideableComp", false)
}

// kept reports whether the rules leave a target as it is: skip_riders one that rides,
// no_ride_change also one that is ridden.
func (r rideRules) kept(t command.Target) bool {
	_, riding := player.TargetVehicle(t)
	switch r {
	case rideSkip:
		return riding
	case rideNoChange:
		_, taken, _ := player.TargetSeats(t)
		return riding || taken > 0
	}
	return false
}

// Run summons a ride for each rider.
func (c rideSummonRide) Run(src command.Source, out *command.Output) {
	h, typ, ok := summonable(src, out, c.EntityType)
	if !ok {
		return
	}
	var done, failed, kept rideNames
	for _, t := range c.Riders.List {
		if c.RideRules.Value.kept(t) {
			kept = append(kept, t.Name())
			continue
		}
		on, made := h.SummonAt(t, typ, c.SpawnEvent.Value, c.NameTag.Value)
		if !made {
			out.Fail("commands.summon.failed")
			return
		}
		if _, _, rideable := player.TargetSeats(on); !rideable {
			out.Fail("commands.ride.summonRide.notRideable")
			return
		}
		if player.StartRiding(t, on, false) {
			done = append(done, t.Name())
		} else {
			failed = append(failed, t.Name())
		}
	}
	done.tell(out, "commands.ride.summonRide.success", true)
	failed.tell(out, "commands.ride.summonRide.failed", false)
	kept.tell(out, "commands.ride.summonRide.skipped", true)
}
