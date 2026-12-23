package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A torch clock whose dust also runs along powered rails that a repeater feeds, with a sticky
// piston at the far end moving the last rail on every pulse. On a real BDS 1.26.60 it sits
// still with the torch lit and the dust dark: when the piston sets the last rail back, the
// rail beside it is set anew, its component goes, and the repeater that had taken over the
// torch's rail entries searches from the torch's place, where it reaches only the dust on the
// ground. A block set or broken beside that dust has the torch search again: one pulse runs
// round, and the piston stops it as before. A block beside the repeater changes nothing.
func TestTorchClockHeldByRailRepeater(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	build := []struct {
		x, dy, z int
		name     string
		states   map[string]any
	}{
		{0, 0, 0, "redstone_wire", nil},
		{0, 0, 1, "redstone_wire", nil},
		{0, 0, 2, "redstone_torch", map[string]any{"torch_facing_direction": "east"}},
		{0, 0, 3, "golden_rail", map[string]any{"rail_direction": int32(2)}},
		{0, 0, 4, "unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "south"}},
		{0, 1, 2, "white_concrete", nil},
		{0, 2, 2, "redstone_wire", nil},
		{1, 0, 0, "redstone_lamp", nil},
		{1, 0, 2, "white_concrete", nil},
		{1, 0, 3, "sticky_piston", map[string]any{"facing_direction": int32(2)}},
		{1, 1, 0, "redstone_wire", nil},
		{1, 1, 2, "white_concrete", nil},
		{1, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{1, 2, 2, "redstone_wire", nil},
		{2, 0, 2, "unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east"}},
		{2, 0, 3, "white_concrete", nil},
		{2, 1, 2, "white_concrete", nil},
		{2, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{2, 2, 2, "redstone_wire", nil},
		{3, 0, 2, "white_concrete", nil},
		{3, 0, 3, "white_concrete", nil},
		{3, 1, 2, "redstone_wire", nil},
		{3, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{4, 0, 2, "white_concrete", nil},
		{4, 0, 3, "white_concrete", nil},
		{4, 1, 2, "redstone_wire", nil},
		{4, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{5, 0, 2, "white_concrete", nil},
		{5, 0, 3, "white_concrete", nil},
		{5, 1, 2, "redstone_wire", nil},
		{5, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{6, 0, 2, "white_concrete", nil},
		{6, 0, 3, "white_concrete", nil},
		{6, 1, 2, "redstone_wire", nil},
		{6, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{7, 0, 3, "white_concrete", nil},
		{7, 1, 2, "white_concrete", nil},
		{7, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{7, 2, 2, "redstone_wire", nil},
		{8, 0, 2, "white_concrete", nil},
		{8, 0, 3, "white_concrete", nil},
		{8, 1, 2, "redstone_wire", nil},
		{8, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{9, 0, 2, "white_concrete", nil},
		{9, 0, 3, "white_concrete", nil},
		{9, 1, 2, "redstone_wire", nil},
		{9, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{10, 0, 2, "white_concrete", nil},
		{10, 0, 3, "white_concrete", nil},
		{10, 1, 2, "unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "west"}},
		{10, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
		{11, 0, 2, "white_concrete", nil},
		{11, 0, 3, "white_concrete", nil},
		{11, 0, 4, "white_concrete", nil},
		{11, 1, 2, "sticky_piston", map[string]any{"facing_direction": int32(2)}},
		{11, 1, 3, "golden_rail", map[string]any{"rail_direction": int32(1)}},
	}
	w.run(func(r *world.Region) {
		for _, b := range build {
			place(r, cube.Pos{b.x, y + b.dy, b.z}, w.state(t, "minecraft:"+b.name, b.states))
		}
	})
	w.pass(40)
	dust := cube.Pos{0, y, 0}
	lit := func(r *world.Region) bool {
		sig, _ := w.states(r, dust)["redstone_signal"].(int32)
		return sig != 0
	}
	// pulses counts how often the dust comes on in the 80 ticks after a block is set. It looks in
	// every one of them: a pulse is over in a few.
	pulses := func(pos cube.Pos, name string) int {
		id := w.state(t, name, nil)
		n, looks, was := 0, 0, false
		w.waitAfter(t, func(r *world.Region) { place(r, pos, id) }, func(r *world.Region) bool {
			on := lit(r)
			if on && !was {
				n++
			}
			was = on
			looks++
			return looks == 80
		})
		return n
	}
	w.run(func(r *world.Region) {
		if lit(r) {
			t.Fatal("the dust is lit at rest")
		}
	})
	beside := cube.Pos{-1, y, 0}
	for _, name := range []string{"minecraft:stone", "minecraft:air", "minecraft:stone", "minecraft:air"} {
		if n := pulses(beside, name); n != 1 {
			t.Fatalf("%s beside the torch's dust: %d pulses, want 1", name, n)
		}
	}
	for _, name := range []string{"minecraft:stone", "minecraft:air"} {
		if n := pulses(cube.Pos{-1, y, 4}, name); n != 0 {
			t.Fatalf("%s beside the repeater: %d pulses, want 0", name, n)
		}
	}
}
