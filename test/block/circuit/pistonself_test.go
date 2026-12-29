package circuit_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// armWays is the way a piston's arm goes for each facing_direction.
var armWays = [6]cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceSouth, cube.FaceNorth, cube.FaceEast, cube.FaceWest}

// pickedStickyPiston is the data a sticky piston picked while out carries, as BDS 1.26.70 gives
// it: out all the way, nothing attached and no isMovable. Put down, it is a piston's data.
func pickedStickyPiston() map[string]any {
	return map[string]any{
		nbtkey.ID: nbtkey.BlockEntityPistonArm,
		"State":   pistonOut, "NewState": pistonOut, "Progress": float32(1), "LastProgress": float32(1),
		"Sticky": uint8(1), "AttachedBlocks": []any{}, "BreakBlocks": []any{},
	}
}

// TestPickedPistonPullsItself checks a reported layout (helix-bedrock/helix#75) against a real
// BDS 1.26.70, in every facing and mirrored: a sticky piston put down out from a picked item,
// with no power, slime beside it and in a hook round to the cell in front of its arm. Lying,
// it draws back and pulls the slime hook, which reaches round to the piston itself: the
// piston goes one back with the slime beside it, and the slime after it in the move lands one
// block up. Standing, a block behind holds the group, so nothing moves.
func TestPickedPistonPullsItself(t *testing.T) {
	t.Parallel()
	for facing, arm := range armWays {
		for _, mirrored := range []bool{false, true} {
			t.Run(fmt.Sprint(arm, mirrored), func(t *testing.T) {
				t.Parallel()
				w := openWorld(t)
				f := cube.Pos{}.Side(arm)
				s := cube.Pos{f[1]*f[1] + f[2]*f[2], 0, f[0] * f[0]} // a level way across the arm
				if mirrored {
					s = cube.Pos{-s[0], -s[1], -s[2]}
				}
				at := cube.Pos{8, surfaceY + 8, 8}
				cell := func(a, b int) cube.Pos {
					return at.Add(cube.Pos{s[0]*a + f[0]*b, s[1]*a + f[1]*b, s[2]*a + f[2]*b})
				}
				standing := f[1] != 0
				slime := w.state(t, "minecraft:slime", nil)
				piston := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(facing)})
				hold := at.Side(cube.FaceDown)
				if standing {
					hold = cell(0, -1)
				}
				w.run(func(r *world.Region) {
					place(r, hold, w.state(t, "minecraft:bedrock", nil))
					for _, c := range [][2]int{{-1, 0}, {-1, 1}, {-1, 2}, {0, 2}} {
						place(r, cell(c[0], c[1]), slime)
					}
					place(r, at, piston)
					be, ok := r.Dimension().BlockEntityMaker().Load(at, pickedStickyPiston())
					if !ok || !r.SetBlockEntity(at, be) {
						t.Error("the piston's data did not load")
					}
				})
				home := at
				if !standing {
					home = cell(0, -1)
				}
				w.wait(t, func(r *world.Region) bool {
					be, ok := r.BlockEntity(home)
					return ok && w.name(r, home) == "minecraft:sticky_piston" && be.SaveData(home)["State"] == pistonIn
				})
				w.pass(4)
				up := cube.Pos{0, 1, 0}
				want := map[cube.Pos]string{at: "minecraft:sticky_piston"}
				for _, c := range [][2]int{{-1, 0}, {-1, 1}, {-1, 2}, {0, 2}} {
					want[cell(c[0], c[1])] = "minecraft:slime"
				}
				if !standing {
					want = map[cube.Pos]string{cell(0, -1): "minecraft:sticky_piston", cell(-1, -1): "minecraft:slime"}
					for _, c := range [][2]int{{-1, 1}, {-1, 2}, {0, 2}} {
						want[cell(c[0], c[1]).Add(up)] = "minecraft:slime"
					}
				}
				w.run(func(r *world.Region) {
					for a := -2; a <= 1; a++ {
						for b := -2; b <= 3; b++ {
							for _, dy := range []cube.Pos{{}, up} {
								p := cell(a, b).Add(dy)
								if p == hold {
									continue
								}
								n, ok := want[p]
								if !ok {
									n = "minecraft:air"
								}
								if got := w.name(r, p); got != n {
									t.Errorf("(%d,%d)%v: %s, want %s", a, b, dy, got, n)
								}
							}
						}
					}
				})
				noDrops(t, w)
			})
		}
	}
}

// TestPickedPistonPullsItselfStanding is the same layout standing with the cell behind the
// piston free, as BDS 1.26.70 gives it (helix-bedrock/helix#75): the piston and the slime
// beside it go one back, and every block after the piston in the move goes one block up.
// Facing down, up is back, so all go one back. Facing up, up is into the group: a slime
// whose cell still held a moving block of the same move when its turn came carries that
// moving block and ends as air, so only the slime in front with free space above lands one up.
func TestPickedPistonPullsItselfStanding(t *testing.T) {
	t.Parallel()
	layout := [][2]int{{-1, 0}, {-1, 1}, {-1, 2}, {0, 2}}
	cases := []struct {
		face cube.Face
		// after is where the slimes end, across and along the arm.
		after [][2]int
	}{
		{cube.FaceDown, [][2]int{{-1, -1}, {-1, 0}, {-1, 1}, {0, 1}}},
		{cube.FaceUp, [][2]int{{-1, -1}, {0, 3}}},
	}
	for _, c := range cases {
		facing := slices.Index(armWays[:], c.face)
		for _, mirrored := range []bool{false, true} {
			t.Run(fmt.Sprint(c.face, mirrored), func(t *testing.T) {
				t.Parallel()
				w := openWorld(t)
				f := cube.Pos{}.Side(c.face)
				s := cube.Pos{1, 0, 0}
				if mirrored {
					s = cube.Pos{-1, 0, 0}
				}
				at := cube.Pos{8, surfaceY + 8, 8}
				cell := func(a, b int) cube.Pos {
					return at.Add(cube.Pos{s[0]*a + f[0]*b, s[1]*a + f[1]*b, s[2]*a + f[2]*b})
				}
				slime := w.state(t, "minecraft:slime", nil)
				w.run(func(r *world.Region) {
					for _, l := range layout {
						place(r, cell(l[0], l[1]), slime)
					}
					place(r, at, w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(facing)}))
					be, ok := r.Dimension().BlockEntityMaker().Load(at, pickedStickyPiston())
					if !ok || !r.SetBlockEntity(at, be) {
						t.Error("the piston's data did not load")
					}
				})
				home := cell(0, -1)
				w.wait(t, func(r *world.Region) bool {
					be, ok := r.BlockEntity(home)
					return ok && w.name(r, home) == "minecraft:sticky_piston" && be.SaveData(home)["State"] == pistonIn
				})
				w.pass(4)
				want := map[cube.Pos]string{home: "minecraft:sticky_piston"}
				for _, a := range c.after {
					want[cell(a[0], a[1])] = "minecraft:slime"
				}
				w.run(func(r *world.Region) {
					for a := -2; a <= 1; a++ {
						for b := -2; b <= 4; b++ {
							p := cell(a, b)
							n, ok := want[p]
							if !ok {
								n = "minecraft:air"
							}
							if got := w.name(r, p); got != n {
								t.Errorf("(%d,%d): %s, want %s", a, b, got, n)
							}
						}
					}
				})
				noDrops(t, w)
			})
		}
	}
}
