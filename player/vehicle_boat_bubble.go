package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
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
	// boatSinkTicks is above_bubble_column_down's timer: 3 seconds.
	boatSinkTicks = 60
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
	// boatDragDown is the column groups' drag_down_on_buoyancy_removed: taken off the
	// boat's up speed once when sink takes the buoyancy away.
	boatDragDown = 0.7
)

// boatColumnBuoyancyData is the buoyant component of above_bubble_column_down and _up as BDS
// hands it to clients in actor data 121: no waves, and drag_down_on_buoyancy_removed 0.7.
// The two keys the groups leave out keep the component's defaults, the floating group's
// numbers.
var boatColumnBuoyancyData = `{"apply_gravity":true,"base_buoyancy":1.0,"big_wave_probability":0.029999999329447746,` +
	`"big_wave_speed":10.0,"can_auto_step_from_liquid":false,"drag_down_on_buoyancy_removed":0.69999998807907104,` +
	`"liquid_blocks":["minecraft:water","minecraft:flowing_water"],"movement_type":"none"}` + newline

// boatGroups are the boat's component groups the bubble columns change. The zero value is
// a new boat's: floating and rideable.
type boatGroups struct {
	// inDown and inUp are the two inside_block_notifier entries: whether the box touched a
	// down or an up column on the last tick.
	inDown, inUp bool
	// down and up are whether above_bubble_column_down or _up is on.
	down, up bool
	// sinkTicks counts the down group's timer to sink, in ticks; 0 when not running.
	sinkTicks int32
	// noFloat is whether the floating group (buoyant with waves) is off.
	noFloat bool
	// noRide is whether sink took the rideable away; exiting the column gives it back.
	noRide bool
}

// outOfControl reports whether a column group is on: the boat's out_of_control flag.
func (g *boatGroups) outOfControl() bool { return g.down || g.up }

// buoyant reports whether the boat has a buoyant component, and whether it is the waves one.
func (g *boatGroups) buoyant() (has, waves bool) {
	if g.outOfControl() {
		return true, false
	}
	return !g.noFloat, !g.noFloat
}

// bubbleColumns is the boat's inside_block_notifier and its above column hook, run once a
// tick after its move. Region tick.
func (b *Boat) bubbleColumns(r *world.Region, e *world.Entity) {
	pos := e.Position()
	lo, hi := boatBox(pos)
	shrink := mgl32.Vec3{shape.InsideShrink, shape.InsideShrink, shape.InsideShrink}
	from, to := world.BlockAt(lo.Add(shrink)), world.BlockAt(hi.Sub(shrink))
	air := b.s.reg.Blocks.Air()
	inDown, inUp, tops := false, false, 0
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				block, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				down, ok := b.s.shapes().BubbleColumn(block)
				if !ok {
					continue
				}
				inDown, inUp = inDown || down, inUp || !down
				if above, _ := r.Block(cube.Pos{x, y + 1, z}, 0); above == air {
					tops++
				}
			}
		}
	}
	g := &b.groups
	was := g.outOfControl()
	wasFloat := g.noFloat
	// The notifier's entries in boat.json's order: down, then up.
	if inDown != g.inDown {
		g.inDown = inDown
		b.columnEvent(inDown, true)
	}
	if inUp != g.inUp {
		g.inUp = inUp
		b.columnEvent(inUp, false)
	}
	if g.sinkDue() {
		b.sink()
	}
	if was != g.outOfControl() || wasFloat != g.noFloat {
		b.sendGroups(e)
	}
	if g.outOfControl() {
		for range tops {
			b.splash(r, pos)
		}
	}
}

// sinkDue counts the down group's timer a tick and reports whether it ran out: time to sink.
func (g *boatGroups) sinkDue() bool {
	if g.sinkTicks <= 0 {
		return false
	}
	g.sinkTicks--
	return g.sinkTicks == 0
}

// columnEvent is entered_bubble_column_down or _up when entered, else exited_bubble_column.
func (b *Boat) columnEvent(entered, down bool) {
	g := &b.groups
	if !entered {
		g.down, g.up, g.sinkTicks = false, false, 0
		g.noFloat, g.noRide = false, false
		return
	}
	g.noFloat = true
	if !down {
		g.up = true
		return
	}
	if !g.down {
		g.down, g.sinkTicks = true, boatSinkTicks
	}
}

// sink is the sink event: floating, rideable and both column groups go, and its riders,
// and seats kept for riders who left the game, with the rideable.
func (b *Boat) sink() {
	g := &b.groups
	g.down, g.up, g.sinkTicks = false, false, 0
	g.noFloat, g.noRide = true, true
	// The column group's buoyant goes: its drag_down_on_buoyancy_removed, once.
	b.motion.vel[1] -= boatDragDown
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
	if b.groups.outOfControl() {
		f |= 1 << (protocol.EntityDataFlagOutOfControl - 64)
	}
	return f
}

// buoyancyData is the boat's buoyant component as actor data 121, false when it has none
// (sunk): then it is the empty string BDS sets on removal, and a spawn sends nothing.
func (b *Boat) buoyancyData() (string, bool) {
	has, waves := b.groups.buoyant()
	switch {
	case !has:
		return "", false
	case waves:
		return boatBuoyancyData, true
	}
	return boatColumnBuoyancyData, true
}
