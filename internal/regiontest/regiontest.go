// Package regiontest opens dimensions for tests and runs parts of the tests on their regions.
//
// API: internal (tests only).
package regiontest

import (
	"maps"
	"math"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// OpenFlat opens a new world's overworld with vanilla's flat land over reg, in a folder of the
// test's own, and closes it when the test ends. edit, when not nil, changes the configuration
// first.
func OpenFlat(tb testing.TB, reg *registry.Registry, edit func(*world.Config)) *world.Dimension {
	tb.Helper()
	d, db := OpenFlatIn(tb, reg, tb.TempDir(), edit)
	tb.Cleanup(func() {
		if err := d.Close(); err != nil {
			tb.Errorf("close the dimension: %v", err)
		}
		if err := db.Close(); err != nil {
			tb.Errorf("close the world: %v", err)
		}
	})
	return d
}

// OpenFlatIn is OpenFlat for the world in dir, which the caller closes: the dimension, then its
// store.
func OpenFlatIn(tb testing.TB, reg *registry.Registry, dir string, edit func(*world.Config)) (*world.Dimension, *mcdb.DB) {
	tb.Helper()
	db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(tb)}.Open(dir)
	if err != nil {
		tb.Fatal(err)
	}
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
	return d, db
}

// LoadedChunks counts the chunks loaded in every region of d. Runs: anywhere.
func LoadedChunks(d *world.Dimension) int {
	n := 0
	for _, r := range d.Regions() {
		n += r.Chunks
	}
	return n
}

// ChunkOf is the chunk a point is in.
func ChunkOf(pos mgl32.Vec3) mcdb.ChunkPos {
	return world.ChunkPos(int32(math.Floor(float64(pos[0]))), int32(math.Floor(float64(pos[2]))))
}

// EntitiesIn gives the entities r keeps in the chunk at pos. Runs: r's region.
func EntitiesIn(r *world.Region, pos mcdb.ChunkPos) []*world.Entity {
	return slices.DeleteFunc(r.AppendEntities(nil), func(e *world.Entity) bool { return e.Chunk() != pos })
}

// Join puts e into d and waits until it is in a region. The chunk at 0,0 stays loaded and ticks
// until the test ends.
func Join(tb testing.TB, d *world.Dimension, e *world.Entity) {
	tb.Helper()
	tb.Cleanup(d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true).Release)
	d.Add(e)
	// An entity joins its region on that region's tick.
	Poll(tb, "the entity in a region", func() bool { return e.Region() != nil })
}

// SetNamed places the block of that name; states are the block states that are not the default's.
// Runs: r's region.
func SetNamed(tb testing.TB, blocks *registry.Blocks, r *world.Region, pos cube.Pos, name string, states map[string]any) {
	tb.Helper()
	id, ok := blocks.Block(name)
	if !ok {
		tb.Fatalf("no block %s", name)
	}
	if states != nil {
		all := maps.Clone(blocks.States(id))
		if all == nil {
			all = map[string]any{}
		}
		maps.Copy(all, states)
		if id, ok = blocks.StateID(name, all); !ok {
			tb.Fatalf("no state of %s: %v", name, states)
		}
	}
	if !r.SetBlock(pos, 0, id) {
		tb.Fatalf("could not place %s", name)
	}
}

// Surface returns the height of the first air above the ground at x, z in the Overworld, 0 for none.
// Runs: r's region.
func Surface(r *world.Region, air uint32, x, z int) int {
	for y := surfaceFrom; y > surfaceTo; y-- {
		if b, ok := r.Block(cube.Pos{x, y, z}, 0); ok && b != air {
			return y + 1
		}
	}
	return 0
}

const (
	// surfaceFrom and surfaceTo are the heights Surface looks between, downwards.
	surfaceFrom, surfaceTo = 100, -64
)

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

const (
	// waitLimit is how long Wait waits at most, not counting the time the whole machine stands still.
	waitLimit = 2 * time.Minute
	// waitLook is how often it looks at the clock.
	waitLook = 100 * time.Millisecond
)

// Wait runs cond on the region owning the chunk at pos in every one of its ticks until it holds. It misses no tick
// on a busy machine while something keeps the chunk loaded, so what cond waits for may last a single
// one. cond may end the test (Fatal).
//
// The world sprints meanwhile: its ticks run one after the other without the time between them, so
// a wait of hundreds of ticks costs their work only. It is back at the normal pace when the tick
// in which cond holds ends. What cond waits for must come from the ticks, not from the time.
//
// The sprint starts in the first look, so a frozen world (Scheduler.Freeze) runs no tick before
// it and is frozen again after the wait: a test that freezes its world runs ticks only in its waits.
func Wait(t testing.TB, d *world.Dimension, pos mcdb.ChunkPos, cond func(r *world.Region) bool) {
	t.Helper()
	limit, over := make(chan time.Time, 1), make(chan struct{})
	defer close(over)
	go func() {
		// Short looks at the clock, not one long one: a machine that stands still for minutes uses up one.
		tick := time.NewTicker(waitLook)
		defer tick.Stop()
		for range waitLimit / waitLook {
			select {
			case <-tick.C:
			case <-over:
				return
			}
		}
		limit <- time.Now()
	}()
	sprint(t, d, pos, limit, cond)
}

// sprint is Wait with its time limit, which may be nil for none.
func sprint(t testing.TB, d *world.Dimension, pos mcdb.ChunkPos, limit <-chan time.Time, cond func(r *world.Region) bool) {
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
		// The first look starts it, and a later one again if it ran out of its own time.
		if !sched.Sprinting() {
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
	case <-limit:
		stop.Store(true)
		sched.StopSprint()
		t.Fatal("condition not met in time")
	}
}

// Ticks runs fn on the region owning the chunk at pos in n of its ticks, once in each. They run one after the other
// without the time between them and none is left out, so what happens only in every so many ticks happens on a busy
// machine too. The ticks are the only limit: a machine that stands still for minutes only makes it slower. A
// frozen world is frozen again after it. fn may end the test (Fatal).
func Ticks(tb testing.TB, d *world.Dimension, pos mcdb.ChunkPos, n int, fn func(r *world.Region)) {
	tb.Helper()
	// Without it the chunk is loaded anew for every call, which takes a tick each time.
	held := d.KeepLoaded(world.Chunks(pos), false)
	defer held.Release()
	ran, last := 0, int64(-1)
	sprint(tb, d, pos, nil, func(r *world.Region) bool {
		if now := r.CurrentTick(); now != last {
			last = now
			fn(r)
			ran++
		}
		return ran >= n
	})
}
