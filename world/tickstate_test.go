package world

import (
	"testing"
	"time"
)

// TestTickTimes checks the percentiles over the ring of tick times, that it keeps only the
// newest 100, and that reading it allocates nothing.
func TestTickTimes(t *testing.T) {
	s := NewScheduler(1)
	defer s.Close()
	if got := s.TickTimes(); got.Samples != 0 || got.P99 != 0 {
		t.Errorf("empty ring: %+v", got)
	}
	for i := 1; i <= 10; i++ {
		s.times.add(time.Duration(i) * time.Millisecond)
	}
	got := s.TickTimes()
	if got.Samples != 10 || got.P50 != 5*time.Millisecond || got.P95 != 10*time.Millisecond || got.P99 != 10*time.Millisecond || got.Mean != 5500*time.Microsecond {
		t.Errorf("10 samples: %+v", got)
	}
	// 1 to 250 ms: the ring keeps 151 to 250.
	for i := 1; i <= 250; i++ {
		s.times.add(time.Duration(i) * time.Millisecond)
	}
	got = s.TickTimes()
	if got.Samples != 100 || got.P50 != 200*time.Millisecond || got.P95 != 245*time.Millisecond || got.P99 != 249*time.Millisecond {
		t.Errorf("full ring: %+v", got)
	}
	if n := testing.AllocsPerRun(20, func() { s.times.add(time.Millisecond); _ = s.TickTimes() }); n != 0 {
		t.Errorf("TickTimes allocates %v times", n)
	}
	var g SimGate
	s.Register(&g)
	if n := testing.AllocsPerRun(20, func() { s.Advance(&g) }); n != 0 {
		t.Errorf("Advance allocates %v times", n)
	}
}
