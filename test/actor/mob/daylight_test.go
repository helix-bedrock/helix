package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
)

// TestDaylightBrightness checks the brightness rule of burns_in_daylight against BDS: in
// the overworld and the End raw light 12 passes (strictly above half in float32) and 11
// does not, rain dimming at noon pushes 12 back under, the Nether's ambient light lets 11
// through, and with no sky light (0) neither dimension passes.
func TestDaylightBrightness(t *testing.T) {
	passes := func(raw uint8, ambient, rain float32) bool {
		return behavior.BrightnessRamp(raw, ambient)-rain > mob.DaylightMinBrightness
	}
	cases := []struct {
		name    string
		raw     uint8
		ambient float32
		rain    float32
		want    bool
	}{
		{"overworld noon", 15, 0, 0, true},
		{"overworld 12", 12, 0, 0, true},
		{"overworld 11", 11, 0, 0, false},
		{"overworld 12 in rain", 12, 0, 3.0 / mob.MaxLight, false},
		{"end, no sky light", 0, 0, 0, false},
		{"nether 11", 11, behavior.NetherAmbient, 0, true},
		{"nether 10", 10, behavior.NetherAmbient, 0, false},
		{"nether, no sky light", 0, behavior.NetherAmbient, 0, false},
	}
	for _, c := range cases {
		if got := passes(c.raw, c.ambient, c.rain); got != c.want {
			t.Errorf("%s: passes %v, want %v", c.name, got, c.want)
		}
	}
}
