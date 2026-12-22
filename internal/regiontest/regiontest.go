// Package regiontest runs parts of tests on a dimension's regions.
package regiontest

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/world"
)

// Run runs fn on the region that owns the chunk at pos and waits for it. fn may end the test
// with Fatal or FailNow: that ends the goroutine it is called on, the region's, so Run ends the
// caller's as well, and the test fails with fn's message instead of waiting for ever. Call it on
// the test's goroutine.
func Run(d *world.Dimension, pos mcdb.ChunkPos, fn func(r *world.Region)) {
	done, returned := make(chan struct{}), false
	d.RunAt(pos, func(r *world.Region) {
		defer close(done)
		fn(r)
		returned = true
	})
	<-done
	if !returned {
		runtime.Goexit()
	}
}

// Wait runs cond on the region owning the chunk at pos in every one of its ticks until it holds. It misses no tick
// on a busy machine, so what cond waits for may last a single one. cond may end the test (Fatal).
//
// The world sprints meanwhile: its ticks run one after the other without the time between them, so
// a wait of hundreds of ticks costs their work only. It is back at the normal pace when the tick
// in which cond holds ends. What cond waits for must come from the ticks, not from the time.
func Wait(t testing.TB, d *world.Dimension, pos mcdb.ChunkPos, cond func(r *world.Region) bool) {
	t.Helper()
	// met is told whether cond held, or false when it ended its goroutine.
	met := make(chan bool, 1)
	var stop atomic.Bool
	sched := d.Scheduler()
	// walk ends the sprint before the region's tick goes on, so no further tick runs in it.
	walk := func() {
		for sched.StopSprint(); sched.Sprinting(); {
			time.Sleep(50 * time.Microsecond)
		}
	}
	var look func(r *world.Region)
	look = func(r *world.Region) {
		if stop.Load() {
			return
		}
		returned := false
		defer func() {
			if !returned {
				walk()
				met <- false
			}
		}()
		holds := cond(r)
		returned = true
		if holds {
			walk()
			met <- true
			return
		}
		d.RunAt(pos, look)
	}
	if err := sched.Sprint(world.MaxTickRun, nil); err != nil {
		t.Fatal(err)
	}
	d.RunAt(pos, look)
	select {
	case held := <-met:
		if !held {
			t.FailNow()
		}
	case <-time.After(2 * time.Minute):
		stop.Store(true)
		sched.StopSprint()
		t.Fatal("condition not met in time")
	}
}
