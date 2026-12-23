package command_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/command"
)

// A command and middleware of an owner that is off are not there; what it replaced is.
func TestOwnersOff(t *testing.T) {
	var runs []string
	m, off := command.NewManager(nil), map[string]bool{}
	m.SetEnabled(func(owner string) bool { return !off[owner] })
	for _, owner := range []string{"minecraft", "a"} {
		c, err := command.NewBuilder("home", owner).Overload(func(command.Source, command.Args, *command.Output) { runs = append(runs, owner) }).Build()
		if err != nil {
			t.Fatal(err)
		}
		m.Register(owner, c)
	}
	m.Wrap("b", func(_ *command.Call, next func()) { runs = append(runs, "b"); next() })
	var panicked string
	m.OnPanic(func(owner string, _ any) { panicked = owner })
	check := func(what string, want ...string) {
		t.Helper()
		runs = nil
		m.Execute(&testSource{}, "home")
		if !slices.Equal(runs, want) || len(m.Commands()) != 1 {
			t.Errorf("%s: ran %v of %d commands, want %v of 1", what, runs, len(m.Commands()), want)
		}
	}
	check("all on", "b", "a")
	off["a"] = true
	m.Refresh()
	check("a off", "b", "minecraft")
	off["b"] = true
	m.Refresh()
	check("both off", "minecraft")
	clear(off)
	m.Refresh()
	check("on again", "b", "a")

	m.Wrap("c", func(*command.Call, func()) { panic("boom") })
	m.Execute(&testSource{}, "home")
	if panicked != "c" {
		t.Errorf("panic reported to %q, want c", panicked)
	}
	if err := m.Remove("home"); err != nil || len(m.Commands()) != 0 {
		t.Errorf("remove: %v, %d commands left", err, len(m.Commands()))
	}
}
