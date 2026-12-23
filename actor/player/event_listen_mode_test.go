package player

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// placeEvent is an event at a place, with a slice the code firing it reuses.
type placeEvent struct {
	Cancellable
	Dim   *world.Dimension
	Pos   cube.Pos
	N     int
	Items []int
}

func (e *placeEvent) Where() (*world.Dimension, cube.Pos) { return e.Dim, e.Pos }
func (e *placeEvent) detach()                             { e.Items = slices.Clone(e.Items) }

// testQueue is a global owner run by hand: what is handed to it waits until run.
type testQueue struct {
	*globalQueue
	waiting []func()
}

func newTestQueue() *testQueue {
	q := &testQueue{globalQueue: newGlobalQueue()}
	q.start(func(fn func()) { q.waiting = append(q.waiting, fn) })
	return q
}

// tick runs what was handed over, as the global owner's tick does; what is handed over
// meanwhile waits for the next.
func (q *testQueue) tick() {
	n := len(q.waiting)
	for i := range n {
		q.waiting[i]()
	}
	q.waiting = append(q.waiting[:0], q.waiting[n:]...)
}

// frozen freezes l with q, as the gameplay does.
func frozen[E any](l *listeners[E], q *testQueue) {
	if l.set != nil {
		l.set.freeze(q.globalQueue)
	}
}

// A Global listener runs only when the global owner runs its queue, after the event's own
// listeners, with a copy as they left it: what it changes stays with it, and the slices are
// its own.
func TestGlobalListenerGetsCopy(t *testing.T) {
	q := newTestQueue()
	o := plugin.NewOwners(nil).Get("test")
	l := &listeners[placeEvent]{}
	var got []placeEvent
	l.add(o, First, func(e *placeEvent) {
		g := *e
		g.Items = slices.Clone(e.Items)
		got = append(got, g)
		e.N, e.Items[0] = 99, 99
		e.Uncancel()
	}, Global())
	l.add(o, Normal, func(e *placeEvent) { e.N++; e.Cancel() })
	frozen(l, q)
	if !l.Has() {
		t.Fatal("Has is false with a Global listener")
	}
	items := []int{1, 2}
	e := placeEvent{N: 1, Items: items}
	l.fire(&e)
	if len(got) != 0 {
		t.Fatal("the Global listener ran before the global owner's tick")
	}
	items[0] = 7 // the code that fired it reuses its slice
	if e.N != 2 || !e.Cancelled() {
		t.Fatalf("after firing N=%d cancelled=%v, want 2 and true", e.N, e.Cancelled())
	}
	q.tick()
	if len(got) != 1 {
		t.Fatalf("Global listener ran %d times, want 1", len(got))
	}
	if g := got[0]; g.N != 2 || !g.Cancelled() || g.Items[0] != 1 {
		t.Errorf("Global listener got N=%d cancelled=%v items=%v, want 2, true, [1 2]", g.N, g.Cancelled(), g.Items)
	}
	if e.N != 2 || !e.Cancelled() || items[0] != 7 {
		t.Error("the Global listener changed the event or its slice")
	}
}
