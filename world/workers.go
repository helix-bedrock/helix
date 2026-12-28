package world

import (
	"container/heap"
	"math/rand/v2"
	"runtime"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Workers are the goroutines that tick the regions of every world of a server, each world with a
// Scheduler of its own (NewScheduler): the tick goroutines, the helpers of crowded regions
// (Region.Parallel) and one queue. The region whose tick has been due longest runs first,
// whichever world it is of, so no core idles while a region waits. Not Config.Workers, which load
// and save chunks.
type Workers struct {
	_ struct{} `image:"-"` // its goroutines run on while a dimension is held
	// mu guards queue and every Scheduler's left. It may be locked under a Scheduler's mu or a
	// Dimension's, never the other way round.
	mu    sync.Mutex
	queue regionQueue
	// wake tells dispatch that the queue changed, work hands a due region to a tick goroutine.
	wake chan struct{}
	work chan *Region
	stop chan struct{}
	wg   sync.WaitGroup
	// n is how many tick goroutines and helpers there are once begin started them.
	n          int
	begin, end sync.Once
	// seq numbers the regions of all worlds in the order they were made (Region.seq).
	seq atomic.Uint64
	// help hands a region's parallel phase to idle helpers (Region.Parallel).
	help   chan *parallelJob
	helpWG sync.WaitGroup
}

// NewWorkers returns workers with n tick goroutines and as many helpers, which start with the
// first Scheduler; 0 means one per CPU. With 1, regions tick one after another in a fixed order.
// Call Close after closing every Scheduler on them.
func NewWorkers(n int) *Workers {
	if n <= 0 {
		n = runtime.GOMAXPROCS(0)
	}
	return &Workers{
		n: n, wake: make(chan struct{}, 1), work: make(chan *Region), stop: make(chan struct{}), help: make(chan *parallelJob),
	}
}

// start starts the goroutines.
func (w *Workers) start() {
	w.startHelpers()
	w.wg.Add(w.n + 1)
	go w.dispatch()
	for range w.n {
		go w.tickRegions()
	}
}

// NewScheduler returns the clock and schedule of one more world, whose regions tick on w. Safe
// from any goroutine.
func (w *Workers) NewScheduler() *Scheduler {
	w.begin.Do(w.start)
	s := &Scheduler{workers: w, stop: make(chan struct{}), seeds: lockedSource{pcg: *rand.NewPCG(rand.Uint64(), rand.Uint64())}} //nolint:gosec // gameplay randomness
	s.SetCurrentTick(0)
	return s
}

// Close stops the goroutines, after the ticks they are in. Regions still scheduled are not ticked
// again. Runs: anywhere but a region.
func (w *Workers) Close() {
	w.end.Do(func() {
		close(w.stop)
		w.wg.Wait()
		w.stopHelpers()
	})
}

// tickRegions ticks the regions dispatch hands out until the workers close. A tick that ends
// the goroutine is reported as a panic to its world, and another goroutine takes this one's place.
func (w *Workers) tickRegions() {
	var r *Region
	defer func() {
		if r == nil {
			w.wg.Done()
			return
		}
		go w.tickRegions()
		r.d.sched.handed.Done()
		r.d.sched.report(r.d.log, errTickExit, debug.Stack())
	}()
	for next := range w.work {
		r = next
		r.d.tickSafely(r)
		r.d.sched.handed.Done()
		r = nil
	}
}

// schedule queues r for its tick at r.next, unless its world left.
func (w *Workers) schedule(r *Region) {
	w.mu.Lock()
	left := r.d.sched.left
	if !left {
		heap.Push(&w.queue, r)
	}
	w.mu.Unlock()
	if !left {
		w.rouse()
	}
}

// rouse has dispatch look at the queue again.
func (w *Workers) rouse() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// hurry makes the queued regions of s due at t.
func (w *Workers) hurry(s *Scheduler, t time.Time) {
	w.mu.Lock()
	for _, r := range w.queue {
		if r.d.sched == s {
			r.next = t
		}
	}
	heap.Init(&w.queue)
	w.mu.Unlock()
	w.rouse()
}

// leave takes the regions of s out of the queue for good and waits for those already handed out.
func (w *Workers) leave(s *Scheduler) {
	w.mu.Lock()
	s.left = true
	w.queue = slices.DeleteFunc(w.queue, func(r *Region) bool { return r.d.sched == s })
	heap.Init(&w.queue)
	w.mu.Unlock()
	s.handed.Wait()
}

// dispatch hands each region to a tick goroutine when its tick is due.
func (w *Workers) dispatch() {
	defer w.wg.Done()
	defer close(w.work)
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		r, wait := w.due()
		if r != nil {
			select {
			case w.work <- r:
			case <-w.stop:
				r.d.sched.handed.Done()
				return
			}
			continue
		}
		timer.Reset(wait)
		select {
		case <-w.stop:
			return
		case <-w.wake:
		case <-timer.C:
		}
	}
}

// due takes the region that has been due longest out of the queue, counted as handed out, or
// says how long to wait for the next one.
func (w *Workers) due() (r *Region, wait time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.queue) == 0 {
		return nil, time.Hour
	}
	first := w.queue[0]
	if wait = time.Until(first.next); wait > 0 {
		return nil, wait
	}
	heap.Pop(&w.queue)
	first.d.sched.handed.Add(1)
	return first, 0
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
