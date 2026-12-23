package player

import "testing"

// TestWindFlight checks when a flight counts and how it ends.
func TestWindFlight(t *testing.T) {
	up := func(w *windFlight, from, to float32) bool { return w.step(windFlightEnd{from: from, to: to}) }
	land := func(w *windFlight, y float32) (won bool, ticks int) {
		for ; w.active && ticks < 100; ticks++ {
			won = w.step(windFlightEnd{from: y, to: y, onGround: true})
		}
		return won, ticks
	}
	var w windFlight
	if w.step(windFlightEnd{from: 100, to: 100, onGround: true}) {
		t.Error("no flight counts")
	}
	w.launch(10)
	up(&w, 10, 16.9)
	up(&w, 16.9, 16.9)
	if won, _ := land(&w, 10); won {
		t.Error("6.9 blocks count")
	}
	w.launch(10)
	up(&w, 10, 17)
	if up(&w, 17, 16) || !w.active {
		t.Error("the flight ended in the air")
	}
	if won, ticks := land(&w, 10); !won || ticks != windFlightTicks-1 {
		t.Errorf("landing at the start: %v after %d ticks", won, ticks)
	}
	w.launch(10)
	up(&w, 17, 17)
	if won, ticks := land(&w, 12); !won || ticks != 1 {
		t.Errorf("landing higher: %v after %d ticks", won, ticks)
	}
	w.smash(10)
	w.smash(12)
	if w.start != 10 {
		t.Errorf("a higher smash moved the start to %v", w.start)
	}
	w.launch(12)
	if w.start != 12 || w.ticks != 0 {
		t.Errorf("a second wind charge left %+v", w)
	}
}
