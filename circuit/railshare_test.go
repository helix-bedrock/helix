package circuit_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Twelve powered rails with a repeater and a torch at one end, and the torch led a second
// time, over dust, to the eighth rail. Each step's rails are what a real BDS 1.26.60 shows:
// the last three stay dark until something next to a rail makes both sources search again,
// when the repeater takes over the torch's entries and lights them; an update of the torch's
// dust drops one of them until the repeater searches again.
func TestRailsSharedByTwoSources(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	type block struct {
		pos    cube.Pos
		name   string
		states map[string]any
	}
	at := func(x, dy, z int, name string, states map[string]any) block {
		return block{cube.Pos{x, y + dy, z}, "minecraft:" + name, states}
	}
	build := make([]block, 0, 30)
	for x := range 12 {
		build = append(build, at(x, 0, 0, "golden_rail", map[string]any{"rail_direction": int32(1)}))
	}
	build = append(build,
		at(-2, 0, 0, "redstone_block", nil),
		at(-1, 0, 0, "unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "west"}),
		at(0, 0, 1, "redstone_torch", map[string]any{"torch_facing_direction": "top"}),
		at(0, 0, 2, "redstone_wire", nil),
	)
	for x := range 8 {
		build = append(build, at(x, 0, 3, "redstone_wire", nil))
	}
	build = append(build,
		at(7, 0, 1, "stone", nil),
		at(7, 0, 2, "redstone_wire", nil),
		at(7, 1, 1, "redstone_wire", nil),
		at(-1, 0, 3, "redstone_wire", nil),
		at(-2, 0, 3, "redstone_wire", nil),
		at(-3, 0, 3, "redstone_wire", nil),
	)
	steps := []struct {
		what   string
		blocks []block
		rails  string
	}{
		{"built", build, "111111111000"},
		{"a piston set beside a rail", []block{at(4, 0, 1, "sticky_piston", map[string]any{"facing_direction": int32(3)})}, "111111111111"},
		{"the piston pushes the rail out", []block{at(4, 1, 1, "redstone_block", nil)}, "111101111111"},
		{"the piston pulls it back", []block{at(4, 1, 1, "air", nil)}, "111111111111"},
		{"dust added to the torch's line", []block{at(-4, 0, 3, "redstone_wire", nil)}, "111111111011"},
		{"that dust taken away", []block{at(-4, 0, 3, "air", nil)}, "111111111011"},
		{"dust set beside the repeater", []block{at(-1, 0, -1, "redstone_wire", nil)}, "111111111111"},
		{"that dust taken away", []block{at(-1, 0, -1, "air", nil)}, "111111111111"},
		{"dust set at the end of the rails", []block{at(12, 0, 0, "redstone_wire", nil)}, "111111111011"},
		{"that dust taken away", []block{at(12, 0, 0, "air", nil)}, "111111111011"},
		{"dust added to the torch's line again", []block{at(-4, 0, 3, "redstone_wire", nil)}, "111111111011"},
	}
	read := func(r *world.Region) string {
		out := make([]byte, 12)
		for x := range out {
			out[x] = '0'
			if w.railOn(r, cube.Pos{x, y, 0}) {
				out[x] = '1'
			}
		}
		return string(out)
	}
	for _, s := range steps {
		for _, b := range s.blocks {
			id := w.state(t, b.name, b.states)
			w.run(func(r *world.Region) { place(r, b.pos, id) })
			// One block a few ticks apart, as a player places them.
			time.Sleep(150 * time.Millisecond)
		}
		time.Sleep(time.Second)
		var got string
		w.run(func(r *world.Region) { got = read(r) })
		if got != s.rails {
			t.Fatalf("%s: rails %s, want %s", s.what, got, s.rails)
		}
	}
}
