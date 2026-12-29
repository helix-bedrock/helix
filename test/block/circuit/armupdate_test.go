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

// TestPistonWithoutItsArmGoes checks a piston that is out and whose arm is replaced by obsidian
// or air goes a tick later, without drops, and leaves what is in front, as on a real BDS 1.26.70.
func TestPistonWithoutItsArmGoes(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:piston", "minecraft:sticky_piston"} {
		for _, front := range []string{"minecraft:obsidian", "minecraft:air"} {
			t.Run(fmt.Sprint(kind, front), func(t *testing.T) {
				t.Parallel()
				w := openWorld(t)
				at := cube.Pos{1, surfaceY, 8}
				extendedPiston(t, w, kind, at, at)
				w.run(func(r *world.Region) { place(r, at.Side(cube.FaceNorth), w.state(t, front, nil)) })
				w.wait(t, func(r *world.Region) bool { return w.name(r, at) == "minecraft:air" })
				w.run(func(r *world.Region) {
					if n := w.name(r, at.Side(cube.FaceNorth)); n != front {
						t.Errorf("in front: %s, want %s", n, front)
					}
				})
				noDrops(t, w)
			})
		}
	}
}

// TestPlacedOutPistonDrawsBack checks a piston put down out from its saved data (as a picked
// one) with no power and a block where its arm would be stands, draws back on its own and
// empties that block without drops, as on a real BDS 1.26.70: nothing in front survives it.
func TestPlacedOutPistonDrawsBack(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minecraft:piston", "minecraft:sticky_piston"} {
		for _, front := range []string{"minecraft:obsidian", "minecraft:air", "minecraft:slime"} {
			t.Run(fmt.Sprint(kind, front), func(t *testing.T) {
				t.Parallel()
				w := openWorld(t)
				copied := cube.Pos{5, surfaceY, 8}
				saved := extendedPiston(t, w, kind, cube.Pos{1, surfaceY, 8}, copied)
				w.run(func(r *world.Region) {
					place(r, copied.Side(cube.FaceNorth), w.state(t, front, nil))
					place(r, copied, w.state(t, kind, map[string]any{"facing_direction": int32(3)}))
					be, ok := r.Dimension().BlockEntityMaker().Load(copied, saved)
					if !ok || !r.SetBlockEntity(copied, be) {
						t.Error("the piston's data did not load")
					}
				})
				w.wait(t, func(r *world.Region) bool {
					be, ok := r.BlockEntity(copied)
					return ok && be.SaveData(copied)["State"] == pistonIn
				})
				w.run(func(r *world.Region) {
					if n := w.name(r, copied); n != kind {
						t.Errorf("piston: %s, want %s", n, kind)
					}
					if n := w.name(r, copied.Side(cube.FaceNorth)); n != "minecraft:air" {
						t.Errorf("in front: %s, want air", n)
					}
				})
				noDrops(t, w)
			})
		}
	}
}

// A piston's saved State when in, and when out all the way.
const pistonIn, pistonOut = uint8(0), uint8(2)

// extendedPiston puts a piston of kind facing north at at, powers it from behind until it is
// out all the way and returns its saved data as if it were at copied.
func extendedPiston(t *testing.T, w *testWorld, kind string, at, copied cube.Pos) map[string]any {
	t.Helper()
	piston := w.state(t, kind, map[string]any{"facing_direction": int32(3)})
	block := w.state(t, "minecraft:redstone_block", nil)
	w.run(func(r *world.Region) { place(r, at, piston) })
	var saved map[string]any
	w.waitAfter(t, func(r *world.Region) { place(r, at.Side(cube.FaceSouth), block) }, func(r *world.Region) bool {
		be, ok := r.BlockEntity(at)
		if !ok {
			return false
		}
		saved = be.SaveData(copied)
		return saved["State"] == pistonOut && saved["NewState"] == pistonOut
	})
	return saved
}

// noDrops fails t if a block of w broke with drops.
func noDrops(t *testing.T, w *testWorld) {
	t.Helper()
	select {
	case pos := <-w.fell:
		t.Errorf("broke with drops at %v", pos)
	default:
	}
}
