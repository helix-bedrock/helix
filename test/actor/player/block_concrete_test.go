package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestConcretePowderHardens puts concrete powder beside water, lets water come to it and drops it
// into water: each becomes concrete of its colour. Water only under it leaves it powder.
func TestConcretePowderHardens(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	block := func(name string) uint32 {
		b, ok := w.Blocks.Block(name)
		if !ok {
			t.Fatal(name)
		}
		return b
	}
	water, glass, powder := block(blockname.Water), block(blockname.Glass), block(blockname.LimeConcretePowder)
	beside, later, over, dropped := cube.Pos{2, y + 2, 2}, cube.Pos{2, y + 2, 8}, cube.Pos{8, y + 2, 2}, cube.Pos{10, y + 1, 10}
	// box puts glass around and under pos, so that water set there stays.
	box := func(r *world.Region, pos cube.Pos) {
		for _, f := range [...]cube.Face{cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
			r.SetBlock(pos.Side(f), 0, glass)
		}
	}
	w.Run(func(r *world.Region) {
		for _, pos := range []cube.Pos{beside, later} {
			box(r, pos.Side(cube.FaceEast))
			r.SetBlock(pos.Side(cube.FaceDown), 0, glass)
		}
		r.SetBlock(beside.Side(cube.FaceEast), 0, water)
		r.SetBlock(beside, 0, powder)
		r.SetBlock(later, 0, powder)
		box(r, over.Side(cube.FaceDown))
		r.SetBlock(over.Side(cube.FaceDown), 0, water)
		r.SetBlock(over, 0, powder)
		for x := -1; x <= 1; x++ {
			for z := -1; z <= 1; z++ {
				for up := 0; up < 3; up++ {
					r.SetBlock(cube.Pos{dropped[0] + x, dropped[1] + up, dropped[2] + z}, 0, water)
				}
			}
		}
	})
	w.WaitTicks(t, 5)
	want := func(what string, pos cube.Pos, name string) {
		t.Helper()
		w.Run(func(r *world.Region) {
			if b, _ := r.Block(pos, 0); w.Blocks.Name(b) != name {
				t.Errorf("%s: %s, want %s", what, w.Blocks.Name(b), name)
			}
		})
	}
	want("beside water", beside, blockname.LimeConcrete)
	want("dry", later, blockname.LimeConcretePowder)
	w.Run(func(r *world.Region) {
		r.SetBlock(later.Side(cube.FaceEast), 0, water)
		r.UpdateNeighbours(later.Side(cube.FaceEast))
	})
	surface := cube.Pos{dropped[0], dropped[1] + 2, dropped[2]}
	if w.Host.SpawnFallingBlock(w.Dim, mgl32.Vec3{float32(surface[0]) + 0.5, float32(surface[1]) + 3, float32(surface[2]) + 0.5}, powder) == nil {
		t.Fatal("no falling block")
	}
	w.WaitTicks(t, 40)
	want("water came", later, blockname.LimeConcrete)
	want("water only under it", over.Side(cube.FaceDown), blockname.LimeConcretePowder)
	want("dropped into water", surface, blockname.LimeConcrete)
}
