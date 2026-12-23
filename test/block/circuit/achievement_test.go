package circuit_test

import (
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestPistonPulledBack checks that a sticky piston a plain one pushed is known to pull that one
// back.
func TestPistonPulledBack(t *testing.T) {
	t.Parallel()
	w, _, power := pushWorld(t, "")
	var pulled atomic.Int32
	w.circuits.SetAchievements(circuit.AchievementHooks{PistonPulledBack: func(_ *world.Region, pos cube.Pos) {
		if pos == (cube.Pos{4, pushY, 4}) {
			pulled.Add(1)
		}
	}})
	// The plain piston at 4 looks along +x at the sticky one, which looks back at it.
	sticky := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(5)})
	w.run(func(r *world.Region) { place(r, cube.Pos{5, pushY, 4}, sticky) })
	at := func(x int, name string) func(r *world.Region) bool {
		return func(r *world.Region) bool {
			b, ok := r.Block(cube.Pos{x, pushY, 4}, 0)
			return ok && w.reg.Blocks.Name(b) == name
		}
	}
	w.run(power)
	w.wait(t, at(6, "minecraft:sticky_piston"))
	air := w.state(t, "minecraft:air", nil)
	w.run(func(r *world.Region) { place(r, cube.Pos{3, pushY, 4}, air) })
	w.wait(t, at(5, "minecraft:air"))
	if pulled.Load() != 0 {
		t.Fatal("counted before the pull")
	}
	block := w.state(t, "minecraft:redstone_block", nil)
	w.run(func(r *world.Region) { place(r, cube.Pos{7, pushY, 4}, block) })
	w.wait(t, func(r *world.Region) bool {
		b, ok := r.Block(cube.Pos{5, pushY, 4}, 0)
		return ok && w.reg.Blocks.Name(b) == "minecraft:sticky_piston_arm_collision"
	})
	w.run(func(r *world.Region) { place(r, cube.Pos{7, pushY, 4}, air) })
	w.wait(t, func(*world.Region) bool { return pulled.Load() == 1 })
}
