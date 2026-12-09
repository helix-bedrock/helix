package drip

import (
	"testing"

	"github.com/helix-bedrock/helix/registry"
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
			id, ok := reg.Blocks.StateID(nameIcicle, map[string]any{stateHanging: k[0], stateThickness: k[1], stateAttached: a})
			if !ok {
				t.Fatalf("no icicle state %v", k)
			}
			if tk.kinds[id] != w || tk.attached[id] != (a == 1) {
				t.Errorf("%v attached %d: kind %d attached %v", k, a, tk.kinds[id], tk.attached[id])
			}
		}
	}
}
