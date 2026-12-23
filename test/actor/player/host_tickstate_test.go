package player_test

import (
	"errors"
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestTickStateEvent checks that the Host's tick state calls fire a TickStateEvent saying
// what changes, that a listener's cancel stops the change, and that the rate is clamped.
func TestTickStateEvent(t *testing.T) {
	t.Parallel()
	var seen []player.TickStateEvent
	refuse := false
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		if err := player.OnTickState(s.As("test"), func(e *player.TickStateEvent) {
			seen = append(seen, *e)
			if refuse {
				e.Cancel()
			}
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	}})
	sched := world.NewScheduler(1)
	defer sched.Close()
	h := w.Host
	h.SetTickScheduler(sched)

	refuse = true
	if _, err := h.FreezeTicks(); !errors.Is(err, player.ErrTickStateCancelled) {
		t.Fatalf("refused freeze: %v, want ErrTickStateCancelled", err)
	}
	if h.TickState().Mode != world.TickRunning {
		t.Fatal("a refused freeze froze the world")
	}
	refuse = false
	if changed, err := h.FreezeTicks(); !changed || err != nil {
		t.Fatalf("freeze: %v, %v", changed, err)
	}
	if !w.HostIn.ClockPaused() {
		t.Error("clients are not told the clock stands still while frozen")
	}
	if err := h.StepTicks(4); err != nil {
		t.Fatal(err)
	}
	if stopped, err := h.StopStepTicks(); !stopped || err != nil {
		t.Fatalf("stop step: %v, %v", stopped, err)
	}
	done := make(chan world.SprintResult, 1)
	if err := h.SprintTicks(3, func(r world.SprintResult) { done <- r }); err != nil {
		t.Fatal(err)
	}
	if w.HostIn.ClockPaused() {
		t.Error("the clock is told paused during a sprint")
	}
	// The Host's own global loop is the only part: run its ticks.
	for range 3 {
		if !w.HostIn.GlobalSimulates() {
			t.Fatal("the global loop did not get a sprint tick")
		}
	}
	if r := <-done; !r.Complete || r.Ran != 3 || !r.Frozen {
		t.Errorf("sprint result %+v", r)
	}
	if w.HostIn.GlobalSimulates() {
		t.Error("the global loop simulates in a frozen world")
	}
	if changed, err := h.UnfreezeTicks(); !changed || err != nil {
		t.Fatalf("unfreeze: %v, %v", changed, err)
	}
	want := []player.TickStateEvent{
		{From: world.TickRunning, To: world.TickFrozen},
		{From: world.TickRunning, To: world.TickFrozen},
		{From: world.TickFrozen, To: world.TickStepping, Ticks: 4},
		{From: world.TickStepping, To: world.TickFrozen},
		{From: world.TickFrozen, To: world.TickSprinting, Ticks: 3},
		{From: world.TickFrozen, To: world.TickRunning},
	}
	if len(seen) != len(want) {
		t.Fatalf("%d events, want %d: %+v", len(seen), len(want), seen)
	}
	for i, e := range seen {
		if e.From != want[i].From || e.To != want[i].To || e.Ticks != want[i].Ticks {
			t.Errorf("event %d: %v to %v (%d ticks), want %v to %v (%d)", i, e.From, e.To, e.Ticks, want[i].From, want[i].To, want[i].Ticks)
		}
	}
	if got := h.SetTickRate(50000); got != player.MaxTickRate {
		t.Errorf("rate %g after asking for 50000, want %g", got, player.MaxTickRate)
	}
	if got := h.SetTickRate(0); got != player.MinTickRate {
		t.Errorf("rate %g after asking for 0, want %g", got, player.MinTickRate)
	}
}
