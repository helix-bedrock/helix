package circuit_test

import (
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A lever's dust runs into the side of a line of powered rails: the rails along the line
// list the lever as their source with the rails it is carried along, as far as rails carry
// power, and the lever lists them back, each with the way the power takes: the dust, the
// rail it powers directly, then the rails between.
func TestRailLinksFollowInheritance(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	golden := w.state(t, "minecraft:golden_rail", nil)
	lever := cube.Pos{5, y, -3}
	w.run(func(r *world.Region) {
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	wire := w.state(t, "minecraft:redstone_wire", nil)
	w.run(func(r *world.Region) { place(r, cube.Pos{5, y, -2}, wire); place(r, cube.Pos{5, y, -1}, wire) })
	for x := range 15 {
		w.run(func(r *world.Region) { place(r, cube.Pos{x, y, 0}, golden) })
		// One block a few ticks apart, as a player places them.
		time.Sleep(100 * time.Millisecond)
	}
	w.wait(t, func(r *world.Region) bool { return w.railOn(r, cube.Pos{13, y, 0}) })
	dust := []cube.Pos{{5, y, -2}, {5, y, -1}}
	// wantPath is the path from the lever to the rail at x: the dust, the rail at x 5, then
	// the rails from there to x, x left out.
	wantPath := func(x int) []cube.Pos {
		path := append([]cube.Pos(nil), dust...)
		if x == 5 {
			return path
		}
		step := 1
		if x < 5 {
			step = -1
		}
		for at := 5; at != x; at += step {
			path = append(path, cube.Pos{at, y, 0})
		}
		return path
	}
	from := func(r *world.Region, at cube.Pos) (via int32, found bool) {
		w.circuits.Links(r, at, func(l circuit.Link) {
			if l.Pos == lever {
				if l.Role != circuit.RoleProducer {
					t.Errorf("lever at %v is role %d, not a producer", at, l.Role)
				}
				if want := wantPath(at[0]); !slices.Equal(l.Path, want) {
					t.Errorf("rail %v: path %v, want %v", at, l.Path, want)
				}
				via, found = l.Via, true
			}
		}, nil)
		return via, found
	}
	w.run(func(r *world.Region) {
		for _, c := range []struct {
			x     int
			via   int32
			found bool
		}{{5, 0, true}, {1, 4, true}, {13, 8, true}, {14, 0, false}} {
			via, found := from(r, cube.Pos{c.x, y, 0})
			if found != c.found || via != c.via {
				t.Errorf("rail %d: lever found %v via %d, want %v via %d", c.x, found, via, c.found, c.via)
			}
		}
		fed := map[int]int32{}
		w.circuits.Links(r, lever, nil, func(l circuit.Link) {
			if l.Pos[2] == 0 {
				if old, ok := fed[l.Pos[0]]; !ok || l.Via < old {
					fed[l.Pos[0]] = l.Via
					if want := wantPath(l.Pos[0]); !slices.Equal(l.Path, want) {
						t.Errorf("lever to rail %v: path %v, want %v", l.Pos, l.Path, want)
					}
				}
			}
		})
		if len(fed) != 14 || fed[5] != 0 || fed[0] != 5 || fed[13] != 8 {
			t.Errorf("lever feeds rails %v", fed)
		}
	})
}

// A lever's dust climbs a block to a lamp: the path the lamp's link gives runs along the
// dust, up the step.
func TestLinkPathClimbsWire(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	at := func(x, dy int) cube.Pos { return cube.Pos{x, y + dy, 10} }
	wire, stone := w.state(t, "minecraft:redstone_wire", nil), w.state(t, "minecraft:stone", nil)
	lamp := at(4, 1)
	w.run(func(r *world.Region) {
		place(r, at(2, 0), stone)
		place(r, at(3, 0), stone)
		place(r, at(4, 0), stone)
		place(r, at(1, 0), wire)
		place(r, at(2, 1), wire)
		place(r, at(3, 1), wire)
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		place(r, at(0, 0), w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:lit_redstone_lamp" })
	want := []cube.Pos{at(1, 0), at(2, 1), at(3, 1)}
	w.run(func(r *world.Region) {
		found := false
		w.circuits.Links(r, lamp, func(l circuit.Link) {
			if l.Pos == at(0, 0) {
				found = true
				if !slices.Equal(l.Path, want) {
					t.Errorf("path %v, want %v", l.Path, want)
				}
			}
		}, nil)
		if !found {
			t.Error("the lamp does not list the lever")
		}
	})
}
