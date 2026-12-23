// Package regiontest opens dimensions for tests and runs parts of the tests on their regions.
package regiontest

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// OpenFlat opens a new world's overworld with vanilla's flat land over reg, in a folder of the
// test's own, and closes it when the test ends. edit, when not nil, changes the configuration
// first.
func OpenFlat(tb testing.TB, reg *registry.Registry, edit func(*world.Config)) *world.Dimension {
	tb.Helper()
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		tb.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	if edit != nil {
		edit(&conf)
	}
	d, err := world.New(conf)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = d.Close() })
	return d
}

const (
	// pollEvery is how often Poll looks.
	pollEvery = 10 * time.Millisecond
	// pollFor is how long Poll goes on.
	pollFor = time.Minute
)

// Poll waits until cond holds, at the world's own pace, and ends the test when it does not within
// a minute. For what the world's ticks do, Wait is faster and misses none of them.
func Poll(tb testing.TB, what string, cond func() bool) {
	tb.Helper()
	for deadline := time.Now().Add(pollFor); !cond(); time.Sleep(pollEvery) {
		if time.Now().After(deadline) {
			tb.Fatalf("timed out waiting for %s", what)
		}
	}
}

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
//
// The sprint starts in the first look, so a frozen world (Scheduler.Freeze) runs no tick before
// it and is frozen again after the wait: a test that freezes its world runs ticks only in its waits.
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
	var started bool
	var err error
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
		if !started {
			started = true
			if err = sched.Sprint(world.MaxTickRun, nil); err != nil {
				met <- false
				return
			}
		}
		d.RunAt(pos, look)
	}
	d.RunAt(pos, look)
	select {
	case held := <-met:
		if err != nil {
			t.Fatal(err)
		}
		if !held {
			t.FailNow()
		}
	case <-time.After(2 * time.Minute):
		stop.Store(true)
		sched.StopSprint()
		t.Fatal("condition not met in time")
	}
}
