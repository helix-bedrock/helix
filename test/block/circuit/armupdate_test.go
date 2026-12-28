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
	w.waitAfter(t, func(r *world.Region) { place(r, power, block) }, pulsed)
	w.wait(t, func(r *world.Region) bool { return quiet(r) && w.name(r, arm) == "minecraft:piston_arm_collision" })
	seenArm, seenBody = false, false
	w.waitAfter(t, func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) }, pulsed)
}

// TestPistonRetractClearsArmPlace checks a piston drawing back removes whatever stands where its
// arm was, not only its arm: an extended piston put down with its saved data (as a picked one)
// facing into obsidian removes the obsidian when it draws back unpowered, as BDS.
func TestPistonRetractClearsArmPlace(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:piston", "minecraft:sticky_piston"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			w := openWorld(t)
			piston := w.state(t, kind, map[string]any{"facing_direction": int32(3)})
			obsidian := w.state(t, "minecraft:obsidian", nil)
			block := w.state(t, "minecraft:redstone_block", nil)
			at, power := cube.Pos{1, surfaceY, 8}, cube.Pos{1, surfaceY, 9}
			copied, front := cube.Pos{5, surfaceY, 8}, cube.Pos{5, surfaceY, 7}
			w.run(func(r *world.Region) { place(r, at, piston) })
			var saved map[string]any
			const extended = uint8(2) // a piston's saved State when out all the way
			w.waitAfter(t, func(r *world.Region) { place(r, power, block) }, func(r *world.Region) bool {
				be, ok := r.BlockEntity(at)
				if !ok {
					return false
				}
				saved = be.SaveData(copied)
				return saved["State"] == extended && saved["NewState"] == extended
			})
			w.run(func(r *world.Region) { place(r, front, obsidian) })
			w.waitAfter(t, func(r *world.Region) {
				place(r, copied, piston)
				be, ok := r.Dimension().BlockEntityMaker().Load(copied, saved)
				if !ok || !r.SetBlockEntity(copied, be) {
					t.Error("the piston's data did not load")
				}
			}, func(r *world.Region) bool { return w.name(r, front) == "minecraft:air" })
		})
	}
}
