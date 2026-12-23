package scoreboard_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/internal/inside"
)

// split is a plain comma split, enough for the tests' score maps.
func split(s string) []string { return strings.Split(s, ",") }

// TestSaveLoadRoundTrip saves a board with every kind of identity and slot and reads it
// back the same.
func TestSaveLoadRoundTrip(t *testing.T) {
	b := scoreboard.New()
	if err := b.AddObjective("kills", "Kills", scoreboard.Criteria); err != nil {
		t.Fatal(err)
	}
	if err := b.AddObjective("deaths", "", scoreboard.Criteria); err != nil {
		t.Fatal(err)
	}
	must(t, b.SetScore("kills", scoreboard.PlayerKey(-42), 5))
	must(t, b.SetScore("kills", scoreboard.EntityKey(77), -3))
	must(t, b.SetScore("deaths", scoreboard.FakeKey("#x"), math.MaxInt32))
	must(t, b.SetDisplay(scoreboard.Sidebar, "kills", scoreboard.Descending))
	must(t, b.SetDisplay(scoreboard.BelowName, "deaths", scoreboard.Ascending))
	v, err := b.Save()
	if err != nil {
		t.Fatal(err)
	}
	if b.Dirty() {
		t.Error("dirty after save")
	}
	got, err := scoreboard.Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := got.Objective("deaths"); !ok || o.DisplayName != "deaths" || o.Criteria != scoreboard.Criteria {
		t.Errorf("deaths = %+v, %v", o, ok)
	}
	for _, c := range []struct {
		obj  string
		k    scoreboard.Key
		want int32
	}{{"kills", scoreboard.PlayerKey(-42), 5}, {"kills", scoreboard.EntityKey(77), -3}, {"deaths", scoreboard.FakeKey("#x"), math.MaxInt32}} {
		if v, ok := got.Score(c.obj, c.k); !ok || v != c.want {
			t.Errorf("%s %+v = %d, %v; want %d", c.obj, c.k, v, ok, c.want)
		}
	}
	if d, ok := got.Display(scoreboard.Sidebar); !ok || d.Objective != "kills" || d.Order != scoreboard.Descending {
		t.Errorf("sidebar = %+v, %v", d, ok)
	}
	if id := got.Inside(inside.Open()).LastID; id != 3 {
		t.Errorf("last ID %d, want 3", id)
	}
	must(t, got.SetScore("kills", scoreboard.FakeKey("new"), 1))
	if id, _ := got.Identity(scoreboard.FakeKey("new")); id.ID != 4 {
		t.Errorf("new identity got %d, want 4: numbers are never reused", id.ID)
	}
}

// TestIdentityDroppedWithLastScore forgets an identity once it holds no score.
func TestIdentityDroppedWithLastScore(t *testing.T) {
	b := scoreboard.New()
	must(t, b.AddObjective("a", "", scoreboard.Criteria))
	must(t, b.AddObjective("b", "", scoreboard.Criteria))
	k := scoreboard.FakeKey("f")
	must(t, b.SetScore("a", k, 1))
	must(t, b.SetScore("b", k, 2))
	must(t, b.ResetScore("a", k))
	if _, ok := b.Identity(k); !ok {
		t.Fatal("identity gone while it still holds b")
	}
	must(t, b.RemoveObjective("b"))
	if _, ok := b.Identity(k); ok {
		t.Error("identity kept with no score")
	}
	if err := b.ResetScore("a", k); !errors.Is(err, scoreboard.ErrNoScore) {
		t.Errorf("reset of nothing = %v", err)
	}
}

// TestWatchOrder tells watchers each change in order, with Displayed set.
func TestWatchOrder(t *testing.T) {
	b := scoreboard.New()
	var kinds []scoreboard.ChangeKind
	var displayed []bool
	stop := b.Watch(func(c scoreboard.Change) {
		kinds = append(kinds, c.Kind)
		if c.Kind == scoreboard.ScoreSet {
			displayed = append(displayed, c.Displayed)
		}
	})
	must(t, b.AddObjective("a", "", scoreboard.Criteria))
	must(t, b.SetScore("a", scoreboard.FakeKey("x"), 1))
	must(t, b.SetDisplay(scoreboard.List, "a", scoreboard.Ascending))
	must(t, b.SetScore("a", scoreboard.FakeKey("x"), 2))
	stop()
	must(t, b.SetScore("a", scoreboard.FakeKey("x"), 3))
	want := []scoreboard.ChangeKind{scoreboard.ObjectiveAdded, scoreboard.IdentityAdded, scoreboard.ScoreSet, scoreboard.DisplaySet, scoreboard.ScoreSet}
	if len(kinds) != len(want) {
		t.Fatalf("changes %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("changes %v, want %v", kinds, want)
		}
	}
	if displayed[0] || !displayed[1] {
		t.Errorf("displayed %v, want [false true]", displayed)
	}
}

// TestRangesAndFilters reads ranges and checks the scores filter.
func TestRangesAndFilters(t *testing.T) {
	for in, want := range map[string]scoreboard.Range{
		"5": {Min: 5, Max: 5}, "1..5": {Min: 1, Max: 5}, "3..": {Min: 3, Max: math.MaxInt32}, "..-2": {Min: math.MinInt32, Max: -2},
	} {
		if got, ok := scoreboard.ParseRange(in); !ok || got != want {
			t.Errorf("%q = %+v, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "..", "a", "1..b", "99999999999"} {
		if _, ok := scoreboard.ParseRange(bad); ok {
			t.Errorf("%q read", bad)
		}
	}
	b := scoreboard.New()
	must(t, b.AddObjective("a", "", scoreboard.Criteria))
	k := scoreboard.FakeKey("x")
	must(t, b.SetScore("a", k, 4))
	f, ok := scoreboard.ParseFilters("{a=1..5}", split)
	if !ok || !b.Matches(k, f) {
		t.Error("4 not in 1..5")
	}
	f, _ = scoreboard.ParseFilters("{a=!4}", split)
	if b.Matches(k, f) {
		t.Error("4 passes !4")
	}
	f, _ = scoreboard.ParseFilters("{missing=!4}", split)
	if b.Matches(k, f) {
		t.Error("a missing objective passes")
	}
}

// must fails the test on an error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestWorldCriteriaAndSlots checks criteria and display slots of other names a world file
// holds are kept, an objective of an unknown criteria is dropped as BDS drops it, and the
// slot filters follow BDS.
func TestWorldCriteriaAndSlots(t *testing.T) {
	b := scoreboard.New()
	in := b.Inside(inside.Open())
	*in.Criteria = []scoreboard.Criterion{{Name: "custom", ReadOnly: true, RenderType: 1}}
	must(t, b.AddObjective("ro", "", "custom"))
	must(t, b.AddObjective("d", "", scoreboard.Criteria))
	if err := b.AddObjective("x", "", "other"); !errors.Is(err, scoreboard.ErrCriteria) {
		t.Error("unknown criteria taken")
	}
	in.Display["extra"] = scoreboard.Display{Objective: "d"}
	in.AddLost(scoreboard.Objective{Name: "gone", Criteria: "lost"})
	v, err := b.Save()
	if err != nil {
		t.Fatal(err)
	}
	got, err := scoreboard.Load(v)
	if err != nil {
		t.Fatal(err)
	}
	criteria := *got.Inside(inside.Open()).Criteria
	if !got.ReadOnly("ro") || got.ReadOnly("d") || len(criteria) != 1 || criteria[0] != (*in.Criteria)[0] {
		t.Errorf("criteria %+v", criteria)
	}
	if got.HasObjective("gone") {
		t.Error("objective of an unknown criteria kept")
	}
	if d, ok := got.Display("extra"); !ok || d.Objective != "d" {
		t.Errorf("extra slot %+v %v", d, ok)
	}
	for _, c := range []struct {
		slot scoreboard.Slot
		k    scoreboard.Key
		want bool
	}{
		{scoreboard.Sidebar, scoreboard.FakeKey("#h"), false}, {scoreboard.Sidebar, scoreboard.EntityKey(1), true}, {scoreboard.List, scoreboard.EntityKey(1), false},
		{scoreboard.List, scoreboard.FakeKey("f"), true}, {scoreboard.List, scoreboard.PlayerKey(1), true}, {scoreboard.BelowName, scoreboard.FakeKey("f"), false},
		{"", scoreboard.FakeKey("#h"), true}, {"extra", scoreboard.PlayerKey(1), false},
	} {
		if c.slot.Shows(c.k) != c.want {
			t.Errorf("%q shows %+v: %v", c.slot, c.k, !c.want)
		}
	}
}
