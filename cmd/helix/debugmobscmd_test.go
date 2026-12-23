package main

import (
	"slices"
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
)

// TestDebugMobWords checks /debug group and trace: the client is offered each word once, as
// one list, bad group arguments are answered before any player is reached, and the trace
// page's answers become the trace words.
func TestDebugMobWords(t *testing.T) {
	s, err := player.NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	var srv atomic.Pointer[helix.Server]
	var mode, names atomic.Int32
	if err := registerToolCommands(s, &srv); err != nil {
		t.Fatal(err)
	}
	if err := registerTestCommands(s, &srv, func(*player.Player) *itemTestDrops { return nil }, &mode, &names, &chestTestFlags{}); err != nil {
		t.Fatal(err)
	}
	pk := player.Commands(s).Packet(ownerSource{})
	for _, c := range pk.Commands {
		if c.Name == "mobdebug" || c.Name == "mobgroup" || c.Name == "mobevent" {
			t.Errorf("/%s is still a command", c.Name)
		}
	}
	for _, word := range []string{debugGroup, debugTrace} {
		n := 0
		for _, e := range pk.Enums {
			for _, v := range e.ValueIndices {
				if int(v) < len(pk.EnumValues) && pk.EnumValues[v] == word {
					n++
				}
			}
		}
		if n != 1 {
			t.Errorf("%q is in %d lists, want 1", word, n)
		}
	}

	if got := debugGroupRun(nil, []string{"group"}); got == "" {
		t.Error("group with no name ran")
	}
	if got := debugGroupRun(nil, []string{"group", "minecraft:can_break_doors", "65"}); got != "The radius must be a number from 1 to 64." {
		t.Errorf("radius 65: %q", got)
	}

	for _, c := range []struct {
		action, typ string
		want        []string
	}{
		{"", "", []string{}},
		{"near", "", []string{"near", "8"}},
		{"type", "minecraft:zombie", []string{"type", "minecraft:zombie", "8"}},
		{"type", "", nil},
		{"dump", "", []string{"dump"}},
	} {
		if got := debugTraceArgs(c.action, c.typ, "8"); !slices.Equal(got, c.want) || (got == nil) != (c.want == nil) {
			t.Errorf("%q %q: %v, want %v", c.action, c.typ, got, c.want)
		}
	}
}
