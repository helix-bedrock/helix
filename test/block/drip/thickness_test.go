package drip_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/drip"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestThickness checks pieces placed one by one working out their thickness, and the
// pieces next to them updating, as BDS 1.26.70: a stalactite reads base, middle, frustum,
// tip from the top; a stalagmite under its tip merges with it unless asked not to.
func TestThickness(t *testing.T) {
	b, tk, _ := testWorld(t)
	stone, _ := b.Block("minecraft:stone")
	var fail []string
	tk.run(func(r *world.Region) {
		put := putAt(r)
		// place puts a pointed dripstone as a player would (without the attached_bit).
		place := func(pos cube.Pos, hanging, merge bool) {
			h := uint8(0)
			if hanging {
				h = 1
			}
			th := drip.Thickness(r, b, pos, blockname.PointedDripstone, hanging, merge)
			id, ok := b.StateID(blockname.PointedDripstone, map[string]any{statename.Hanging: h, statename.DripstoneThickness: th})
			if !ok {
				t.Fatal("no dripstone state")
			}
			put(pos, id)
		}
		check := func(pos cube.Pos, want string) {
			if got := drip.PieceAt(r, b, pos).Thickness; got != want {
				fail = append(fail, pos.String()+": "+got+", want "+want)
			}
		}

		put(cube.Pos{2, -50, 2}, stone)
		for y := -51; y >= -54; y-- {
			place(cube.Pos{2, y, 2}, true, true)
		}
		for y, want := range map[int]string{-51: statename.ValueBase, -52: statename.ValueMiddle, -53: statename.ValueFrustum, -54: statename.ValueTip} {
			check(cube.Pos{2, y, 2}, want)
		}
		place(cube.Pos{2, -55, 2}, false, true)
		check(cube.Pos{2, -55, 2}, statename.ValueMerge)
		check(cube.Pos{2, -54, 2}, statename.ValueMerge)
		check(cube.Pos{2, -53, 2}, statename.ValueFrustum)

		put(cube.Pos{5, -50, 5}, stone)
		place(cube.Pos{5, -51, 5}, true, true)
		place(cube.Pos{5, -52, 5}, false, false)
		check(cube.Pos{5, -51, 5}, statename.ValueTip)
		check(cube.Pos{5, -52, 5}, statename.ValueTip)

		for y := -59; y <= -57; y++ {
			place(cube.Pos{8, y, 8}, false, true)
		}
		check(cube.Pos{8, -59, 8}, statename.ValueBase)
		check(cube.Pos{8, -58, 8}, statename.ValueFrustum)
		check(cube.Pos{8, -57, 8}, statename.ValueTip)
	})
	for _, f := range fail {
		t.Error(f)
	}
}
