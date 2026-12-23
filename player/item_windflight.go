package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

const (
	// windFlightHeight is how many blocks above its start a wind flight must get for the
	// achievement.
	windFlightHeight = 7
	// windFlightTicks is how many ticks a wind flight lasts at least, unless the player lands
	// higher than it began, swims or is teleported.
	windFlightTicks = 40
	// windFlightEps is the smallest height that counts as above the start, or as a movement up.
	windFlightEps = 1.1920929e-07
)

// windFlight is a player's flight after wind threw it up, from the hit until it ends, matching
// BDS. It decides the achievement for getting high with a wind charge, given when the flight ends.
type windFlight struct {
	// active is if there is a flight, reached if it got windFlightHeight above its start.
	active, reached bool
	// start is the height of the player's eyes when it began.
	start float32
	// ticks is how many ticks it lasts.
	ticks int32
}

// windFlightEnd is what a tick found that can end a wind flight.
type windFlightEnd struct {
	// from and to are the height of the player's eyes before and after the tick's movement.
	from, to float32
	// onGround is if the player stands, swimming if it swims, moved if it was teleported.
	onGround, swimming, moved bool
	// floating is if levitation, a climb or a glide carries the player, riding if a mount does,
	// inLiquid if it is in water or lava.
	floating, riding, inLiquid bool
}

// launch is wind throwing the player, whose eyes are at height y: a flight begins, or the running
// one counts from here again without losing what it reached.
func (w *windFlight) launch(y float32) {
	if !w.active {
		*w = windFlight{active: true}
	}
	w.start, w.ticks = y, 0
}

// smash is the player, its eyes at height y, smashing something with a mace: a flight begins, or
// the running one counts from here if that is lower.
func (w *windFlight) smash(y float32) {
	if !w.active {
		*w = windFlight{active: true, start: y}
	}
	w.start = min(w.start, y)
}

// step counts a tick of the flight. It reports whether the flight ended in it and had got high
// enough for the achievement.
func (w *windFlight) step(e windFlightEnd) bool {
	if !w.active {
		return false
	}
	if e.from-w.start >= windFlightHeight {
		w.reached = true
	}
	w.ticks++
	dy := e.to - e.from
	if !e.swimming && !e.moved && (!e.onGround || e.to-windFlightEps <= w.start) {
		slowed := e.floating || e.riding || e.onGround && dy <= 0 || e.inLiquid && dy < windFlightEps
		if !slowed || w.ticks <= windFlightTicks {
			return false
		}
	}
	w.active = false
	return w.reached
}

// tickWindFlight runs a tick of the player's wind flight with its movement m, and awards it when it
// ends high enough. Runs: the player's region.
func (p *Player) tickWindFlight(r *world.Region, m *MoveInfo) {
	if !p.move.wind.active {
		return
	}
	_, levitating := p.Effect(EffectLevitation)
	if p.move.wind.step(windFlightEnd{
		from: m.From[1], to: m.To[1], onGround: m.OnGround, swimming: p.Moving(MoveSwimming),
		floating: levitating || m.Climbing || p.Moving(MoveGliding), riding: p.vehicle != nil,
		inLiquid: m.InWater || p.lavaAtFeet(r),
	}) {
		p.awardAchievement(protocol.AchievementWhoNeedsRockets)
	}
}

// lavaAtFeet reports whether the block at the player's feet is lava. Runs: the player's region.
func (p *Player) lavaAtFeet(r *world.Region) bool {
	b, ok := r.Block(world.BlockAt(p.feet()), 0)
	return ok && p.s.lavaBlock(b)
}
