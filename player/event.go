package player

import (
	"cmp"
	"fmt"
	"log/slog"
	"slices"
	"sync"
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

// listener is one registered listener of an event of type E.
type listener[E any] struct {
	owner    string
	priority Priority
	seq      int
	fn       func(e *E)
}

// listeners are an event's listeners, sorted by priority then registration
// order at freeze. Firing runs on the caller's goroutine and allocates
// nothing; with no listeners the event is never built (check Has first).
type listeners[E any] struct {
	list []listener[E]
	// boxes are events to hand to listeners. A listener is code the compiler cannot see
	// into, so an event passed to it straight from the stack would be allocated every time.
	boxes *sync.Pool
}

// add registers fn; seq keeps registrations of one priority in order.
func (l *listeners[E]) add(owner string, p Priority, fn func(e *E)) {
	l.list = append(l.list, listener[E]{owner: owner, priority: p, seq: len(l.list), fn: fn})
}

// freeze sorts the listeners.
func (l *listeners[E]) freeze() {
	slices.SortStableFunc(l.list, func(a, b listener[E]) int { return cmp.Compare(a.priority, b.priority) })
	l.boxes = &sync.Pool{New: func() any { return new(E) }}
}

// Has reports whether anyone listens, so an event nobody hears is never
// built.
func (l *listeners[E]) Has() bool { return len(l.list) > 0 }

// fire runs every listener in order. A panicking listener is logged with
// its plugin's name and skipped; the server keeps running. Listeners get a
// reused copy of e, so they must not keep it after they return.
func (l *listeners[E]) fire(log *slog.Logger, e *E) {
	if len(l.list) == 0 || l.boxes == nil {
		return
	}
	box, ok := l.boxes.Get().(*E)
	if !ok {
		return
	}
	*box = *e
	for next := 0; next < len(l.list); {
		next = l.run(log, next, box)
	}
	*e = *box
	// A kept box would hold the event's player and items alive.
	var zero E
	*box = zero
	l.boxes.Put(box)
}

// run calls the listeners from the one at first, and returns the next to call: after the
// last, or after one that panicked. One recover guards the whole run, so listeners do not
// pay for one each.
func (l *listeners[E]) run(log *slog.Logger, first int, e *E) (next int) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("event listener panicked", "plugin", l.list[next].owner, "event", fmt.Sprintf("%T", e), "panic", r)
			next++
		}
	}()
	for next = first; next < len(l.list); next++ {
		l.list[next].fn(e)
	}
	return next
}
