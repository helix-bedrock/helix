package attach_test

import (
	"testing"

	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// TestTopHolds asks the top faces of whole and thin blocks for each kind of hold: a sniffer
// egg carries a torch or a lantern, but no door, wire or snow, as a fence does.
func TestTopHolds(t *testing.T) {
	table, reg := vanillaTable(t)
	for _, c := range []struct {
		name               string
		centre, edge, full bool
	}{
		{blockname.Stone, true, true, true},
		{blockname.Glowstone, true, true, true},
		{blockname.RedstoneLamp, true, true, true},
		{blockname.LitRedstoneLamp, true, true, true},
		{blockname.StructureBlock, true, true, true},
		{blockname.SnifferEgg, true, false, false},
		{blockname.DecoratedPot, true, false, false},
		{blockname.OakFence, true, false, false},
		{blockname.Composter, false, true, false},
		{blockname.Chest, false, false, false},
	} {
		b, ok := reg.Blocks.Block(c.name)
		if !ok {
			t.Fatal(c.name)
		}
		for kind, want := range map[attach.Kind]bool{attach.Center: c.centre, attach.Edge: c.edge, attach.Full: c.full} {
			if got := table.Holds(b, cube.FaceUp, kind); got != want {
				t.Errorf("%s, kind %d: got %v, want %v", c.name, kind, got, want)
			}
		}
		if got := table.WireFlags(b) != 0; got != c.full {
			t.Errorf("%s holds wire: got %v, want %v", c.name, got, c.full)
		}
	}
}

// TestUndersideHolds asks undersides for the full hold levers and buttons need: a narrow block
// has none, one that covers its whole place has.
func TestUndersideHolds(t *testing.T) {
	table, reg := vanillaTable(t)
	for name, want := range map[string]bool{
		blockname.Stone:           true,
		blockname.EnchantingTable: true,
		blockname.Composter:       true,
		blockname.Chest:           false,
		blockname.TurtleEgg:       false,
		blockname.Candle:          false,
		blockname.RedCandle:       false,
		blockname.HeavyCore:       false,
		blockname.OakHangingSign:  false,
	} {
		b, ok := reg.Blocks.Block(name)
		if !ok {
			t.Fatal(name)
		}
		if got := table.Holds(b, cube.FaceDown, attach.Full); got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}
