package world

import (
	"log/slog"
	"math"
	"runtime"
	"sync/atomic"
)

// A crowded region must not sit on one core (API_DESIGN goal 8, "Crowded regions work in
// parallel inside the tick"). Region.Parallel is the one way any system spreads a phase of a
// region's tick over idle cores: mob AI first, later player input, redstone and the rest.
// Every item of a phase only reads the region and changes its own state; what it does to
// shared state it queues, and the system applies the queue afterwards in a fixed order. The
// same code runs inline below the threshold, so results never depend on the core count.

const (
	// DefaultParallelMin is how many items a phase needs before it spreads over more cores.
	// Below it, handing work to other goroutines costs more than it saves.
	DefaultParallelMin = 32
	// DefaultParallelHelpers is how many goroutines at most help one region's phase besides
	// its own, when the config gives none: every other core (defaultParallelHelpers). A
	// helper only joins while idle, so a crowded region takes the cores other regions leave,
	// and a phase takes one helper per DefaultParallelMin items, so small phases stay cheap.
	DefaultParallelHelpers = 0
	// parallelSlices is how many slices each goroutine's share is cut into, so a goroutine
	// that drew cheap items takes more while another is busy with a slow one.
	parallelSlices = 8
)

// defaultParallelHelpers is the helpers a phase may take when the config gives none: one per
// core besides the region's own.
func defaultParallelHelpers() int { return max(runtime.GOMAXPROCS(0)-1, 0) }

// parallelJob is one phase being spread over goroutines. Each region keeps one and reuses it,
// so a phase allocates nothing.
type parallelJob struct {
	_     struct{} `image:"-"` // its helpers may still look at it after the phase
	fn    func(i int)
	n     int64
	batch int64
	next  atomic.Int64
	log   *slog.Logger
	sched *Scheduler
	// inside is how many helpers work on the phase, plus jobClosed once it takes no more.
	inside atomic.Int32
	// left gets a value when the last helper leaves a phase that was closed with helpers inside.
	left chan struct{}
}

// jobClosed is added to parallelJob.inside when a phase takes no more helpers.
const jobClosed = math.MinInt32

// open lets helpers into the phase whose fields are set.
func (j *parallelJob) open() {
	if j.left == nil {
		j.left = make(chan struct{}, 1)
	}
	j.inside.Store(0)
}

// enter reports whether a helper may work on the phase; it calls leave when it is done. A helper
// that comes after the phase it was asked for joins the region's next one if that is open.
func (j *parallelJob) enter() bool {
	for {
		n := j.inside.Load()
		if n < 0 {
			return false
		}
		if j.inside.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

// leave ends the work of a helper that entered.
func (j *parallelJob) leave() {
	if j.inside.Add(-1) == jobClosed {
		j.left <- struct{}{}
	}
}

// finish lets no more helpers in and waits for those inside. A helper that was asked but has not
// begun is not waited for: while the chunk workers keep every core busy it gets a core only
// after many milliseconds, long after the region did its share.
func (j *parallelJob) finish() {
	if j.inside.Add(jobClosed) != jobClosed {
		<-j.left
	}
}

// run takes slices of the items until none are left.
func (j *parallelJob) run() {
	for {
		end := j.next.Add(j.batch)
		start := end - j.batch
		if start >= j.n {
			return
		}
		for i := start; i < min(end, j.n); i++ {
			j.fn(int(i))
		}
	}
}

// help runs j on a helper goroutine. A panic goes to the scheduler's panic handler, as a panic
// in the region's own tick does.
func (j *parallelJob) help() {
	if !j.enter() {
		return
	}
	defer j.leave()
	defer j.sched.recovered(j.log)
	j.run()
}

// startHelpers starts the goroutines that help regions with their parallel phases. A helper
// only joins a phase when it is idle, so a busy server never queues behind one.
func (w *Workers) startHelpers() {
	w.helpWG.Add(w.n)
	for range w.n {
		go func() {
			defer w.helpWG.Done()
			for j := range w.help {
				j.help()
			}
		}()
	}
}

// stopHelpers ends the helpers once no region ticks any more.
func (w *Workers) stopHelpers() {
	close(w.help)
	w.helpWG.Wait()
}

// SetParallel sets how many items a phase of Region.Parallel needs before it spreads over more
// cores (min, at least 1) and how many goroutines at most help one region besides its own
// (helpers; 0 keeps every phase on the region's goroutine). Safe from any goroutine; it takes
// effect from the next phase.
func (d *Dimension) SetParallel(min, helpers int) {
	d.parallelMin.Store(int64(max(min, 1)))
	d.parallelHelpers.Store(int64(max(helpers, 0)))
}

// Parallel calls fn(i) once for each i in [0, n), on the region's goroutine and, when n reaches
// the dimension's threshold (SetParallel), also on idle helper goroutines. It returns once
// every call has returned.
//
// While it runs the region is read-only: fn may read blocks, light, heights, entities and its
// own item's state, and change only its own item's state. It must not change blocks or other
// entities, send packets, call Local or start another Parallel; it queues those and applies
// them after Parallel returns, in an order that does not depend on which goroutine ran what.
// Then the results are the same on one core and many. Runs: owner.
func (r *Region) Parallel(n int, fn func(i int)) {
	helpers := 0
	if pmin := r.d.parallelMin.Load(); int64(n) >= pmin {
		// One helper per pmin items: handing a few items to many goroutines costs more than
		// it saves.
		helpers = int(min(r.d.parallelHelpers.Load(), int64(n)/pmin, int64(n-1)))
	}
	if helpers <= 0 {
		for i := range n {
			fn(i)
		}
		return
	}
	// Reads flush pending light work and cache the last chunk; settle both first, so the
	// reads of the phase only read.
	r.flushLight()
	r.light.lastChunk = nil
	j := &r.job
	j.fn, j.n, j.log, j.sched = fn, int64(n), r.d.log, r.d.sched
	j.batch = max(int64(n)/int64((helpers+1)*parallelSlices), 1)
	j.next.Store(0)
	r.parallel.Store(true)
	j.open()
	// Deferred, so that a panic in fn waits for the helpers too: the region is theirs until then.
	defer func() {
		j.finish()
		r.parallel.Store(false)
		j.fn = nil
	}()
hand:
	for range helpers {
		select {
		case r.d.sched.workers.help <- j:
		default:
			// No helper is idle: the cores are busy with other regions anyway.
			break hand
		}
	}
	j.run()
}

// InParallel reports that a Parallel phase is running on the region, when the read-only rules
// apply. Runs: owner and Parallel's goroutines.
func (r *Region) InParallel() bool { return r.parallel.Load() }
