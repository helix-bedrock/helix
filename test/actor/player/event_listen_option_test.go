package player_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// listenRun fires one event at the listeners reg adds and returns the names of those that ran, in order.
func listenRun(t *testing.T, reg func(on listenFunc, ran *[]string)) []string {
	t.Helper()
	var ran []string
	listenTo(t, func(on listenFunc) { reg(on, &ran) }).fire(&noteEvent{})
	return ran
}

// note is a listener that writes name down and then runs then, nil for nothing.
func note(ran *[]string, name string, then func(e *noteEvent)) func(e *noteEvent) {
	return func(e *noteEvent) {
		*ran = append(*ran, name)
		if then != nil {
			then(e)
		}
	}
}

// A listener with IgnoreCancelled is skipped once an earlier listener cancelled the event,
// and the others still run.
func TestIgnoreCancelledSkipsCancelled(t *testing.T) {
	ran := listenRun(t, func(on listenFunc, ran *[]string) {
		on("test", player.First, note(ran, "canceller", func(e *noteEvent) { e.Cancel() }))
		on("test", player.Normal, note(ran, "ignores", nil), player.IgnoreCancelled())
		on("test", player.Late, note(ran, "plain", nil))
		on("test", player.Monitor, note(ran, "monitor-ignores", nil), player.IgnoreCancelled())
	})
	if want := []string{"canceller", "plain"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// IgnoreCancelled listeners run when nothing cancelled the event.
func TestIgnoreCancelledRunsWhenNotCancelled(t *testing.T) {
	ran := listenRun(t, func(on listenFunc, ran *[]string) {
		on("test", player.Normal, note(ran, "a", nil), player.IgnoreCancelled())
		on("test", player.Late, note(ran, "b", nil), player.IgnoreCancelled())
	})
	if want := []string{"a", "b"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// The check is made when each listener's turn comes: one that uncancels the event brings the
// later IgnoreCancelled listeners back.
func TestIgnoreCancelledSeesUncancel(t *testing.T) {
	ran := listenRun(t, func(on listenFunc, ran *[]string) {
		on("test", player.First, note(ran, "cancel", func(e *noteEvent) { e.Cancel() }))
		on("test", player.Early, note(ran, "skipped", nil), player.IgnoreCancelled())
		on("test", player.Normal, note(ran, "uncancel", func(e *noteEvent) { e.Uncancel() }))
		on("test", player.Late, note(ran, "back", nil), player.IgnoreCancelled())
	})
	if want := []string{"cancel", "uncancel", "back"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// uncancellable has no Cancelled method: IgnoreCancelled never skips its listeners.
type uncancellable struct{ n int }

// An event that cannot be cancelled reaches its IgnoreCancelled listeners.
func TestIgnoreCancelledOnUncancellableEvent(t *testing.T) {
	ev := player.NewEvent[uncancellable]()
	h, _ := playertest.OpenHost(t, func(s *player.Setup) {
		if err := player.Listen(s, ev, func(e *uncancellable) { e.n++ }, player.Normal, player.IgnoreCancelled()); err != nil {
			t.Fatal(err)
		}
	})
	e := uncancellable{}
	ev.Fire(h, &e)
	if e.n != 1 {
		t.Fatalf("listener ran %d times, want 1", e.n)
	}
}

// A nil option is ignored rather than crashing registration.
func TestNilListenOption(t *testing.T) {
	ran := listenRun(t, func(on listenFunc, ran *[]string) {
		on("test", player.Normal, note(ran, "a", nil), nil)
	})
	if want := []string{"a"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// A panicking listener is skipped and the IgnoreCancelled check still applies after it.
func TestIgnoreCancelledAfterPanic(t *testing.T) {
	ran := listenRun(t, func(on listenFunc, ran *[]string) {
		on("test", player.First, func(e *noteEvent) { e.Cancel(); panic("boom") })
		on("test", player.Normal, note(ran, "skipped", nil), player.IgnoreCancelled())
		on("test", player.Late, note(ran, "plain", nil))
	})
	if want := []string{"plain"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// End to end: a player breaks a real block, one plugin cancels it, and the IgnoreCancelled
// listener registered through OnBlockBreak is skipped while a plain one still runs.
func TestOnBlockBreakIgnoreCancelled(t *testing.T) {
	t.Parallel()
	var ran []string
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		_ = player.OnBlockBreak(s, func(e *player.BlockBreakEvent) { ran = append(ran, "cancel"); e.Cancel() }, player.First)
		_ = player.OnBlockBreak(s, func(*player.BlockBreakEvent) { ran = append(ran, "skipped") }, player.Normal, player.IgnoreCancelled())
		_ = player.OnBlockBreak(s, func(*player.BlockBreakEvent) { ran = append(ran, "plain") }, player.Late)
	}})
	*w.In.GameMode = player.GameModeCreative // breaks at once
	dirt, ok := w.Blocks.Block(blockname.Dirt)
	if !ok {
		t.Fatal("no dirt")
	}
	w.Run(func(r *world.Region) {
		at := cube.Pos{4, 0, 4}
		r.SetBlock(at, 0, dirt)
		if w.HostIn.Systems().BreakFinish(w.Player, at) {
			t.Error("cancelled break went through")
		}
		if got, _ := r.Block(at, 0); got != dirt {
			t.Errorf("block is %d after a cancelled break, want dirt %d", got, dirt)
		}
	})
	if want := []string{"cancel", "plain"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// Skipping cancelled events allocates nothing.
func TestIgnoreCancelledAllocs(t *testing.T) {
	l := listenTo(t, func(on listenFunc) {
		on("test", player.First, func(e *noteEvent) { e.Cancel() })
		for range 50 {
			on("test", player.Normal, func(e *noteEvent) { e.N++ }, player.IgnoreCancelled())
		}
	})
	if n := testing.AllocsPerRun(1000, func() { l.fire(&noteEvent{}) }); n != 0 {
		t.Fatalf("%v allocations per event, want 0", n)
	}
}
