package view_test

import (
	"testing"

	"github.com/helix-bedrock/helix/debug/view"
)

// TestTitle checks goal component names become clean titles.
func TestTitle(t *testing.T) {
	for in, want := range map[string]string{
		"minecraft:behavior.random_stroll":             "Random Stroll",
		"minecraft:behavior.look_at_player":            "Look At Player",
		"minecraft:behavior.nearest_attackable_target": "Nearest Attackable Target",
		"behavior.float":                               "Float",
	} {
		if got := view.Title(in); got != want {
			t.Errorf("Title(%q) = %q, want %q", in, got, want)
		}
	}
}
