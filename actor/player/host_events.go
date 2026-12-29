package player

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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
//
// Where a listener runs is an option too (RFC 0005). By default it runs where the event
// happens, on that region's goroutine, and may cancel or change the event; regions tick at
// the same time, so what it shares with other listeners must be safe for that. InDimension
// and InArea scope it to some places: events elsewhere never call it. Global runs it on the
// global owner instead, one event at a time.
type ListenOption func(o *listenOptions)

// listenOptions are what the options of one listener set.
type listenOptions struct {
	ignoreCancelled bool
	// global runs the listener on the global owner (Global).
	global bool
	// places are where the listener hears events (InDimension, InArea); none is everywhere.
	places []listenArea
}

// IgnoreCancelled skips the listener when an earlier one cancelled the event, so it need
// not check. It does nothing for events that cannot be cancelled. A later listener that
// uncancels the event is still called.
func IgnoreCancelled() ListenOption {
	return func(o *listenOptions) { o.ignoreCancelled = true }
}

// Global runs the listener on the global owner instead of where the event happens: from a
// queue, once the event's own listeners are done, with a copy of the event as they left it.
// It cannot cancel or change the event, and the region never waits for it. Global listeners
// run one at a time and hear the events in the order they happened, events of every kind
// together, so what only Global listeners use needs no locks. Use it for work too slow for a
// region's tick, such as an anti-cheat's analysis, logs or statistics; a listener that must
// cancel stays in the region.
//
// Priorities order an event's Global listeners among themselves. The copy is the listener's
// only while it runs. The players, regions and entities it points to are live and belong to
// their regions: read a player with Player.State and reach it with Player.Run. Global
// listeners hear nothing until the server runs.
func Global() ListenOption { return func(o *listenOptions) { o.global = true } }

// listenArea is a dimension, or an area of one, that a scoped listener hears events in.
type listenArea struct {
	dim      mcdb.Dimension
	area     bool
	min, max cube.Pos
}

// InDimension calls the listener only for events in one of dims: mcdb.Overworld,
// mcdb.Nether or mcdb.End. Given with InArea, or more than once, the listener hears events
// in any of the places named. Only Located events can be scoped: for any other event a
// scoped listener is never called.
func InDimension(dims ...mcdb.Dimension) ListenOption {
	return func(o *listenOptions) {
		for _, d := range dims {
			o.places = append(o.places, listenArea{dim: d})
		}
	}
}

// InArea calls the listener only for events in dim at a block between the corners a and b,
// both included. Given with InDimension, or more than once, the listener hears events in any
// of the places named.
func InArea(dim mcdb.Dimension, a, b cube.Pos) ListenOption {
	lo := cube.Pos{min(a[0], b[0]), min(a[1], b[1]), min(a[2], b[2])}
	hi := cube.Pos{max(a[0], b[0]), max(a[1], b[1]), max(a[2], b[2])}
	return func(o *listenOptions) {
		o.places = append(o.places, listenArea{dim: dim, area: true, min: lo, max: hi})
	}
}

// Located is an event that happens at a place. Every built-in event about a player, a
// block, a region or an entity is Located (a player is where it was at the end of its last
// tick); a plugin's own events may be too. Scoped listeners (InDimension, InArea) need it.
type Located interface {
	// Where is the dimension and the block the event happens at; a nil dimension is
	// nowhere, which no scoped listener hears. Runs: anywhere.
	Where() (*world.Dimension, cube.Pos)
}

// where is the place of e, nowhere unless it is Located. e must not be the caller's own
// event: going into the interface, it escapes.
func where[E any](e *E) (*world.Dimension, cube.Pos) {
	if l, ok := any(e).(Located); ok {
		return l.Where()
	}
	return nil, cube.Pos{}
}

// hears reports whether a listener scoped to places hears an event at dim and pos. One with
// no places hears every event.
func hears(places []listenArea, dim *world.Dimension, pos cube.Pos) bool {
	if len(places) == 0 {
		return true
	}
	if dim == nil {
		return false
	}
	id := dim.ID()
	for _, pl := range places {
		if pl.dim == id && (!pl.area || pos.Within(pl.min, pl.max)) {
			return true
		}
	}
	return false
}

// listener is one registered listener of an event of type E. Firing walks lists of these,
// so it is kept as small as it was before listeners had places.
type listener[E any] struct {
	owner *plugin.Owner
	fn    func(e *E)
	// places are where it hears events, nil for everywhere.
	places          *[]listenArea
	priority        Priority
	ignoreCancelled bool
	global          bool
}

// skips reports whether the listener is left out of e, which happened at dim and pos.
func (li *listener[E]) skips(e *E, dim *world.Dimension, pos cube.Pos) bool {
	if li.ignoreCancelled && cancelled(e) {
		return true
	}
	return li.places != nil && !hears(*li.places, dim, pos)
}

// picky reports whether the listener skips some events, which plain ones never do: firing
// asks only these.
func (li *listener[E]) picky() bool { return li.ignoreCancelled || li.places != nil }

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
	live atomic.Pointer[active[E]]
	// boxes are events to hand to listeners. A listener is code the compiler cannot see
	// into, so an event passed to it straight from the stack would be allocated every time.
	boxes sync.Pool
	// queue carries copies of events to the Global listeners, and pending are this event's
	// copies, one list for each of the queue's two turns.
	queue   *globalQueue
	pending [2][]globalEvent[E]
}

// active are the listeners of the plugins enabled now.
type active[E any] struct {
	// here run where the event happens, global on the global owner (Global).
	here, global []listener[E]
	// scoped says some listener has places, so firing works out where the event is.
	scoped bool
}

// globalEvent is a copy of an event for the Global listeners, with where it happened.
type globalEvent[E any] struct {
	e   E
	dim *world.Dimension
	pos cube.Pos
}

// detacher is an event holding slices that the code firing it may reuse; a Global
// listener's copy gets slices of its own.
type detacher interface{ detach() }

// newListenerSet returns a set with the listeners all.
func newListenerSet[E any](all []listener[E]) *listenerSet[E] {
	s := &listenerSet[E]{all: all}
	s.boxes.New = func() any { return new(E) }
	return s
}

// add registers fn.
func (l *listeners[E]) add(owner *plugin.Owner, p Priority, fn func(e *E), opts ...ListenOption) {
	if l.set == nil {
		l.set = newListenerSet[E](nil)
	}
	var o listenOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	li := listener[E]{owner: owner, fn: fn, priority: p, ignoreCancelled: o.ignoreCancelled, global: o.global}
	if len(o.places) > 0 {
		li.places = &o.places
	}
	l.set.all = append(l.set.all, li)
}

// refresher is an event's listeners of any type.
type refresher interface{ refresh() }

// eventList is a listeners of any event.
type eventList interface {
	own(q *globalQueue) refresher
	copied() eventList
}

// own gives l a set of its own with the listeners it has now, ready to fire, their copies for Global listeners going
// through q. It returns nil if there are none.
func (l *listeners[E]) own(q *globalQueue) refresher {
	if l.set == nil {
		return nil
	}
	l.set = newListenerSet(slices.Clone(l.set.all))
	l.set.freeze(q)
	return l.set
}

// copied is another list with the same set.
func (l *listeners[E]) copied() eventList {
	c := *l
	return &c
}

// freeze makes the listeners ready to fire and adds them to out, for plugins turning on and
// off. Without a queue their Global listeners hear nothing.
func (l *listeners[E]) freeze(out *[]refresher) {
	if l.set == nil {
		return
	}
	l.set.freeze(nil)
	*out = append(*out, l.set)
}

// freeze sorts the listeners by priority, then registration order, and makes them ready to
// fire, their copies for Global listeners going through q.
func (s *listenerSet[E]) freeze(q *globalQueue) {
	s.queue = q
	slices.SortStableFunc(s.all, func(a, b listener[E]) int { return cmp.Compare(a.priority, b.priority) })
	s.refresh()
}

// refresh makes live the listeners of the plugins enabled now. Events being fired finish
// with the listeners they started with.
func (s *listenerSet[E]) refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := &active[E]{}
	for _, li := range s.all {
		if !li.owner.Enabled() {
			continue
		}
		if li.global {
			a.global = append(a.global, li)
		} else {
			a.here = append(a.here, li)
		}
		a.scoped = a.scoped || li.places != nil
	}
	s.live.Store(a)
}

// now are the listeners to call, nil before the freeze.
func (l *listeners[E]) now() *active[E] {
	if l.set == nil {
		return nil
	}
	return l.set.live.Load()
}

// Has reports whether anyone listens, so an event nobody hears is never
// built.
func (l *listeners[E]) Has() bool {
	a := l.now()
	return a != nil && (len(a.here) > 0 || len(a.global) > 0)
}

// fire runs the listeners where the event happens, in order, then queues a copy for the
// Global ones. A panicking listener is reported to its plugin and skipped; the server keeps
// running. Listeners get a reused copy of e, so they must not keep it after they return.
func (l *listeners[E]) fire(e *E) {
	a := l.now()
	if a == nil || len(a.here)+len(a.global) == 0 {
		return
	}
	box, ok := l.set.boxes.Get().(*E)
	if !ok {
		return
	}
	*box = *e
	var dim *world.Dimension
	var pos cube.Pos
	if a.scoped {
		dim, pos = where(box)
	}
	if len(a.here) > 0 {
		runAll(a.here, box, dim, pos)
		*e = *box
	}
	if len(a.global) > 0 {
		l.set.toGlobal(a.global, box, dim, pos)
	}
	// A kept box would hold the event's player and items alive.
	var zero E
	*box = zero
	l.set.boxes.Put(box)
}

// runAll calls each listener in live that hears e, in order.
func runAll[E any](live []listener[E], e *E, dim *world.Dimension, pos cube.Pos) {
	timed := plugin.Sampled()
	for next := 0; next < len(live); {
		if timed {
			next = runTimed(live, next, e, dim, pos)
		} else {
			next = runListeners(live, next, e, dim, pos)
		}
	}
}

// runListeners calls the listeners from the one at first, and returns the next to call: after
// the last, or after one that panicked. One recover guards the whole run, so listeners do not
// pay for one each.
func runListeners[E any](live []listener[E], first int, e *E, dim *world.Dimension, pos cube.Pos) (next int) {
	defer func() {
		if r := recover(); r != nil {
			live[next].owner.Panicked(fmt.Sprintf("%T", e), r)
			next++
		}
	}()
	for next = first; next < len(live); next++ {
		if live[next].picky() && live[next].skips(e, dim, pos) {
			continue
		}
		live[next].fn(e)
	}
	return next
}

// runTimed is runListeners for the events that are measured, each listener on its own.
func runTimed[E any](live []listener[E], first int, e *E, dim *world.Dimension, pos cube.Pos) (next int) {
	defer func() {
		if r := recover(); r != nil {
			live[next].owner.Panicked(fmt.Sprintf("%T", e), r)
			next++
		}
	}()
	start := time.Now()
	for next = first; next < len(live); next++ {
		if live[next].picky() && live[next].skips(e, dim, pos) {
			continue
		}
		live[next].fn(e)
		end := time.Now()
		live[next].owner.Spent(end.Sub(start), plugin.SampleEvery)
		start = end
	}
	return next
}

// toGlobal queues a copy of e, which happened at dim and pos, if one of the Global listeners
// hears it.
func (s *listenerSet[E]) toGlobal(global []listener[E], e *E, dim *world.Dimension, pos cube.Pos) {
	q := s.queue
	if q == nil || q.run.Load() == nil {
		return
	}
	heard := false
	for i := range global {
		if !global[i].skips(e, dim, pos) {
			heard = true
			break
		}
	}
	if !heard {
		return
	}
	q.mu.Lock()
	t := q.turn
	s.pending[t] = append(s.pending[t], globalEvent[E]{e: *e, dim: dim, pos: pos})
	i := len(s.pending[t]) - 1
	if d, ok := any(&s.pending[t][i].e).(detacher); ok {
		d.detach()
	}
	q.order = append(q.order, queued{set: s, i: i})
	post := !q.posted
	q.posted = true
	q.mu.Unlock()
	if post {
		(*q.run.Load())(q.drain)
	}
}

// runGlobal runs the Global listeners enabled now on the i'th copy of turn. Global owner
// only.
func (s *listenerSet[E]) runGlobal(turn, i int) {
	a := s.live.Load()
	if a == nil || len(a.global) == 0 {
		return
	}
	ev := &s.pending[turn][i]
	runAll(a.global, &ev.e, ev.dim, ev.pos)
}

// clearGlobal empties turn's copies, which the global owner has run.
func (s *listenerSet[E]) clearGlobal(turn int) {
	clear(s.pending[turn])
	s.pending[turn] = s.pending[turn][:0]
}

// globalQueue carries copies of events to the Global listeners on the global owner, in the
// order they were fired, events of every kind together. Firing only adds, under a lock: no
// region waits for a Global listener, and the copies' lists are reused, so a steady stream
// of events allocates nothing.
type globalQueue struct {
	// run hands work to the global owner; the Host sets it when it starts. Until then
	// nothing is queued.
	run atomic.Pointer[func(fn func())]
	// drain is runQueued, made once.
	drain func()

	mu sync.Mutex
	// turn is which of each event's two lists of copies firing adds to; the global owner
	// runs, then clears, the other.
	turn   int
	order  []queued
	spare  []queued
	posted bool
}

// queued is one copy waiting: the i'th of its event's list.
type queued struct {
	set globalSet
	i   int
}

// globalSet is an event's listeners as the queue sees them, whatever the event's type.
type globalSet interface {
	runGlobal(turn, i int)
	clearGlobal(turn int)
}

func newGlobalQueue() *globalQueue {
	q := &globalQueue{}
	q.drain = q.runQueued
	return q
}

// start sends the copies to the global owner with run.
func (q *globalQueue) start(run func(fn func())) { q.run.Store(&run) }

// runQueued runs the Global listeners on every copy queued so far, in order. Global owner
// only; events fired meanwhile wait for the next run.
func (q *globalQueue) runQueued() {
	q.mu.Lock()
	order, turn := q.order, q.turn
	q.order, q.spare = q.spare, nil
	q.turn ^= 1
	q.posted = false
	q.mu.Unlock()
	for _, it := range order {
		it.set.runGlobal(turn, it.i)
	}
	for _, it := range order {
		it.set.clearGlobal(turn)
	}
	clear(order)
	q.mu.Lock()
	q.spare = order[:0]
	q.mu.Unlock()
}
