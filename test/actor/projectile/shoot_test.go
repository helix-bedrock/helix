package projectile_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/projectile"
)

// A bow's draw follows BDS's sum: too short does nothing, a second is 0.33, a full draw 1.
func TestBowPull(t *testing.T) {
	for _, c := range []struct {
		ticks int32
		want  float32
	}{{0, 0}, {20, 1}, {40, 1}, {10, 0.41666666}} {
		if got := projectile.BowPull(c.ticks); got != c.want {
			t.Errorf("%d ticks: %v, want %v", c.ticks, got, c.want)
		}
	}
	if projectile.BowPull(1) >= projectile.BowMinPull {
		t.Error("one tick shoots")
	}
}
