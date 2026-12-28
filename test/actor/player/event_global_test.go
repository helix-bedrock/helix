package player_test

import (
	"errors"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/alloctest"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// noteEvent is a plugin's own event, which happens at a place.
type noteEvent struct {
	player.Cancellable
	Dim *world.Dimension
	Pos cube.Pos
	// N tells events apart.
	N int
}

func (e *noteEvent) Where() (dim *world.Dimension, pos cube.Pos) { return e.Dim, e.Pos }

// listenFunc listens to a test's event for the plugin of that name.
type listenFunc func(by string, p player.Priority, fn func(e *noteEvent), opts ...player.ListenOption)

// noted is an event and the host its listeners are on.
type noted struct {
	*player.Host
	in     *player.HostInside
	ev     *player.Event[noteEvent]
	owners *plugin.Owners
}

// listenTo makes a host with the listeners reg adds to one event.
func listenTo(t *testing.T, reg func(on listenFunc)) noted {
	t.Helper()
	n := noted{ev: player.NewEvent[noteEvent]()}
	n.Host, n.in = playertest.OpenHost(t, func(s *player.Setup) {
		n.owners = s.Owners()
		reg(func(by string, p player.Priority, fn func(e *noteEvent), opts ...player.ListenOption) {
			if err := player.Listen(s.As(by), n.ev, fn, p, opts...); err != nil {
				t.Fatal(err)
			}
		})
	})
	return n
}

// fire fires e on the host.
func (n noted) fire(e *noteEvent) { n.ev.Fire(n.Host, e) }

// Scoped listeners hear only events in their places; the others hear everything.
func TestScopedListeners(t *testing.T) {
	t.Parallel()
	over := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	nether := regiontest.OpenFlat(t, regtest.Vanilla(t), func(c *world.Config) { c.Dim = mcdb.Nether })
	var ran []string
	l := listenTo(t, func(on listenFunc) {
		on("test", player.Normal, func(*noteEvent) { ran = append(ran, "nether") }, player.InDimension(mcdb.Nether))
		on("test", player.Normal, func(*noteEvent) { ran = append(ran, "area") }, player.InArea(mcdb.Overworld, cube.Pos{10, 0, 10}, cube.Pos{0, 5, 0}))
		on("test", player.Normal, func(*noteEvent) { ran = append(ran, "either") }, player.InDimension(mcdb.Nether), player.InArea(mcdb.Overworld, cube.Pos{0, 0, 0}, cube.Pos{1, 1, 1}))
		on("test", player.Normal, func(*noteEvent) { ran = append(ran, "all") })
	})
	for _, c := range []struct {
		name string
		e    noteEvent
		want []string
	}{
		{"area corner", noteEvent{Dim: over, Pos: cube.Pos{0, 0, 0}}, []string{"area", "either", "all"}},
		{"area far corner", noteEvent{Dim: over, Pos: cube.Pos{10, 5, 10}}, []string{"area", "all"}},
		{"just outside", noteEvent{Dim: over, Pos: cube.Pos{10, 6, 10}}, []string{"all"}},
		{"nether", noteEvent{Dim: nether, Pos: cube.Pos{5, 1, 5}}, []string{"nether", "either", "all"}},
		{"nowhere", noteEvent{}, []string{"all"}},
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
	type nowhere struct{ player.Cancellable }
	ev := player.NewEvent[nowhere]()
	var ran []string
	h, _ := playertest.OpenHost(t, func(s *player.Setup) {
		if err := errors.Join(
			player.Listen(s, ev, func(*nowhere) { ran = append(ran, "scoped") }, player.Normal, player.InDimension(mcdb.Overworld)),
			player.Listen(s, ev, func(*nowhere) { ran = append(ran, "plain") }, player.Normal),
		); err != nil {
			t.Fatal(err)
		}
	})
	ev.Fire(h, &nowhere{})
	if want := []string{"plain"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// Global listeners hear events in the order they were fired, events of every kind together,
// and an event's Global listeners in priority order.
func TestGlobalOrderAcrossEvents(t *testing.T) {
	var order []string
	a, b := player.NewEvent[noteEvent](), player.NewEvent[noteEvent]()
	h, in := playertest.OpenHost(t, func(s *player.Setup) {
		if err := errors.Join(
			player.Listen(s, a, func(e *noteEvent) { order = append(order, "a-late", "a"+strconv.Itoa(e.N)) }, player.Late, player.Global()),
			player.Listen(s, a, func(*noteEvent) { order = append(order, "a-first") }, player.First, player.Global()),
			player.Listen(s, b, func(e *noteEvent) { order = append(order, "b"+strconv.Itoa(e.N)) }, player.Normal, player.Global()),
		); err != nil {
			t.Fatal(err)
		}
	})
	tick := in.QueueGlobal()
	a.Fire(h, &noteEvent{N: 1})
	b.Fire(h, &noteEvent{N: 1})
	a.Fire(h, &noteEvent{N: 2})
	tick()
	want := []string{"a-first", "a-late", "a1", "b1", "a-first", "a-late", "a2"}
	if !slices.Equal(order, want) {
		t.Fatalf("order %v, want %v", order, want)
	}
	// The queue's lists are reused tick after tick.
	order = nil
	b.Fire(h, &noteEvent{N: 2})
	tick()
	b.Fire(h, &noteEvent{N: 3})
	tick()
	if want := []string{"b2", "b3"}; !slices.Equal(order, want) {
		t.Fatalf("order %v, want %v", order, want)
	}
}

// Scopes and IgnoreCancelled apply to Global listeners too, and an event no Global listener
// hears is never copied.
func TestGlobalScopedAndCancelled(t *testing.T) {
	t.Parallel()
	over := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	nether := regiontest.OpenFlat(t, regtest.Vanilla(t), func(c *world.Config) { c.Dim = mcdb.Nether })
	var ran []string
	l := listenTo(t, func(on listenFunc) {
		on("test", player.Normal, func(*noteEvent) { ran = append(ran, "nether") }, player.Global(), player.InDimension(mcdb.Nether))
		on("test", player.Normal, func(*noteEvent) { ran = append(ran, "uncancelled") }, player.Global(), player.IgnoreCancelled())
		on("test", player.First, func(e *noteEvent) {
			if e.N == 1 {
				e.Cancel()
			}
		})
	})
	tick := l.in.QueueGlobal()
	l.fire(&noteEvent{Dim: over, N: 1}) // cancelled, overworld: no Global listener hears it
	if tick() {
		t.Fatal("an event no Global listener hears was queued")
	}
	l.fire(&noteEvent{Dim: nether, N: 1}) // cancelled, nether
	l.fire(&noteEvent{Dim: over, N: 2})   // overworld
	tick()
	if want := []string{"nether", "uncancelled"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
}

// A plugin turned off before the global owner gets to its events hears none of them, and a
// panicking Global listener is reported while the others and later events still run.
func TestGlobalDisabledAndPanics(t *testing.T) {
	var ran []string
	l := listenTo(t, func(on listenFunc) {
		on("off", player.Normal, func(*noteEvent) { ran = append(ran, "off") }, player.Global())
		on("boom", player.First, func(*noteEvent) { panic("boom") }, player.Global())
		on("on", player.Late, func(e *noteEvent) { ran = append(ran, "on"+string(rune('0'+e.N))) }, player.Global())
	})
	tick := l.in.QueueGlobal()
	l.fire(&noteEvent{N: 1})
	l.owners.SetEnabled("off", false)
	l.fire(&noteEvent{N: 2})
	tick()
	if want := []string{"on1", "on2"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
	if n := l.owners.Get("boom").Stats().Panics; n != 2 {
		t.Errorf("%d panics counted, want 2", n)
	}
}

// Without a global owner (a Setup frozen with no Host) Global listeners hear nothing and
// nothing piles up.
func TestGlobalWithoutOwner(t *testing.T) {
	ran := false
	l := listenTo(t, func(on listenFunc) {
		on("test", player.Normal, func(*noteEvent) { ran = true }, player.Global())
	})
	l.fire(&noteEvent{})
	if tick := l.in.QueueGlobal(); tick() || ran {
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
	onGlobal := func() bool { return strings.Contains(string(debug.Stack()), "(*global).loop") }
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		_ = player.OnBlockBreak(s, func(e *player.BlockBreakEvent) {
			calls <- call{"region", onGlobal(), e.Cancelled()}
			e.Cancel()
		}, player.Normal)
		_ = player.OnBlockBreak(s, func(e *player.BlockBreakEvent) {
			calls <- call{"global", onGlobal(), e.Cancelled()}
			e.Uncancel()
		}, player.Normal, player.Global())
		_ = player.OnBlockBreak(s, func(e *player.BlockBreakEvent) {
			calls <- call{"nether", onGlobal(), e.Cancelled()}
		}, player.Normal, player.Global(), player.InDimension(mcdb.Nether))
	}})
	w.StartGlobal(t)
	*w.In.GameMode = player.GameModeCreative // breaks at once
	dirt, _ := w.Blocks.Block(blockname.Dirt)
	try := func(r *world.Region) {
		at := cube.Pos{4, 0, 4}
		r.SetBlock(at, 0, dirt)
		if w.HostIn.Systems().BreakFinish(w.Player, at) {
			t.Error("the region's cancel did not hold")
		}
		if got, _ := r.Block(at, 0); got != dirt {
			t.Errorf("block is %d after a cancelled break, want dirt %d", got, dirt)
		}
	}
	// The second break shows that nothing came after the first one's calls.
	w.Run(try)
	next := func(want call) {
		t.Helper()
		select {
		case c := <-calls:
			if c != want {
				t.Fatalf("call %+v, want %+v", c, want)
			}
		case <-time.After(testwait.Limit):
			t.Fatalf("no call of %s", want.who)
		}
	}
	for range 2 {
		next(call{"region", false, false})
		next(call{"global", true, true})
		w.Run(try)
	}
}

// A steady stream of events to a Global listener allocates nothing once its lists have grown.
func TestGlobalAllocs(t *testing.T) {
	if alloctest.RaceDetector() {
		t.Skip("the race detector makes sync.Pool drop boxes")
	}
	n := 0
	l := listenTo(t, func(on listenFunc) {
		on("test", player.Normal, func(*noteEvent) { n++ }, player.Global())
		on("test", player.Normal, func(e *noteEvent) { e.N++ })
	})
	tick := l.in.QueueGlobal()
	burst := func() {
		for range 10 {
			l.fire(&noteEvent{})
		}
		tick()
	}
	burst()
	if a := testing.AllocsPerRun(200, burst); a != 0 {
		t.Fatalf("%v allocations per burst, want 0", a)
	}
	if n == 0 {
		t.Fatal("the Global listener never ran")
	}
}
