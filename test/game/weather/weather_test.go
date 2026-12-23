package weather_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/game/weather"
)

// guarded is a Weather whose guard keeps what it is asked and refuses while refuse is set.
func guarded(l weather.Levels, refuse *bool) (*weather.Weather, *[]weather.Change) {
	var asked []weather.Change
	w := weather.New(l, true, 1, nil)
	w.SetGuard(func(c weather.Change) bool {
		asked = append(asked, c)
		return !*refuse
	})
	return w, &asked
}

// The cycle asks before rain or thunder starts: refused, the weather stays clear and the timer
// is drawn again; let through, it starts.
func TestCycleAsksGuard(t *testing.T) {
	for _, thunder := range []bool{false, true} {
		l := weather.Levels{RainTime: 1, ThunderTime: 1000}
		if thunder {
			l = weather.Levels{RainTime: 1000, ThunderTime: 1}
		}
		refuse := true
		w, asked := guarded(l, &refuse)
		w.Tick()
		want := []weather.Change{{Thunder: thunder, On: true, Cause: weather.CauseCycle}}
		if !slices.Equal(*asked, want) {
			t.Fatalf("thunder %v: asked %+v, want %+v", thunder, *asked, want)
		}
		// The levels move on the next tick: they stay at 0.
		w.Tick()
		s := w.Saved()
		if s.Rain != 0 || s.Thunder != 0 || w.Rain() != 0 || w.Thunder() != 0 {
			t.Errorf("thunder %v: refused, the levels are %v and %v", thunder, s.Rain, s.Thunder)
		}
		if s.RainTime <= 1 && !thunder || s.ThunderTime <= 1 && thunder {
			t.Errorf("thunder %v: refused, the timer was not drawn again: %+v", thunder, s)
		}

		refuse = false
		w, _ = guarded(l, &refuse)
		w.Tick()
		w.Tick()
		if !thunder && w.Rain() == 0 || thunder && w.Thunder() == 0 {
			t.Errorf("thunder %v: let through, rain %v, thunder %v", thunder, w.Rain(), w.Thunder())
		}
	}
}

// A command that changes the weather while the cycle's guard runs stands: the cycle's change
// is dropped.
func TestCommandBeatsCycle(t *testing.T) {
	w := weather.New(weather.Levels{RainTime: 1, ThunderTime: 1000}, true, 1, nil)
	w.SetGuard(func(c weather.Change) bool {
		if c.Cause == weather.CauseCycle {
			w.Set(5000, 5000, 0, 0)
		}
		return true
	})
	w.Tick()
	w.Tick()
	if w.Rain() != 0 {
		t.Errorf("the cycle's rain started over the command's clear weather: %v", w.Rain())
	}
	if s := w.Saved(); s.RainTime > 5000 || s.RainTime < 4990 {
		t.Errorf("the command's rain time was lost: %d", s.RainTime)
	}
}

// Toggle asks before rain starts: refused, nothing changes.
func TestToggleAsksGuard(t *testing.T) {
	refuse := true
	w, asked := guarded(weather.Levels{RainTime: 1000, ThunderTime: 1000}, &refuse)
	w.Toggle()
	if !slices.Equal(*asked, []weather.Change{{On: true, Cause: weather.CauseCommand}}) {
		t.Fatalf("asked %+v", *asked)
	}
	if w.Query() != weather.Clear {
		t.Errorf("refused, the weather is %v", w.Query())
	}
	refuse = false
	w.Toggle()
	if w.Query() != weather.Raining {
		t.Errorf("let through, the weather is %v", w.Query())
	}
}

// Toggle in a thunderstorm stops the rain; refused, the thunder goes on.
func TestToggleKeepsRefusedThunder(t *testing.T) {
	var refuseThunder bool
	w := weather.New(weather.Levels{Rain: 1, Thunder: 1, RainTime: 1000, ThunderTime: 1000}, true, 1, nil)
	w.SetGuard(func(c weather.Change) bool { return !c.Thunder || !refuseThunder })
	refuseThunder = true
	w.Toggle()
	if s := w.Saved(); s.Rain != 0 || s.Thunder != 1 || s.ThunderTime != 1000 {
		t.Errorf("thunder refused: %+v", s)
	}
	refuseThunder = false
	w = weather.New(weather.Levels{Rain: 1, Thunder: 1, RainTime: 1000, ThunderTime: 1000}, true, 1, nil)
	w.Toggle()
	if s := w.Saved(); s.Rain != 0 || s.Thunder != 0 {
		t.Errorf("let through: %+v", s)
	}
}
