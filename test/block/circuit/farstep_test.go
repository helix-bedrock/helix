package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/internal/alloctest"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestFarStepAllocs has the look at what the views hold allocate nothing while no view moves.
func TestFarStepAllocs(t *testing.T) {
	w := openWorld(t)
	look := w.circuits.Inside(inside.Open()).FarStep
	var tick int64
	regiontest.Run(w.d, mcdb.ChunkPos{}, func(r *world.Region) {
		tick = r.CurrentTick()
		step := func() {
			tick += 20
			look(r.Dimension(), tick)
		}
		step()
		step()
		if n := alloctest.PerCall(step); n != 0 {
			t.Errorf("%v allocations a look, want 0", n)
		}
	})
}
