package circuit_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// farRing is a loop of repeaters of delay 4 in one chunk, two rows joined by wire, in which a
// pulse runs round: where it is tells how many redstone ticks ran.
type farRing struct {
	at mcdb.ChunkPos
	// steps are its repeaters in the order the pulse takes them.
	steps []cube.Pos
}

// buildRing makes a ring in the loaded chunk at and sets a pulse off in it.
func buildRing(t *testing.T, w *testWorld, at mcdb.ChunkPos) *farRing {
	t.Helper()
	g := &farRing{at: at}
	pos := func(x, z int) cube.Pos { return cube.Pos{int(at[0])<<4 + x, surfaceY, int(at[1])<<4 + z} }
	wire := w.state(t, "minecraft:redstone_wire", nil)
	rep := func(dir string) uint32 {
		return w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": dir, "repeater_delay": int32(3)})
	}
	east, west := rep("west"), rep("east")
	source := w.state(t, "minecraft:redstone_block", nil)
	g.run(t, w, func(r *world.Region) {
		for x := 3; x <= 13; x++ {
			place(r, pos(x, 3), east)
			g.steps = append(g.steps, pos(x, 3))
		}
		for x := 13; x >= 3; x-- {
			place(r, pos(x, 6), west)
			g.steps = append(g.steps, pos(x, 6))
		}
		for z := 3; z <= 6; z++ {
			place(r, pos(14, z), wire)
			place(r, pos(2, z), wire)
		}
		place(r, pos(1, 4), source)
	})
	g.wait(t, w, "the pulse never set off", func(r *world.Region) bool { return w.circuits.Signal(r, g.steps[0]) > 0 })
	g.run(t, w, func(r *world.Region) { place(r, pos(1, 4), w.reg.Blocks.Air()) })
	return g
}

// run runs fn on the region of the ring's chunk, which must be loaded.
func (g *farRing) run(t *testing.T, w *testWorld, fn func(r *world.Region)) {
	t.Helper()
	done := make(chan struct{})
	if !w.d.RunIfLoaded(g.at, func(r *world.Region) { fn(r); close(done) }) {
		t.Fatal("the ring's chunk is not loaded")
	}
	<-done
}

// loaded reports whether the ring's chunk is loaded.
func (g *farRing) loaded(w *testWorld) bool {
	is := make(chan bool, 1)
	return w.d.RunIfLoaded(g.at, func(r *world.Region) { is <- r.ChunkLoaded(g.at) }) && <-is
}

// wait waits until cond holds on the ring's region.
func (g *farRing) wait(t *testing.T, w *testWorld, what string, cond func(r *world.Region) bool) {
	t.Helper()
	for deadline := time.Now().Add(testwait.Limit); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		ok := false
		g.run(t, w, func(r *world.Region) { ok = cond(r) })
		if ok {
			return
		}
	}
	t.Fatal(what)
}

// front is the step the front of the pulse is at, -1 when it is lost. Runs: owner of the region.
func (g *farRing) front(w *testWorld, r *world.Region) int {
	at, n := -1, len(g.steps)
	for i := range g.steps {
		if w.circuits.Signal(r, g.steps[i]) > 0 && w.circuits.Signal(r, g.steps[(i+1)%n]) == 0 {
			at = i
		}
	}
	return at
}

// place is front, asked from the test.
func (g *farRing) place(t *testing.T, w *testWorld) int {
	t.Helper()
	at := -1
	g.run(t, w, func(r *world.Region) { at = g.front(w, r) })
	return at
}

// ringTicks counts the ticks a ring's region has run while the ring's chunk was loaded.
type ringTicks struct {
	g       *farRing
	w       *testWorld
	n       int
	stopped bool
}

// ticks starts counting. The chunk may not be loaded yet. Once it was counted and comes back after
// being gone, it is counted from the tick it loads in: its circuit runs from there, and a look
// for it from the test may come ticks later.
func (g *farRing) ticks(w *testWorld) *ringTicks {
	c := &ringTicks{g: g, w: w, stopped: true}
	w.d.SetChunkHooks(&world.ChunkHooks{Loaded: func(_ *world.Region, pos mcdb.ChunkPos, _ bool) {
		if pos == g.at && c.stopped {
			c.stopped = false
			c.n++
			c.next()
		}
	}})
	return c
}

// resume goes on counting when the chunk is loaded, false when it is not.
func (c *ringTicks) resume() bool {
	on := make(chan bool, 1)
	return c.w.d.RunIfLoaded(c.g.at, func(r *world.Region) {
		if !r.ChunkLoaded(c.g.at) {
			on <- false
			return
		}
		if c.stopped {
			c.stopped = false
			c.next()
		}
		on <- true
	}) && <-on
}

// next counts the region's next tick, until the chunk is gone.
func (c *ringTicks) next() {
	if !c.w.d.RunIfLoaded(c.g.at, func(r *world.Region) {
		if !r.ChunkLoaded(c.g.at) {
			c.stopped = true
			return
		}
		c.n++
		c.next()
	}) {
		c.stopped = true
	}
}

// ringMark is where a ring's pulse was, and after how many ticks.
type ringMark struct{ step, ticks int }

// mark reads both in one tick.
func (c *ringTicks) mark(t *testing.T) ringMark {
	t.Helper()
	var m ringMark
	c.g.run(t, c.w, func(r *world.Region) { m = ringMark{step: c.g.front(c.w, r), ticks: c.n} })
	if m.step < 0 {
		t.Fatal("the pulse is lost")
	}
	return m
}

// inStep fails the test unless the pulse went a step on for every eight ticks since from, as a
// repeater of delay 4 takes, give or take one step. Each region goes by its own ticks, which on
// a busy machine are not another region's: so a ring is not compared with one elsewhere.
func (c *ringTicks) inStep(t *testing.T, from ringMark, when string) {
	t.Helper()
	to, n := c.mark(t), len(c.g.steps)
	went, want := (to.step-from.step+n)%n, (to.ticks-from.ticks)/8
	t.Logf("%s: %d steps in %d ticks", when, went, to.ticks-from.ticks)
	if off := ((went-want)%n + n) % n; off > 1 && off < n-1 {
		t.Fatalf("%s the pulse went %d steps in %d ticks, want %d", when, went, to.ticks-from.ticks, want%n)
	}
}

// awaitStep waits until the ring's pulse is n steps on from where it is.
func (g *farRing) awaitStep(t *testing.T, w *testWorld, n int) {
	t.Helper()
	for ; n > 0; n-- {
		next := (g.place(t, w) + 1) % len(g.steps)
		g.wait(t, w, "the pulse stopped", func(r *world.Region) bool { return w.circuits.Signal(r, g.steps[next]) > 0 })
	}
}

// TestClockRunsAcrossTheView is what BDS 1.26.70 does (measured): a clock of repeaters far past
// the ticking chunks but in the view goes on as one that ticks does, while its blocks keep
// their look; out of the view it stands still, and back in it, it goes on where it stopped.
func TestClockRunsAcrossTheView(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	keep := w.d.KeepLoaded(world.Chunks(mcdb.ChunkPos{200, 0}), true)
	t.Cleanup(keep.Release)
	ref := &farRing{at: mcdb.ChunkPos{200, 0}}
	for deadline := time.Now().Add(testwait.Limit); !ref.loaded(w); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the ticket's chunk never loaded")
		}
	}
	ref = buildRing(t, w, ref.at)
	ring := buildRing(t, w, mcdb.ChunkPos{0, 0})
	// The view takes hold of the chunk at its look every ten ticks; before it only the zone has it.
	w.pass(15)
	clock := ring.ticks(w)
	if !clock.resume() {
		t.Fatal("the ring's chunk is not loaded")
	}
	start := clock.mark(t)

	// Nine chunks away it does not tick, and nothing reaches it.
	w.leave.Move(mcdb.ChunkPos{9, 0}, 12)
	var looks []uint32
	look := func(r *world.Region) []uint32 {
		s := make([]uint32, 0, len(ring.steps))
		for _, p := range ring.steps {
			b, _ := r.Block(p, 0)
			s = append(s, b)
		}
		return s
	}
	ref.awaitStep(t, w, 2)
	ring.run(t, w, func(r *world.Region) { looks = look(r) })
	ref.awaitStep(t, w, 6)
	clock.inStep(t, start, "in the view")
	ring.run(t, w, func(r *world.Region) {
		for i, b := range look(r) {
			if b != looks[i] {
				t.Errorf("repeater %d changed its look in a chunk that does not tick", i)
			}
		}
	})

	// Out of the view it goes, and stands still: the ticks are counted while its chunk is there.
	start = clock.mark(t)
	w.leave.Move(mcdb.ChunkPos{60, 0}, 12)
	for deadline := time.Now().Add(testwait.Limit); ring.loaded(w); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the ring's chunk stayed loaded out of every view")
		}
	}
	ref.awaitStep(t, w, 6)
	w.leave.Move(mcdb.ChunkPos{9, 0}, 12)
	for deadline := time.Now().Add(testwait.Limit); !clock.resume(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the ring's chunk did not come back with the view")
		}
	}
	ref.awaitStep(t, w, 1)
	clock.inStep(t, start, "over the time out of the view")
	start = clock.mark(t)
	ref.awaitStep(t, w, 5)
	clock.inStep(t, start, "back in the view")

	// Close to it, its blocks show where it is.
	w.leave.Move(mcdb.ChunkPos{}, 12)
	ring.wait(t, w, "its blocks never showed the pulse", func(r *world.Region) bool {
		for i, b := range look(r) {
			if (w.reg.Blocks.Name(b) == "minecraft:powered_repeater") != (w.circuits.Signal(r, ring.steps[i]) > 0) {
				return false
			}
		}
		return true
	})
}

// TestClockOnlySeen has a clock run that no player came close to since the world opened: the
// chunk is only read to be sent, which is enough to know it has one.
func TestClockOnlySeen(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	ring := buildRing(t, w, mcdb.ChunkPos{0, 0})
	ring.awaitStep(t, w, 2)
	w.leave.Close()
	if err := w.d.Close(); err != nil {
		t.Fatal(err)
	}
	w.open(t)
	v := w.d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{9, 0}, 12)
	for deadline := time.Now().Add(testwait.Limit); !ring.loaded(w); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the clock's chunk was never held")
		}
	}
	ring.awaitStep(t, w, 4)
}

// TestClockLineHeldAcross has the chunk a clock's wire runs on into held with the clock's own,
// though it has no part that runs on its own, and both let go out of the view.
func TestClockLineHeldAcross(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	here, beside := &farRing{at: mcdb.ChunkPos{0, 0}}, &farRing{at: mcdb.ChunkPos{1, 0}}
	w.run(func(r *world.Region) {
		wire := w.state(t, "minecraft:redstone_wire", nil)
		for x := 12; x <= 19; x++ {
			place(r, cube.Pos{x, surfaceY, 8}, wire)
		}
		place(r, cube.Pos{11, surfaceY, 8}, w.state(t, "minecraft:redstone_torch", map[string]any{"torch_facing_direction": "top"}))
	})
	at := cube.Pos{19, surfaceY, 8}
	beside.wait(t, w, "the wire never got power", func(r *world.Region) bool { return w.circuits.Signal(r, at) == 8 })
	// The chunks to hold are looked for every ten ticks. Before the first look only the zone has
	// them, and they would go with it for as long as it takes to load them again.
	w.pass(15)
	w.leave.Move(mcdb.ChunkPos{-9, 0}, 12)
	time.Sleep(time.Second)
	if !here.loaded(w) || !beside.loaded(w) {
		t.Fatal("a chunk of the clock went though it is in the view")
	}
	beside.run(t, w, func(r *world.Region) {
		if got := w.circuits.Signal(r, at); got != 8 {
			t.Errorf("the wire's end has %d, want 8", got)
		}
	})
	w.leave.Move(mcdb.ChunkPos{-60, 0}, 12)
	for deadline := time.Now().Add(testwait.Limit); here.loaded(w) || beside.loaded(w); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the clock's chunks stayed loaded out of every view")
		}
	}
}

// TestClockInDeclaredArea has a clock run in a player's spawn area that no player has seen
// since the server started: on BDS that area is loaded, so its circuits run.
func TestClockInDeclaredArea(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	ring := buildRing(t, w, mcdb.ChunkPos{0, 0})
	ring.awaitStep(t, w, 2)
	w.leave.Close()
	if err := w.d.Close(); err != nil {
		t.Fatal(err)
	}
	w.open(t)
	keep := w.d.KeepLoaded(world.Chunks(mcdb.ChunkPos{200, 0}), true)
	t.Cleanup(keep.Release)
	spawn := w.d.NewAreaHold(world.HolderSpawn)
	t.Cleanup(spawn.Release)
	spawn.MoveAround(8, 8, 112)
	for deadline := time.Now().Add(testwait.Limit); !ring.loaded(w); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the clock's chunk in the spawn area was never held")
		}
	}
	ring.awaitStep(t, w, 4)
	spawn.Release()
	for deadline := time.Now().Add(testwait.Limit); ring.loaded(w); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the clock's chunk stayed held after the spawn area went")
		}
	}
}
