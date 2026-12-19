package scoreboard

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// split is a plain comma split, enough for the tests' score maps.
func split(s string) []string { return strings.Split(s, ",") }

// TestSaveLoadRoundTrip saves a board with every kind of identity and slot and reads it
// back the same.
func TestSaveLoadRoundTrip(t *testing.T) {
	b := New()
	if err := b.AddObjective("kills", "Kills", Criteria); err != nil {
		t.Fatal(err)
	}
	if err := b.AddObjective("deaths", "", Criteria); err != nil {
		t.Fatal(err)
	}
	must(t, b.SetScore("kills", PlayerKey(-42), 5))
	must(t, b.SetScore("kills", EntityKey(77), -3))
	must(t, b.SetScore("deaths", FakeKey("#x"), math.MaxInt32))
	must(t, b.SetDisplay(Sidebar, "kills", Descending))
	must(t, b.SetDisplay(BelowName, "deaths", Ascending))
	v, err := b.Save()
	if err != nil {
		t.Fatal(err)
	}
	if b.Dirty() {
		t.Error("dirty after save")
	}
	got, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := got.Objective("deaths"); !ok || o.DisplayName != "deaths" || o.Criteria != Criteria {
		t.Errorf("deaths = %+v, %v", o, ok)
	}
	for _, c := range []struct {
		obj  string
		k    Key
		want int32
	}{{"kills", PlayerKey(-42), 5}, {"kills", EntityKey(77), -3}, {"deaths", FakeKey("#x"), math.MaxInt32}} {
		if v, ok := got.Score(c.obj, c.k); !ok || v != c.want {
			t.Errorf("%s %+v = %d, %v; want %d", c.obj, c.k, v, ok, c.want)
		}
	}
	if d, ok := got.Display(Sidebar); !ok || d.Objective != "kills" || d.Order != Descending {
		t.Errorf("sidebar = %+v, %v", d, ok)
	}
	if got.lastID != 3 {
		t.Errorf("last ID %d, want 3", got.lastID)
	}
	must(t, got.SetScore("kills", FakeKey("new"), 1))
	if id, _ := got.Identity(FakeKey("new")); id.ID != 4 {
		t.Errorf("new identity got %d, want 4: numbers are never reused", id.ID)
	}
}

// TestIdentityDroppedWithLastScore forgets an identity once it holds no score.
func TestIdentityDroppedWithLastScore(t *testing.T) {
	b := New()
	must(t, b.AddObjective("a", "", Criteria))
	must(t, b.AddObjective("b", "", Criteria))
	k := FakeKey("f")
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
	if err := b.ResetScore("a", k); !errors.Is(err, ErrNoScore) {
		t.Errorf("reset of nothing = %v", err)
	}
}

// TestWatchOrder tells watchers each change in order, with Displayed set.
func TestWatchOrder(t *testing.T) {
	b := New()
	var kinds []ChangeKind
	var displayed []bool
	stop := b.Watch(func(c Change) {
		kinds = append(kinds, c.Kind)
		if c.Kind == ScoreSet {
			displayed = append(displayed, c.Displayed)
		}
	})
	must(t, b.AddObjective("a", "", Criteria))
	must(t, b.SetScore("a", FakeKey("x"), 1))
	must(t, b.SetDisplay(List, "a", Ascending))
	must(t, b.SetScore("a", FakeKey("x"), 2))
	stop()
	must(t, b.SetScore("a", FakeKey("x"), 3))
	want := []ChangeKind{ObjectiveAdded, IdentityAdded, ScoreSet, DisplaySet, ScoreSet}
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
	for in, want := range map[string]Range{
		"5": {5, 5}, "1..5": {1, 5}, "3..": {3, math.MaxInt32}, "..-2": {math.MinInt32, -2},
	} {
		if got, ok := ParseRange(in); !ok || got != want {
			t.Errorf("%q = %+v, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "..", "a", "1..b", "99999999999"} {
		if _, ok := ParseRange(bad); ok {
			t.Errorf("%q read", bad)
		}
	}
	b := New()
	must(t, b.AddObjective("a", "", Criteria))
	k := FakeKey("x")
	must(t, b.SetScore("a", k, 4))
	f, ok := ParseFilters("{a=1..5}", split)
	if !ok || !b.Matches(k, f) {
		t.Error("4 not in 1..5")
	}
	f, _ = ParseFilters("{a=!4}", split)
	if b.Matches(k, f) {
		t.Error("4 passes !4")
	}
	f, _ = ParseFilters("{missing=!4}", split)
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
	b := New()
	b.criteria = []Criterion{{Name: "custom", ReadOnly: true, RenderType: 1}}
	must(t, b.AddObjective("ro", "", "custom"))
	must(t, b.AddObjective("d", "", Criteria))
	if err := b.AddObjective("x", "", "other"); !errors.Is(err, ErrCriteria) {
		t.Error("unknown criteria taken")
	}
	b.display["extra"] = Display{Objective: "d"}
	b.byName["gone"] = &objective{Objective: Objective{Name: "gone", Criteria: "lost"}, scores: map[ID]int32{}}
	b.objectives = append(b.objectives, b.byName["gone"])
	v, err := b.Save()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if !got.ReadOnly("ro") || got.ReadOnly("d") || len(got.criteria) != 1 || got.criteria[0] != b.criteria[0] {
		t.Errorf("criteria %+v", got.criteria)
	}
	if got.HasObjective("gone") {
		t.Error("objective of an unknown criteria kept")
	}
	if d, ok := got.Display("extra"); !ok || d.Objective != "d" {
		t.Errorf("extra slot %+v %v", d, ok)
	}
	for _, c := range []struct {
		slot Slot
		k    Key
		want bool
	}{
		{Sidebar, FakeKey("#h"), false}, {Sidebar, EntityKey(1), true}, {List, EntityKey(1), false},
		{List, FakeKey("f"), true}, {List, PlayerKey(1), true}, {BelowName, FakeKey("f"), false},
		{"", FakeKey("#h"), true}, {"extra", PlayerKey(1), false},
	} {
		if c.slot.Shows(c.k) != c.want {
			t.Errorf("%q shows %+v: %v", c.slot, c.k, !c.want)
		}
	}
}
