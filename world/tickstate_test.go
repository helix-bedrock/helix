package world

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// simCounter is a RegionTicker that counts each region's simulated ticks: AfterEntities runs
// once per simulated region tick.
type simCounter struct {
	mu sync.Mutex
	// n is how many simulated ticks each region (by ID) ran.
	n map[uint64]int
}

func (*simCounter) RandomTicks(uint32, uint8) bool                              { return false }
func (*simCounter) RandomTick(*Region, cube.Pos, uint32, uint8)                 {}
func (*simCounter) QueuedTick(*Region, cube.Pos, uint32)                        {}
func (*simCounter) Placed(*Region, cube.Pos, uint32, uint8)                     {}
func (*simCounter) NeighbourChanged(*Region, cube.Pos, cube.Pos, uint32, uint8) {}
func (*simCounter) ChunkTicked(*Region, mcdb.ChunkPos)                          {}
func (*simCounter) ChunkArrived(*Region, mcdb.ChunkPos)                         {}
func (*simCounter) RegionsMerged(*Region, *Region)                              {}
func (*simCounter) RegionSplit(*Region, *Region, func(mcdb.ChunkPos) bool)      {}
func (c *simCounter) AfterEntities(r *Region) {
	c.mu.Lock()
	c.n[r.ID()]++
	c.mu.Unlock()
}

// counts copies the counters.
func (c *simCounter) counts() map[uint64]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[uint64]int, len(c.n))
	for id, n := range c.n {
		out[id] = n
	}
	return out
}

// TestTickFreezeStepSprint checks, with two regions ticking on their own goroutines, that a
// freeze stops the simulation and the world's tick while regions keep serving work, that a
// step and a sprint run every region exactly the ticks asked for, and that the world goes
// back to what it was.
func TestTickFreezeStepSprint(t *testing.T) {
	reg := vanillaRegistry(t)
	counter := &simCounter{n: map[uint64]int{}}
	d, db := openDimWith(t, reg, t.TempDir(), func(c *Config) { c.Ticker = counter })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	for _, at := range []mcdb.ChunkPos{{0, 0}, {400, 400}} {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		defer v.Close()
		v.Move(at, 2)
	}
	waitFor(t, "two regions simulating", func() bool { return len(d.Regions()) == 2 && len(counter.counts()) == 2 })
	s := d.sched

	if err := s.Step(1); !errors.Is(err, ErrNotFrozen) {
		t.Fatalf("step while running: %v, want ErrNotFrozen", err)
	}
	if changed := s.Freeze(); !changed {
		t.Fatal("freeze reported no change")
	}
	if s.Freeze() {
		t.Error("a second freeze reported a change")
	}
	// A region tick that began before the freeze may still end.
	time.Sleep(3 * TickDuration)
	before, tick := counter.counts(), d.CurrentTick()
	time.Sleep(4 * TickDuration)
	for id, n := range counter.counts() {
		if n != before[id] {
			t.Errorf("region %d simulated %d ticks while frozen", id, n-before[id])
		}
	}
	if got := d.CurrentTick(); got != tick {
		t.Errorf("world tick moved %d while frozen", got-tick)
	}
	if st := s.TickState(); st.Mode != TickFrozen {
		t.Errorf("mode %v, want frozen", st.Mode)
	}
	// Frozen regions still run the work given to them.
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		if r.Simulating() {
			t.Error("a frozen region says it simulates")
		}
		if got := r.CurrentTick(); got != tick {
			t.Errorf("frozen region tick %d, want %d", got, tick)
		}
	})

	if err := s.Step(3); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the step to end", func() bool { return s.TickState().Mode == TickFrozen })
	time.Sleep(4 * TickDuration)
	for id, n := range counter.counts() {
		if n != before[id]+3 {
			t.Errorf("region %d simulated %d ticks in a step of 3", id, n-before[id])
		}
	}
	if got := d.CurrentTick(); got != tick+3 {
		t.Errorf("world tick moved %d in a step of 3", got-tick)
	}

	const sprint = 200
	done := make(chan SprintResult, 1)
	if err := s.Sprint(sprint, func(r SprintResult) { done <- r }); err != nil {
		t.Fatal(err)
	}
	var res SprintResult
	select {
	case res = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the sprint did not end")
	}
	if !res.Complete || res.Ticks != sprint || res.Ran != sprint || !res.Frozen || res.TPS() <= MaxTPS {
		t.Errorf("sprint result %+v", res)
	}
	if res.Took >= sprint*TickDuration {
		t.Errorf("sprint of %d ticks took %v, no faster than normal", sprint, res.Took)
	}
	time.Sleep(4 * TickDuration)
	for id, n := range counter.counts() {
		if n != before[id]+3+sprint {
			t.Errorf("region %d simulated %d ticks in a sprint of %d", id, n-before[id]-3, sprint)
		}
	}
	if got := d.CurrentTick(); got != tick+3+sprint {
		t.Errorf("world tick moved %d over the step and the sprint, want %d", got-tick, 3+sprint)
	}
	if st := s.TickState(); st.Mode != TickFrozen {
		t.Errorf("mode %v after a sprint from frozen, want frozen", st.Mode)
	}

	if !s.Unfreeze() {
		t.Error("unfreeze reported no change")
	}
	after := counter.counts()
	waitFor(t, "the regions to simulate again", func() bool {
		for id, n := range counter.counts() {
			if n <= after[id] {
				return false
			}
		}
		return true
	})
}

// TestSimGateCounts checks the gate arithmetic without regions: a frozen gate never runs, a
// step releases exactly its ticks to each gate however late it asks, and a gate that last
// ran before the freeze does not get a tick for it.
func TestSimGateCounts(t *testing.T) {
	s := NewScheduler(1)
	defer s.Close()
	s.SetCurrentTick(1000)
	var a, b SimGate
	s.Register(&a)
	s.Register(&b)
	if _, run := s.Advance(&a); !run {
		t.Fatal("a running world refused a tick")
	}
	s.Freeze()
	frozen := s.CurrentTick()
	for range 5 {
		if _, run := s.Advance(&a); run {
			t.Fatal("a frozen gate ran")
		}
	}
	if err := s.Step(0); !errors.Is(err, ErrTickCount) {
		t.Errorf("step 0: %v, want ErrTickCount", err)
	}
	// A long tick length: only the step's first tick is released at once.
	s.SetTickLength(time.Hour)
	if err := s.Step(2); err != nil {
		t.Fatal(err)
	}
	if tick, run := s.Advance(&a); !run || tick != frozen+1 {
		t.Errorf("first step tick: tick %d run %v, want %d true", tick, run, frozen+1)
	}
	if _, run := s.Advance(&a); run {
		t.Error("the step's second tick ran before it was due")
	}
	if st := s.TickState(); st.Mode != TickStepping || st.Left != 1 {
		t.Errorf("state %+v, want stepping with 1 left", st)
	}
	// A sprint releases everything at once, to each gate separately.
	if err := s.Sprint(10, nil); err != nil {
		t.Fatal(err)
	}
	for _, g := range []*SimGate{&a, &b} {
		n := 0
		for range 50 {
			if _, run := s.Advance(g); run {
				n++
			}
		}
		// The sprint starts where the furthest gate is (a, one tick into the step): b skips
		// to it, and both run the sprint's 10.
		const want = 10
		if n != want {
			t.Errorf("gate ran %d ticks, want %d", n, want)
		}
	}
	waitFor(t, "the sprint to end", func() bool { return s.TickState().Mode == TickFrozen })
	if got := s.CurrentTick(); got != frozen+11 {
		t.Errorf("world tick %d after step 2 and sprint 10, want %d", got, frozen+11)
	}
}

// TestFreezeStopsEveryPart freezes the world again and again while a part takes its ticks as
// fast as it can: once Freeze returned, no part may be past the world's tick, or it would run
// one tick fewer in the next step than the others.
func TestFreezeStopsEveryPart(t *testing.T) {
	s := NewScheduler(1)
	defer s.Close()
	s.SetCurrentTick(1000)
	s.SetTickLength(time.Hour)
	var g SimGate
	s.Register(&g)
	var asked atomic.Int64
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				s.Advance(&g)
				asked.Add(1)
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	for i := range 20000 {
		s.Freeze()
		tick := s.CurrentTick()
		// The turn under way when the world froze, and one more.
		for n := asked.Load(); asked.Load() < n+2; {
			runtime.Gosched()
		}
		if got := s.TickOf(&g); got > tick {
			t.Fatalf("freeze %d: the part is at tick %d, the world at %d", i, got, tick)
		}
		s.Unfreeze()
	}
}

// TestSprintTimeout checks that a sprint waiting for a part that never ticks ends once its time is up.
func TestSprintTimeout(t *testing.T) {
	s := NewScheduler(1)
	defer s.Close()
	s.SetTickLength(time.Hour)
	s.SetSprintTimeout(time.Millisecond)
	var g SimGate
	s.Register(&g)
	done := make(chan SprintResult, 1)
	if err := s.Sprint(5, func(r SprintResult) { done <- r }); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.Complete || r.Ran != 0 {
		t.Errorf("result %+v, want not complete, none ran", r)
	}
}

// TestSprintRestoresAndStops checks that a sprint of a running world leaves it running,
// that a stopped sprint reports how far it got and leaves the world's tick there, that a
// second sprint takes the first one's place, and that freezing during a sprint decides what
// the world goes back to.
func TestSprintRestoresAndStops(t *testing.T) {
	s := NewScheduler(1)
	defer s.Close()
	s.SetCurrentTick(500)
	s.SetTickLength(time.Hour)
	var g SimGate
	s.Register(&g)
	run := func(n int) {
		for range n {
			s.Advance(&g)
		}
	}
	done := make(chan SprintResult, 4)
	report := func(r SprintResult) { done <- r }

	// From running, to the end: running again.
	if err := s.Sprint(5, report); err != nil {
		t.Fatal(err)
	}
	if st := s.TickState(); st.Mode != TickSprinting || st.Left != 5 || st.Resume != TickRunning {
		t.Errorf("state %+v, want sprinting, 5 left, resuming running", st)
	}
	run(5)
	if r := <-done; !r.Complete || r.Ran != 5 || r.Frozen {
		t.Errorf("result %+v, want complete, 5 ran, not frozen", r)
	}
	if st := s.TickState(); st.Mode != TickRunning || st.Tick != 505 {
		t.Errorf("state %+v, want running at 505", st)
	}

	// Stopped after 3 of 10: the world's tick is where the part got to.
	if err := s.Sprint(10, report); err != nil {
		t.Fatal(err)
	}
	run(3)
	if !s.StopSprint() {
		t.Error("StopSprint found no sprint")
	}
	if r := <-done; r.Complete || r.Ran != 3 || r.Ticks != 10 {
		t.Errorf("result %+v, want incomplete with 3 of 10", r)
	}
	if st := s.TickState(); st.Mode != TickRunning || st.Tick != 508 {
		t.Errorf("state %+v, want running at 508", st)
	}
	if s.StopSprint() {
		t.Error("StopSprint found a sprint after it ended")
	}

	// A second sprint replaces the first; a freeze meanwhile is what the world returns to.
	if err := s.Sprint(10, report); err != nil {
		t.Fatal(err)
	}
	run(2)
	if !s.Freeze() {
		t.Error("freeze during a sprint reported no change")
	}
	if err := s.Sprint(4, report); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.Complete || r.Ran != 2 {
		t.Errorf("replaced sprint's result %+v, want incomplete with 2", r)
	}
	n := 0
	for range 20 {
		if _, ok := s.Advance(&g); ok {
			n++
		}
	}
	if n != 4 {
		t.Errorf("the second sprint ran %d ticks, want 4", n)
	}
	if r := <-done; !r.Complete || r.Ran != 4 || !r.Frozen {
		t.Errorf("result %+v, want complete, 4 ran, frozen", r)
	}
	if st := s.TickState(); st.Mode != TickFrozen || st.Tick != 514 {
		t.Errorf("state %+v, want frozen at 514", st)
	}

	// A step can be stopped, and only a frozen world steps.
	if err := s.Step(5); err != nil {
		t.Fatal(err)
	}
	if !s.StopStep() || s.StopStep() {
		t.Error("StopStep: want true once, then false")
	}
	if st := s.TickState(); st.Mode != TickFrozen || st.Tick != 515 {
		t.Errorf("state %+v, want frozen at 515 (the step's first tick was released)", st)
	}
}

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

// TestFrozenKeepsRiddenTicking checks that while the world's ticks are frozen an entity
// stops thinking unless it is kept ticking each tick, as what a player rides is, and that a
// player's own entity is never frozen.
func TestFrozenKeepsRiddenTicking(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	// The zone holds the chunk only now: an entity added before leaves with it.
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("the zone never loaded")
	}
	var mu sync.Mutex
	thinks := map[string]int{}
	count := func(name string) func(*Entity) {
		return func(*Entity) {
			mu.Lock()
			thinks[name]++
			mu.Unlock()
		}
	}
	read := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		return map[string]int{"mob": thinks["mob"], "ridden": thinks["ridden"], "player": thinks["player"]}
	}
	spawn := func(*Entity) []packet.Packet { return nil }
	at := mgl32.Vec3{8, 0, 8}
	var ridden *Entity
	d.AddEntity(EntityConfig{UniqueID: 1, RuntimeID: 1, Pos: at, Spawn: spawn, TickAnywhere: true, Think: count("mob")})
	// As a boat or a horse: it ticks only while its chunk does, and no chunk ticks while frozen.
	ridden = d.AddEntity(EntityConfig{UniqueID: 2, RuntimeID: 2, Pos: at, Spawn: spawn, Think: count("ridden")})
	// The player's tick keeps its ride ticking, as player.Player does.
	d.AddEntity(EntityConfig{UniqueID: 3, RuntimeID: 3, Pos: at, Spawn: spawn, Viewer: v, Think: count("player"), Input: func(e *Entity) {
		if r := e.Region(); r != nil && !r.Simulating() {
			r.KeepTicking(ridden)
		}
	}})
	waitFor(t, "every entity to think", func() bool {
		got := read()
		return got["mob"] > 0 && got["ridden"] > 0 && got["player"] > 0
	})
	d.sched.Freeze()
	time.Sleep(3 * TickDuration)
	before := read()
	time.Sleep(6 * TickDuration)
	after := read()
	if after["mob"] != before["mob"] {
		t.Errorf("a mob thought %d times while frozen", after["mob"]-before["mob"])
	}
	if after["ridden"] <= before["ridden"] {
		t.Error("a ridden entity did not think while frozen")
	}
	if after["player"] <= before["player"] {
		t.Error("a player's entity did not think while frozen")
	}
}
