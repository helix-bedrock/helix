package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestPistonArmTellsItsNeighbours checks an observer looking at where a piston's arm goes,
// and one looking at the piston itself, pulse when the arm comes out and again when it
// goes back.
func TestPistonArmTellsItsNeighbours(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	observer := w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": "east"})
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	arm := cube.Pos{1, surfaceY, 7}
	watch := cube.Pos{0, surfaceY, 7}
	body := cube.Pos{2, surfaceY, 8}
	west := w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": "west"})
	power := cube.Pos{1, surfaceY, 9}
	on := func(r *world.Region, at cube.Pos) bool {
		b, _ := r.Block(at, 0)
		v, _ := w.reg.Blocks.States(b)["powered_bit"].(bool)
		if n, ok := w.reg.Blocks.States(b)["powered_bit"].(uint8); ok {
			v = n != 0
		}
		return v
	}
	// The pulses are short, so each observer's is remembered when seen.
	var seenArm, seenBody bool
	pulsed := func(r *world.Region) bool {
		seenArm, seenBody = seenArm || on(r, watch), seenBody || on(r, body)
		return seenArm && seenBody
	}
	quiet := func(r *world.Region) bool { return !on(r, watch) && !on(r, body) }
	w.run(func(r *world.Region) {
		place(r, watch, observer)
		place(r, body, west)
		place(r, at, piston)
	})
	w.wait(t, quiet)
	w.run(func(r *world.Region) { place(r, power, block) })
	w.wait(t, pulsed)
	w.wait(t, func(r *world.Region) bool { return quiet(r) && w.name(r, arm) == "minecraft:piston_arm_collision" })
	seenArm, seenBody = false, false
	w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
	w.wait(t, pulsed)
}
