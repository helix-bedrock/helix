package plugin_test

import (
	"testing"

	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/plugin"
)

type spell struct {
	Power, Range int
	Words        []string
	Cast         func() int
}

// TestChangesUndone checks a plugin's changes go when it is off, in the middle of others', and
// that only those of its Setup come back.
func TestChangesUndone(t *testing.T) {
	owners := plugin.NewOwners(nil)
	a, b := owners.Get("a"), owners.Get("b")
	c := plugin.Map(map[string]int{"x": 1, "y": 1})
	owners.OnChange(c.Refresh)
	set := func(by *plugin.Owner, k string, v int) { c.Set(by, k, func(m *map[string]int) { (*m)[k] = v }) }
	want := func(x, y int) {
		t.Helper()
		if m := c.Get(); m["x"] != x || m["y"] != y {
			t.Fatalf("got %v, want x %d y %d", m, x, y)
		}
	}
	set(a, "x", 2)
	set(b, "x", 3)
	set(a, "y", 2)
	c.Run()
	want(3, 2)
	owners.SetEnabled("b", false)
	want(2, 2)
	owners.SetEnabled("b", true)
	owners.SetEnabled("a", false)
	want(3, 1)
	owners.SetEnabled("a", true)
	set(a, "x", 9)
	set(nil, "y", 7)
	want(9, 7)
	owners.SetEnabled("a", false)
	want(3, 7)
	set(a, "x", 50)
	want(3, 7)
	owners.SetEnabled("a", true)
	want(3, 7)
	for i := range 1000 {
		set(a, "x", i)
		set(nil, "y", i)
	}
	if n := c.Inside(inside.Open()); n < 0 || n > 5 {
		t.Fatalf("%d edits kept", n)
	}
}

// TestDiff checks two plugins' changes of different fields do not undo each other.
func TestDiff(t *testing.T) {
	owners := plugin.NewOwners(nil)
	a, b := owners.Get("a"), owners.Get("b")
	c := plugin.NewChanges(&spell{Power: 1, Range: 1, Words: []string{"a"}, Cast: func() int { return 1 }}, func(s *spell) *spell { v := plugin.Copy(*s); return &v })
	owners.OnChange(c.Refresh)
	c.Run()
	edit := func(by *plugin.Owner, fn func(s *spell)) {
		c.Change(by, func(cur *spell) []plugin.Edit[spell] {
			next := plugin.Copy(*cur)
			fn(&next)
			return plugin.Diff("", cur, &next)
		})
	}
	n := 2
	edit(a, func(s *spell) { s.Power = 5; s.Words[0] = "b" })
	edit(b, func(s *spell) { s.Range = 5; s.Cast = func() int { return n } })
	owners.SetEnabled("a", false)
	if s := c.Load(); s.Power != 1 || s.Words[0] != "a" || s.Range != 5 || s.Cast() != 2 {
		t.Fatalf("a off: %+v", s)
	}
	owners.SetEnabled("b", false)
	if s := c.Load(); s.Range != 1 || s.Cast() != 1 {
		t.Fatalf("b off: %+v", s)
	}
}

// TestOwnersOnChangeRemoved checks that what a closed world hooked to the plugins' switches is not told any more, and
// what others hooked still is.
func TestOwnersOnChangeRemoved(t *testing.T) {
	owners := plugin.NewOwners(nil)
	var first, second int
	remove := owners.OnChange(func() { first++ })
	owners.OnChange(func() { second++ })
	owners.SetEnabled("shop", false)
	remove()
	owners.SetEnabled("shop", true)
	if first != 1 || second != 2 {
		t.Fatalf("told %d and %d times, want 1 and 2", first, second)
	}
}
