// Package daytime is the world's clock and what the time of day means for the sky, as BDS
// 1.26.60 has it: the overworld clock, the sun's angle, how dark the sky is, and what a
// daylight sensor reads.
//
// API: advanced (may change with Minecraft versions).
package daytime

import (
	"fmt"
	"math"
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/nbtkey"
)

// DayLength is the ticks in one day.
const DayLength = 24000

// The moon goes through moonPhases phases, one a day, from FullMoon.
const (
	moonPhases = 8
	// FullMoon is the phase of the first day.
	FullMoon = 0
)

// MoonPhase is the moon's phase, 0 to 7, at a time counted from the world's first day.
func MoonPhase(t int64) int { return int(((t/DayLength)%moonPhases + moonPhases) % moonPhases) }

// OverworldClockName is the name of the clock days run on, and OverworldClockID its ID.
const (
	OverworldClockName        = "minecraft:overworld"
	OverworldClockID   uint64 = 7194480507151251734
)

// MarkerPeriod is how often each marker comes round.
const MarkerPeriod = DayLength

// The names of the markers, without the namespace they are sent with.
const (
	// MarkerSunrise is the marker at 23000 ticks.
	MarkerSunrise = "sunrise"
	// MarkerDay is the marker at 1000 ticks.
	MarkerDay = "day"
	// MarkerNoon is the marker at 6000 ticks.
	MarkerNoon = "noon"
	// MarkerSunset is the marker at 12000 ticks.
	MarkerSunset = "sunset"
	// MarkerNight is the marker at 13000 ticks.
	MarkerNight = "night"
	// MarkerMidnight is the marker at 18000 ticks.
	MarkerMidnight = "midnight"
)

// Marker is a named moment of the day on a clock.
type Marker struct {
	ID   uint64
	Name string
	Time int32
}

// Markers are the overworld clock's markers, in BDS's order, read from a running BDS.
var Markers = [...]Marker{
	{2625810911898139949, identifier.Prefix + MarkerSunrise, 23000},
	{4918950784056990566, identifier.Prefix + MarkerNight, 13000},
	{6827470627776846754, identifier.Prefix + MarkerNoon, 6000},
	{11262090321339182944, identifier.Prefix + MarkerMidnight, 18000},
	{13638948813458750018, identifier.Prefix + MarkerDay, 1000},
	{16664792990819124822, identifier.Prefix + MarkerSunset, 12000},
}

// clockState is the clock's reading at a world tick.
type clockState struct {
	// time is the clock's time at the world tick at.
	time int32
	at   int64
	// cycle is the dodaylightcycle game rule, paused what /time pause and resume switch. The clock
	// runs with the one on and the other off.
	cycle, paused bool
}

// Clock is the overworld's clock. It is worked out from the world's tick rather than counted
// up, so regions on any core read the same time without sharing a lock. Safe from any goroutine.
type Clock struct {
	ticks func() int64
	state atomic.Pointer[clockState]
}

// NewClock returns a clock showing time now. ticks is the world's tick; cycle is the
// dodaylightcycle game rule: without it the clock stands still.
func NewClock(ticks func() int64, time int32, cycle bool) *Clock {
	c := &Clock{ticks: ticks}
	c.state.Store(&clockState{time: time, at: ticks(), cycle: cycle})
	return c
}

// clockEnd is the first time a clock cannot show.
const clockEnd = math.MaxInt32 + 1

// held is t as a clock shows it: past the largest number it goes on at the same time of the first day,
// as BDS's does.
func held(t int64) int32 {
	if t >= clockEnd {
		t %= DayLength
	}
	return int32(t) //nolint:gosec // range checked above
}

// Time returns the clock's time. After the largest number it goes on at the same time of the first day,
// so the sun never jumps or stands still.
func (c *Clock) Time() int32 {
	s := c.state.Load()
	if !s.cycle || s.paused {
		return s.time
	}
	t := int64(s.time) + c.ticks() - s.at
	if t >= clockEnd {
		again := int64(held(clockEnd))
		t = again + (t-clockEnd)%(clockEnd-again)
	}
	return int32(t) //nolint:gosec // range checked above
}

// change replaces the reading with the one fn makes of it as it is now.
func (c *Clock) change(fn func(s *clockState)) {
	for {
		old := c.state.Load()
		s := clockState{time: c.Time(), at: c.ticks(), cycle: old.cycle, paused: old.paused}
		fn(&s)
		if c.state.CompareAndSwap(old, &s) {
			return
		}
	}
}

// Set changes the time.
func (c *Clock) Set(time int32) { c.change(func(s *clockState) { s.time = time }) }

// Cycle reports whether days pass, the dodaylightcycle game rule.
func (c *Clock) Cycle() bool { return c.state.Load().cycle }

// SetCycle starts or stops days passing.
func (c *Clock) SetCycle(on bool) { c.change(func(s *clockState) { s.cycle = on }) }

// Paused reports whether the clock was paused by itself, beside the dodaylightcycle game rule.
func (c *Clock) Paused() bool { return c.state.Load().paused }

// SetPaused stops the clock where it is, or lets it go on from there when the game rule does. The
// world keeps it.
func (c *Clock) SetPaused(on bool) { c.change(func(s *clockState) { s.paused = on }) }

// Tags of the world's clocks as BDS saves them.
const (
	// tagClocks is the list of clocks, each with its name (nbtkey.Name).
	tagClocks = "clocks"
	// tagPaused says a clock is paused, and tagTime is its time. BDS leaves a clock whose time is
	// not a TAG_Int running.
	tagPaused = "IsPaused"
	tagTime   = "Time"
)

// Save encodes the clock as BDS saves the world's clocks.
func (c *Clock) Save() ([]byte, error) {
	var paused uint8
	if c.Paused() {
		paused = 1
	}
	value, err := nbt.MarshalEncoding(map[string]any{tagClocks: []any{map[string]any{
		tagPaused: paused, nbtkey.Name: OverworldClockName, tagTime: c.Time(),
	}}}, nbt.LittleEndian)
	if err != nil {
		return nil, fmt.Errorf("daytime: encode clocks: %w", err)
	}
	return value, nil
}

// LoadPaused pauses the clock if value, what Save made, says so. The time is not read from it: the
// world's level.dat has it, as for BDS, so it does not matter that some versions of Helix saved it as
// a TAG_Long. An empty value leaves the clock running.
func (c *Clock) LoadPaused(value []byte) error {
	if len(value) == 0 {
		return nil
	}
	var saved map[string]any
	if err := nbt.UnmarshalEncoding(value, &saved, nbt.LittleEndian); err != nil {
		return fmt.Errorf("daytime: read clocks: %w", err)
	}
	clocks, _ := saved[tagClocks].([]any)
	for _, v := range clocks {
		clock, _ := v.(map[string]any)
		if clock[nbtkey.Name] == OverworldClockName {
			paused, _ := clock[tagPaused].(uint8)
			c.SetPaused(paused != 0)
		}
	}
	return nil
}

// tableScale turns radians into steps of BDS's sine table, which all of this is read through.
const tableScale = 10430.378

const pi32 = float32(math.Pi)

// tableCos is the cosine as BDS's table gives it, to the same step.
func tableCos(x float32) float32 {
	return direction.Cos(x * tableScale)
}

// SunAngle is BDS's sun angle, 0 to 1 with 0 at noon. A clock that runs is a tick ahead here.
func SunAngle(time int32, cycle bool) float32 {
	var ahead float32
	if cycle {
		ahead = 1
	}
	x := (float32(time%DayLength)+ahead)/DayLength - 0.25
	if x < 0 {
		x++
	}
	if x > 1 {
		x--
	}
	return ((((tableCos(pi32*x)+1)*-0.5 + 1) - x) / 3) + x
}

// SkyDarken is how much the sky takes off sky light, 0 at noon and 11 at midnight, with rain
// and thunder at their levels (0 to 1, see the weather package) dimming the day further, as
// BDS's Dimension tick works it out: rain and thunder each take off up to 5/16 of
// the brightness. Pass 0 for both where there is no weather.
func SkyDarken(time int32, cycle bool, rain, thunder float32) int32 {
	a := SunAngle(time, cycle)
	c := tableCos(a*pi32 + a*pi32)
	bright := 1 - min(1, max(0, 1-(c+c+0.5)))
	bright *= 1 - rain*weatherDim/16
	bright *= 1 - thunder*weatherDim/16
	return int32((1 - bright) * 11)
}

// weatherDim is how many sixteenths of the brightness full rain, and again full thunder,
// take off.
const weatherDim = 5

// SensorSignal is the power of a daylight sensor with sky light at it. An inverted one gives
// what the sky lacks. The other follows the sun, its angle pulled a fifth of the way to noon.
func SensorSignal(sky uint8, angle float32, darken int32, inverted bool) int32 {
	light := int32(sky) - darken
	if inverted {
		return min(max(15-light, 0), 15)
	}
	if light <= 0 {
		return 0
	}
	a := angle*pi32 + angle*pi32
	var noon float32
	if a >= pi32 {
		noon = 2 * pi32
	}
	a += (noon - a) * 0.2
	power := int32(math.Round(float64(float32(light) * tableCos(a))))
	return min(max(power, 0), 15)
}

// MarkerTime returns the time of day of the marker called name, such as noon or
// minecraft:noon.
func MarkerTime(name string) (int32, bool) {
	for _, m := range Markers {
		if m.Name == identifier.Full(name) {
			return m.Time, true
		}
	}
	return 0, false
}

// NextOccurrence is the clock time BDS moves to for a named time of day: that time today if it
// is still to come, else tomorrow. Already there, the clock stays.
func NextOccurrence(now, timeOfDay int32) int32 {
	today := now % DayLength
	switch {
	case timeOfDay > today:
		return held(int64(now-today) + int64(timeOfDay))
	case timeOfDay < today:
		return held(int64(now-today) + int64(timeOfDay) + DayLength)
	}
	return now
}

// PreviousOccurrence is the last time the time of day came round, now included. False says
// it never has: it is still to come on the first day.
func PreviousOccurrence(now, timeOfDay int32) (int32, bool) {
	at := int64(now-now%DayLength) + int64(timeOfDay)
	if at > int64(now) {
		at -= DayLength
	}
	return int32(at), at >= 0 //nolint:gosec // at most now
}

// SameDay is the time of day on the day the clock shows, before or after now.
func SameDay(now, timeOfDay int32) int32 {
	return held(int64(now-now%DayLength) + int64(timeOfDay))
}

// Added is now moved on by n, or back with n below 0. Past the largest number it is the same time of
// the first day.
func Added(now, n int32) int32 { return held(int64(now) + int64(n)) }
