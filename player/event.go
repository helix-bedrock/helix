package player

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/helix/plugin"
)

// Priority says when a listener runs (API_DESIGN.md, "Events"): First to
// Last, then Monitor. The last listener to run has the final say; Monitor
// listeners only look, after everything.
type Priority uint8

// The priorities, in the order they run.
const (
	First Priority = iota
	Early
	Normal
	Late
	Last
	Monitor
)

// Cancellable is embedded in events that can be cancelled.
type Cancellable struct{ cancelled bool }

// Cancel stops what the event is about. A later listener may Uncancel it.
func (c *Cancellable) Cancel() { c.cancelled = true }

// Uncancel undoes Cancel.
func (c *Cancellable) Uncancel() { c.cancelled = false }

// Cancelled reports whether the event was cancelled.
func (c *Cancellable) Cancelled() bool { return c.cancelled }

// ListenOption changes how a listener is called. Options are given when the listener is
// registered (player.OnBlockBreak(s, fn, player.Normal, player.IgnoreCancelled())), so new
// ones can be added later without changing any registration.
type ListenOption func(o *listenOptions)

// listenOptions are what the options of one listener set.
type listenOptions struct {
	ignoreCancelled bool
}

// IgnoreCancelled skips the listener when an earlier one cancelled the event, so it need
// not check. It does nothing for events that cannot be cancelled. A later listener that
// uncancels the event is still called.
func IgnoreCancelled() ListenOption {
	return func(o *listenOptions) { o.ignoreCancelled = true }
}

// listener is one registered listener of an event of type E.
type listener[E any] struct {
	owner    *plugin.Owner
	priority Priority
	fn       func(e *E)
	listenOptions
}

// cancelled reports whether e is a cancellable event that was cancelled. A pointer goes
// into the interface, so the check allocates nothing.
func cancelled[E any](e *E) bool {
	c, ok := any(e).(interface{ Cancelled() bool })
	return ok && c.Cancelled()
}

// listeners are an event's listeners. Firing runs on the caller's goroutine
// and allocates nothing; with no listeners the event is never built (check
// Has first). The zero value is ready for add.
type listeners[E any] struct {
	set *listenerSet[E]
}

// listenerSet is what an event's listeners share once registered.
type listenerSet[E any] struct {
	// all are the listeners of every plugin, and live those of enabled plugins, which
	// firing uses: a disabled plugin costs nothing.
	mu   sync.Mutex
	all  []listener[E]
	live atomic.Pointer[[]listener[E]]
	// boxes are events to hand to listeners. A listener is code the compiler cannot see
	// into, so an event passed to it straight from the stack would be allocated every time.
	boxes sync.Pool
}

// add registers fn.
func (l *listeners[E]) add(owner *plugin.Owner, p Priority, fn func(e *E), opts ...ListenOption) {
	if l.set == nil {
		l.set = &listenerSet[E]{}
		l.set.boxes.New = func() any { return new(E) }
	}
	li := listener[E]{owner: owner, priority: p, fn: fn}
	for _, o := range opts {
		if o != nil {
			o(&li.listenOptions)
		}
	}
	l.set.all = append(l.set.all, li)
}

// refresher is an event's listeners of any type.
type refresher interface{ refresh() }

// eventSet is an event's listeners of any type, as the Setup keeps them until it is frozen.
type eventSet interface {
	refresher
	freeze()
}

// freeze makes the listeners ready to fire and adds them to out, for plugins turning on and
// off.
func (l *listeners[E]) freeze(out *[]refresher) {
	if l.set == nil {
		return
	}
	l.set.freeze()
	*out = append(*out, l.set)
}

// freeze sorts the listeners by priority, then registration order, and makes them ready to
// fire.
func (s *listenerSet[E]) freeze() {
	slices.SortStableFunc(s.all, func(a, b listener[E]) int { return cmp.Compare(a.priority, b.priority) })
	s.refresh()
}

// refresh makes live the listeners of the plugins enabled now. Events being fired finish
// with the listeners they started with.
func (s *listenerSet[E]) refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := make([]listener[E], 0, len(s.all))
	for _, li := range s.all {
		if li.owner.Enabled() {
			live = append(live, li)
		}
	}
	s.live.Store(&live)
}

// now are the listeners to call.
func (l *listeners[E]) now() []listener[E] {
	if l.set == nil {
		return nil
	}
	if live := l.set.live.Load(); live != nil {
		return *live
	}
	return nil
}

// Has reports whether anyone listens, so an event nobody hears is never
// built.
func (l *listeners[E]) Has() bool { return len(l.now()) > 0 }

// fire runs every listener in order. A panicking listener is reported to
// its plugin and skipped; the server keeps running. Listeners get a reused
// copy of e, so they must not keep it after they return.
func (l *listeners[E]) fire(e *E) {
	live := l.now()
	if len(live) == 0 {
		return
	}
	box, ok := l.set.boxes.Get().(*E)
	if !ok {
		return
	}
	*box = *e
	timed := plugin.Sampled()
	for next := 0; next < len(live); {
		if timed {
			next = runTimed(live, next, box)
		} else {
			next = runListeners(live, next, box)
		}
	}
	*e = *box
	// A kept box would hold the event's player and items alive.
	var zero E
	*box = zero
	l.set.boxes.Put(box)
}

// runListeners calls the listeners from the one at first, and returns the next to call: after
// the last, or after one that panicked. One recover guards the whole run, so listeners do not
// pay for one each.
func runListeners[E any](live []listener[E], first int, e *E) (next int) {
	defer func() {
		if r := recover(); r != nil {
			live[next].owner.Panicked(fmt.Sprintf("%T", e), r)
			next++
		}
	}()
	for next = first; next < len(live); next++ {
		if live[next].ignoreCancelled && cancelled(e) {
			continue
		}
		live[next].fn(e)
	}
	return next
}

// runTimed is runListeners for the events that are measured, each listener on its own.
func runTimed[E any](live []listener[E], first int, e *E) (next int) {
	defer func() {
		if r := recover(); r != nil {
			live[next].owner.Panicked(fmt.Sprintf("%T", e), r)
			next++
		}
	}()
	start := time.Now()
	for next = first; next < len(live); next++ {
		if live[next].ignoreCancelled && cancelled(e) {
			continue
		}
		live[next].fn(e)
		end := time.Now()
		live[next].owner.Spent(end.Sub(start), plugin.SampleEvery)
		start = end
	}
	return next
}
