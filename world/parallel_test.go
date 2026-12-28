package world

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// TestParallelLateHelper checks that a phase does not wait for a helper that took it but has not
// begun, that the helper then finds the phase closed, and that a helper which did begin is waited
// for.
func TestParallelLateHelper(t *testing.T) {
	const items = 4
	r, _, _ := cacheRegion(t)
	r.light = &lightWork{}
	r.d.sched = &Scheduler{workers: &Workers{help: make(chan *parallelJob)}}
	r.d.SetParallel(1, 1)

	taken := make(chan *parallelJob)
	receive := func() { taken <- <-r.d.sched.workers.help }
	// A phase only asks helpers that are idle at that moment, so ask until this one is.
	ask := func(fn func(i int)) *parallelJob {
		go receive()
		for {
			done := make(chan struct{})
			go func() { defer close(done); r.Parallel(items, fn) }()
			select {
			case <-done:
			case <-time.After(testwait.Limit):
				t.Fatal("the phase waits for a helper that has not begun")
			}
			select {
			case j := <-taken:
				return j
			case <-time.After(time.Millisecond):
			}
		}
	}
	var ran atomic.Int64
	j := ask(func(int) { ran.Add(1) })
	if n := ran.Load(); n%items != 0 || n == 0 {
		t.Fatalf("%d items ran, want whole phases of %d", n, items)
	}
	if j.enter() {
		t.Fatal("a helper entered a phase that is over")
	}

	j.open()
	if !j.enter() {
		t.Fatal("a helper could not enter an open phase")
	}
	over := make(chan struct{})
	go func() { j.finish(); close(over) }()
	select {
	case <-over:
		t.Fatal("the phase ended with a helper inside")
	case <-time.After(20 * time.Millisecond):
	}
	j.leave()
	<-over
}
