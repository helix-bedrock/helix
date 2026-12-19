package mob

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
)

// TestWaterSplash checks a mob queues the splash sound and game event only on the tick it gets
// into water, at the middle of its box, and only the game event when it is silent.
func TestWaterSplash(t *testing.T) {
	cases := []struct {
		name          string
		wasIn, inNow  bool
		silent        bool
		sound, gameEv bool
	}{
		{name: "gets in", inNow: true, sound: true, gameEv: true},
		{name: "stays in", wasIn: true, inNow: true},
		{name: "gets out", wasIn: true},
		{name: "stays out"},
		{name: "silent gets in", inNow: true, silent: true, gameEv: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := &Mob{thinking: true}
			m.body.WasInWater = c.inNow
			m.body.Pos = behavior.Vec3{X: 1, Y: 64, Z: 2}
			m.body.Box.Min.Y, m.body.Box.Max.Y = 64, 65.4
			m.body.Vel = behavior.Vec3{Y: -1}
			if c.silent {
				m.flags.Set(behavior.FlagSilent, true)
			}
			m.waterSplash(c.wasIn)
			var sound, gameEv bool
			for _, o := range m.ops {
				switch {
				case o.kind == opSplash:
					sound = true
					if o.at != (behavior.Vec3{X: 1, Y: 64.7, Z: 2}) {
						t.Errorf("splash at %v, want the middle of the box", o.at)
					}
					if want := SplashData(0, -1, 0); o.n != want {
						t.Errorf("splash data %d, want %d", o.n, want)
					}
				case o.kind == opGameEvent && o.name == gameEventSplash:
					gameEv = true
				}
			}
			if sound != c.sound || gameEv != c.gameEv {
				t.Fatalf("sound %v game event %v, want %v %v", sound, gameEv, c.sound, c.gameEv)
			}
		})
	}
}

// TestSplashData checks the splash sound's data matches BDS: the weighted speed times 0.2,
// capped at 1, as a fraction of 2^24-1.
func TestSplashData(t *testing.T) {
	for _, c := range []struct {
		vx, vy, vz float32
		want       int32
	}{
		{0, 0, 0, 0},
		{0, -1, 0, 3355443},   // 0.2 of 16777215, truncated.
		{0, -10, 0, 16777215}, // capped at 1.
		{1, 0, 0, 1500598},    // sqrt(0.2)·0.2 of 16777215.
	} {
		if got := SplashData(c.vx, c.vy, c.vz); got-c.want > 1 || c.want-got > 1 {
			t.Errorf("SplashData(%v, %v, %v) = %d, want %d", c.vx, c.vy, c.vz, got, c.want)
		}
	}
}
