package shulker_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/actor/mob/shulker"
)

// fixed is a random source whose every number is the same.
type fixed struct {
	behavior.Random
	n int32
	f float32
}

func (r fixed) NextInt(int32) int32 { return r.n }
func (r fixed) NextFloat() float32  { return r.f }

// TestBoxOpensAwayFromSupport checks an open shell grows on the side away from its support.
func TestBoxOpensAwayFromSupport(t *testing.T) {
	at := behavior.Vec3{X: 0.5, Z: 0.5}
	for face := range shulker.Faces {
		s := shulker.State{Face: face}
		shut := s.Box(at)
		s.Peek = 1
		open := s.Box(at)
		to := shulker.Opens(behavior.Pos{}, face)
		want := shut
		for _, a := range []struct {
			d        int32
			min, max *float32
		}{{to.X, &want.Min.X, &want.Max.X}, {to.Y, &want.Min.Y, &want.Max.Y}, {to.Z, &want.Min.Z, &want.Max.Z}} {
			if a.d > 0 {
				*a.max++
			} else if a.d < 0 {
				*a.min--
			}
		}
		for _, d := range []float32{
			open.Min.X - want.Min.X, open.Min.Y - want.Min.Y, open.Min.Z - want.Min.Z,
			open.Max.X - want.Max.X, open.Max.Y - want.Max.Y, open.Max.Z - want.Max.Z,
		} {
			if d > 1e-5 || d < -1e-5 {
				t.Errorf("face %d: box %v, want %v", face, open, want)
				break
			}
		}
	}
}

// TestStep checks the shell opens in 20 ticks and stops at its target both ways.
func TestStep(t *testing.T) {
	var s shulker.State
	for range 21 {
		s.Step(100)
	}
	if s.Peek != 1 {
		t.Errorf("open: %v", s.Peek)
	}
	for range 21 {
		s.Step(30)
	}
	if s.Peek != 0.3 {
		t.Errorf("peeking: %v", s.Peek)
	}
}

// TestSupport checks the support and the opening are the two sides of the block.
func TestSupport(t *testing.T) {
	p := behavior.Pos{X: 3, Y: 4, Z: 5}
	for face := range shulker.Faces {
		a, b := shulker.Support(p, face), shulker.Opens(p, face)
		if a.X+b.X != 2*p.X || a.Y+b.Y != 2*p.Y || a.Z+b.Z != 2*p.Z || a == p {
			t.Errorf("face %d: %v and %v", face, a, b)
		}
	}
	if got := shulker.Support(p, shulker.Down); got.Y != p.Y-1 {
		t.Errorf("down sticks to %v", got)
	}
}

// TestRolls checks when a hurt teleports and when a bullet leaves a copy.
func TestRolls(t *testing.T) {
	if shulker.HurtTeleports(15, 30, fixed{}) || !shulker.HurtTeleports(14, 30, fixed{}) || shulker.HurtTeleports(14, 30, fixed{n: 1}) {
		t.Error("a hurt teleports it 1 time in 4 under half its health only")
	}
	for _, c := range []struct {
		others int
		roll   float32
		want   bool
	}{{0, 0, true}, {1, 0, true}, {2, 0.1, false}, {2, 0.3, true}, {6, 0.99, false}} {
		if got := shulker.Copies(c.others, fixed{f: c.roll}); got != c.want {
			t.Errorf("%d others, roll %v: %t", c.others, c.roll, got)
		}
	}
}

// TestCopyArea checks the area keeps the box's middle and is 8 times as wide.
func TestCopyArea(t *testing.T) {
	got := shulker.CopyArea(behavior.Box{Min: behavior.Vec3{X: 1, Y: 2, Z: 3}, Max: behavior.Vec3{X: 2, Y: 3, Z: 4}})
	if got.Min != (behavior.Vec3{X: -2.5, Y: -1.5, Z: -0.5}) || got.Max != (behavior.Vec3{X: 5.5, Y: 6.5, Z: 7.5}) {
		t.Errorf("area %v", got)
	}
}
