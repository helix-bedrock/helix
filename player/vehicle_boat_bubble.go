package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/server/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// A boat over a bubble column, as entities/boat.json and chest_boat.json run it on BDS
// 1.26.70: inside_block_notifier fires entered_bubble_column_down or _up when the boat's box
// first touches a column of that way, and exited_bubble_column when it no longer does.
// Entering swaps the floating group (waves) for above_bubble_column_down or _up: buoyant with
// movement_type none and out_of_control, which the client shows as the boat rocking and
// stops its paddles. The down group's 3 second timer fires sink, which takes away the
// buoyancy and rideable, so the boat sinks and its riders get off. Exiting brings floating
// and rideable back. While out of control, each column cell at a column's top the boat
// touches throws the splash particle, and 1 in 30 of them the splash sound and game event.
//
// A boat a player steers is the player's client's movement, as everywhere else: the client
// gets the new buoyancy and flag and predicts the boat with them, and Helix takes its place
// as sent, so nothing is corrected.
const (
	// boatSplashOdds is the 1 in n chance of the splash sound for each splash particle.
	boatSplashOdds = 30
	// boatSplashUp is how far above the boat's position the splash particle shows.
	boatSplashUp = 0.7
	// boatSplashPitch and boatSplashPitchSpread give the splash sound's data,
	// 0.8 + 0.4 * a draw in [0, 1), cut to a whole number as the sound's data is.
	boatSplashPitch       = 0.8
	boatSplashPitchSpread = 0.4
	// gameEventSplash is the splash game event's ID (61 is single_item_swap).
	gameEventSplash int32 = 62
)

// boatColumnBuoyancyData is the buoyant component of above_bubble_column_down and _up as BDS
// hands it to clients in actor data 121: no waves, and drag_down_on_buoyancy_removed 0.7.
// The two keys the groups leave out keep the component's defaults, the floating group's
// numbers.
var boatColumnBuoyancyData = `{"apply_gravity":true,"base_buoyancy":1.0,"big_wave_probability":0.029999999329447746,` +
	`"big_wave_speed":10.0,"can_auto_step_from_liquid":false,"drag_down_on_buoyancy_removed":0.69999998807907104,` +
	`"liquid_blocks":["minecraft:water","minecraft:flowing_water"],"movement_type":"none"}` + newline

// bubbleColumns is the boat's inside_block_notifier and its above column hook, run once a
// tick after its move. Region tick.
func (b *Boat) bubbleColumns(r *world.Region, e *world.Entity) {
	pos := e.Position()
	lo, hi := vehicle.BoatBox(pos)
	inDown, inUp, tops := b.s.vehicles().ColumnsIn(r, lo, hi)
	g := &b.motion.Columns
	was := g.OutOfControl()
	wasFloat := g.NoFloat
	g.Touch(inDown, inUp)
	if g.SinkDue() {
		b.sink()
	}
	if was != g.OutOfControl() || wasFloat != g.NoFloat {
		b.sendGroups(e)
	}
	if g.OutOfControl() {
		for range tops {
			b.splash(r, pos)
		}
	}
}

// sink is the sink event: floating, rideable and both column groups go, and its riders,
// and seats kept for riders who left the game, with the rideable.
func (b *Boat) sink() {
	b.motion.Sink()
	letOffAll(b)
	b.awayIDs = b.awayIDs[:0]
}

// splash is BDS's above column hook for an out of control boat at pos: the splash particle
// a little off the boat, and 1 in 30 the splash sound and game event.
func (b *Boat) splash(r *world.Region, pos mgl32.Vec3) {
	r1, r2 := rand.Float32(), rand.Float32() //nolint:gosec // looks only
	r.SpawnParticle(particle.WaterSplash, mgl32.Vec3{pos[0] - r1, pos[1] + boatSplashUp, pos[2] - r2})
	if rand.IntN(boatSplashOdds) != 0 { //nolint:gosec // looks only
		return
	}
	pitch := int32(boatSplashPitch + boatSplashPitchSpread*rand.Float32()) //nolint:gosec // looks only
	playSound(r, world.BlockAt(pos), soundEvent{name: packet.SoundEventSplash, pos: pos, extra: pitch}, nil)
	b.s.postGameEvent(r, gameEventSplash, pos, nil, 0, false)
}

// sendGroups tells viewers the boat's out_of_control flag and buoyancy after a change.
func (b *Boat) sendGroups(e *world.Entity) {
	meta := protocol.EntityMetadata{protocol.EntityDataKeyFlagsTwo: b.flagsTwo()}
	// With the buoyant gone BDS sets the data to the empty string and sends that.
	data, _ := b.buoyancyData()
	meta[protocol.EntityDataKeyBuoyancyData] = data
	e.Send(actorData(e.RuntimeID(), meta))
}

// boatCollidable is the collidable actor flag (is_collidable) in the second flag word.
const boatCollidable = int64(1 << (protocol.EntityDataFlagCollidable - 64))

// flagsTwo is the boat's second actor flag word: collidable (is_collidable) always, so a
// player's client stands on it, and out_of_control while a column group is on.
func (b *Boat) flagsTwo() int64 {
	f := boatCollidable
	if b.motion.Columns.OutOfControl() {
		f |= 1 << (protocol.EntityDataFlagOutOfControl - 64)
	}
	return f
}

// buoyancyData is the boat's buoyant component as actor data 121, false when it has none
// (sunk): then it is the empty string BDS sets on removal, and a spawn sends nothing.
func (b *Boat) buoyancyData() (string, bool) {
	has, waves := b.motion.Columns.Buoyant()
	switch {
	case !has:
		return "", false
	case waves:
		return boatBuoyancyData, true
	}
	return boatColumnBuoyancyData, true
}
