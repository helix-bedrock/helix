package player

import (
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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

// testDimensions opens an empty overworld and nether to happen in.
func testDimensions(t *testing.T) (over, nether *world.Dimension) {
	t.Helper()
	reg := testPlayer(t).s.reg
	open := func(id mcdb.Dimension) *world.Dimension {
		db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		r, _ := id.Range()
		flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
		if err != nil {
			t.Fatal(err)
		}
		conf := world.DefaultConfig()
		conf.Dim, conf.Store, conf.Blocks, conf.Biomes, conf.Generator = id, db, reg.Blocks, reg.Biomes, flat
		d, err := world.New(conf)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	return open(mcdb.Overworld), open(mcdb.Nether)
}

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

// goroutineStack is the calling goroutine's stack.
func goroutineStack() string { return string(debug.Stack()) }

// frozen freezes l with q, as the gameplay does.
func frozen[E any](l *listeners[E], q *testQueue) {
	if l.set != nil {
		l.set.freeze(q.globalQueue)
	}
}

// Scoped listeners hear only events in their places; the others hear everything.
func TestScopedListeners(t *testing.T) {
	t.Parallel()
	over, nether := testDimensions(t)
	o := plugin.NewOwners(nil).Get("test")
	var ran []string
	l := &listeners[placeEvent]{}
	l.add(o, Normal, func(*placeEvent) { ran = append(ran, "nether") }, InDimension(mcdb.Nether))
	l.add(o, Normal, func(*placeEvent) { ran = append(ran, "area") }, InArea(mcdb.Overworld, cube.Pos{10, 0, 10}, cube.Pos{0, 5, 0}))
	l.add(o, Normal, func(*placeEvent) { ran = append(ran, "either") }, InDimension(mcdb.Nether), InArea(mcdb.Overworld, cube.Pos{0, 0, 0}, cube.Pos{1, 1, 1}))
	l.add(o, Normal, func(*placeEvent) { ran = append(ran, "all") })
	l.freeze(new([]refresher))
	for _, c := range []struct {
		name string
		e    placeEvent
		want []string
	}{
		{"area corner", placeEvent{Dim: over, Pos: cube.Pos{0, 0, 0}}, []string{"area", "either", "all"}},
		{"area far corner", placeEvent{Dim: over, Pos: cube.Pos{10, 5, 10}}, []string{"area", "all"}},
		{"just outside", placeEvent{Dim: over, Pos: cube.Pos{10, 6, 10}}, []string{"all"}},
		{"nether", placeEvent{Dim: nether, Pos: cube.Pos{5, 1, 5}}, []string{"nether", "either", "all"}},
		{"nowhere", placeEvent{}, []string{"all"}},
	} {
		ran = nil
		l.fire(&c.e)
		if !slices.Equal(ran, c.want) {
			t.Errorf("%s: ran %v, want %v", c.name, ran, c.want)
		}
	}
}

// An event that is not Located never reaches a scoped listener.
func TestScopedNeedsLocated(t *testing.T) {
	ran := listenRun(t, func(l *listeners[benchEvent], o *plugin.Owner, ran *[]string) {
		l.add(o, Normal, note(ran, "scoped", nil), InDimension(mcdb.Overworld))
		l.add(o, Normal, note(ran, "plain", nil))
	})
	if want := []string{"plain"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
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

// Global listeners hear events in the order they were fired, events of every kind together,
// and an event's Global listeners in priority order.
func TestGlobalOrderAcrossEvents(t *testing.T) {
	q := newTestQueue()
	o := plugin.NewOwners(nil).Get("test")
	var order []string
	a := &listeners[placeEvent]{}
	b := &listeners[benchEvent]{}
	a.add(o, Late, func(e *placeEvent) { order = append(order, "a-late", "a"+string(rune('0'+e.N))) }, Global())
	a.add(o, First, func(e *placeEvent) { order = append(order, "a-first") }, Global())
	b.add(o, Normal, func(e *benchEvent) { order = append(order, "b"+string(rune('0'+int(e.To[0])))) }, Global())
	frozen(a, q)
	frozen(b, q)
	a.fire(&placeEvent{N: 1})
	b.fire(&benchEvent{To: [3]float32{1}})
	a.fire(&placeEvent{N: 2})
	q.tick()
	want := []string{"a-first", "a-late", "a1", "b1", "a-first", "a-late", "a2"}
	if !slices.Equal(order, want) {
		t.Fatalf("order %v, want %v", order, want)
	}
	// The queue's lists are reused tick after tick.
	order = nil
	b.fire(&benchEvent{To: [3]float32{2}})
	q.tick()
	b.fire(&benchEvent{To: [3]float32{3}})
	q.tick()
	if want := []string{"b2", "b3"}; !slices.Equal(order, want) {
		t.Fatalf("order %v, want %v", order, want)
	}
}

// Scopes and IgnoreCancelled apply to Global listeners too, and an event no Global listener
// hears is never copied.
func TestGlobalScopedAndCancelled(t *testing.T) {
	t.Parallel()
	over, nether := testDimensions(t)
	q := newTestQueue()
	o := plugin.NewOwners(nil).Get("test")
	var ran []string
	l := &listeners[placeEvent]{}
	l.add(o, Normal, func(*placeEvent) { ran = append(ran, "nether") }, Global(), InDimension(mcdb.Nether))
	l.add(o, Normal, func(*placeEvent) { ran = append(ran, "uncancelled") }, Global(), IgnoreCancelled())
	l.add(o, First, func(e *placeEvent) {
		if e.N == 1 {
			e.Cancel()
		}
	})
	frozen(l, q)
	l.fire(&placeEvent{Dim: over, N: 1}) // cancelled, overworld: no Global listener hears it
	if len(q.order) != 0 || len(l.set.pending[0])+len(l.set.pending[1]) != 0 {
		t.Fatal("an event no Global listener hears was queued")
	}
	l.fire(&placeEvent{Dim: nether, N: 1}) // cancelled, nether
	l.fire(&placeEvent{Dim: over, N: 2})   // overworld
	q.tick()
	if want := []string{"nether", "uncancelled"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// A plugin turned off before the global owner gets to its events hears none of them, and a
// panicking Global listener is reported while the others and later events still run.
func TestGlobalDisabledAndPanics(t *testing.T) {
	q := newTestQueue()
	owners := plugin.NewOwners(nil)
	var ran []string
	l := &listeners[placeEvent]{}
	l.add(owners.Get("off"), Normal, func(*placeEvent) { ran = append(ran, "off") }, Global())
	l.add(owners.Get("boom"), First, func(*placeEvent) { panic("boom") }, Global())
	l.add(owners.Get("on"), Late, func(e *placeEvent) { ran = append(ran, "on"+string(rune('0'+e.N))) }, Global())
	frozen(l, q)
	owners.OnChange(l.set.refresh)
	l.fire(&placeEvent{N: 1})
	owners.SetEnabled("off", false)
	l.fire(&placeEvent{N: 2})
	q.tick()
	if want := []string{"on1", "on2"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
	if n := owners.Get("boom").Stats().Panics; n != 2 {
		t.Errorf("%d panics counted, want 2", n)
	}
}

// Without a global owner (a Setup frozen with no Host) Global listeners hear nothing and
// nothing piles up.
func TestGlobalWithoutOwner(t *testing.T) {
	o := plugin.NewOwners(nil).Get("test")
	l := &listeners[placeEvent]{}
	ran := false
	l.add(o, Normal, func(*placeEvent) { ran = true }, Global())
	l.freeze(new([]refresher)) // no queue
	l.fire(&placeEvent{})
	q := newGlobalQueue() // a queue never started
	l.set.freeze(q)
	l.fire(&placeEvent{})
	if ran || len(q.order) != 0 {
		t.Fatal("a Global listener ran, or an event was queued, with no global owner")
	}
}

// Global listeners run on the global owner's goroutine: here a real one, from a region's
// block break, while the region's own listeners run in the region. The Global listener gets
// the break as the region left it, cancelled, and cannot take that back.
func TestGlobalFromRegion(t *testing.T) {
	t.Parallel()
	type call struct {
		who               string
		global, cancelled bool
	}
	calls := make(chan call, 8)
	onGlobal := func() bool { return strings.Contains(goroutineStack(), "(*global).loop") }
	p, d := apiWorld(t, func(s *Setup) {
		_ = OnBlockBreak(s, func(e *BlockBreakEvent) {
			calls <- call{"region", onGlobal(), e.Cancelled()}
			e.Cancel()
		}, Normal)
		_ = OnBlockBreak(s, func(e *BlockBreakEvent) {
			calls <- call{"global", onGlobal(), e.Cancelled()}
			e.Uncancel()
		}, Normal, Global())
		_ = OnBlockBreak(s, func(e *BlockBreakEvent) {
			calls <- call{"nether", onGlobal(), e.Cancelled()}
		}, Normal, Global(), InDimension(mcdb.Nether))
	})
	g := newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	t.Cleanup(g.close)
	p.s.game.toGlobal.start(g.run)
	p.s.game.sys.Exhaust = func(*Player, float32) {}
	dirt, _ := p.s.reg.Blocks.Block("minecraft:dirt")
	runIn(t, d, func(r *world.Region) {
		at := cube.Pos{4, 0, 4}
		r.SetBlock(at, 0, dirt)
		p.brk.progress = 1
		if vanillaBreakFinish(p, at) {
			t.Error("the region's cancel did not hold")
		}
		if got, _ := r.Block(at, 0); got != dirt {
			t.Errorf("block is %d after a cancelled break, want dirt %d", got, dirt)
		}
	})
	for i, w := range []call{{"region", false, false}, {"global", true, true}} {
		select {
		case c := <-calls:
			if c != w {
				t.Fatalf("call %d was %+v, want %+v", i, c, w)
			}
		case <-time.After(time.Minute):
			t.Fatalf("no call %d (%s)", i, w.who)
		}
	}
	select {
	case c := <-calls:
		t.Fatalf("unexpected call %+v", c)
	case <-time.After(200 * time.Millisecond):
	}
}

// A steady stream of events to a Global listener allocates nothing once its lists have grown.
func TestGlobalAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector makes sync.Pool drop boxes")
	}
	q := newTestQueue()
	o := plugin.NewOwners(nil).Get("test")
	l := &listeners[benchEvent]{}
	n := 0
	l.add(o, Normal, func(*benchEvent) { n++ }, Global())
	l.add(o, Normal, func(e *benchEvent) { e.To[0]++ })
	frozen(l, q)
	burst := func() {
		for range 10 {
			fireBench(l)
		}
		q.tick()
	}
	burst()
	if a := testing.AllocsPerRun(200, burst); a != 0 {
		t.Fatalf("%v allocations per burst, want 0", a)
	}
	if n == 0 {
		t.Fatal("the Global listener never ran")
	}
}
