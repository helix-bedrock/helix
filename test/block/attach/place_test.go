package attach_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestMayPlaceLeverAndButton checks BDS's mayPlace for levers and buttons: the block behind the
// face clicked must give a full hold on that face, so neither goes on redstone dust, a fence
// top, a chest or a bottom slab, while both go on stone, under a block or against a side.
func TestMayPlaceLeverAndButton(t *testing.T) {
	table, reg := vanillaTable(t)
	d := regiontest.OpenFlat(t, reg, nil)
	at := cube.Pos{8, 100, 8}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		for _, placed := range []string{blockname.Lever, blockname.StoneButton} {
			block, ok := reg.Blocks.Block(placed)
			if !ok {
				t.Fatal("no block", placed)
			}
			for _, c := range []struct {
				holder string
				states map[string]any
				face   cube.Face
				want   bool
			}{
				{blockname.Stone, nil, cube.FaceUp, true},
				{blockname.Stone, nil, cube.FaceEast, true},
				{blockname.Stone, nil, cube.FaceDown, true},
				{blockname.RedstoneWire, nil, cube.FaceUp, false},
				{blockname.OakFence, nil, cube.FaceUp, false},
				{blockname.Chest, nil, cube.FaceUp, false},
				{blockname.Chest, nil, cube.FaceDown, false},
				{blockname.CobblestoneSlab, map[string]any{statename.VerticalHalf: statename.ValueBottom}, cube.FaceUp, false},
				{blockname.CobblestoneSlab, map[string]any{statename.VerticalHalf: statename.ValueTop}, cube.FaceUp, true},
				{blockname.GrassPath, nil, cube.FaceUp, false},
				{blockname.GrassPath, nil, cube.FaceDown, true},
				{blockname.OakLeaves, nil, cube.FaceUp, false},
				{blockname.GlassPane, nil, cube.FaceEast, false},
			} {
				holder := at.Side(c.face.Opposite())
				regiontest.SetNamed(t, reg.Blocks, r, holder, c.holder, c.states)
				if got := table.MayPlace(r, at, block, c.face); got != c.want {
					t.Errorf("%s on %s %v: got %v, want %v", placed, c.holder, c.face, got, c.want)
				}
				r.SetBlock(holder, 0, reg.Blocks.Air())
			}
		}
	})
}
