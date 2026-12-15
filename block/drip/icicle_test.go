package drip

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

func TestIcicleMelt(t *testing.T) {
	cases := []struct {
		light                uint8
		warm, attached, hang bool
		want                 icicleMelt
	}{
		{4, false, false, true, icicleStays},
		{5, false, false, true, icicleFalls},
		{5, false, false, false, icicleBreaks},
		{0, true, false, false, icicleBreaks},
		{15, false, true, true, icicleStays},
		{0, true, true, false, icicleStays},
	}
	for _, c := range cases {
		if got := icicleMeltOf(c.light, c.warm, c.attached, c.hang); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}

// Dripstone and icicles never join each other's stalactites.
func TestIcicleKinds(t *testing.T) {
	if !sameBlock(kindIcicleTip, kindIcicleHanging) || sameBlock(kindTip, kindIcicleHanging) {
		t.Fatal("same block")
	}
	if !hangingLike(kindIcicleStanding, kindIcicleTip) || hangingLike(kindIcicleTip, kindTip) {
		t.Fatal("hanging like")
	}
	if !standingLike(kindIcicleTip, kindIcicleStandingTip) || standingLike(kindStanding, kindIcicleStanding) {
		t.Fatal("standing like")
	}
	if !isSpeleothem(kindIcicleStandingTip) || isSpeleothem(kindCauldron) || isIcicle(kindTip) {
		t.Fatal("kinds")
	}
}

func TestIcicleKindOf(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	tk := NewTicker(reg.Blocks, nil, nil, nil)
	want := map[[2]any]kind{
		{uint8(1), "tip"}: kindIcicleTip, {uint8(1), "base"}: kindIcicleHanging,
		{uint8(0), "tip"}: kindIcicleStandingTip, {uint8(0), "middle"}: kindIcicleStanding,
	}
	for k, w := range want {
		for _, a := range []uint8{0, 1} {
			id, ok := reg.Blocks.StateID(blockname.Icicle, map[string]any{statename.Hanging: k[0], statename.DripstoneThickness: k[1], statename.AttachedBit: a})
			if !ok {
				t.Fatalf("no icicle state %v", k)
			}
			if tk.kinds[id] != w || tk.attached[id] != (a == 1) {
				t.Errorf("%v attached %d: kind %d attached %v", k, a, tk.kinds[id], tk.attached[id])
			}
		}
	}
}

// TestIcicleGrows checks an icicle growing in the dark, as BDS 1.26.70: only under packed
// ice, a new tip at a time up to five pieces, the pieces above updating their thickness, and
// a merge with a standing tip right under it.
func TestIcicleGrows(t *testing.T) {
	b, tk, _ := testWorld(t)
	packed, _ := b.Block(blockname.PackedIce)
	stone, _ := b.Block("minecraft:stone")
	icicle := func(hanging, attached uint8, th string) uint32 {
		id, ok := b.StateID(blockname.Icicle, map[string]any{statename.Hanging: hanging, statename.DripstoneThickness: th, statename.AttachedBit: attached})
		if !ok {
			t.Fatal("no icicle state")
		}
		return id
	}
	dripTip, _ := b.StateID(blockname.PointedDripstone, map[string]any{statename.Hanging: uint8(0), statename.DripstoneThickness: statename.ValueTip})
	var fail []string
	tk.run(func(r *world.Region) {
		put, at := putAt(r), blockAt(r)
		want := func(pos cube.Pos, block uint32, what string) {
			if at(pos) != block {
				fail = append(fail, what+" at "+pos.String()+": "+b.Name(at(pos)))
			}
		}
		grow := func(top cube.Pos, n int) {
			for range n {
				tk.growIcicle(r, top, tk.kindOfID(at(top)))
			}
		}

		top := cube.Pos{2, -51, 2}
		put(top.Side(cube.FaceUp), packed)
		put(top, icicle(1, 1, statename.ValueTip))
		grow(top, 10)
		want(top, icicle(1, 1, statename.ValueBase), "root base")
		want(cube.Pos{2, -52, 2}, icicle(1, 0, statename.ValueMiddle), "middle")
		want(cube.Pos{2, -53, 2}, icicle(1, 0, statename.ValueMiddle), "middle")
		want(cube.Pos{2, -54, 2}, icicle(1, 0, statename.ValueFrustum), "frustum")
		want(cube.Pos{2, -55, 2}, icicle(1, 0, statename.ValueTip), "tip")
		want(cube.Pos{2, -56, 2}, b.Air(), "air past five pieces")

		top = cube.Pos{5, -51, 5}
		put(top.Side(cube.FaceUp), stone)
		put(top, icicle(1, 1, statename.ValueTip))
		grow(top, 3)
		want(top.Side(cube.FaceDown), b.Air(), "growth under stone")

		top = cube.Pos{8, -51, 8}
		put(top.Side(cube.FaceUp), packed)
		put(top, icicle(1, 1, statename.ValueTip))
		put(top.Side(cube.FaceDown), dripTip)
		grow(top, 1)
		want(top, icicle(1, 1, statename.ValueMerge), "hanging merge")
		want(top.Side(cube.FaceDown), icicle(0, 1, statename.ValueMerge), "standing merge")
	})
	for _, f := range fail {
		t.Error(f)
	}
}
