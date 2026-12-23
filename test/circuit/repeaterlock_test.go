package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A repeater with a powered repeater at its side shows the lock in its locked state, and
// loses it when the side goes off (BDS 1.26.70).
func TestRepeaterLockedState(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	main := cube.Pos{0, y, 0}
	// The side repeater takes its input from the redstone block east of it and powers main.
	feed := cube.Pos{2, y, 0}
	w.run(func(r *world.Region) {
		place(r, main, w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "south"}))
		place(r, cube.Pos{1, y, 0}, w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east"}))
		place(r, feed, w.state(t, "minecraft:redstone_block", nil))
	})
	locked := func(want uint8) func(r *world.Region) bool {
		return func(r *world.Region) bool {
			b, _ := r.Block(main, 0)
			return w.reg.Blocks.States(b)["locked"] == want
		}
	}
	w.wait(t, locked(1))
	air := w.state(t, "minecraft:air", nil)
	w.run(func(r *world.Region) { place(r, feed, air) })
	w.wait(t, locked(0))
}
