package daytime_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix/game/daytime"
)

func TestDarkenAndSignal(t *testing.T) {
	for _, c := range []struct {
		name             string
		time             int32
		darken           int32
		signal, inverted int32
	}{
		{"noon", 6000, 0, 15, 0},
		{"midnight", 18000, 11, 0, 11},
	} {
		a, d := daytime.SunAngle(c.time, false), daytime.SkyDarken(c.time, false, 0, 0)
		if d != c.darken {
			t.Errorf("%s: darken %d, want %d", c.name, d, c.darken)
		}
		if got := daytime.SensorSignal(15, a, d, false); got != c.signal {
			t.Errorf("%s: signal %d, want %d", c.name, got, c.signal)
		}
		if got := daytime.SensorSignal(15, a, d, true); got != c.inverted {
			t.Errorf("%s: inverted %d, want %d", c.name, got, c.inverted)
		}
	}
}

func TestClock(t *testing.T) {
	tick := int64(100)
	c := daytime.NewClock(func() int64 { return tick }, 50, true)
	tick += 30
	if got := c.Time(); got != 80 {
		t.Errorf("time %d, want 80", got)
	}
	c.SetCycle(false)
	tick += 30
	if got := c.Time(); got != 80 {
		t.Errorf("stopped clock moved to %d", got)
	}
}

// A paused clock stands whatever the game rule says, can be set, goes on from there, and is paused
// again from what it was saved as.
func TestClockPaused(t *testing.T) {
	tick := int64(0)
	ticks := func() int64 { return tick }
	c := daytime.NewClock(ticks, 50, true)
	pass := func(want int32) {
		t.Helper()
		if tick += 10; c.Time() != want {
			t.Errorf("tick %d: time %d, want %d", tick, c.Time(), want)
		}
	}
	c.SetPaused(true)
	pass(50)
	c.SetCycle(false)
	c.SetCycle(true)
	c.Set(100)
	pass(100)
	saved, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	c.SetPaused(false)
	pass(110)
	running, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		value  []byte
		paused bool
	}{{saved, true}, {running, false}, {nil, false}} {
		c := daytime.NewClock(ticks, 7, true)
		if err := c.LoadPaused(s.value); err != nil || c.Paused() != s.paused || c.Time() != 7 {
			t.Errorf("loaded: %v, paused %v at %d, want %v at 7", err, c.Paused(), c.Time(), s.paused)
		}
	}
	if err := c.LoadPaused([]byte{1}); err == nil {
		t.Error("broken data was read")
	}
}

func TestNextOccurrence(t *testing.T) {
	for _, c := range []struct{ now, at, want int32 }{
		{1000, 6000, 6000},
		{7000, 6000, 30000},
		{6000, 6000, 6000},
		{30000, 13000, 37000},
	} {
		if got := daytime.NextOccurrence(c.now, c.at); got != c.want {
			t.Errorf("from %d to %d: %d, want %d", c.now, c.at, got, c.want)
		}
	}
	if at, ok := daytime.MarkerTime("midnight"); !ok || at != 18000 {
		t.Errorf("midnight is %d, %v", at, ok)
	}
}

// A marker's last occurrence and the one of the same day.
func TestOtherOccurrences(t *testing.T) {
	const noon = 6000
	for _, c := range []struct {
		now, previous, same int32
		found               bool
	}{
		{1000, 0, 6000, false},
		{6000, 6000, 6000, true},
		{50000, 30000, 54000, true},
		{60000, 54000, 54000, true},
	} {
		if got, ok := daytime.PreviousOccurrence(c.now, noon); ok != c.found || ok && got != c.previous {
			t.Errorf("before %d: %d, %v, want %d, %v", c.now, got, ok, c.previous, c.found)
		}
		if got := daytime.SameDay(c.now, noon); got != c.same {
			t.Errorf("the day of %d: %d, want %d", c.now, got, c.same)
		}
	}
	if got := daytime.Added(1024, -5); got != 1019 {
		t.Errorf("1024 moved back by 5 is %d", got)
	}
}

// TestClockPastItsEnd checks that a clock at its largest number goes on at the same time of the first
// day, tick by tick and in one step, and does so again the next time round. The numbers are BDS's.
func TestClockPastItsEnd(t *testing.T) {
	var tick int64
	c := daytime.NewClock(func() int64 { return tick }, 2147483600, true)
	for _, s := range []struct {
		at   int64
		want int32
	}{{47, math.MaxInt32}, {48, 11648}, {49, 11649}, {24000, 35600}, {47 + math.MaxInt32 - 11647, math.MaxInt32}, {48 + math.MaxInt32 - 11647, 11648}} {
		if tick = s.at; c.Time() != s.want {
			t.Errorf("after %d ticks the clock shows %d, want %d", s.at, c.Time(), s.want)
		}
	}
	if got := daytime.Added(2147483007, 2000); got != 13007 {
		t.Errorf("added past the end: %d, want 13007", got)
	}
	if got := daytime.NextOccurrence(math.MaxInt32, 6000); got != 6000 {
		t.Errorf("next noon past the end: %d, want 6000", got)
	}
	if got, ok := daytime.PreviousOccurrence(math.MaxInt32, 23000); !ok || got != 2147471000 {
		t.Errorf("last sunrise before the end: %d %v, want 2147471000", got, ok)
	}
}
