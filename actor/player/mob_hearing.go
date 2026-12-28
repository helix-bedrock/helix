package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/vibration"
	"github.com/helix-bedrock/helix/world"
)

// Mobs that hear vibrations (the warden, and the allay note blocks), as BDS: a vibration takes a tick a block to the mob's
// head, and the mob gets angry at who made it (mob.Mob.HeardNoise).

// noiseDelay is how long after a vibration the mob took up it hears no other, in ticks.
const noiseDelay = 40

// mobEars are a hearing mob's vibration listener.
type mobEars struct {
	l vibration.Listener
	// next is the tick from which it takes up another vibration.
	next int64
}

// hearing is the mob's EntityConfig.Hear, nil for a mob that hears nothing.
func (o *Mob) hearing() func(*world.Region, world.GameEvent) {
	if !o.m.HearsNoise() && !o.m.HearsNotes() {
		return nil
	}
	o.ears = &mobEars{}
	return o.hear
}

// ear is where the mob hears.
func (o *Mob) ear() mgl32.Vec3 { return mglVec(o.m.Head()) }

// hear offers the mob a game event near it. The wait starts with every event it would listen
// to, one that wool hides too. Runs: owner.
func (o *Mob) hear(r *world.Region, ev world.GameEvent) {
	now := r.CurrentTick()
	if o.gone || o.m.Dead() || o.ears.l.Busy() || now < o.ears.next || !o.noise(ev) {
		return
	}
	ear := o.ear()
	if !world.GameEventInReach(ear, ev.Pos) {
		return
	}
	o.ears.next = now + noiseDelay
	at := world.BlockAt(ear)
	if o.s.vibrationOccluded(r, world.BlockAt(ev.Pos), at) {
		return
	}
	o.ears.l.Consider(r, at, ev)
}

// noise reports an event that mobs listen to: every vibration but wing beats, and a shrieker's
// shriek; an allay only note blocks. What it made itself, or what one it would never suspect made, is none.
func (o *Mob) noise(ev world.GameEvent) bool {
	id := gameevent.ID(ev.ID)
	if o.m.HearsNotes() {
		return id == gameevent.NoteBlockPlay
	}
	if id == gameevent.Flap || id != gameevent.Shriek && id.Flags()&gameevent.Heard == 0 {
		return false
	}
	by := noiseMaker(ev.Source)
	return by == behavior.NoID || by != o.m.ID() && o.m.CanSuspect(by)
}

// noiseMaker is the player or mob that caused a game event, behavior.NoID for none and for a
// projectile, which nothing gets angry at.
func noiseMaker(src any) behavior.ID {
	switch v := src.(type) {
	case *Player:
		return behavior.ID(v.uniqueID)
	case *Mob:
		return v.m.ID()
	}
	return behavior.NoID
}

// tick moves the vibration on its way along, and tells the mob once it is there.
func (e *mobEars) tick(o *Mob, r *world.Region) {
	if e == nil || o.m.Dead() {
		return
	}
	e.l.Tick(r, world.BlockAt(o.ear()), func(v vibration.Vibration) {
		if o.m.HearsNotes() {
			o.m.HeardNote(goalPos(v.From), uint64(max(r.CurrentTick(), 0))) //nolint:gosec // clamped
			return
		}
		o.entity.Send(actorEvent(o.entity.RuntimeID(), packet.ActorEventVibrationDetected))
		n := mob.Noise{From: goalPos(v.From), Maker: noiseMaker(v.By), Shooter: behavior.NoID}
		if t, ok := v.By.(*Projectile); ok {
			n.Shooter = t.shotBy()
		}
		o.m.HeardNoise(n)
	})
}

// goalPos is a block position as the mobs' goals have it.
func goalPos(p cube.Pos) behavior.Pos {
	return behavior.Pos{X: int32(p[0]), Y: int32(p[1]), Z: int32(p[2])} //nolint:gosec // world coordinates fit
}
