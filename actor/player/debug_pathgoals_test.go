package player

import "testing"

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
