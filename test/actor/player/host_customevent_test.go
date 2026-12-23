package player_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// greetEvent is a plugin's own event, which happens at a place.
type greetEvent struct {
	player.Cancellable
	Who string
	Dim *world.Dimension
}

func (e *greetEvent) Where() (dim *world.Dimension, pos cube.Pos) { return e.Dim, cube.Pos{} }

var (
	greet = player.NewEvent[greetEvent]()
	other = player.NewEvent[greetEvent]()
)

// eventWorld is a world with the listeners listen adds.
func eventWorld(t *testing.T, listen func(s *player.Setup) error) *playertest.World {
	t.Helper()
	return playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		if err := listen(s); err != nil {
			t.Fatal(err)
		}
	}})
}

// A plugin's own event is listened to like a built-in one, in every mode: listeners where it
// fires may cancel and change it, scoped ones hear it only in their places, Global ones get
// a copy later, and a plugin turned off hears nothing.
func TestCustomEvent(t *testing.T) {
	t.Parallel()
	var ran []string
	var owners *plugin.Owners
	w := eventWorld(t, func(s *player.Setup) error {
		owners = s.Owners()
		return errors.Join(
			player.Listen(s.As("a"), greet, func(e *greetEvent) { ran = append(ran, "a:"+e.Who); e.Who = "changed" }, player.Normal),
			player.Listen(s.As("b"), greet, func(e *greetEvent) { ran = append(ran, "b:"+e.Who); e.Cancel() }, player.Late),
			player.Listen(s.As("b"), greet, func(e *greetEvent) { ran = append(ran, "nether:"+e.Who) }, player.First, player.InDimension(mcdb.Nether)),
			player.Listen(s.As("c"), greet, func(e *greetEvent) {
				ran = append(ran, "global:"+e.Who)
				e.Uncancel()
			}, player.Normal, player.Global()),
		)
	})
	tick := w.HostIn.QueueGlobal()
	h, over := w.Host, w.Dim
	nether := regiontest.OpenFlat(t, regtest.Vanilla(t), func(c *world.Config) { c.Dim = mcdb.Nether })
	if !greet.Has(h) || other.Has(h) {
		t.Fatalf("Has: greet %v other %v, want true false", greet.Has(h), other.Has(h))
	}

	e := greetEvent{Who: "steve", Dim: over}
	greet.Fire(h, &e)
	if want := []string{"a:steve", "b:changed"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
	if e.Who != "changed" || !e.Cancelled() {
		t.Fatalf("after firing Who=%q cancelled=%v, want changed and true", e.Who, e.Cancelled())
	}
	tick()
	if want := []string{"a:steve", "b:changed", "global:changed"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}
	if !e.Cancelled() {
		t.Error("the Global listener uncancelled the event")
	}

	ran = nil
	greet.Fire(h, &greetEvent{Who: "alex", Dim: nether})
	if want := []string{"nether:alex", "a:alex", "b:changed"}; !slices.Equal(ran, want) {
		t.Fatalf("in the nether ran %v, want %v", ran, want)
	}

	ran = nil
	owners.SetEnabled("a", false)
	owners.SetEnabled("c", false)
	greet.Fire(h, &greetEvent{Who: "sam"})
	tick()
	if want := []string{"b:sam"}; !slices.Equal(ran, want) {
		t.Fatalf("with a and c off ran %v, want %v", ran, want)
	}
}

// Each server has its own listeners: firing on one never reaches another's.
func TestCustomEventPerServer(t *testing.T) {
	t.Parallel()
	newServer := func(listen bool, ran *int) *player.Host {
		return eventWorld(t, func(s *player.Setup) error {
			if !listen {
				return nil
			}
			return player.Listen(s.As("p"), greet, func(*greetEvent) { *ran++ }, player.Normal)
		}).Host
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
	t.Parallel()
	var nilEvent *player.Event[greetEvent]
	var s *player.Setup
	h := eventWorld(t, func(setup *player.Setup) error {
		s = setup
		if err := player.Listen(s, nilEvent, func(*greetEvent) {}, player.Normal); !errors.Is(err, player.ErrNoEvent) {
			t.Errorf("listening to a nil event: %v, want ErrNoEvent", err)
		}
		return nil
	}).Host
	if err := player.Listen(s, greet, func(*greetEvent) {}, player.Normal); !errors.Is(err, registry.ErrFrozen) {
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
	n := 0
	h := eventWorld(t, func(s *player.Setup) error {
		return player.Listen(s.As("p"), greet, func(e *greetEvent) { n += len(e.Who) }, player.Normal)
	}).Host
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
