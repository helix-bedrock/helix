package world

import (
	"errors"
	"slices"
)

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

// saveClosing runs the work still queued for r and saves its chunks, as Close's last look at it.
// What panics is left out, so one broken chunk or queued call does not lose the rest. Runs: Close,
// with no region ticking.
func (d *Dimension) saveClosing(r *Region) {
	r.ticking.Store(true)
	defer r.ticking.Store(false)
	r.requeue()
	for !d.guarded(r.drain) {
		r.requeue()
	}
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
