package circuit_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// handedMachine is a rail machine built by a player, by offset from its corner (y 0 is the
// ground): a torch feeds dust to a lamp and a golden rail line that a repeater also powers.
var handedMachine = []struct {
	// at is the block's offset from the machine's corner.
	at cube.Pos
	// name is the block's name.
	name string
	// state is the block's state changes from its default, nil for none.
	state map[string]any
}{
	{cube.Pos{0, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{0, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{0, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{0, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{0, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{1, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{1, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{1, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{1, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{1, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{2, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{2, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{2, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{2, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{2, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{3, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{3, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{3, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{3, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{3, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{4, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{4, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{4, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{4, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{4, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{5, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{5, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{5, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{5, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{5, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{6, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{6, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{6, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{6, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{6, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{7, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{7, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{7, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{7, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{7, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{8, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{8, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{8, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{8, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{8, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{9, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{9, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{9, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{9, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{9, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{10, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{10, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{10, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{10, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{10, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{11, 0, 0}, "minecraft:stone", nil},
	{cube.Pos{11, 0, 1}, "minecraft:stone", nil},
	{cube.Pos{11, 0, 2}, "minecraft:stone", nil},
	{cube.Pos{11, 0, 3}, "minecraft:stone", nil},
	{cube.Pos{11, 0, 4}, "minecraft:stone", nil},
	{cube.Pos{0, 1, 0}, "minecraft:redstone_wire", nil},
	{cube.Pos{0, 1, 1}, "minecraft:redstone_wire", nil},
	{cube.Pos{0, 1, 2}, "minecraft:redstone_torch", map[string]any{"torch_facing_direction": "east"}},
	{cube.Pos{0, 1, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(2)}},
	{cube.Pos{0, 1, 4}, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "south", "repeater_delay": int32(0)}},
	{cube.Pos{0, 2, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{0, 3, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{1, 1, 0}, "minecraft:redstone_lamp", nil},
	{cube.Pos{1, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{1, 1, 3}, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(2)}},
	{cube.Pos{1, 2, 0}, "minecraft:redstone_wire", nil},
	{cube.Pos{1, 2, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{1, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{1, 3, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{2, 1, 2}, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east", "repeater_delay": int32(0)}},
	{cube.Pos{2, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{2, 2, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{2, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{2, 3, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{3, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{3, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{3, 2, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{3, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{4, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{4, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{4, 2, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{4, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{5, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{5, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{5, 2, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{5, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{6, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{6, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{6, 2, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{6, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{7, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{7, 2, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{7, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{7, 3, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{8, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{8, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{8, 2, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{8, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{9, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{9, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{9, 2, 2}, "minecraft:redstone_wire", nil},
	{cube.Pos{9, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{10, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{10, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{10, 2, 2}, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "west", "repeater_delay": int32(0)}},
	{cube.Pos{10, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
	{cube.Pos{11, 1, 2}, "minecraft:white_concrete", nil},
	{cube.Pos{11, 1, 3}, "minecraft:white_concrete", nil},
	{cube.Pos{11, 1, 4}, "minecraft:white_concrete", nil},
	{cube.Pos{11, 2, 2}, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(2)}},
	{cube.Pos{11, 2, 3}, "minecraft:golden_rail", map[string]any{"rail_direction": int32(1)}},
}

// Breaking the torch of handedMachine keeps the lamp lit, as on BDS: the rails handed the
// torch's entries on to the repeater's power as it was carried along them, so the dust holds
// an entry still naming the torch's place whose power is the repeater's. Links lists the
// repeater, not the broken torch, with a path through the torch's place, the dust lists
// the lamp it lights, and taking the repeater's power away puts
// the lamp out.
func TestHandedEntryListsRealSource(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	at := func(p cube.Pos) cube.Pos { return cube.Pos{p[0], surfaceY + p[1], p[2]} }
	torch, repeater, feed := at(cube.Pos{0, 1, 2}), at(cube.Pos{0, 1, 4}), at(cube.Pos{0, 1, 5})
	dust := []cube.Pos{at(cube.Pos{0, 1, 1}), at(cube.Pos{0, 1, 0}), at(cube.Pos{1, 2, 0})}
	w.run(func(r *world.Region) {
		for _, b := range handedMachine {
			place(r, at(b.at), w.state(t, b.name, b.state))
		}
	})
	time.Sleep(300 * time.Millisecond)
	w.run(func(r *world.Region) { place(r, feed, w.state(t, "minecraft:redstone_block", nil)) })
	time.Sleep(time.Second)
	w.run(func(r *world.Region) { place(r, torch, w.reg.Blocks.Air()) })
	time.Sleep(time.Second)
	w.run(func(r *world.Region) {
		for _, d := range dust {
			if s, _ := w.states(r, d)["redstone_signal"].(int32); s == 0 {
				t.Errorf("dust %v went off with the torch, want it lit by the repeater as on BDS", d)
			}
			found := false
			w.circuits.Links(r, d, func(l circuit.Link) {
				if l.Pos == torch {
					t.Errorf("dust %v lists the broken torch", d)
				}
				if l.Pos == repeater {
					found = true
					if len(l.Path) == 0 || l.Path[0] != torch {
						t.Errorf("dust %v: path %v from the repeater, want it through the torch's place", d, l.Path)
					}
				}
			}, nil)
			if !found {
				t.Errorf("dust %v does not list the repeater", d)
			}
		}
		lists := false
		w.circuits.Links(r, repeater, nil, func(l circuit.Link) { lists = lists || l.Pos == dust[0] })
		if !lists {
			t.Errorf("repeater does not list dust %v", dust[0])
		}
		// The wire shows the lamp its power reaches.
		for _, d := range dust {
			lamp := false
			w.circuits.Links(r, d, nil, func(l circuit.Link) { lamp = lamp || l.Pos == at(cube.Pos{1, 1, 0}) })
			if !lamp {
				t.Errorf("dust %v does not list the lamp it powers", d)
			}
		}
	})
	w.run(func(r *world.Region) { place(r, feed, w.reg.Blocks.Air()) })
	w.wait(t, func(r *world.Region) bool { return w.states(r, dust[0])["redstone_signal"] == int32(0) })
}
