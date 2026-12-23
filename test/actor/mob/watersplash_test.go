package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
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
			_, in := mob.InsideMob(inside.Open(), mob.Bare{})
			in.Body.WasInWater = c.inNow
			in.Body.Pos = behavior.Vec3{X: 1, Y: 64, Z: 2}
			in.Body.Box.Min.Y, in.Body.Box.Max.Y = 64, 65.4
			in.Body.Vel = behavior.Vec3{Y: -1}
			if c.silent {
				in.Flags.Set(behavior.FlagSilent, true)
			}
			in.WaterSplash(c.wasIn)
			var sound, gameEv bool
			for _, o := range in.Queued() {
				switch {
				case o.Kind == mob.QueuedSplash:
					sound = true
					if o.At != (behavior.Vec3{X: 1, Y: 64.7, Z: 2}) {
						t.Errorf("splash at %v, want the middle of the box", o.At)
					}
					if want := mob.SplashData(0, -1, 0); o.Data != want {
						t.Errorf("splash data %d, want %d", o.Data, want)
					}
				case o.Kind == mob.QueuedGameEvent && o.Name == mob.GameEventSplash:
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
		if got := mob.SplashData(c.vx, c.vy, c.vz); got-c.want > 1 || c.want-got > 1 {
			t.Errorf("SplashData(%v, %v, %v) = %d, want %d", c.vx, c.vy, c.vz, got, c.want)
		}
	}
}

// TestLavaSplash checks a mob posts the splash game event, with no sound, on the tick it gets
// into lava, and that its head going under water or coming out that same tick counts instead.
func TestLavaSplash(t *testing.T) {
	for _, c := range []struct {
		name     string
		was, now mob.Wet
		want     bool
	}{
		{name: "gets in", now: mob.Wet{Lava: true}, want: true},
		{name: "stays in", was: mob.Wet{Lava: true}, now: mob.Wet{Lava: true}},
		{name: "gets out", was: mob.Wet{Lava: true}},
		{name: "water", now: mob.Wet{Water: true}},
		{name: "from under water", was: mob.Wet{Water: true, Head: true}, now: mob.Wet{Lava: true}},
		{name: "head under water", now: mob.Wet{Lava: true, Head: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, in := mob.InsideMob(inside.Open(), mob.Bare{})
			in.Body.WasInWater, in.Body.WasInLava, in.Body.HeadInWater = c.now.Water, c.now.Lava, c.now.Head
			in.Body.Pos = behavior.Vec3{X: 1, Y: 64, Z: 2}
			in.Body.Box.Min.Y, in.Body.Box.Max.Y = 64, 65.4
			in.LavaSplash(c.was)
			ops := in.Queued()
			got := len(ops) == 1 && ops[0].Kind == mob.QueuedGameEvent && ops[0].Name == mob.GameEventSplash &&
				ops[0].At == (behavior.Vec3{X: 1, Y: 64.7, Z: 2})
			if got != c.want || !c.want && len(ops) != 0 {
				t.Fatalf("ops %+v, want the event: %v", ops, c.want)
			}
		})
	}
}
