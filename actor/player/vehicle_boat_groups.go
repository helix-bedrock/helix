package player

import "github.com/helix-bedrock/helix/actor/vehicle"

// A boat's component group stack as BDS saves it under "definitions": the base, written
// "+minecraft:boat" or "+minecraft:chest_boat", then each group added ("+name") or removed
// ("-name") in order. BDS replays the list on load: an added group puts its components on
// (over the base's), and a removed group takes every component type it defines away, even
// one the base components also give. So a boat after boat.json's sink event, which removes
// floating, both can_ride groups and both column groups, has no buoyant and no rideable
// component at all: a "sinking boat". Players make one with /summon boat ~ ~ ~ minecraft:sink
// or a down bubble column, and move it in structures and worlds.

// The boat's component groups, as entities/boat.json and chest_boat.json name them.
const (
	// BoatGroupFloating is buoyant with movement_type waves, the base's own buoyancy.
	BoatGroupFloating = "minecraft:floating"
	// BoatGroupColumnDown is buoyant with movement_type none, out_of_control and the
	// 3 second timer to sink.
	BoatGroupColumnDown = "minecraft:above_bubble_column_down"
	// BoatGroupColumnUp is buoyant with movement_type none and out_of_control.
	BoatGroupColumnUp = "minecraft:above_bubble_column_up"
	// BoatGroupRideDefault is the rideable of every boat but the raft.
	BoatGroupRideDefault = "minecraft:can_ride_default"
	// BoatGroupRideBamboo is the raft's rideable.
	BoatGroupRideBamboo = "minecraft:can_ride_bamboo"
)

const (
	// KeyDefinitions is the saved key of an actor's group stack.
	KeyDefinitions = "definitions"
	// groupAdded stands before the actor's own definition and each group added in that stack, groupRemoved before a
	// group taken off.
	groupAdded   = "+"
	groupRemoved = "-"
)

// boatParts are the boat's components the groups change, as the stack's replay leaves them.
type boatParts struct {
	// buoyant is whether it has a buoyant component; waves whether that is the waves one
	// (base or floating) rather than a column group's flat one.
	buoyant, waves bool
	// outOfControl is whether it has out_of_control.
	outOfControl bool
	// timer is whether it has above_bubble_column_down's timer to sink.
	timer bool
	// rideable is whether it has a rideable component.
	rideable bool
}

// apply puts on (added) or takes off the components of group; groups the boat does not
// have change nothing.
func (p *boatParts) apply(group string, added bool) {
	switch group {
	case BoatGroupFloating:
		p.buoyant, p.waves = added, added
	case BoatGroupColumnDown, BoatGroupColumnUp:
		p.buoyant, p.waves, p.outOfControl = added, false, added
		if group == BoatGroupColumnDown {
			p.timer = added
		}
	case BoatGroupRideDefault, BoatGroupRideBamboo:
		p.rideable = added
	}
}

// BoatGroupsFrom replays a saved "definitions" list into the boat's groups. Anything that is
// not a list of strings, and entries too short to name a group, are skipped, so bad saves
// give a normal boat. A column group comes back on with the boat not yet inside a column,
// as BDS's notifier starts; the down group's timer starts over (its saved time is not read).
func BoatGroupsFrom(saved any) vehicle.Columns {
	defs, _ := saved.([]any)
	p := boatParts{buoyant: true, waves: true, rideable: true}
	for i, d := range defs {
		s, ok := d.(string)
		if !ok || i == 0 || len(s) < 2 {
			continue
		}
		p.apply(s[1:], s[0] == '+')
	}
	var g vehicle.Columns
	switch {
	case p.outOfControl && p.timer:
		g.Down, g.SinkIn = true, vehicle.SinkTicks
	case p.outOfControl:
		g.Up = true
	}
	// A column group's flat buoyancy is what buoyant() gives while out of control; with
	// none, the boat has no buoyancy (a stack that took it away under out_of_control keeps
	// the flat one: Helix's groups have no such state).
	g.NoFloat = g.OutOfControl() || !p.buoyant || !p.waves
	g.NoRide = !p.rideable
	return g
}

// definitions is the boat's group stack as BDS saves it: the base, its rideable group, and
// whatever took its buoyancy away or put a column group on. Replayed by BoatGroupsFrom it
// gives the same groups back.
func (b *Boat) definitions() []any {
	ride := BoatGroupRideDefault
	if b.wood == woodBamboo {
		ride = BoatGroupRideBamboo
	}
	g := &b.motion.Columns
	sign := groupAdded
	if g.NoRide {
		sign = groupRemoved
	}
	defs := []any{groupAdded + b.id(), sign + ride}
	switch {
	case g.Down:
		defs = append(defs, groupRemoved+BoatGroupFloating, groupAdded+BoatGroupColumnDown)
	case g.Up:
		defs = append(defs, groupRemoved+BoatGroupFloating, groupAdded+BoatGroupColumnUp)
	case g.NoFloat:
		defs = append(defs, groupRemoved+BoatGroupFloating)
	}
	return defs
}
