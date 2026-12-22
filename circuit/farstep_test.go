package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
)

// TestFarStepAllocs has the look at what the views hold allocate nothing while no view moves.
func TestFarStepAllocs(t *testing.T) {
	w := openWorld(t)
	var tick int64
	w.run(func(r *world.Region) {
		tick = r.CurrentTick()
		step := func() {
			tick += 20
			circuit.StepFar(w.circuits, r.Dimension(), tick)
		}
		step()
		step()
		if n := testing.AllocsPerRun(100, step); n != 0 {
			t.Errorf("%v allocations a look, want 0", n)
		}
	})
}
