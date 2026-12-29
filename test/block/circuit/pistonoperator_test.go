package circuit_test

import (
	"fmt"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// operatorOnlyBlocks are blocks a creative player who is no operator may not break, one of
// each kind the block data flags.
var operatorOnlyBlocks = []string{
	blockname.CommandBlock, blockname.ChainCommandBlock, blockname.RepeatingCommandBlock, blockname.StructureBlock,
	blockname.Allow, blockname.Deny, blockname.BorderBlock,
}

// settleTicks is how long a test lets a piston that may not move try again.
const settleTicks = 10

// putPickedPiston puts a piston of kind facing facing at at, with the data of one picked
// while out.
func putPickedPiston(t *testing.T, w *testWorld, r *world.Region, at cube.Pos, kind string, facing int) {
	t.Helper()
	place(r, at, w.state(t, kind, map[string]any{"facing_direction": int32(facing)}))
	saved := pickedStickyPiston()
	if kind != blockname.StickyPiston {
		saved["Sticky"] = uint8(0)
	}
	be, ok := r.Dimension().BlockEntityMaker().Load(at, saved)
	if !ok || !r.SetBlockEntity(at, be) {
		t.Error("the piston's data did not load")
	}
}

// pistonState is the saved State of the piston at at.
func pistonState(w *testWorld, at cube.Pos) any {
	var s any
	w.run(func(r *world.Region) {
		if be, ok := r.BlockEntity(at); ok {
			s = be.SaveData(at)["State"]
		}
	})
	return s
}

// TestPlacedOutPistonKeepsOperatorBlocks checks Helix's rule for helix-bedrock/helix#75: a
// piston put down out from a picked item, with no power, in every facing, does not clear a
// block only an operator may break in its arm's cell. It stays out and the block stays,
// with nothing dropped; a plain block there is still cleared, as on BDS.
func TestPlacedOutPistonKeepsOperatorBlocks(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{blockname.Piston, blockname.StickyPiston} {
		for facing, arm := range armWays {
			for _, front := range append([]string{blockname.Obsidian}, operatorOnlyBlocks...) {
				t.Run(fmt.Sprint(kind, arm, front), func(t *testing.T) {
					t.Parallel()
					w := openWorld(t)
					at := cube.Pos{8, surfaceY + 8, 8}
					w.run(func(r *world.Region) {
						place(r, at.Side(arm), w.state(t, front, nil))
						putPickedPiston(t, w, r, at, kind, facing)
					})
					w.pass(settleTicks)
					want, wantState := front, pistonOut
					if front == blockname.Obsidian {
						want, wantState = blockname.Air, pistonIn
					}
					w.run(func(r *world.Region) {
						if n := w.name(r, at.Side(arm)); n != want {
							t.Errorf("arm's cell: %s, want %s", n, want)
						}
						if n := w.name(r, at); n != kind {
							t.Errorf("piston: %s, want %s", n, kind)
						}
					})
					if s := pistonState(w, at); s != wantState {
						t.Errorf("piston state %v, want %v", s, wantState)
					}
					noDrops(t, w)
				})
			}
		}
	}
}

// TestOverwriteOperatorBlocksSetting checks the setting for owners who want BDS exactly: with
// it on, a piston put down out clears a command block in its arm's cell.
func TestOverwriteOperatorBlocksSetting(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	conf := circuit.DefaultConfig()
	conf.Piston.OverwriteOperatorBlocks = true
	w.circuits.SetSettings(circuit.NewSettings(conf))
	at := cube.Pos{8, surfaceY + 8, 8}
	w.run(func(r *world.Region) {
		place(r, at.Side(armWays[2]), w.state(t, blockname.CommandBlock, nil))
		putPickedPiston(t, w, r, at, blockname.Piston, 2)
	})
	w.pass(settleTicks)
	w.run(func(r *world.Region) {
		if n := w.name(r, at.Side(armWays[2])); n != blockname.Air {
			t.Errorf("arm's cell: %s, want air", n)
		}
	})
}

// TestPickedPistonPullKeepsOperatorBlocks is the layout of TestPickedPistonPullsItself, lying,
// in every facing and mirrored, with a block only an operator may break in one of the cells
// the slime goes into once the piston carried itself (one up). On BDS that block is lost;
// in Helix the move does not start: the piston stays out, nothing moves, nothing drops.
func TestPickedPistonPullKeepsOperatorBlocks(t *testing.T) {
	t.Parallel()
	for facing, arm := range armWays {
		f := cube.Pos{}.Side(arm)
		if f[1] != 0 {
			continue
		}
		for _, mirrored := range []bool{false, true} {
			for i, guarded := range operatorOnlyBlocks {
				t.Run(fmt.Sprint(arm, mirrored, guarded), func(t *testing.T) {
					t.Parallel()
					w := openWorld(t)
					s := cube.Pos{f[2] * f[2], 0, f[0] * f[0]}
					if mirrored {
						s = cube.Pos{-s[0], 0, -s[2]}
					}
					at := cube.Pos{8, surfaceY + 8, 8}
					cell := func(a, b int) cube.Pos {
						return at.Add(cube.Pos{s[0]*a + f[0]*b, 0, s[2]*a + f[2]*b})
					}
					slimes := [][2]int{{-1, 0}, {-1, 1}, {-1, 2}, {0, 2}}
					// Each block of the list takes another of the three cells the slime goes into.
					into := slimes[1+i%3]
					over := cell(into[0], into[1]).Add(cube.Pos{0, 1, 0})
					slime := w.state(t, blockname.Slime, nil)
					w.run(func(r *world.Region) {
						place(r, at.Side(cube.FaceDown), w.state(t, blockname.Bedrock, nil))
						for _, c := range slimes {
							place(r, cell(c[0], c[1]), slime)
						}
						place(r, over, w.state(t, guarded, nil))
						putPickedPiston(t, w, r, at, blockname.StickyPiston, facing)
					})
					w.pass(settleTicks)
					w.run(func(r *world.Region) {
						if n := w.name(r, over); n != guarded {
							t.Errorf("guarded cell: %s, want %s", n, guarded)
						}
						if n := w.name(r, at); n != blockname.StickyPiston {
							t.Errorf("piston: %s, want sticky piston", n)
						}
						for _, c := range slimes {
							if n := w.name(r, cell(c[0], c[1])); n != blockname.Slime {
								t.Errorf("(%d,%d): %s, want slime", c[0], c[1], n)
							}
						}
					})
					if st := pistonState(w, at); st != pistonOut {
						t.Errorf("piston state %v, want out", st)
					}
					noDrops(t, w)
				})
			}
		}
	}
}
