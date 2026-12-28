package vehicle

import "github.com/helix-bedrock/entity/definition"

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
	// GroupFloating is buoyant with movement_type waves, the base's own buoyancy.
	GroupFloating = "minecraft:floating"
	// GroupColumnDown is buoyant with movement_type none, out_of_control and the
	// 3 second timer to sink.
	GroupColumnDown = "minecraft:above_bubble_column_down"
	// GroupColumnUp is buoyant with movement_type none and out_of_control.
	GroupColumnUp = "minecraft:above_bubble_column_up"
	// GroupRideDefault is the rideable of every boat but the raft.
	GroupRideDefault = "minecraft:can_ride_default"
	// GroupRideBamboo is the raft's rideable.
	GroupRideBamboo = "minecraft:can_ride_bamboo"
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
	case GroupFloating:
		p.buoyant, p.waves = added, added
	case GroupColumnDown, GroupColumnUp:
		p.buoyant, p.waves, p.outOfControl = added, false, added
		if group == GroupColumnDown {
			p.timer = added
		}
	case GroupRideDefault, GroupRideBamboo:
		p.rideable = added
	}
}

// GroupsFrom replays a saved stack, without its base, into the boat's groups. A column group comes
// back on with the boat not yet inside a column, as BDS's notifier starts; the down group's timer
// starts over (its saved time is not read).
func GroupsFrom(stack []definition.StackEntry) Columns {
	p := boatParts{buoyant: true, waves: true, rideable: true}
	for _, e := range stack {
		p.apply(e.Group, e.Added)
	}
	var g Columns
	switch {
	case p.outOfControl && p.timer:
		g.Down, g.SinkIn = true, SinkTicks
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

// Stack is the group stack of a boat, a raft or not, as BDS saves it after the base: its rideable
// group, and whatever took its buoyancy away or put a column group on. Replayed by [GroupsFrom] it
// gives the same groups back.
func (c *Columns) Stack(raft bool) []definition.StackEntry {
	ride := GroupRideDefault
	if raft {
		ride = GroupRideBamboo
	}
	stack := []definition.StackEntry{{Group: ride, Added: !c.NoRide}}
	if c.NoFloat || c.OutOfControl() {
		stack = append(stack, definition.StackEntry{Group: GroupFloating})
	}
	switch {
	case c.Down:
		stack = append(stack, definition.StackEntry{Group: GroupColumnDown, Added: true})
	case c.Up:
		stack = append(stack, definition.StackEntry{Group: GroupColumnUp, Added: true})
	}
	return stack
}

// BuoyancyWaves is the boat's buoyant component as BDS 1.26.60 hands it to clients in
// actor data 121: JSON with its keys in order, no spaces and a closing newline.
// The client floats a boat it steers, and shows one it does not, by these; without them a boat sinks.
const BuoyancyWaves = `{"apply_gravity":true,"base_buoyancy":1.0,"big_wave_probability":0.029999999329447746,` +
	`"big_wave_speed":10.0,"can_auto_step_from_liquid":false,"drag_down_on_buoyancy_removed":0.0,` +
	`"liquid_blocks":["minecraft:water","minecraft:flowing_water"],"movement_type":"waves"}` + newline

// newline ends the JSON of a component.
const newline = "\n"

// BuoyancyFlat is the buoyant component of above_bubble_column_down and _up as BDS
// hands it to clients in actor data 121: no waves, and drag_down_on_buoyancy_removed 0.7.
// The two keys the groups leave out keep the component's defaults, the floating group's
// numbers.
const BuoyancyFlat = `{"apply_gravity":true,"base_buoyancy":1.0,"big_wave_probability":0.029999999329447746,` +
	`"big_wave_speed":10.0,"can_auto_step_from_liquid":false,"drag_down_on_buoyancy_removed":0.69999998807907104,` +
	`"liquid_blocks":["minecraft:water","minecraft:flowing_water"],"movement_type":"none"}` + newline

// BuoyancyData is the boat's buoyant component as actor data 121, false when it has none
// (sunk): then it is the empty string BDS sets on removal, and a spawn sends nothing.
func (c *Columns) BuoyancyData() (string, bool) {
	has, waves := c.Buoyant()
	switch {
	case !has:
		return "", false
	case waves:
		return BuoyancyWaves, true
	}
	return BuoyancyFlat, true
}
