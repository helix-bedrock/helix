package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/protocol/packet"
)

// The bat's own rules, as BDS 1.26.60's Bat class: it spawns resting, hangs under a solid
// block, wakes for a player near it, a hit or the block going, and flies with its rise and
// fall slowed. Its flight itself is the float_wander goal and navigation.float.

// The bat's numbers.
const (
	batRestOdds   = 100 // one in how many ticks a flying bat under a block starts to rest
	batTurnOdds   = 200 // one in how many ticks a resting bat turns its head
	batWakeSq     = 16  // a player closer than this, squared, wakes it
	batRiseKept   = 0.6 // the share of its vertical velocity a flying bat keeps each tick
	batFullTurn   = 360
	flierInterval = 6 // the ambient sound interval of the small fliers
)

// FlierAmbientInterval is the ambient sound interval of a mob type that has its own, which
// minecraft:ambient_sound_interval replaces.
func FlierAmbientInterval(typ string) (float32, bool) {
	v := classOf(typ).ambientInterval
	return v, v > 0
}

// startBat puts a new bat to rest.
func (m *Mob) startBat(definition.InitMethod) {
	m.flags.Set(behavior.FlagResting, true)
	m.wasResting = true
}

// batTick is a bat's step before it moves: a resting one hangs still from the block above,
// a flying one slows its rise and fall and is heard taking off.
func (m *Mob) batTick() {
	was := m.wasResting
	m.wasResting = m.flags.Has(behavior.FlagResting)
	b := &m.body
	if m.wasResting {
		b.Vel = behavior.Vec3{}
		b.Pos.Y = float32(floor32(b.Pos.Y)) + 1 - b.Height
		b.Box = boxAt(b.Pos, b.Width, b.Height)
		return
	}
	b.Vel.Y *= batRiseKept
	if was {
		m.PlaySoundAt(soundTakeoff, m.Pos())
	}
}

// batThink is a bat's AI step: whether it rests or flies.
func (m *Mob) batThink() {
	if m.noAITick || m.Dead() {
		return
	}
	if !m.flags.Has(behavior.FlagResting) {
		if m.v.rnd.NextInt(batRestOdds) == 0 && m.underBlock() {
			m.SetFlag(behavior.FlagResting, true)
		}
		return
	}
	if !m.underBlock() {
		m.SetFlag(behavior.FlagResting, false)
		return
	}
	if m.v.rnd.NextInt(batTurnOdds) == 0 {
		m.headYaw = m.v.rnd.NextFloat() * batFullTurn
	}
	if m.playerWithin(batWakeSq) {
		m.SetFlag(behavior.FlagResting, false)
	}
}

// underBlock reports a solid, motion-blocking block in the cell above the bat's feet.
func (m *Mob) underBlock() bool {
	p := m.body.Pos
	in := m.v.blocks.Path(m.v.block(path.Pos{X: floor32(p.X), Y: floor32(p.Y) + 1, Z: floor32(p.Z)}, 0))
	return in.Solid && in.SolidBlocking
}

// playerWithin reports a player, spectators apart, closer than the squared distance.
func (m *Mob) playerWithin(distSq float32) bool {
	if m.v.r == nil {
		return false
	}
	m.pushNear = m.rt.Env.Players(m.v.r, m.pushNear[:0])
	found := false
	for _, a := range m.pushNear {
		q := a.Pos()
		dx, dy, dz := q.X-m.body.Pos.X, q.Y-m.body.Pos.Y, q.Z-m.body.Pos.Z
		if a.Interacts() && dx*dx+dy*dy+dz*dz < distSq {
			found = true
			break
		}
	}
	m.dropNear()
	return found
}

// batHurt wakes a resting bat.
func (m *Mob) batHurt(int, float32, behavior.Actor) (stop bool) {
	m.SetFlag(behavior.FlagResting, false)
	return false
}

// The level sound events played here, by number.
var (
	// soundTakeoff is the takeoff sound.
	soundTakeoff = soundNumber(packet.SoundEventTakeoff)
)
