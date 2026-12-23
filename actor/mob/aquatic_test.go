package mob

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
)

// The mob must be able to run aquatic_charge_attack: the goal is only built for a mob with
// all of its methods.
var _ behavior.AquaticCharger = (*Mob)(nil)

// TestMovementAttribute picks the speed the charge goal swims at between charges.
func TestMovementAttribute(t *testing.T) {
	for _, c := range []struct{ water, land, want float32 }{
		{0.1, 0.15, 0.1}, {0, 0.15, 0.15}, {0, 0, defaultMovementAttribute},
	} {
		m := &Mob{}
		m.underwaterSpeed, m.speedAttr = c.water, newMovement()
		m.speedAttr.SetBase(c.land)
		if got := m.MovementAttribute(); got != c.want {
			t.Fatalf("water %v land %v: got %v, want %v", c.water, c.land, got, c.want)
		}
	}
}
