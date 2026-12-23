package player

import (
	"errors"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// greetEvent is a plugin's own event.
type greetEvent struct {
	Cancellable
	Who string
	At  placeEvent
}

func (e *greetEvent) Where() (dim *world.Dimension, pos cube.Pos) { return e.At.Where() }

var (
	greet = NewEvent[greetEvent]()
	other = NewEvent[greetEvent]()
)

// customHost freezes s into a Host whose Global listeners run when q ticks.
func customHost(t *testing.T, s *Setup, q *testQueue) *Host {
	t.Helper()
	g, err := s.freezeGameplay()
	if err != nil {
		t.Fatal(err)
	}
	s.h.owners.OnChange(g.refreshPlugins)
	if q != nil {
		g.toGlobal = q.globalQueue
		for _, set := range s.h.game.sets {
			set.freeze(q.globalQueue)
		}
	}
	return &Host{game: g}
}

// A plugin's own event is listened to like a built-in one, in every mode: listeners where it
// fires may cancel and change it, scoped ones hear it only in their places, Global ones get
// a copy later, and a plugin turned off hears nothing.
func TestCustomEvent(t *testing.T) {
	t.Parallel()
	over, nether := testDimensions(t)
	s, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Listen(s.As("a"), greet, func(e *greetEvent) { ran = append(ran, "a:"+e.Who); e.Who = "changed" }, Normal))
	must(Listen(s.As("b"), greet, func(e *greetEvent) { ran = append(ran, "b:"+e.Who); e.Cancel() }, Late))
	must(Listen(s.As("b"), greet, func(e *greetEvent) { ran = append(ran, "nether:"+e.Who) }, First, InDimension(mcdb.Nether)))
	must(Listen(s.As("c"), greet, func(e *greetEvent) {
		ran = append(ran, "global:"+e.Who)
		e.Uncancel()
	}, Normal, Global()))
	q := newTestQueue()
	h := customHost(t, s, q)
	if !greet.Has(h) || other.Has(h) {
		t.Fatalf("Has: greet %v other %v, want true false", greet.Has(h), other.Has(h))
	}

	e := greetEvent{Who: "steve", At: placeEvent{Dim: over}}
	greet.Fire(h, &e)
	if want := []string{"a:steve", "b:changed"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
	if e.Who != "changed" || !e.Cancelled() {
		t.Fatalf("after firing Who=%q cancelled=%v, want changed and true", e.Who, e.Cancelled())
	}
	q.tick()
	if want := []string{"a:steve", "b:changed", "global:changed"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
	if !e.Cancelled() {
		t.Error("the Global listener uncancelled the event")
	}

	ran = nil
	greet.Fire(h, &greetEvent{Who: "alex", At: placeEvent{Dim: nether}})
	if want := []string{"nether:alex", "a:alex", "b:changed"}; !slices.Equal(ran, want) {
		t.Fatalf("in the nether ran %v, want %v", ran, want)
	}

	ran = nil
	s.h.owners.SetEnabled("a", false)
	s.h.owners.SetEnabled("c", false)
	greet.Fire(h, &greetEvent{Who: "sam"})
	q.tick()
	if want := []string{"b:sam"}; !slices.Equal(ran, want) {
		t.Fatalf("with a and c off ran %v, want %v", ran, want)
	}
}

// Each server has its own listeners: firing on one never reaches another's.
func TestCustomEventPerServer(t *testing.T) {
	newServer := func(listen bool, ran *int) *Host {
		s, err := NewSetup(nil)
		if err != nil {
			t.Fatal(err)
		}
		if listen {
			if err := Listen(s.As("p"), greet, func(*greetEvent) { *ran++ }, Normal); err != nil {
				t.Fatal(err)
			}
		}
		return customHost(t, s, nil)
	}
	var ranA, ranB int
	a, b := newServer(true, &ranA), newServer(false, &ranB)
	greet.Fire(b, &greetEvent{})
	if ranA != 0 || greet.Has(b) {
		t.Fatal("a listener of one server heard another's event")
	}
	greet.Fire(a, &greetEvent{})
	if ranA != 1 {
		t.Fatalf("listener ran %d times, want 1", ranA)
	}
}

// The mistakes are refused or do nothing: a nil event, listening once the Setup is frozen,
// firing on no server or an event nobody declared listeners for.
func TestCustomEventMistakes(t *testing.T) {
	s, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	var nilEvent *Event[greetEvent]
	if err := Listen(s, nilEvent, func(*greetEvent) {}, Normal); !errors.Is(err, ErrNoEvent) {
		t.Errorf("listening to a nil event: %v, want ErrNoEvent", err)
	}
	h := customHost(t, s, nil)
	s.freeze()
	if err := Listen(s, greet, func(*greetEvent) {}, Normal); !errors.Is(err, registry.ErrFrozen) {
		t.Errorf("listening after the freeze: %v, want ErrFrozen", err)
	}
	nilEvent.Fire(h, &greetEvent{})
	greet.Fire(nil, &greetEvent{})
	greet.Fire(h, &greetEvent{})
	if nilEvent.Has(h) || greet.Has(nil) || greet.Has(h) {
		t.Error("Has is true with no listeners")
	}
}

// Firing a plugin's own event allocates nothing.
func TestCustomEventAllocs(t *testing.T) {
	s, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := Listen(s.As("p"), greet, func(e *greetEvent) { n += len(e.Who) }, Normal); err != nil {
		t.Fatal(err)
	}
	h := customHost(t, s, nil)
	if a := testing.AllocsPerRun(1000, func() {
		if greet.Has(h) {
			e := greetEvent{Who: "x"}
			greet.Fire(h, &e)
		}
	}); a != 0 {
		t.Fatalf("%v allocations per event, want 0", a)
	}
	if n == 0 {
		t.Fatal("the listener never ran")
	}
}
