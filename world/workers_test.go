package world

import (
	"errors"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// poolWorld is one world on shared Workers: a scheduler and an overworld whose regions hold one
// chunk each.
type poolWorld struct {
	*Dimension
	sched *Scheduler
	// ticks counts the region ticks that ended, work is how long each keeps its tick goroutine.
	ticks, work atomic.Int64
	close       func()
}

// newPoolWorld opens a world of n regions on w.
func newPoolWorld(tb testing.TB, w *Workers, n int) *poolWorld {
	tb.Helper()
	p := &poolWorld{sched: w.NewScheduler()}
	d, db := openDimWith(tb, vanillaRegistry(tb), tb.TempDir(), func(c *Config) {
		c.Scheduler, c.DiscardGenerated, c.Workers = p.sched, true, 1
	})
	p.Dimension = d
	p.close = sync.OnceFunc(func() {
		if err := errors.Join(d.Close(), db.Close()); err != nil {
			tb.Error("close:", err)
		}
		p.sched.Close()
	})
	tb.Cleanup(p.close)
	d.SetTickObserver(func(TickStats) {
		// Asleep instead of busy: to the queue a taken goroutine is the same, and the PC stays free.
		time.Sleep(time.Duration(p.work.Load()))
		p.ticks.Add(1)
	})
	keepRegions(tb, d, n)
	return p
}

// eventually waits until ok, and fails the test with what when it does not come.
func eventually(tb testing.TB, what string, ok func() bool) {
	tb.Helper()
	for end := time.Now().Add(testwait.Limit); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			tb.Fatal("did not happen:", what)
		}
	}
}

// goesOn fails the test unless every world ticks on.
func goesOn(tb testing.TB, worlds ...*poolWorld) {
	tb.Helper()
	for _, p := range worlds {
		from := p.ticks.Load()
		eventually(tb, "the world ticks on", func() bool { return p.ticks.Load() > from+5 })
	}
}

// TestWorkersClocks checks that each world on shared workers has a clock of its own: one frozen and
// one sprinting leave the third at its rate.
func TestWorkersClocks(t *testing.T) {
	w := NewWorkers(2)
	defer w.Close()
	quiet, frozen, sprinting := newPoolWorld(t, w, 1), newPoolWorld(t, w, 2), newPoolWorld(t, w, 4)
	frozen.sched.Freeze()
	frozen.sched.SetTickLength(TickDuration / 2)
	still := frozen.CurrentTick()
	done := make(chan SprintResult, 1)
	if err := sprinting.sched.Sprint(MaxTickRun, func(r SprintResult) { done <- r }); err != nil {
		t.Fatal(err)
	}
	const measured = 2 * time.Second
	from, ticks := sprinting.ticks.Load(), quiet.ticks.Load()
	began := time.Now()
	time.Sleep(measured)
	want := int64(time.Since(began) / TickDuration)
	ticks = quiet.ticks.Load() - ticks
	if ticks < want*3/4 || ticks > want+maxTickDrift {
		t.Errorf("the quiet world ran %d ticks, want about %d", ticks, want)
	}
	if ran := (sprinting.ticks.Load() - from) / 4; ran <= want {
		t.Errorf("each region of the sprinting world ran %d ticks, no more than the quiet one's %d", ran, want)
	}
	if now := frozen.CurrentTick(); now != still {
		t.Errorf("the frozen world went from tick %d to %d", still, now)
	}
	if quiet.sched.Frozen() || quiet.sched.Sprinting() || quiet.TickLength() != TickDuration {
		t.Error("the quiet world took over another's state")
	}
	sprinting.close()
	if r := <-done; r.Complete || r.Ran == 0 {
		t.Errorf("sprint of a closed world: %+v", r)
	}
	goesOn(t, quiet, frozen)
}

// TestWorkersPanic checks that a panic, or an exit of the goroutine, on a region reaches the handler
// of its own world only, that the other worlds tick on and that both close.
func TestWorkersPanic(t *testing.T) {
	for name, fail := range map[string]func(){"panic": func() { panic("broken") }, "exit": runtime.Goexit} {
		t.Run(name, func(t *testing.T) {
			w := NewWorkers(1)
			defer w.Close()
			broken, fine := newPoolWorld(t, w, 2), newPoolWorld(t, w, 1)
			told := make(chan any, 1)
			broken.sched.SetPanicHandler(func(v any, _ []byte) { told <- v })
			fine.sched.SetPanicHandler(func(v any, _ []byte) { t.Error("told the wrong world:", v) })
			broken.RunAt(mcdb.ChunkPos{}, func(*Region) { fail() })
			select {
			case <-told:
			case <-time.After(testwait.Limit):
				t.Fatal("no world was told")
			}
			goesOn(t, fine)
			broken.close()
			goesOn(t, fine)
		})
	}
}

// TestWorkersCloseWhileTicking checks that a world closes while its regions tick, that none of them
// ticks or is queued after it, and that the other world does not stop.
func TestWorkersCloseWhileTicking(t *testing.T) {
	w := NewWorkers(4)
	defer w.Close()
	stays := newPoolWorld(t, w, 2)
	for range 5 {
		goes := newPoolWorld(t, w, 8)
		goes.sched.SetTickLength(MinTickLength)
		goes.work.Store(int64(time.Millisecond))
		goesOn(t, goes)
		goes.close()
		ended := goes.ticks.Load()
		w.mu.Lock()
		queued := slices.ContainsFunc(w.queue, func(r *Region) bool { return r.d.sched == goes.sched })
		w.mu.Unlock()
		if queued {
			t.Error("a region of the closed world is still queued")
		}
		goesOn(t, stays)
		if now := goes.ticks.Load(); now != ended {
			t.Errorf("%d ticks after the world closed", now-ended)
		}
	}
}

// TestWorkersManyWorlds opens and closes 100 worlds, ten at a time, some in a sprint, and checks that
// no goroutine is left, neither of theirs nor, at the end, of the workers.
func TestWorkersManyWorlds(t *testing.T) {
	// The registry and what else is made once.
	newPoolWorld(t, NewWorkers(1), 1).sched.workers.Close()
	before := runtime.NumGoroutine()
	idle := NewWorkers(0)
	idle.Close()
	w := NewWorkers(4)
	stays := newPoolWorld(t, w, 1)
	alone := runtime.NumGoroutine()
	for range 10 {
		var worlds [10]*poolWorld
		for i := range worlds {
			worlds[i] = newPoolWorld(t, w, 1+i%3)
		}
		var wg sync.WaitGroup
		for i, p := range worlds {
			if i%2 == 0 {
				if err := p.sched.Sprint(MaxTickRun, nil); err != nil {
					t.Error(err)
				}
			}
			wg.Go(p.close)
		}
		wg.Wait()
	}
	eventually(t, "the goroutines of the closed worlds end", func() bool { return runtime.NumGoroutine() <= alone })
	goesOn(t, stays)
	stays.close()
	w.Close()
	eventually(t, "the goroutines of the workers end", func() bool { return runtime.NumGoroutine() <= before })
}
