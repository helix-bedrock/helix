package world

import (
	"errors"
	"slices"
	"time"
)

// closePatience is how long closing waits for what is on its way to a chunk no worker has a load
// of: longer than a disk that refused something takes to be tried again. One that is queued or
// being made is waited for as long as it takes, since the workers end with it either way. Tests
// shorten it.
var closePatience = 10 * time.Second

// closeLook is how long closing waits between two looks at the chunks still loading.
const closeLook = 2 * time.Millisecond

// Close stops the regions after their current tick, runs the work queued for them, waits for the
// chunks that work and travellers need, saves every changed chunk and waits for the store writes. The
// store itself is left open. Dimensions that things travel between are closed with [CloseAll].
func (d *Dimension) Close() error { return CloseAll(d) }

// CloseAll closes the dimensions, each given once, as one: all stop before any is saved, so what
// is on its way from one to another arrives and is saved there. Closing one that is closed
// already does nothing. Runs: anywhere but a region.
func CloseAll(dims ...*Dimension) error {
	var mine []*Dimension
	var each func(rest []*Dimension)
	each = func(rest []*Dimension) {
		if len(rest) == 0 {
			closeTogether(mine)
			return
		}
		first := false
		// Another goroutine closing one of them too waits until this is done.
		rest[0].closeOnce.Do(func() {
			first = true
			mine = append(mine, rest[0])
			each(rest[1:])
		})
		if !first {
			each(rest[1:])
		}
	}
	each(dims)
	errs := make([]error, 0, len(dims))
	for _, d := range dims {
		errs = append(errs, d.closeErr)
	}
	return errors.Join(errs...)
}

// closeTogether is CloseAll for dimensions that are not closed.
func closeTogether(dims []*Dimension) {
	for _, d := range dims {
		d.mu.Lock()
		d.closing = true
		d.idle.Broadcast()
		d.mu.Unlock()
	}
	for _, d := range dims {
		d.mu.Lock()
		for d.ticking > 0 || d.held {
			d.idle.Wait()
		}
		d.mu.Unlock()
	}
	settleClosing(dims)
	for _, d := range dims {
		d.mu.Lock()
		d.settled = true
		regions := slices.Clone(d.regions)
		d.mu.Unlock()
		for _, r := range regions {
			d.saveClosing(r)
		}
	}
	for _, d := range dims {
		d.pool.close()
	}
	for _, d := range dims {
		d.saves.stopWaiting()
		if d.ownSched {
			d.sched.Close()
		}
		d.closeErr = d.flushAll()
		if d.ownSaves {
			d.closeErr = errors.Join(d.closeErr, d.saves.Close())
		}
	}
}

// settleClosing runs what is queued for the regions of dims, none of which ticks any more, and
// what that queues in turn, until everything on its way to a chunk is there. Work that queues itself
// again each time is left after a few rounds.
func settleClosing(dims []*Dimension) {
	idle, last := time.Duration(0), time.Now() // idle is how long no worker has been at what is waited for
	for calm := 0; calm < settleRounds; calm++ {
		for _, d := range dims {
			for _, r := range d.allRegions() {
				d.drainClosing(r)
			}
		}
		waits, queued, loads := false, false, false
		for _, d := range dims {
			for _, r := range d.allRegions() {
				w, q := r.expects()
				waits, queued, loads = waits || w, queued || q, loads || r.awaitsWorker()
			}
		}
		switch {
		case !waits && !queued:
			return
		case !waits:
			continue
		case !loads:
			idle += time.Since(last)
		}
		if idle > closePatience {
			dims[0].log.Error("closing: chunks that something is on its way to do not load, what it left stays as last saved")
			return
		}
		last = time.Now()
		calm = -1
		time.Sleep(closeLook)
	}
}

// allRegions lists the regions. Runs: anywhere.
func (d *Dimension) allRegions() []*Region {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.regions)
}

// drainClosing runs the work queued for r, leaving out what panics. Runs: closing, with no region
// ticking.
func (d *Dimension) drainClosing(r *Region) {
	r.ticking.Store(true)
	defer r.ticking.Store(false)
	r.source = tieSource{}
	r.requeue()
	for !d.guarded(r.drain) {
		r.source = tieSource{}
		r.requeue()
	}
}

// expects reports whether something waits to arrive in the region, with a chunk that loads or as
// an entity to add, and whether any work is queued. Runs: owner.
func (r *Region) expects() (waits, queued bool) {
	waits = len(r.awaiting) > 0
	r.inMu.Lock()
	defer r.inMu.Unlock()
	return waits || slices.ContainsFunc(r.in, func(e entry) bool { return e.add != nil || e.arrival }), len(r.in) > 0
}

// awaitsWorker reports whether a worker has, or will come to, a chunk that something waits to
// arrive with. Runs: owner.
func (r *Region) awaitsWorker() bool {
	for pos := range r.awaiting {
		if r.d.pool.has(pos) {
			return true
		}
	}
	return false
}

// errTickExit is reported for a tick that ended its goroutine (runtime.Goexit) instead of
// returning, as a test's Fatal called on a region does.
var errTickExit = errors.New("world: a region's tick ended its goroutine")

// tickFailed ends a tick of r that panicked or exited: r never ticks again, but Close, Hold and
// the regions waiting for its tick to end no longer wait for it, so the world is still saved.
// Runs: deferred by runTick, on r's goroutine.
func (d *Dimension) tickFailed(r *Region) {
	r.ticking.Store(false)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ticking--
	r.state = stateCrashed
	d.sched.Unregister(&r.gate)
	d.idle.Broadcast()
	d.settleParked()
}

// guarded runs fn and reports whether it returned; a panic in it goes to the scheduler's handler.
func (d *Dimension) guarded(fn func()) (ok bool) {
	defer d.sched.recovered(d.log)
	fn()
	return true
}

// saveClosing saves r's chunks, as Close's last look at it. What panics is left out, so one broken
// chunk does not lose the rest. Runs: Close,
// with no region ticking.
func (d *Dimension) saveClosing(r *Region) {
	r.ticking.Store(true)
	defer r.ticking.Store(false)
	r.source = tieSource{}
	broken := false
	for _, c := range r.chunks {
		broken = !d.guarded(func() { r.save(c, true, true) }) || broken
	}
	for _, c := range r.chunks {
		d.guarded(func() {
			if broken && c.dirty {
				// Tied to one that cannot be saved.
				r.save(c, true, true)
			}
			d.keepUnstored(c)
		})
	}
}

// requeue puts back the work a drain that panicked had not come to yet, ahead of what was queued
// since. What panicked is not run again. Runs: owner.
func (r *Region) requeue() {
	left := slices.DeleteFunc(slices.Clone(r.run), func(e entry) bool { return e.fn == nil && e.add == nil })
	clear(r.run)
	r.run = r.run[:0]
	if len(left) == 0 {
		return
	}
	r.inMu.Lock()
	r.in = append(left, r.in...)
	r.addsWait.Store(true)
	r.inMu.Unlock()
}
