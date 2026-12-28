// Package vibration is a listener for vanilla's game events, as sculk sensors, shriekers and
// wardens have one: it picks one event a tick and lets it travel to the listener. What a
// listener takes up and what it does with it is its owner's. It is alone so that blocks and
// mobs listen with the same code.
//
// A Listener belongs to its owner's region; nothing here is safe for several goroutines.
//
// API: advanced (may change with Minecraft versions).
package vibration

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/world"
)

// The names of a saved listener.
const (
	// Tag is the listener in its owner's data.
	Tag         = "VibrationListener"
	selectorTag = "selector"
	eventTag    = "event"
)

const (
	// secondsPerBlock turns distance into seconds of flight and ticksPerSecond those into ticks.
	secondsPerBlock = 0.05
	ticksPerSecond  = 20
	particleSpeed   = 20
	// sameDistance is how close two distances count as the same.
	sameDistance = 0.005
)

// Vibration is one heard vibration.
type Vibration struct {
	Event gameevent.ID
	// From is the block it came from, Dist how far that is in blocks.
	From cube.Pos
	Dist float32
	// By is what caused it, nil for nothing (world.GameEvent.Source).
	By any
}

// Listener is BDS's VibrationListener with its VibrationSelector: one candidate per tick, the
// nearest (on a tie the higher frequency), sent on the next tick and travelling one tick a block.
type Listener struct {
	// Range is how far it hears, in blocks.
	Range    int32
	cand     Vibration
	hasCand  bool
	candTick int64
	flight   Vibration
	inFlight bool
	ticks    int32
	latest   gameevent.ID
}

// Busy reports a vibration on its way, during which the listener takes no other.
func (l *Listener) Busy() bool { return l.inFlight }

// Latest is the event of the last vibration that arrived, 0 for none.
func (l *Listener) Latest() gameevent.ID { return l.latest }

// Consider offers the listener at pos a game event of this tick.
func (l *Listener) Consider(r *world.Region, pos cube.Pos, ev world.GameEvent) {
	l.offer(r.CurrentTick(), pos, Vibration{Event: gameevent.ID(ev.ID), From: world.BlockAt(ev.Pos), By: ev.Source})
}

// offer makes v, heard at tick now by the listener at pos, the candidate if it beats the one
// there is, matching BDS.
func (l *Listener) offer(now int64, pos cube.Pos, v Vibration) {
	if l.hasCand && l.candTick != now {
		return
	}
	dx, dy, dz := int64(pos[0]-v.From[0]), int64(pos[1]-v.From[1]), int64(pos[2]-v.From[2])
	v.Dist = float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
	if l.hasCand {
		if diff := l.cand.Dist - v.Dist; diff <= sameDistance && diff >= -sameDistance {
			if l.cand.Event.Frequency() >= v.Event.Frequency() {
				return
			}
		} else if v.Dist > l.cand.Dist {
			return
		}
	}
	l.cand, l.hasCand, l.candTick = v, true, now
}

// Tick matches BDS: a candidate from an earlier tick takes flight, and one in flight arrives
// when its ticks run out, handed to arrive.
func (l *Listener) Tick(r *world.Region, pos cube.Pos, arrive func(v Vibration)) {
	if !l.inFlight && l.hasCand && l.candTick != r.CurrentTick() {
		l.flight, l.inFlight, l.hasCand = l.cand, true, false
		secs := l.flight.Dist * secondsPerBlock
		l.ticks = int32(secs * ticksPerSecond)
		showFlight(r, l.flight.From, pos, secs)
	}
	if !l.inFlight {
		return
	}
	l.ticks--
	if l.ticks > 0 {
		return
	}
	l.inFlight = false
	l.latest = l.flight.Event
	arrive(l.flight)
}

// Save writes the listener as BDS saves it: an empty selector and the last event. A vibration
// in flight is not saved (BDS's pending and ticks tags were not read).
func (l *Listener) Save() map[string]any {
	m := map[string]any{selectorTag: map[string]any{}}
	if l.latest != 0 {
		m[eventTag] = int32(l.latest)
	}
	return m
}

// Load takes back the last event from the owner's data.
func (l *Listener) Load(saved map[string]any) {
	if m, ok := saved[Tag].(map[string]any); ok {
		latest, _ := m[eventTag].(int32)
		l.latest = gameevent.ID(latest)
	}
}

// The fields of a vibration's particle, and of the place one of its ends is.
const (
	keyOrigin = "origin"
	keyTarget = "target"
	keySpeed  = "speed"
	keyTime   = "timeToLive"
	// keyType is the kind of place, placeFixed for a fixed one.
	keyType    = "type"
	placeFixed = "vec3"
)

// showFlight shows the vibration going from its block to the listener's in secs seconds.
func showFlight(r *world.Region, from, to cube.Pos, secs float32) {
	pk := particle.Generic(packet.LevelEventParticlesVibrationSignal, map[string]any{
		keyOrigin: fixedPlace(from), keyTarget: fixedPlace(to), keySpeed: float32(particleSpeed), keyTime: secs,
	})
	if pk != nil {
		r.Broadcast(to, pk, nil)
	}
}

// fixedPlace is the middle of a block as BDS writes a place that does not move.
func fixedPlace(p cube.Pos) map[string]any {
	c := mgl32.Vec3{float32(p[0]) + 0.5, float32(p[1]) + 0.5, float32(p[2]) + 0.5}
	return map[string]any{keyType: placeFixed, "x": c[0], "y": c[1], "z": c[2]}
}
