package circuit_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Golden rails take power from a torch under the block at their east end, then from a
// lever whose dust reaches the line twice: the rails copy the torch's entries for the lever
// as the lever's power is carried along them, so an entry of the lever's can keep the torch's
// place. Breaking the torch leaves every dust and the rails the lever reaches on its own
// powered by the lever. The east rail, which the torch fed, drops every entry at the torch's
// place, the lever's copy too, and nothing has the lever search again, so it goes off, as on
// BDS.
func TestTorchBreakKeepsLever(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	ly := y + 1
	at := func(x, dy, z int) cube.Pos { return cube.Pos{x, ly + dy, z} }
	stone := w.state(t, "minecraft:stone", nil)
	wire := w.state(t, "minecraft:redstone_wire", nil)
	golden := w.state(t, "minecraft:golden_rail", nil)
	torch, lever := at(6, -1, 2), at(0, 0, 0)
	w.run(func(r *world.Region) {
		for x := 0; x <= 7; x++ {
			for z := 0; z <= 3; z++ {
				if p := at(x, -1, z); p != torch {
					place(r, p, stone)
				}
			}
		}
		place(r, at(6, 0, 2), stone)
		place(r, at(2, 0, 3), stone)
		place(r, torch, w.state(t, "minecraft:redstone_torch", map[string]any{"torch_facing_direction": "top"}))
	})
	time.Sleep(200 * time.Millisecond)
	dust := []cube.Pos{at(1, 0, 0), at(1, 0, 1), at(1, 0, 2), at(1, 0, 3), at(2, 0, 0), at(2, 1, 3), at(3, 0, 0), at(4, 0, 0), at(4, 0, 1)}
	w.run(func(r *world.Region) {
		for _, d := range dust {
			place(r, d, wire)
		}
	})
	for x := 2; x <= 5; x++ {
		w.run(func(r *world.Region) { place(r, at(x, 0, 2), golden) })
		// One rail a few ticks apart, as a player places them.
		time.Sleep(100 * time.Millisecond)
	}
	w.run(func(r *world.Region) {
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.states(r, at(4, 0, 1))["redstone_signal"] == int32(11) })
	w.run(func(r *world.Region) { place(r, torch, w.reg.Blocks.Air()) })
	time.Sleep(500 * time.Millisecond)
	w.run(func(r *world.Region) {
		lists := func(p cube.Pos) (found bool) {
			w.circuits.Links(r, p, func(l circuit.Link) {
				if l.Pos == torch {
					t.Errorf("%v still lists the broken torch", p)
				}
				found = found || l.Pos == lever
			}, nil)
			return found
		}
		for _, d := range dust {
			if s, _ := w.states(r, d)["redstone_signal"].(int32); s == 0 || !lists(d) {
				t.Errorf("dust %v: signal %d, lists the lever %v", d, s, lists(d))
			}
		}
		for x := 2; x <= 4; x++ {
			if p := at(x, 0, 2); !w.railOn(r, p) || !lists(p) {
				t.Errorf("rail %v: on %v, lists the lever %v", p, w.railOn(r, p), lists(p))
			}
		}
		if p := at(5, 0, 2); w.railOn(r, p) {
			t.Errorf("rail %v is on, want off as on BDS", p)
		}
	})
}
