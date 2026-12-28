package world

import (
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Scheduler is the clock and the schedule of one world, shared by its dimensions (RFC 0002,
// "Scheduling"): the world's tick, how long a tick is, freezing, stepping and sprinting. Every
// region has its own 20 TPS schedule and ticks on the Workers, which several worlds may share.
type Scheduler struct {
	// workers tick the regions; ownWorkers says they are closed with the scheduler.
	workers    *Workers `image:"-"`
	ownWorkers bool
	// handed counts the regions the workers took out of the queue and did not finish with yet.
	handed sync.WaitGroup
	// left is set once the scheduler closed and none of its regions is queued. Under workers.mu.
	left bool
	// regions counts the regions of every dimension of the world.
	regions atomic.Int32
	// seenOutside is set once something on no region, such as a plugin's command, looked
	// through the entities (Dimension.AppendSeen).
	seenOutside atomic.Bool

	mu sync.Mutex
	// stop is closed, under mu, when the scheduler closes.
	stop chan struct{}
	once sync.Once
	// clock is the world's tick clock: a tick count and when it was set.
	clock atomic.Pointer[tickClock]
	// length is a tick's length in nanoseconds, 0 for TickDuration (SetTickLength).
	length atomic.Int64
	// panicked is told of a panic in a tick or a chunk job (SetPanicHandler).
	panicked atomic.Pointer[PanicHandler]
	// gates are the simulating parts a sprint waits for (Register). Under mu.
	gates []*SimGate
	// sprint is the sprint in progress, nil for none. Under mu.
	sprint *sprintRun
	// sprintTimeout is how long a sprint may take, 0 for DefaultSprintTimeout. Under mu.
	sprintTimeout time.Duration
	// sprinting is set while sprint is, read by Pace without the lock.
	sprinting atomic.Bool
	// sprintWG waits for the sprint's watcher when the scheduler closes.
	sprintWG sync.WaitGroup
	// times are the last simulated region tick times, for TickTimes.
	times tickTimes
	// checks counts the world-wide checks of every entity's chunk asked for in any dimension
	// (Dimension.CheckEntityChunks), for the stray ones that wait for the next
	// (Region.settleStrays).
	checks atomic.Uint64
	// entries counts the entities that came into a chunk, in any dimension (Entity.entered).
	entries atomic.Uint64
	// owners and flyers are the world's lists of entities and of projectiles, and ticked the
	// entities that ticked this tick in every region, for the projectiles' order
	// (Region.flightOrder).
	owners, flyers slotList
	ticked         atomic.Int64
	// fuses is the world's list of primed fuses, for the order they burn in (Region.burnFuses).
	fuses slotList
	// seeds seeds the generators of the regions and dimensions (newRandom).
	seeds lockedSource
}

// PanicHandler is told of a panic the world recovered: what was panicked with and the stack.
// The panicking region stops ticking, so the server should stop. Runs: the goroutine that
// panicked.
type PanicHandler func(v any, stack []byte)

// SetPanicHandler sets what is told when a region's tick or a chunk job panics; nil only logs.
// Safe from any goroutine.
func (s *Scheduler) SetPanicHandler(fn PanicHandler) {
	if fn == nil {
		s.panicked.Store(nil)
		return
	}
	s.panicked.Store(&fn)
}

// recovered is deferred around ticks and jobs: it recovers a panic and passes it on, so one
// goroutine's panic does not kill the process before the players are told.
func (s *Scheduler) recovered(log *slog.Logger) {
	v := recover()
	if v == nil {
		return
	}
	s.report(log, v, debug.Stack())
}

// report passes a panic on to the handler, or logs it when there is none.
func (s *Scheduler) report(log *slog.Logger, v any, stack []byte) {
	if fn := s.panicked.Load(); fn != nil {
		(*fn)(v, stack)
		return
	}
	log.Error("World goroutine panicked", "panic", v, "stack", string(stack))
}

// tickClock is the world's tick count: tick at start, one more every length since.
type tickClock struct {
	// tick is the world's tick at start.
	tick int64
	// start is when the clock was set.
	start time.Time
	// length is a tick's length: TickDuration unless SetTickLength changed it.
	length time.Duration
	// gated says the simulation is frozen, stepping or sprinting (tickstate.go): the clock
	// then advances at most limit ticks past tick, and a part simulates only up to it.
	gated bool
	// limit is how many ticks a gated clock may still advance: 0 frozen, the ticks of a step.
	limit int64
	// floor is the world tick the gating began at: a part that last simulated before it
	// counts as being at it, so no part runs a tick the freeze already stopped.
	floor int64
}

// SetCurrentTick sets the world's tick, level.dat's currentTick, to tick
// now; it then advances one every tick length. Safe from any goroutine.
func (s *Scheduler) SetCurrentTick(tick int64) {
	s.clock.Store(&tickClock{tick: tick, start: time.Now(), length: s.TickLength()})
}

// SetTickLength changes how long a tick is, TickDuration (20 ticks a second) by default: a
// test and debugging tool to run the world faster or slower than BDS. Every region ticks
// at the new rate from its next tick on, and the world's tick (CurrentTick, so scheduled
// block ticks and the time of day) counts at it from now. Lengths below MinTickLength are
// raised to it. Safe from any goroutine.
func (s *Scheduler) SetTickLength(length time.Duration) {
	length = max(length, MinTickLength)
	s.mu.Lock()
	defer s.mu.Unlock()
	c, t := s.clock.Load(), time.Now()
	tick := c.now(t)
	s.length.Store(int64(length))
	// A frozen world stays frozen, and a step keeps the ticks it has left.
	s.clock.Store(&tickClock{tick: tick, start: t, length: length, gated: c.gated, limit: max(c.tick+c.limit-tick, 0), floor: c.floor})
}

// TickLength is how long a tick is: TickDuration unless SetTickLength changed it. Safe from
// any goroutine.
func (s *Scheduler) TickLength() time.Duration {
	if l := s.length.Load(); l > 0 {
		return time.Duration(l)
	}
	return TickDuration
}

// CurrentTick returns the world's tick: the one set plus the ticks since. It stands still
// while the ticks are frozen, and during a step or sprint it is the tick released so far.
// Every region and dimension ticking on s shares it, so tick times stay
// valid when chunks move between regions. Safe from any goroutine.
func (s *Scheduler) CurrentTick() int64 {
	return s.clock.Load().now(time.Now())
}

// NewScheduler returns a scheduler with n tick goroutines of its own (NewWorkers), for a world that
// shares them with no other. Call Close after closing every dimension that uses it.
func NewScheduler(n int) *Scheduler {
	s := NewWorkers(n).NewScheduler()
	s.ownWorkers = true
	return s
}

// Close ends the world's sprint and waits for its regions' ticks; those still scheduled are not
// ticked again. The workers and the other worlds on them go on, unless they are the scheduler's
// own. Closing again does nothing. Runs: anywhere but a region.
func (s *Scheduler) Close() {
	s.once.Do(func() {
		// Under mu, so that no sprint begins after it.
		s.mu.Lock()
		close(s.stop)
		s.mu.Unlock()
		s.workers.leave(s)
		s.sprintWG.Wait()
		if s.ownWorkers {
			s.workers.Close()
		}
	})
}
