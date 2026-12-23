package attach_test

import (
	"maps"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestLeans puts one block after the other where spore blossoms, hanging roots, moss, grindstones
// and wrongly turned signs and ladders have their holder and compares what stays with BDS 1.26.70,
// measured.
func TestLeans(t *testing.T) {
	table, reg := vanillaTable(t)
	d := regiontest.OpenFlat(t, reg, nil)
	at := cube.Pos{8, 100, 8}
	turned := func(f cube.Face) map[string]any {
		return map[string]any{statename.FacingDirection: int32(f)}
	}
	attached := func(how string) map[string]any { return map[string]any{statename.Attachment: how} }
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		for _, c := range []struct {
			name     string
			states   map[string]any
			holder   cube.Face
			yes, not []string
		}{
			{
				blockname.SporeBlossom, nil, cube.FaceUp,
				[]string{blockname.Stone, blockname.OakFence, blockname.IronBars, blockname.Chest, blockname.Composter},
				[]string{blockname.Air, blockname.OakLeaves, blockname.Hopper, blockname.WhiteShulkerBox, blockname.Water},
			},
			{
				blockname.HangingRoots, nil, cube.FaceUp,
				[]string{blockname.Stone, blockname.OakFence, blockname.GlassPane},
				[]string{blockname.Air, blockname.OakLeaves, blockname.Hopper},
			},
			{
				blockname.PaleHangingMoss, nil, cube.FaceUp,
				[]string{blockname.Stone, blockname.OakLeaves, blockname.PaleHangingMoss, blockname.Composter},
				[]string{blockname.Air, blockname.OakFence, blockname.IronBars, blockname.Hopper, blockname.Water},
			},
			{
				blockname.MossCarpet, nil, cube.FaceDown,
				[]string{blockname.Stone, blockname.Water, blockname.Hopper}, []string{blockname.Air},
			},
			{
				blockname.PaleMossCarpet, nil, cube.FaceDown,
				[]string{blockname.Stone, blockname.OakFence}, []string{blockname.Air},
			},
			{
				blockname.Grindstone, attached(statename.ValueStanding), cube.FaceDown,
				[]string{blockname.Stone, blockname.Water, blockname.OakLeaves}, []string{blockname.Air},
			},
			{blockname.Grindstone, attached(statename.ValueHanging), cube.FaceUp, []string{blockname.Stone}, []string{blockname.Air}},
			{blockname.Grindstone, attached(statename.ValueSide), cube.FaceNorth, []string{blockname.Stone}, []string{blockname.Air}},
			{blockname.Grindstone, attached(statename.ValueSide), cube.FaceSouth, nil, []string{blockname.Stone}},
			{blockname.Grindstone, attached(statename.ValueMultiple), cube.FaceNorth, []string{blockname.Air}, nil},
			{blockname.WallSign, turned(cube.FaceDown), cube.FaceUp, []string{blockname.Stone, blockname.OakLeaves}, []string{blockname.Air, blockname.Water}},
			{blockname.WallSign, turned(cube.FaceUp), cube.FaceDown, []string{blockname.Stone}, []string{blockname.Air}},
			{blockname.WallBanner, turned(cube.FaceUp), cube.FaceDown, nil, []string{blockname.Stone}},
			{blockname.Ladder, turned(cube.FaceDown), cube.FaceUp, []string{blockname.Stone}, []string{blockname.Air, blockname.Glass}},
			{blockname.Ladder, turned(cube.FaceUp), cube.FaceDown, []string{blockname.Stone}, []string{blockname.Air, blockname.Glass}},
		} {
			b, _ := reg.Blocks.Block(c.name)
			all := maps.Clone(reg.Blocks.States(b))
			maps.Copy(all, c.states)
			b, ok := reg.Blocks.StateID(c.name, all)
			if !ok {
				t.Error("no state of", c.name, c.states)
				continue
			}
			holder := at.Side(c.holder)
			for _, l := range []struct {
				names []string
				want  bool
			}{{c.yes, true}, {c.not, false}} {
				for _, name := range l.names {
					h, ok := reg.Blocks.Block(name)
					if !ok {
						t.Error("no block", name)
						continue
					}
					// The water of the holder before must not stay in this one.
					r.SetBlock(holder, 1, reg.Blocks.Air())
					r.SetBlock(holder, 0, reg.Blocks.Air())
					r.SetBlock(holder, 0, h)
					if got := table.Held(r, at, b); got != l.want {
						t.Errorf("%s %v with %s on side %d: held %v, want %v", c.name, c.states, name, c.holder, got, l.want)
					}
				}
			}
			r.SetBlock(holder, 0, reg.Blocks.Air())
		}
	})
}
