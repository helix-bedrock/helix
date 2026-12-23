package drip_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestDripstoneGrows checks how pointed dripstone grows under a dripstone block with a water source on it, as seen
// on BDS 1.26.70: the stalactite and the stalagmite below grow piece by piece until they merge, and neither does
// under another block, with lava or nothing on it. No stalagmite starts on a slab or in water, or further
// than ten blocks below the tip.
func TestDripstoneGrows(t *testing.T) {
	b, tk, falls := testWorld(t)
	block := func(name string) uint32 {
		id, ok := b.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		return id
	}
	// The letters are the pieces, stalactites in capitals: tip, frustum, middle, base, merge (x).
	letters := map[uint32]byte{b.Air(): '.', block(blockname.SmoothStoneSlab): '#', block(blockname.Water): '~'}
	piece := func(hanging uint8, thickness string) uint32 {
		id, ok := b.StateID(blockname.PointedDripstone, map[string]any{statename.Hanging: hanging, statename.DripstoneThickness: thickness})
		if !ok {
			t.Fatalf("no dripstone %d %s", hanging, thickness)
		}
		return id
	}
	for thickness, l := range map[string]byte{
		statename.ValueTip: 't', statename.ValueFrustum: 'f', statename.ValueMiddle: 'm', statename.ValueBase: 'b', statename.ValueMerge: 'x',
	} {
		letters[piece(0, thickness)], letters[piece(1, thickness)] = l, l-'a'+'A'
	}
	falls.weak = map[uint32]bool{b.Air(): true, block(blockname.SmoothStoneSlab): true, block(blockname.Water): true}
	stone, dripstone, water, lava := block(blockname.Stone), block(blockname.DripstoneBlock), block(blockname.Water), block(blockname.Lava)
	const down, up = 'd', 'u'
	for name, c := range map[string]struct {
		roof, over, floor uint32
		gap               int
		steps, want       string
	}{
		"stalactite":     {dripstone, water, b.Air(), 7, "dddd", "BMMFT.."},
		"stalagmite":     {dripstone, water, b.Air(), 7, "uuu", "T...tfb"},
		"merge":          {dripstone, water, b.Air(), 7, "dduuuuu", "BFXxfmb"},
		"longest":        {dripstone, water, b.Air(), 9, "ddddddddd", "BMMMMMFT."},
		"stone roof":     {stone, water, b.Air(), 7, "dudu", "T......"},
		"lava":           {dripstone, lava, b.Air(), 7, "dudu", "T......"},
		"nothing on it":  {dripstone, b.Air(), b.Air(), 7, "dudu", "T......"},
		"slab":           {dripstone, water, block(blockname.SmoothStoneSlab), 7, "uu", "T.....#"},
		"water below":    {dripstone, water, water, 7, "uu", "T.....~"},
		"ten blocks":     {dripstone, water, b.Air(), 10, "u", "T........t"},
		"eleven blocks":  {dripstone, water, b.Air(), 11, "u", "T.........."},
		"eleven, longer": {dripstone, water, b.Air(), 11, "du", "FT........t"},
	} {
		tk.run(func(r *world.Region) {
			top := cube.Pos{8, -40, 8}
			r.SetBlock(top.Side(cube.FaceUp), 0, c.roof)
			r.SetBlock(top.Add(cube.Pos{0, 2, 0}), 0, c.over)
			for i := range c.gap {
				r.SetBlock(top.Add(cube.Pos{0, -i, 0}), 0, b.Air())
			}
			r.SetBlock(top.Add(cube.Pos{0, -c.gap, 0}), 0, stone)
			r.SetBlock(top.Add(cube.Pos{0, 1 - c.gap, 0}), 0, c.floor)
			r.SetBlock(top, 0, piece(1, statename.ValueTip))
			for _, step := range c.steps {
				k := tk.KindOfID(blockAt(r)(top))
				switch step {
				case down:
					tk.Grow(r, top, k)
				case up:
					tk.GrowStalagmite(r, top, k)
				}
			}
			got := make([]byte, c.gap)
			for i := range got {
				if got[i] = letters[blockAt(r)(top.Add(cube.Pos{0, -i, 0}))]; got[i] == 0 {
					got[i] = '?'
				}
			}
			if string(got) != c.want {
				t.Errorf("%s: %s, want %s", name, got, c.want)
			}
		})
	}
}
