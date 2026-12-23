package circuit_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A lever's dust turns a corner on its way to a lamp: the lever's link to the lamp carries
// the dust in the order the power runs, lever end first, around the corner.
func TestWirePathFollowsDust(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	lever := cube.Pos{0, y, 0}
	lamp := cube.Pos{4, y, 2}
	dust := []cube.Pos{{1, y, 0}, {2, y, 0}, {2, y, 1}, {2, y, 2}, {3, y, 2}}
	wire := w.state(t, "minecraft:redstone_wire", nil)
	w.run(func(r *world.Region) {
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		for _, p := range dust {
			place(r, p, wire)
		}
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool {
		found := false
		w.circuits.Links(r, lever, nil, func(l circuit.Link) { found = found || l.Pos == lamp })
		return found
	})
	w.run(func(r *world.Region) {
		w.circuits.Links(r, lever, nil, func(l circuit.Link) {
			if l.Pos == lamp && !slices.Equal(l.Path, dust) {
				t.Errorf("path to the lamp %v, want %v", l.Path, dust)
			}
		})
		w.circuits.Links(r, lamp, func(l circuit.Link) {
			if l.Pos == lever && !slices.Equal(l.Path, dust) {
				t.Errorf("lamp's path from the lever %v, want %v", l.Path, dust)
			}
		}, nil)
	})
}
