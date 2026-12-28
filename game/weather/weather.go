// Package weather is BDS 1.26.60's weather: rain and thunder coming and going on its server
// tick, /weather's change, sleep clearing it, and on every ticking chunk lightning, ice and
// snow. Only the overworld has weather.
//
// API: advanced (may change with Minecraft versions).
package weather

import (
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/protocol/packet"
)

// BDS's numbers for the weather cycle.
const (
	// fade is how far a level moves towards its target each tick.
	fade = 0.01
	// clearSpan and stormSpan are the random part of how long clear weather and rain or
	// thunder last, in ticks; minSpan is added to clear weather and rain, thunderMin to thunder.
	clearSpan  = 168000
	stormSpan  = 12000
	minSpan    = 12000
	thunderMin = 3600
	// eventScale turns a level into a level event's data.
	eventScale = 65535
	// RainingLevel is the rain level above which it rains on blocks.
	RainingLevel = 0.2
	// StormLevel is the product of the rain and thunder levels above which it is a thunderstorm.
	StormLevel = 0.9
)

// RainsAt reports whether it rains at a rain level.
func RainsAt(rain float32) bool { return rain > RainingLevel }

// StormsAt reports whether it is a thunderstorm at a rain and thunder level.
func StormsAt(rain, thunder float32) bool { return rain*thunder > StormLevel }

// Levels is the weather as level.dat keeps it.
type Levels struct {
	Rain, Thunder         float32
	RainTime, ThunderTime int32
}

// Broadcast sends a level event to every player online. Runs: the caller of the method that
// changed the weather.
type Broadcast func(event, data int32)

// Weather is the world's weather. Its levels are read from any goroutine; Tick, Set and Stop
// change it and may be called from any goroutine, one at a time each tick by the server.
type Weather struct {
	mu        sync.Mutex
	rng       *rand.Rand
	broadcast Broadcast

	// rain and thunder are the levels now, old the levels a tick ago, target where they
	// head; all float32 bits.
	rain, oldRain, rainTarget          atomic.Uint32
	thunder, oldThunder, thunderTarget atomic.Uint32
	// rainTime and thunderTime count down to the next change, level.dat's.
	rainTime, thunderTime int32
	// savedRain and savedThunder are level.dat's levels: the levels now, but set at once by
	// a change.
	savedRain, savedThunder float32
	cycle                   atomic.Bool
	// guard decides the changes, nil for all; gen counts the changes Set, Stop and Toggle make,
	// so the cycle's change, asked for with the lock let go, does not undo one.
	guard Guard
	gen   uint64
}

// Cause is what changes the weather.
type Cause uint8

// The causes.
const (
	// CauseCycle is rain and thunder coming and going on their own.
	CauseCycle Cause = iota
	// CauseCommand is /weather or /toggledownfall.
	CauseCommand
	// CauseSleep is a night slept through.
	CauseSleep
)

// Change is rain or thunder about to start or stop.
type Change struct {
	// Thunder is a change of thunder, else of rain; On is whether it starts.
	Thunder, On bool
	Cause       Cause
}

// Guard decides whether a change happens: false keeps the weather as it was. It runs on the
// goroutine changing the weather with no lock held, so it may read and change the weather.
type Guard func(Change) bool

// SetGuard sets what decides the changes; nil lets every change happen. Call it before the
// weather ticks.
func (w *Weather) SetGuard(g Guard) { w.guard = g }

// allowed asks the guard about a change.
func (w *Weather) allowed(c Change) bool { return w.guard == nil || w.guard(c) }

// New makes the weather from level.dat's: it heads for the saved levels from none, as BDS's
// does when the world loads. cycle is the doweathercycle game rule.
func New(l Levels, cycle bool, seed uint64, broadcast Broadcast) *Weather {
	w := &Weather{rng: rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15)), broadcast: broadcast} //nolint:gosec // weather, not a secret
	w.rainTarget.Store(math.Float32bits(l.Rain))
	w.thunderTarget.Store(math.Float32bits(l.Thunder))
	w.rainTime, w.thunderTime = l.RainTime, l.ThunderTime
	w.savedRain, w.savedThunder = l.Rain, l.Thunder
	w.cycle.Store(cycle)
	return w
}

// NewTimes are a new world's timers: BDS starts both on a clear spell.
func NewTimes(seed uint64) (rainTime, thunderTime int32) {
	r := rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15)) //nolint:gosec // weather, not a secret
	return int32(r.IntN(clearSpan)) + minSpan, int32(r.IntN(clearSpan)) + minSpan
}

func load(a *atomic.Uint32) float32     { return math.Float32frombits(a.Load()) }
func store(a *atomic.Uint32, v float32) { a.Store(math.Float32bits(v)) }

// Rain is the rain level now, 0 to 1; 0 on a nil Weather. Safe from any goroutine.
func (w *Weather) Rain() float32 {
	if w == nil {
		return 0
	}
	return load(&w.rain)
}

// Thunder is the thunder level now, 0 to 1; 0 on a nil Weather. Safe from any goroutine.
func (w *Weather) Thunder() float32 {
	if w == nil {
		return 0
	}
	return load(&w.thunder)
}

// OldRain is the rain level a tick ago. Safe from any goroutine.
func (w *Weather) OldRain() float32 {
	if w == nil {
		return 0
	}
	return load(&w.oldRain)
}

// SetCycle sets the doweathercycle game rule. Safe from any goroutine.
func (w *Weather) SetCycle(on bool) { w.cycle.Store(on) }

// Cycle reports the doweathercycle game rule. Safe from any goroutine.
func (w *Weather) Cycle() bool { return w.cycle.Load() }

// Saved is the weather as level.dat keeps it. Safe from any goroutine.
func (w *Weather) Saved() Levels {
	w.mu.Lock()
	defer w.mu.Unlock()
	return Levels{Rain: w.savedRain, Thunder: w.savedThunder, RainTime: w.rainTime, ThunderTime: w.thunderTime}
}

// Kind is what /weather query answers.
type Kind int

// The weather kinds.
const (
	Clear Kind = iota
	Raining
	Thundering
)

// Query is BDS's /weather query: thunder when level.dat's thunder level is above 0, rain when
// its rain level is, else clear.
func (w *Weather) Query() Kind {
	l := w.Saved()
	switch {
	case l.Thunder > 0:
		return Thundering
	case l.Rain > 0:
		return Raining
	}
	return Clear
}

// JoinEvent is the level event BDS sends a joining player: thunder at its level if there is
// any, else rain at its level if there is any. ok is false when it is clear.
func (w *Weather) JoinEvent() (event, data int32, ok bool) {
	l := w.Saved()
	switch {
	case l.Thunder != 0:
		return packet.LevelEventStartThunderstorm, EventData(l.Thunder), true
	case l.Rain > 0:
		return packet.LevelEventStartRaining, EventData(l.Rain), true
	}
	return 0, 0, false
}

// EventData is a level as the data of a level event starting rain or thunder.
func EventData(level float32) int32 { return int32(math.Floor(float64(level * eventScale))) }

// approach moves v a step towards target, kept within 0 and 1.
func approach(v, target float32) float32 {
	if target > v {
		v = min(v+fade, target)
	} else {
		v = max(v-fade, target)
	}
	return min(max(v, 0), 1)
}

// Tick is one world tick of the weather: the levels fade towards their
// targets, and with doweathercycle the timers count down and rain and thunder come and go.
func (w *Weather) Tick() {
	w.mu.Lock()
	store(&w.oldRain, load(&w.rain))
	store(&w.oldThunder, load(&w.thunder))
	store(&w.thunder, approach(load(&w.thunder), load(&w.thunderTarget)))
	store(&w.rain, approach(load(&w.rain), load(&w.rainTarget)))
	var f flips
	if w.cycle.Load() {
		f = w.cycleTick()
	}
	w.savedRain, w.savedThunder = load(&w.rain), load(&w.thunder)
	if !f.thunder && !f.rain {
		w.mu.Unlock()
		return
	}
	gen := w.gen
	w.mu.Unlock()
	f.thunder = f.thunder && w.allowed(Change{Thunder: true, On: f.thunderOn, Cause: CauseCycle})
	f.rain = f.rain && w.allowed(Change{On: f.rainOn, Cause: CauseCycle})
	w.mu.Lock()
	if w.gen != gen {
		// A command or sleep changed the weather meanwhile: it stands.
		w.mu.Unlock()
		return
	}
	if f.thunder {
		store(&w.thunderTarget, level(f.thunderOn))
	}
	if f.rain {
		store(&w.rainTarget, level(f.rainOn))
	}
	w.mu.Unlock()
	if !f.rain || w.broadcast == nil {
		return
	}
	event := int32(packet.LevelEventStartRaining)
	if !f.rainOn {
		event = packet.LevelEventStopRaining
	}
	w.broadcast(event, EventData(float32(f.rainTime)))
}

// flips are the changes a cycle tick wants: rain or thunder starting (On) or stopping, and the
// rain time it drew.
type flips struct {
	rain, rainOn, thunder, thunderOn bool
	rainTime                         int32
}

// cycleTick is Weather's server tick: both timers count down; when one runs out, rain or
// thunder flips and a new time is drawn. The flips are left to Tick, which asks the guard: a
// rain change is told to everyone with the new rain time scaled as BDS does; a thunder change
// is told to no one until they join again.
func (w *Weather) cycleTick() flips {
	if w.thunderTime >= 2 && w.rainTime >= 2 {
		w.thunderTime--
		w.rainTime--
		return flips{}
	}
	raining, thundering := load(&w.rainTarget) > 0, load(&w.thunderTarget) > 0
	thunder := thundering != (w.thunderTime < 2)
	thunderTime := w.thunderTime - 1
	if w.thunderTime <= 1 {
		if thunder {
			thunderTime = int32(w.rng.IntN(stormSpan)) + thunderMin
		} else {
			thunderTime = int32(w.rng.IntN(clearSpan)) + minSpan
		}
	}
	rain := raining != (w.rainTime < 2)
	rainTime := w.rainTime - 1
	if w.rainTime <= 1 {
		span := clearSpan
		if rain {
			span = stormSpan
		}
		rainTime = int32(w.rng.IntN(span)) + minSpan
	}
	w.thunderTime, w.rainTime = thunderTime, rainTime
	return flips{rain: rain != raining, rainOn: rain, thunder: thunder != thundering, thunderOn: thunder, rainTime: rainTime}
}

func level(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

// Set matches BDS, which /weather runs: the levels head for rain and thunder
// (0 to 1) and the timers are set. When a level changes everyone is told: rain and thunder
// starting at their level, or stopping. A start or stop the guard refuses keeps that level.
func (w *Weather) Set(rainTime, thunderTime int32, rain, thunder float32) {
	w.mu.Lock()
	rainFlip, thunderFlip := (rain > 0) != (w.savedRain > 0), (thunder > 0) != (w.savedThunder > 0)
	w.mu.Unlock()
	keepRain := rainFlip && !w.allowed(Change{On: rain > 0, Cause: CauseCommand})
	keepThunder := thunderFlip && !w.allowed(Change{Thunder: true, On: thunder > 0, Cause: CauseCommand})
	w.mu.Lock()
	w.gen++
	if keepRain {
		rain = w.savedRain
	}
	if keepThunder {
		thunder = w.savedThunder
	}
	rainChanged, thunderChanged := w.savedRain != rain, w.savedThunder != thunder
	w.rainTime, w.thunderTime = rainTime, thunderTime
	if !rainChanged && !thunderChanged {
		w.mu.Unlock()
		return
	}
	store(&w.rainTarget, rain)
	store(&w.thunderTarget, thunder)
	w.savedRain, w.savedThunder = rain, thunder
	w.mu.Unlock()
	if w.broadcast == nil {
		return
	}
	if rainChanged {
		if rain > 0 {
			w.broadcast(packet.LevelEventStartRaining, EventData(rain))
		} else {
			w.broadcast(packet.LevelEventStopRaining, 0)
		}
	}
	if thunderChanged {
		if thunder > 0 {
			w.broadcast(packet.LevelEventStartThunderstorm, EventData(thunder))
		} else {
			w.broadcast(packet.LevelEventStopThunderstorm, 0)
		}
	}
}

// RandomTime is BDS's /weather time when none is given: 300 to 900 seconds, in ticks.
func (w *Weather) RandomTime() int32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return int32(20*w.rng.IntN(600)) + 6000
}

// Stop is the weather clearing after a night is slept through: with
// doweathercycle, rain or thunder stops at once, both timers are drawn again and everyone is
// told. Rain or thunder the guard keeps goes on.
func (w *Weather) Stop() {
	if !w.cycle.Load() {
		return
	}
	raining, thundering := load(&w.rain) != 0, load(&w.thunder) != 0
	if !raining && !thundering {
		return
	}
	stopRain := raining && w.allowed(Change{Cause: CauseSleep})
	stopThunder := thundering && w.allowed(Change{Thunder: true, Cause: CauseSleep})
	w.mu.Lock()
	w.gen++
	if stopRain {
		for _, a := range []*atomic.Uint32{&w.rain, &w.oldRain, &w.rainTarget} {
			store(a, 0)
		}
		w.savedRain = 0
	}
	if stopThunder {
		for _, a := range []*atomic.Uint32{&w.thunder, &w.oldThunder, &w.thunderTarget} {
			store(a, 0)
		}
		w.savedThunder = 0
	}
	w.thunderTime = int32(w.rng.IntN(clearSpan)) + minSpan
	w.rainTime = int32(w.rng.IntN(clearSpan)) + minSpan
	w.mu.Unlock()
	if w.broadcast == nil {
		return
	}
	if stopRain {
		w.broadcast(packet.LevelEventStopRaining, 0)
	}
	if stopThunder {
		w.broadcast(packet.LevelEventStopThunderstorm, 0)
	}
}

// Toggle is BDS's /toggledownfall: with no rain, rain starts for 12000 to 23999
// ticks; with rain, rain and thunder stop and both timers are drawn again. Everyone is told. A
// change the guard refuses does not happen: refused rain changes nothing, refused thunder
// keeps thundering (and its timer) while the rain stops.
func (w *Weather) Toggle() {
	w.mu.Lock()
	start, thundering := w.savedRain == 0, w.savedThunder != 0
	w.mu.Unlock()
	if !w.allowed(Change{On: start, Cause: CauseCommand}) {
		return
	}
	keepThunder := !start && thundering && !w.allowed(Change{Thunder: true, Cause: CauseCommand})
	w.mu.Lock()
	w.gen++
	span := clearSpan
	if start {
		span = stormSpan
	}
	w.rainTime = int32(w.rng.IntN(span)) + minSpan
	if start {
		w.savedRain = 1
		store(&w.rainTarget, 1)
		w.mu.Unlock()
		if w.broadcast != nil {
			w.broadcast(packet.LevelEventStartRaining, EventData(1))
		}
		return
	}
	w.savedRain = 0
	store(&w.rainTarget, 0)
	if !keepThunder {
		w.savedThunder = 0
		store(&w.thunderTarget, 0)
		w.thunderTime = int32(w.rng.IntN(clearSpan)) + minSpan
	}
	w.mu.Unlock()
	if w.broadcast != nil {
		w.broadcast(packet.LevelEventStopRaining, 0)
		if !keepThunder {
			w.broadcast(packet.LevelEventStopThunderstorm, 0)
		}
	}
}
