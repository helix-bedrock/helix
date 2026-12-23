package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestChangesRecordsEvaluation checks the change record: asking turns it on, and a redstone
// block placed beside a lamp then lists the lamp as changed, in the phase of everything
// that is not a producer, at full strength.
func TestChangesRecordsEvaluation(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	block := w.state(t, "minecraft:redstone_block", nil)
	lamp := w.state(t, "minecraft:redstone_lamp", nil)
	at, source := cube.Pos{1, surfaceY, 1}, cube.Pos{2, surfaceY, 1}
	w.run(func(r *world.Region) {
		if changes, _, _ := w.circuits.Changes(r); len(changes) != 0 {
			t.Errorf("the first answer lists %d changes", len(changes))
		}
		place(r, at, lamp)
	})
	var first uint64
	w.wait(t, func(r *world.Region) bool {
		// Wait for an evaluation with no change left over from placing the lamp.
		changes, round, _ := w.circuits.Changes(r)
		first = round
		return round > 2 && len(changes) == 0
	})
	w.waitAfter(t, func(r *world.Region) { place(r, source, block) }, func(r *world.Region) bool {
		changes, round, tick := w.circuits.Changes(r)
		for _, c := range changes {
			if c.Pos.X == int32(at[0]) && c.Pos.Y == int32(at[1]) && c.Pos.Z == int32(at[2]) {
				if c.Phase != circuit.PhaseOther || c.Strength != 15 || round <= first || tick > r.CurrentTick() {
					t.Errorf("lamp change %+v in round %d (after %d) at tick %d of %d", c, round, first, tick, r.CurrentTick())
				}
				return true
			}
		}
		return false
	})
}
