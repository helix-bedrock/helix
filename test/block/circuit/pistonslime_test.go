package circuit_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// What a sticky piston pointing up takes along through slime and honey, as on a real BDS
// 1.26.60: each build lists its blocks beside and above the piston, then what stands there
// with the piston out and with it back in. A block that cannot move, or glazed terracotta,
// beside a sticky block is left where it is, and so is one a pull reaches first; only one
// in the way of the move stops the piston. Slime and honey do not hold on to each other.
func TestPistonSlimeAndHoney(t *testing.T) {
	t.Parallel()
	type cell struct {
		dx, dy int
		name   string
	}
	builds := []struct {
		name          string
		set, out, in_ []cell
	}{
		{"chain", []cell{{0, 1, "slime"}, {0, 2, "slime"}, {0, 3, "stone"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {0, 3, "slime"}, {0, 4, "stone"}},
			[]cell{{0, 1, "slime"}, {0, 2, "slime"}, {0, 3, "stone"}}},
		{"gap", []cell{{0, 1, "slime"}, {0, 2, "stone"}, {0, 3, "slime"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {0, 3, "stone"}, {0, 4, "slime"}},
			[]cell{{0, 1, "slime"}, {0, 2, "stone"}, {0, 4, "slime"}}},
		{"obsSide", []cell{{0, 1, "slime"}, {1, 1, "obsidian"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {1, 1, "obsidian"}},
			[]cell{{0, 1, "slime"}, {1, 1, "obsidian"}}},
		{"glazedSide", []cell{{0, 1, "slime"}, {1, 1, "white_glazed_terracotta"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {1, 1, "white_glazed_terracotta"}},
			[]cell{{0, 1, "slime"}, {1, 1, "white_glazed_terracotta"}}},
		{"honeySlime", []cell{{0, 1, "honey_block"}, {1, 1, "slime"}, {2, 1, "stone"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "honey_block"}, {1, 1, "slime"}, {2, 1, "stone"}},
			[]cell{{0, 1, "honey_block"}, {1, 1, "slime"}, {2, 1, "stone"}}},
		{"obsSideUp", []cell{{0, 1, "slime"}, {0, 2, "slime"}, {1, 2, "obsidian"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {0, 3, "slime"}, {1, 2, "obsidian"}},
			[]cell{{0, 1, "slime"}, {0, 2, "slime"}, {1, 2, "obsidian"}}},
		{"sideStack", []cell{{0, 1, "slime"}, {1, 1, "stone"}, {1, 2, "stone"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {1, 2, "stone"}, {1, 3, "stone"}},
			[]cell{{0, 1, "slime"}, {1, 1, "stone"}, {1, 3, "stone"}}},
		{"glazedTop", []cell{{0, 1, "white_glazed_terracotta"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "white_glazed_terracotta"}},
			[]cell{{0, 2, "white_glazed_terracotta"}}},
		{"honeyChain", []cell{{0, 1, "honey_block"}, {0, 2, "honey_block"}, {1, 2, "stone"}, {0, 3, "stone"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "honey_block"}, {0, 3, "honey_block"}, {0, 4, "stone"}, {1, 3, "stone"}},
			[]cell{{0, 1, "honey_block"}, {0, 2, "honey_block"}, {0, 3, "stone"}, {1, 2, "stone"}}},
		{"slimeL", []cell{{0, 1, "slime"}, {1, 1, "slime"}, {1, 2, "slime"}, {2, 2, "stone"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {1, 2, "slime"}, {1, 3, "slime"}, {2, 3, "stone"}},
			[]cell{{0, 1, "slime"}, {1, 1, "slime"}, {1, 2, "slime"}, {2, 2, "stone"}}},
		{"obsAbove", []cell{{0, 1, "slime"}, {1, 1, "slime"}, {1, 2, "obsidian"}},
			[]cell{{0, 1, "slime"}, {1, 1, "slime"}, {1, 2, "obsidian"}},
			[]cell{{0, 1, "slime"}, {1, 1, "slime"}, {1, 2, "obsidian"}}},
		{"glazedOnSlime", []cell{{0, 1, "slime"}, {0, 2, "white_glazed_terracotta"}},
			[]cell{{0, 1, "sticky_piston_arm_collision"}, {0, 2, "slime"}, {0, 3, "white_glazed_terracotta"}},
			[]cell{{0, 1, "slime"}, {0, 3, "white_glazed_terracotta"}}},
	}
	w := openWorld(t)
	y := surfaceY
	w.run(func(r *world.Region) {
		for i, b := range builds {
			place(r, cube.Pos{i * 4, y, 0}, w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(1)}))
			for _, c := range b.set {
				place(r, cube.Pos{i*4 + c.dx, y + c.dy, 0}, w.state(t, "minecraft:"+c.name, nil))
			}
		}
	})
	w.pass(20)
	power := func(name string) {
		id := w.state(t, name, nil)
		w.run(func(r *world.Region) {
			for i := range builds {
				place(r, cube.Pos{i * 4, y, -1}, id)
			}
		})
		w.pass(40)
	}
	check := func(when string, want func(i int) []cell) {
		w.run(func(r *world.Region) {
			for i, b := range builds {
				var got []cell
				for dx := range 3 {
					for dy := 1; dy < 6; dy++ {
						if n := w.name(r, cube.Pos{i*4 + dx, y + dy, 0}); n != "minecraft:air" {
							got = append(got, cell{dx, dy, n[len("minecraft:"):]})
						}
					}
				}
				if !slices.Equal(got, want(i)) {
					t.Errorf("%s, piston %s: got %v, want %v", b.name, when, got, want(i))
				}
			}
		})
	}
	power("minecraft:redstone_block")
	check("out", func(i int) []cell { return builds[i].out })
	power("minecraft:air")
	check("in", func(i int) []cell { return builds[i].in_ })
}

// TestStickyPistonStaysInItsOwnSlime checks slime that reaches round to the sticky piston moving
// it leaves the piston where it stands, as on a real BDS 1.26.70: a pull takes the slime beside
// the piston along and the piston stays, a push that would carry the piston into itself does
// not start, and slime beside the piston's body is pushed past it.
func TestStickyPistonStaysInItsOwnSlime(t *testing.T) {
	t.Parallel()
	type cell struct{ dx, dz int }
	builds := []struct {
		name       string
		pull       bool
		set, after []cell
		arm        bool
	}{
		{"pullRoundTheBody", true,
			[]cell{{2, 0}, {3, 0}, {3, 1}, {2, 1}, {1, 1}, {0, 1}, {-1, 1}},
			[]cell{{-2, 1}, {-1, 1}, {0, 1}, {1, 0}, {1, 1}, {2, 0}, {2, 1}}, false},
		{"pushIntoItself", false,
			[]cell{{1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}},
			[]cell{{-1, 0}, {-1, 1}, {0, 1}, {1, 0}, {1, 1}}, false},
		{"pushBesideTheBody", false,
			[]cell{{1, 0}, {1, 1}, {0, 1}},
			[]cell{{1, 1}, {2, 0}, {2, 1}}, true},
	}
	for _, b := range builds {
		t.Run(b.name, func(t *testing.T) {
			t.Parallel()
			w := openWorld(t)
			// Up in the air, so the slime holds on to nothing but itself.
			y := surfaceY + 5
			at := cube.Pos{4, y, 8}
			power := at.Side(cube.FaceUp)
			east := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(4)})
			slime := w.state(t, "minecraft:slime", nil)
			red := w.state(t, "minecraft:redstone_block", nil)
			arm := at.Side(cube.FaceEast)
			setSlime := func(r *world.Region) {
				for _, c := range b.set {
					place(r, cube.Pos{at[0] + c.dx, y, at[2] + c.dz}, slime)
				}
			}
			w.run(func(r *world.Region) { place(r, at, east) })
			if b.pull {
				w.waitAfter(t, func(r *world.Region) { place(r, power, red) }, func(r *world.Region) bool {
					return w.name(r, arm) == "minecraft:sticky_piston_arm_collision"
				})
				w.run(setSlime)
				w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
			} else {
				w.run(setSlime)
				w.run(func(r *world.Region) { place(r, power, red) })
			}
			w.pass(20)
			w.run(func(r *world.Region) {
				if n := w.name(r, at); n != "minecraft:sticky_piston" {
					t.Errorf("the piston's place holds %s", n)
				}
				if got := w.name(r, arm) == "minecraft:sticky_piston_arm_collision"; got != b.arm {
					t.Errorf("arm out %v, want %v", got, b.arm)
				}
				var got []cell
				for dx := -3; dx <= 5; dx++ {
					for dz := -2; dz <= 2; dz++ {
						if w.name(r, cube.Pos{at[0] + dx, y, at[2] + dz}) == "minecraft:slime" {
							got = append(got, cell{dx, dz})
						}
					}
				}
				if !slices.Equal(got, b.after) {
					t.Errorf("slime at %v, want %v", got, b.after)
				}
			})
		})
	}
}
