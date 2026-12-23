package player

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// listenRun fires one benchEvent at listeners registered by reg and returns the names of the
// listeners that ran, in order.
func listenRun(t *testing.T, reg func(l *listeners[benchEvent], owner *plugin.Owner, ran *[]string)) []string {
	t.Helper()
	var ran []string
	l := &listeners[benchEvent]{}
	reg(l, plugin.NewOwners(nil).Get("test"), &ran)
	l.freeze(new([]refresher))
	l.fire(&benchEvent{})
	return ran
}

func note(ran *[]string, name string, then func(e *benchEvent)) func(e *benchEvent) {
	return func(e *benchEvent) {
		*ran = append(*ran, name)
		if then != nil {
			then(e)
		}
	}
}

// A listener with IgnoreCancelled is skipped once an earlier listener cancelled the event,
// and the others still run.
func TestIgnoreCancelledSkipsCancelled(t *testing.T) {
	ran := listenRun(t, func(l *listeners[benchEvent], o *plugin.Owner, ran *[]string) {
		l.add(o, First, note(ran, "canceller", func(e *benchEvent) { e.Cancel() }))
		l.add(o, Normal, note(ran, "ignores", nil), IgnoreCancelled())
		l.add(o, Late, note(ran, "plain", nil))
		l.add(o, Monitor, note(ran, "monitor-ignores", nil), IgnoreCancelled())
	})
	if want := []string{"canceller", "plain"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// IgnoreCancelled listeners run when nothing cancelled the event.
func TestIgnoreCancelledRunsWhenNotCancelled(t *testing.T) {
	ran := listenRun(t, func(l *listeners[benchEvent], o *plugin.Owner, ran *[]string) {
		l.add(o, Normal, note(ran, "a", nil), IgnoreCancelled())
		l.add(o, Late, note(ran, "b", nil), IgnoreCancelled())
	})
	if want := []string{"a", "b"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// The check is made when each listener's turn comes: one that uncancels the event brings the
// later IgnoreCancelled listeners back.
func TestIgnoreCancelledSeesUncancel(t *testing.T) {
	ran := listenRun(t, func(l *listeners[benchEvent], o *plugin.Owner, ran *[]string) {
		l.add(o, First, note(ran, "cancel", func(e *benchEvent) { e.Cancel() }))
		l.add(o, Early, note(ran, "skipped", nil), IgnoreCancelled())
		l.add(o, Normal, note(ran, "uncancel", func(e *benchEvent) { e.Uncancel() }))
		l.add(o, Late, note(ran, "back", nil), IgnoreCancelled())
	})
	if want := []string{"cancel", "uncancel", "back"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// uncancellable has no Cancelled method: IgnoreCancelled never skips its listeners.
type uncancellable struct{ n int }

func TestIgnoreCancelledOnUncancellableEvent(t *testing.T) {
	l := &listeners[uncancellable]{}
	l.add(plugin.NewOwners(nil).Get("test"), Normal, func(e *uncancellable) { e.n++ }, IgnoreCancelled())
	l.freeze(new([]refresher))
	e := uncancellable{}
	l.fire(&e)
	if e.n != 1 {
		t.Fatalf("listener ran %d times, want 1", e.n)
	}
}

// A nil option is ignored rather than crashing registration.
func TestNilListenOption(t *testing.T) {
	ran := listenRun(t, func(l *listeners[benchEvent], o *plugin.Owner, ran *[]string) {
		l.add(o, Normal, note(ran, "a", nil), nil)
	})
	if want := []string{"a"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// A panicking listener is skipped and the IgnoreCancelled check still applies after it.
func TestIgnoreCancelledAfterPanic(t *testing.T) {
	ran := listenRun(t, func(l *listeners[benchEvent], o *plugin.Owner, ran *[]string) {
		l.add(o, First, func(e *benchEvent) { e.Cancel(); panic("boom") })
		l.add(o, Normal, note(ran, "skipped", nil), IgnoreCancelled())
		l.add(o, Late, note(ran, "plain", nil))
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
	p, d := apiWorld(t, func(s *Setup) {
		_ = OnBlockBreak(s, func(e *BlockBreakEvent) { ran = append(ran, "cancel"); e.Cancel() }, First)
		_ = OnBlockBreak(s, func(*BlockBreakEvent) { ran = append(ran, "skipped") }, Normal, IgnoreCancelled())
		_ = OnBlockBreak(s, func(*BlockBreakEvent) { ran = append(ran, "plain") }, Late)
	})
	p.s.game.sys.Exhaust = func(*Player, float32) {}
	dirt, ok := p.s.reg.Blocks.Block("minecraft:dirt")
	if !ok {
		t.Fatal("no dirt")
	}
	runIn(t, d, func(r *world.Region) {
		at := cube.Pos{4, 0, 4}
		r.SetBlock(at, 0, dirt)
		p.brk.progress = 1
		if vanillaBreakFinish(p, at) {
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
	l := &listeners[benchEvent]{}
	o := plugin.NewOwners(nil).Get("test")
	l.add(o, First, func(e *benchEvent) { e.Cancel() })
	for range 50 {
		l.add(o, Normal, func(e *benchEvent) { e.To[0]++ }, IgnoreCancelled())
	}
	l.freeze(new([]refresher))
	if n := testing.AllocsPerRun(1000, func() { fireBench(l) }); n != 0 {
		t.Fatalf("%v allocations per event, want 0", n)
	}
}
