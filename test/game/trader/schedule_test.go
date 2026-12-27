package trader_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/trader"
)

// draws gives the same float each time and the highest number of IntN.
type draws float32

func (d draws) Float32() float32 { return float32(d) }
func (d draws) IntN(n int) int   { return n - 1 }

// TestRolls checks the rolls: one a day, never on the first, with a chance that grows until one hits,
// and that the state survives a save.
func TestRolls(t *testing.T) {
	t.Parallel()
	s := trader.New()
	const day = daytime.DayLength
	for i, roll := range []draws{0, 0.25, 0.5} { // each just misses
		now := int64(i) * day
		if !s.Tick(now, roll) || s.Due() {
			t.Fatalf("day %d: due %v", i, s.Due())
		}
		if s.Tick(now+day-1, draws(0)) {
			t.Fatalf("day %d: rolled twice", i)
		}
	}
	s.Tick(3*day, draws(0.74))
	if !s.Due() {
		t.Fatal("no trader at 75 %")
	}
	s = reload(t, s)
	if !s.Due() || s.Out() != trader.NoTrader {
		t.Fatalf("reloaded: due %v, out %d", s.Due(), s.Out())
	}
	s.Came(7)
	if s = reload(t, s); s.Due() || s.Out() != 7 {
		t.Fatalf("reloaded: due %v, out %d", s.Due(), s.Out())
	}
	if s.Tick(4*day, draws(0)); s.Due() {
		t.Fatal("a trader on the day after the last")
	}
}

func reload(t *testing.T, s *trader.Schedule) *trader.Schedule {
	t.Helper()
	b, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	if s, err = trader.Load(b); err != nil {
		t.Fatal(err)
	}
	return s
}
