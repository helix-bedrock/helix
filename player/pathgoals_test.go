package player

import "testing"

// TestGoalTitle checks goal component names become clean titles.
func TestGoalTitle(t *testing.T) {
	for in, want := range map[string]string{
		"minecraft:behavior.random_stroll":             "Random Stroll",
		"minecraft:behavior.look_at_player":            "Look At Player",
		"minecraft:behavior.nearest_attackable_target": "Nearest Attackable Target",
		"behavior.float":                               "Float",
	} {
		if got := goalTitle(in); got != want {
			t.Errorf("goalTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestGoalParams checks the parameter line keeps scalars, skips priority and nested values.
func TestGoalParams(t *testing.T) {
	got := goalParams([]byte(`{"priority":6,"speed_multiplier":1.0,"interval":120,"within_radius":10,"filters":{"test":"x"}}`))
	if want := "interval 120 · speed 1 · radius 10"; got != want {
		t.Errorf("goalParams = %q, want %q", got, want)
	}
	if got := goalParams(nil); got != "" {
		t.Errorf("goalParams(nil) = %q, want empty", got)
	}
}
