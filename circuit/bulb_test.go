package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestCopperBulbToggles checks a copper bulb as BDS: a lever turning on sets powered_bit
// and lights it, turning off only clears powered_bit, and the next power turns it off.
func TestCopperBulbToggles(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	ly := surfaceY + 1
	bulb, lever := cube.Pos{0, ly, 0}, cube.Pos{1, ly, 0}
	stone := w.state(t, "minecraft:stone", nil)
	leverAt := func(on uint8) uint32 {
		return w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": on})
	}
	w.run(func(r *world.Region) {
		place(r, cube.Pos{0, ly - 1, 0}, stone)
		place(r, cube.Pos{1, ly - 1, 0}, stone)
		place(r, bulb, w.state(t, "minecraft:exposed_copper_bulb", nil))
	})
	is := func(lit, powered uint8) func(r *world.Region) bool {
		return func(r *world.Region) bool {
			s := w.states(r, bulb)
			return s["lit"] == lit && s["powered_bit"] == powered
		}
	}
	w.run(func(r *world.Region) { place(r, lever, leverAt(1)) })
	w.wait(t, is(1, 1))
	w.run(func(r *world.Region) { place(r, lever, leverAt(0)) })
	w.wait(t, is(1, 0))
	w.run(func(r *world.Region) { place(r, lever, leverAt(1)) })
	w.wait(t, is(0, 1))
}
