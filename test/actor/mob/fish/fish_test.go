package fish_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob/fish"
)

// rolls is a random that gives its numbers in turn.
type rolls struct {
	behavior.Random
	next []float32
}

// NextFloat gives the next number.
func (r *rolls) NextFloat() float32 {
	v := r.next[0]
	r.next = r.next[1:]
	return v
}

// TestThrow checks a flop goes up by its share of the jump, to the sides by the first two rolls and
// faces the way of the third, for a fish and a tadpole.
func TestThrow(t *testing.T) {
	for _, c := range []struct {
		name string
		flop fish.Flop
		want behavior.Vec3
	}{
		{"fish", fish.Usual(), behavior.Vec3{X: 0.2, Y: 0.25, Z: -0.2}},
		{"tadpole", fish.Tadpole(), behavior.Vec3{X: 0.1, Y: 0.4, Z: -0.1}},
	} {
		got, yaw := c.flop.Throw(behavior.Vec3{}, 0.5, &rolls{next: []float32{1, 0, 0.25}})
		if got != c.want || yaw != 90 {
			t.Errorf("%s: thrown %v facing %v, want %v facing 90", c.name, got, yaw, c.want)
		}
	}
}

// TestAshore checks only a mob on dry ground flops.
func TestAshore(t *testing.T) {
	if !fish.Ashore(true, false) || fish.Ashore(true, true) || fish.Ashore(false, false) {
		t.Error("it flops elsewhere than on dry ground")
	}
}

// TestSink checks where water is looked for and what pulls a water animal down without it.
func TestSink(t *testing.T) {
	if got, want := fish.Surface(behavior.Vec3{X: -0.5, Y: 62.9, Z: 3.2}), (behavior.Pos{X: -1, Y: 63, Z: 3}); got != want {
		t.Errorf("looks for water at %v, want %v", got, want)
	}
	if fish.Sink(0, false, false) >= 0 || fish.Sink(0, true, false) != 0 || fish.Sink(0, false, true) != 0 {
		t.Error("only a water animal without water and levitation is pulled down")
	}
}
