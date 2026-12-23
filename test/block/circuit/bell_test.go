package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

func TestBellRingsFromTheRightSideAndOnPower(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	power := cube.Pos{5, surfaceY, 4}
	south := int32(direction.South)
	still := w.state(t, "minecraft:bell", map[string]any{"attachment": "standing", "direction": south, "toggle_bit": uint8(0)})
	rung := w.state(t, "minecraft:bell", map[string]any{"attachment": "standing", "direction": south, "toggle_bit": uint8(1)})
	w.run(func(r *world.Region) {
		place(r, at, still)
		if w.circuits.RingBell(r, at, still, 90) {
			t.Error("rang from the side")
		}
		if !w.circuits.RingBell(r, at, still, 0) {
			t.Fatal("did not ring from the front")
		}
		if b, _ := r.Block(at, 0); b != rung {
			t.Error("the ring did not toggle the bell")
		}
	})
	w.run(func(r *world.Region) { place(r, power, w.state(t, "minecraft:redstone_block", nil)) })
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return b == still
	})
}

func TestBellWarnsOnceInAWhile(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY, 4}
	warned := 0
	w.circuits.SetBellHeard(func(*world.Region, cube.Pos) { warned++ })
	still := w.state(t, "minecraft:bell", map[string]any{"attachment": "standing", "direction": int32(0), "toggle_bit": uint8(0)})
	w.run(func(r *world.Region) {
		place(r, at, still)
		w.circuits.SwingBell(r, at, still, 0)
		if warned != 0 {
			t.Error("a village's own bell warned")
		}
		w.circuits.HitBell(r, at, still)
		w.circuits.HitBell(r, at, still)
		if warned != 1 {
			t.Errorf("two hits warned %d times", warned)
		}
	})
	w.wait(t, func(r *world.Region) bool {
		w.circuits.HitBell(r, at, still)
		return warned == 2
	})
}

func TestBellBecomesMultipleAndFalls(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := cube.Pos{4, surfaceY + 1, 4}
	west, east := cube.Pos{3, surfaceY + 1, 4}, cube.Pos{5, surfaceY + 1, 4}
	stone, air := w.state(t, "minecraft:stone", nil), w.state(t, "minecraft:air", nil)
	dir := int32(direction.East)
	side := w.state(t, "minecraft:bell", map[string]any{"attachment": "side", "direction": dir})
	both := w.state(t, "minecraft:bell", map[string]any{"attachment": "multiple", "direction": dir})
	w.run(func(r *world.Region) {
		place(r, west, stone)
		place(r, at, side)
		place(r, east, stone)
	})
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return b == both
	})
	w.run(func(r *world.Region) { place(r, east, air) })
	w.wait(t, func(r *world.Region) bool {
		b, _ := r.Block(at, 0)
		return b == side
	})
	w.run(func(r *world.Region) { place(r, west, air) })
	w.wait(t, func(r *world.Region) bool { return w.name(r, at) != "minecraft:bell" })
}
