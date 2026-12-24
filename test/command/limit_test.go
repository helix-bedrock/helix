package command_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
)

// playerSource is a source cheats may be closed to.
type playerSource struct {
	testSource
	// cheats is whether the world's cheats are on.
	cheats bool
}

// CheatsAllowed is whether the world's cheats are on.
func (s *playerSource) CheatsAllowed() bool { return s.cheats }

// who is "/who <player>", for everyone.
type who struct{ Player command.TargetsOrNone }

// Run counts a success.
func (who) Run(_ command.Source, out *command.Output) { out.Succeed() }

// TestSelectorNeedsLevel checks that a player below operator, and any player with cheats off, may
// name a player but not use a selector.
func TestSelectorNeedsLevel(t *testing.T) {
	m := command.NewManager(nil)
	if err := m.Add("test", command.Spec{Name: "who", Overloads: []command.Runnable{who{}}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		perm    command.Permission
		cheats  bool
		line    string
		refused bool
	}{
		{command.Any, true, "who @s", true},
		{command.Any, true, "who Steve", false},
		{command.GameDirectors, true, "who @s", false},
		{command.GameDirectors, false, "who @s", true},
		{command.GameDirectors, false, "who Steve", false},
	} {
		out := m.Execute(&playerSource{testSource: testSource{perm: c.perm}, cheats: c.cheats}, c.line)
		refused := slices.ContainsFunc(out.Messages(), func(m command.Message) bool { return m.Text == command.KeySelector })
		if refused != c.refused {
			t.Errorf("%q at level %d, cheats %v: refused %v, want %v", c.line, c.perm, c.cheats, refused, c.refused)
		}
	}
}

// around is "/around <name> [at] <word>": an optional argument with a required one after it.
type around struct {
	// Name is any word.
	Name string
	// At is a position that may be left out.
	At command.Optional[command.Position]
	// Size is what follows either way.
	Size command.Literal `cmd:"wide"`
}

// Run tells whether a position was given.
func (a around) Run(_ command.Source, out *command.Output) { out.Printf("%v", a.At.Set) }

// TestOptionalInTheMiddle reads a line with and without an optional argument others follow.
func TestOptionalInTheMiddle(t *testing.T) {
	m := command.NewManager(nil)
	if err := m.Add("test", command.Spec{Name: "around", Overloads: []command.Runnable{around{}}}); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{"around a 1 2 3 wide": "true", "around a wide": "false", "around a": command.KeySyntax, "around a 1 2 3": command.KeySyntax} {
		if got := first(m.Execute(&testSource{perm: command.Owner}, line)).Text; got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
	if p := m.Packet(&testSource{}).Commands[0].Overloads[0].Parameters; !p[1].Optional || p[2].Optional {
		t.Errorf("sent as %+v", p)
	}
}

// TestLimits checks what clients are told of names they keep back.
func TestLimits(t *testing.T) {
	m := command.NewManager(nil)
	for _, spec := range []command.Spec{
		{Name: "open", Overloads: []command.Runnable{who{}}},
		{Name: "cheat", Cheat: true, Permission: command.GameDirectors, Overloads: []command.Runnable{who{}}},
		{Name: "host", Permission: command.Owner, Overloads: []command.Runnable{who{}}},
	} {
		if err := m.Add("test", spec); err != nil {
			t.Fatal(err)
		}
	}
	pk := m.Packet(&testSource{})
	got := map[string][]byte{}
	for _, c := range pk.Constraints {
		if pk.Enums[c.EnumIndex].Type == command.EnumCommandName {
			got[pk.EnumValues[c.EnumValueIndex]] = c.Constraints
		}
	}
	if len(got) != 2 || !slices.Equal(got["cheat"], []byte{protocol.CommandEnumConstraintCheatsEnabled, protocol.CommandEnumConstraintOperatorPermissions}) || !slices.Equal(got["host"], []byte{protocol.CommandEnumConstraintHostPermissions}) {
		t.Errorf("limits %v", got)
	}
}
