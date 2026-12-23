package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestStalagmiteTip checks the blocks a landing counts as a stalagmite's tip: a
// standing tip of pointed dripstone or of an icicle, nothing else.
func TestStalagmiteTip(t *testing.T) {
	s := testPlayer(t).s
	for _, c := range []struct {
		name      string
		hanging   uint8
		thickness string
		want      bool
	}{
		{blockname.PointedDripstone, 0, "tip", true},
		{blockname.Icicle, 0, "tip", true},
		{blockname.Icicle, 1, "tip", false},
		{blockname.Icicle, 0, "frustum", false},
		{blockname.PointedDripstone, 0, "base", false},
	} {
		states := map[string]any{"hanging": c.hanging, "dripstone_thickness": c.thickness}
		if c.name == blockname.Icicle {
			states["attached_bit"] = uint8(0)
		}
		b, ok := s.reg.Blocks.StateID(c.name, states)
		if !ok {
			t.Fatalf("no state %s %v", c.name, states)
		}
		if got := s.isStalagmiteTip(b); got != c.want {
			t.Errorf("%s hanging=%d %s: got %v, want %v", c.name, c.hanging, c.thickness, got, c.want)
		}
	}
}

// TestDripstonePlacement checks a placed pointed dripstone's state as BDS 1.26.70 works it
// out: it stands when something holds it from below unless put against the bottom of a
// block held from above, hangs otherwise, and merges with an opposite tip unless sneaking.
func TestDripstonePlacement(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	item, ok := blocks.Block(blockname.PointedDripstone)
	if !ok {
		t.Fatal("no pointed dripstone")
	}
	down, up, side := int32(cube.FaceDown), int32(cube.FaceUp), int32(cube.FaceNorth)
	for _, c := range []struct {
		name      string
		pos       cube.Pos
		face      int32
		ceiling   bool
		tipAbove  bool
		sneak     bool
		hanging   uint8
		thickness string
	}{
		{"on top", cube.Pos{10, y + 1, 2}, up, false, false, false, 0, "tip"},
		{"side, held below", cube.Pos{10, y + 1, 3}, side, true, false, false, 0, "tip"},
		{"under a block", cube.Pos{10, y + 3, 4}, down, true, false, false, 1, "tip"},
		{"side, nothing below", cube.Pos{10, y + 3, 5}, side, true, false, false, 1, "tip"},
		{"under a stalactite tip", cube.Pos{10, y + 1, 6}, up, false, true, false, 0, "merge"},
		{"under a stalactite tip, sneaking", cube.Pos{10, y + 1, 7}, up, false, true, true, 0, "tip"},
	} {
		var got uint32
		onRegion(d, func(r *world.Region) {
			if c.ceiling {
				setNamed(t, p, r, cube.Pos{c.pos[0], y + 4, c.pos[2]}, "minecraft:stone", nil)
			}
			if c.tipAbove {
				setNamed(t, p, r, c.pos.Side(cube.FaceUp).Side(cube.FaceUp), "minecraft:stone", nil)
				setNamed(t, p, r, c.pos.Side(cube.FaceUp), blockname.PointedDripstone,
					map[string]any{"hanging": uint8(1), "dripstone_thickness": "tip"})
			}
			p.move.flags = 0
			if c.sneak {
				p.move.flags = 1 << MoveSneaking
			}
			got, _ = dripstoneState(&Placement{Player: p, Face: c.face, Pos: c.pos, Block: item}, blockname.PointedDripstone)
		})
		states := blocks.States(got)
		if h, _ := states["hanging"].(uint8); h != c.hanging || states["dripstone_thickness"] != c.thickness {
			t.Errorf("%s: hanging %v %v, want %d %s", c.name, states["hanging"], states["dripstone_thickness"], c.hanging, c.thickness)
		}
	}
}
