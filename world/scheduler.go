package world

import (
	"container/heap"
	"log/slog"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Scheduler ticks regions on a pool of goroutines (RFC 0002, "Scheduling").
// Every region has its own 20 TPS schedule; the region whose tick is due
// earliest runs first, so a slow region never slows the others. One
// Scheduler is shared by every dimension of a server.
type Scheduler struct {
	// regions counts the regions of every dimension of the world.
	regions atomic.Int32
	// seenOutside is set once something on no region, such as a plugin's command, looked
	// through the entities (Dimension.AppendSeen).
	seenOutside atomic.Bool

	mu    sync.Mutex
	queue regionQueue
	wake  chan struct{}
	work  chan *Region
	stop  chan struct{}
	wg    sync.WaitGroup
	once  sync.Once
	seq   atomic.Uint64
	// clock is the world's tick clock: a tick count and when it was set.
	clock atomic.Pointer[tickClock]
	// length is a tick's length in nanoseconds, 0 for TickDuration (SetTickLength).
	length atomic.Int64
	// panicked is told of a panic in a tick or a chunk job (SetPanicHandler).
	panicked atomic.Pointer[PanicHandler]
	// help hands a region's parallel phase to idle helpers (Region.Parallel).
	help     chan *parallelJob
	helpWG   sync.WaitGroup
	helpOnce sync.Once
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

// NewScheduler starts a scheduler with n tick goroutines; 0 means one per
// CPU. With 1, regions tick one after another in a fixed order. Call Close
// after closing every dimension that uses it.
func NewScheduler(n int) *Scheduler {
	if n <= 0 {
		n = runtime.GOMAXPROCS(0)
	}
	s := &Scheduler{wake: make(chan struct{}, 1), work: make(chan *Region), stop: make(chan struct{})}
	s.SetCurrentTick(0)
	s.startHelpers(n)
	s.wg.Add(n + 1)
	go s.dispatch()
	for range n {
		go s.tickRegions()
	}
	return s
}

// tickRegions ticks the regions dispatch hands out until the scheduler closes. A tick that ends
// the goroutine is reported as a panic, and another goroutine takes this one's place.
func (s *Scheduler) tickRegions() {
	var r *Region
	defer func() {
		if r == nil {
			s.wg.Done()
			return
		}
		go s.tickRegions()
		s.report(r.d.log, errTickExit, debug.Stack())
	}()
	for next := range s.work {
		r = next
		r.d.tickSafely(r)
		r = nil
	}
}

// Close stops the scheduler. Regions still scheduled are not ticked again.
func (s *Scheduler) Close() {
	s.once.Do(func() { close(s.stop) })
	s.wg.Wait()
	s.sprintWG.Wait()
	s.helpOnce.Do(s.stopHelpers)
}

// schedule queues r for its tick at r.next.
func (s *Scheduler) schedule(r *Region) {
	s.mu.Lock()
	heap.Push(&s.queue, r)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// dispatch hands each region to a tick goroutine when its tick is due.
func (s *Scheduler) dispatch() {
	defer s.wg.Done()
	defer close(s.work)
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		s.mu.Lock()
		wait := time.Hour
		if len(s.queue) > 0 {
			r := s.queue[0]
			if wait = time.Until(r.next); wait <= 0 {
				heap.Pop(&s.queue)
				s.mu.Unlock()
				select {
				case s.work <- r:
				case <-s.stop:
					return
				}
				continue
			}
		}
		s.mu.Unlock()
		timer.Reset(wait)
		select {
		case <-s.stop:
			return
		case <-s.wake:
		case <-timer.C:
		}
	}
}

// regionQueue orders regions by their next tick, then by when they were
// made, so the order is fixed for equal deadlines.
type regionQueue []*Region

func (q regionQueue) Len() int { return len(q) }
func (q regionQueue) Less(i, j int) bool {
	if !q[i].next.Equal(q[j].next) {
		return q[i].next.Before(q[j].next)
	}
	return q[i].seq < q[j].seq
}
func (q regionQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *regionQueue) Push(x any) {
	if r, ok := x.(*Region); ok {
		*q = append(*q, r)
	}
}
func (q *regionQueue) Pop() any {
	old := *q
	r := old[len(old)-1]
	old[len(old)-1] = nil
	*q = old[:len(old)-1]
	return r
}
