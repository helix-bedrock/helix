package circuit_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Wire into a dispenser turns off a torch standing on it. As in BDS the dispenser hands the
// power one step on: the dispenser beside it takes it, but as weak power, so its own torch
// stays lit and the piston past it gets nothing.
func TestDispenserTurnsItsTorchOff(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	first, firstTop := cube.Pos{4, y, 4}, cube.Pos{4, y + 1, 4}
	second, secondTop := cube.Pos{4, y, 3}, cube.Pos{4, y + 1, 3}
	torch := w.state(t, "minecraft:redstone_torch", map[string]any{"torch_facing_direction": "top"})
	w.run(func(r *world.Region) {
		place(r, first, w.state(t, "minecraft:dispenser", nil))
		place(r, second, w.state(t, "minecraft:dropper", nil))
		place(r, firstTop, torch)
		place(r, secondTop, torch)
		place(r, cube.Pos{4, y, 2}, w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)}))
		place(r, cube.Pos{5, y, 4}, w.state(t, "minecraft:redstone_wire", nil))
		place(r, cube.Pos{6, y, 4}, w.state(t, "minecraft:redstone_block", nil))
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, firstTop) == "minecraft:unlit_redstone_torch" })
	time.Sleep(500 * time.Millisecond)
	w.run(func(r *world.Region) {
		if n := w.name(r, secondTop); n != "minecraft:redstone_torch" {
			t.Errorf("torch on the second dispenser is %s", n)
		}
		if n := w.name(r, cube.Pos{4, y, 1}); n != "minecraft:air" {
			t.Errorf("piston past the second dispenser pushed: %s", n)
		}
	})
}

// A torch on a powered piston turns off.
func TestPoweredPistonTurnsItsTorchOff(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	piston, top := cube.Pos{10, y, 8}, cube.Pos{10, y + 1, 8}
	w.run(func(r *world.Region) {
		place(r, piston, w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)}))
		place(r, top, w.state(t, "minecraft:redstone_torch", map[string]any{"torch_facing_direction": "top"}))
	})
	time.Sleep(300 * time.Millisecond)
	w.run(func(r *world.Region) {
		if n := w.name(r, top); n != "minecraft:redstone_torch" {
			t.Fatalf("torch on an unpowered piston is %s", n)
		}
		place(r, cube.Pos{10, y, 9}, w.state(t, "minecraft:stone", nil))
		place(r, cube.Pos{10, y, 10}, w.state(t, "minecraft:redstone_wire", nil))
		place(r, cube.Pos{10, y, 11}, w.state(t, "minecraft:redstone_block", nil))
	})
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, cube.Pos{10, y, 7}) == "minecraft:piston_arm_collision" && w.name(r, top) == "minecraft:unlit_redstone_torch"
	})
}
