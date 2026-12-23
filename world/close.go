package world

import (
	"errors"
	"slices"
	"time"
)

// closePatience is how long closing waits for what is on its way to a chunk that is still
// loading: longer than a disk that refused something takes to be tried again. Tests shorten it.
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
	end := time.Now().Add(closePatience)
	for calm := 0; calm < settleRounds; calm++ {
		for _, d := range dims {
			for _, r := range d.allRegions() {
				d.drainClosing(r)
			}
		}
		waits, queued := false, false
		for _, d := range dims {
			for _, r := range d.allRegions() {
				w, q := r.expects()
				waits, queued = waits || w, queued || q
			}
		}
		switch {
		case !waits && !queued:
			return
		case !waits:
			continue
		case time.Now().After(end):
			dims[0].log.Error("closing: chunks that something is on its way to do not load, what it left stays as last saved")
			return
		}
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
