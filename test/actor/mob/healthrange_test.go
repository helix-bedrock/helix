package mob_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
)

// TestSetHealthRange checks a new health component fills a mob at full health and leaves a
// hurt one's health, cut to the new maximum.
func TestSetHealthRange(t *testing.T) {
	for _, c := range []struct{ from, health, to, want float32 }{
		{8, 8, 40, 40}, {8, 5, 40, 5}, {40, 30, 8, 8}, {40, 40, 8, 8}, {8, 0, 40, 0},
	} {
		_, in := mob.InsideMob(inside.Open(), mob.Bare{})
		in.SetHealthRange(c.from)
		in.Health.SetValue(c.health)
		in.SetHealthRange(c.to)
		if got, top := in.Health.Value(), in.Health.Max(); got != c.want || top != c.to {
			t.Errorf("%v of %v to %v: health %v of %v, want %v", c.health, c.from, c.to, got, top, c.want)
		}
	}
}
