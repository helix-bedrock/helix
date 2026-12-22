package circuit_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Two torches up a staircase, each lighting the dust that powers the other's block, with a
// sticky piston on top. On a real BDS 1.26.60 both torches blink, yet the piston stays out:
// the lower torch finds its own output first on its block, so it flips on every tick and its
// half pulses count as full power for the piston. A block set or broken beside the piston
// base has the torches search again; for a few ticks the lower torch finds the other torch
// first, the half pulses stop and the arm comes in, then it goes out again and stays. A block
// beside the arm changes nothing.
func TestPistonHeldByBlinkingTorches(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	build := []struct {
		dy, z  int
		name   string
		states map[string]any
	}{
		{0, 0, "white_concrete", nil},
		{0, 1, "redstone_torch", map[string]any{"torch_facing_direction": "north"}},
		{1, 0, "redstone_wire", nil},
		{1, 1, "white_concrete", nil},
		{1, 2, "redstone_torch", map[string]any{"torch_facing_direction": "north"}},
		{2, 1, "redstone_wire", nil},
		{2, 2, "white_concrete", nil},
		{3, 2, "sticky_piston", map[string]any{"facing_direction": int32(1)}},
		{4, 2, "white_concrete", nil},
	}
	w.run(func(r *world.Region) {
		for _, b := range build {
			place(r, cube.Pos{0, y + b.dy, b.z}, w.state(t, "minecraft:"+b.name, b.states))
		}
	})
	time.Sleep(3 * time.Second)
	// in counts the samples, over two seconds, on which the arm is not out.
	in := func() (n int) {
		for range 80 {
			w.run(func(r *world.Region) {
				if w.name(r, cube.Pos{0, y + 4, 2}) != "minecraft:sticky_piston_arm_collision" {
					n++
				}
			})
			time.Sleep(25 * time.Millisecond)
		}
		return n
	}
	set := func(pos cube.Pos, name string) {
		id := w.state(t, name, nil)
		w.run(func(r *world.Region) { place(r, pos, id) })
	}
	if n := in(); n != 0 {
		t.Fatalf("at rest the arm was in on %d samples, want 0", n)
	}
	for _, name := range []string{"minecraft:stone", "minecraft:air", "minecraft:stone", "minecraft:air"} {
		set(cube.Pos{1, y + 3, 2}, name)
		if n := in(); n == 0 || n > 30 {
			t.Fatalf("%s beside the piston: arm in on %d samples, want a short retract", name, n)
		}
		if n := in(); n != 0 {
			t.Fatalf("%s beside the piston: arm in on %d later samples, want 0", name, n)
		}
	}
	for _, name := range []string{"minecraft:stone", "minecraft:air"} {
		set(cube.Pos{1, y + 4, 2}, name)
		if n := in(); n != 0 {
			t.Fatalf("%s beside the arm: arm in on %d samples, want 0", name, n)
		}
	}
}
