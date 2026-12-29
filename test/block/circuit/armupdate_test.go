package circuit_test

import (
	"fmt"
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

// TestPistonWithoutItsArmGoes checks a piston that is out but has no arm in front goes a tick
// later, without drops, and leaves what is in front, as on a real BDS 1.26.70: one whose arm is
// replaced by obsidian or air, and one put down with its saved data (as a picked one) facing
// into obsidian.
func TestPistonWithoutItsArmGoes(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:piston", "minecraft:sticky_piston"} {
		for _, front := range []string{"minecraft:obsidian", "minecraft:air"} {
			for _, loaded := range []bool{false, true} {
				t.Run(fmt.Sprint(kind, front, loaded), func(t *testing.T) {
					t.Parallel()
					pistonWithoutArm(t, kind, front, loaded)
				})
			}
		}
	}
}

// pistonWithoutArm is one case of TestPistonWithoutItsArmGoes: front is what takes the arm's
// place, loaded if a copy is put down from the piston's saved data instead.
func pistonWithoutArm(t *testing.T, kind, front string, loaded bool) {
	w := openWorld(t)
	piston := w.state(t, kind, map[string]any{"facing_direction": int32(3)})
	inFront := w.state(t, front, nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at, power := cube.Pos{1, surfaceY, 8}, cube.Pos{1, surfaceY, 9}
	copied := cube.Pos{5, surfaceY, 8}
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
	watch := at
	if loaded {
		watch = copied
		w.run(func(r *world.Region) {
			place(r, copied.Side(cube.FaceNorth), inFront)
			place(r, copied, piston)
			be, ok := r.Dimension().BlockEntityMaker().Load(copied, saved)
			if !ok || !r.SetBlockEntity(copied, be) {
				t.Error("the piston's data did not load")
			}
		})
	} else {
		w.run(func(r *world.Region) { place(r, at.Side(cube.FaceNorth), inFront) })
	}
	w.wait(t, func(r *world.Region) bool { return w.name(r, watch) == "minecraft:air" })
	w.run(func(r *world.Region) {
		if n := w.name(r, watch.Side(cube.FaceNorth)); n != front {
			t.Errorf("in front: %s, want %s", n, front)
		}
	})
	select {
	case pos := <-w.fell:
		t.Errorf("broke with drops at %v", pos)
	default:
	}
}
