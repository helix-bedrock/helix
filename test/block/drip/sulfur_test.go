package drip_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A sulfur spike grows under sulfur with nothing above it, to three pieces, and not under dripstone;
// without its roof it falls like pointed dripstone, and a standing one breaks (all measured on BDS
// 1.26.70).
func TestSulfurSpikes(t *testing.T) {
	b, tk, falls := testWorld(t)
	block := func(name string) uint32 {
		id, ok := b.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		return id
	}
	spike := func(hanging uint8, th string) uint32 {
		id, ok := b.StateID(blockname.SulfurSpike, map[string]any{statename.Hanging: hanging, statename.DripstoneThickness: th})
		if !ok {
			t.Fatalf("no sulfur spike %d %s", hanging, th)
		}
		return id
	}
	sulfur, dripstone, stone := block(blockname.Sulfur), block(blockname.DripstoneBlock), block(blockname.Stone)
	top, other, standing := cube.Pos{2, -51, 2}, cube.Pos{5, -51, 5}, cube.Pos{8, -51, 8}
	tk.run(func(r *world.Region) {
		put, at := putAt(r), blockAt(r)
		for pos, roof := range map[cube.Pos]uint32{top: sulfur, other: dripstone} {
			put(pos.Side(cube.FaceUp), roof)
			put(pos, spike(1, statename.ValueTip))
			for range 10 {
				tk.Grow(r, pos, tk.KindOfID(at(pos)))
			}
		}
		for i, want := range []uint32{spike(1, statename.ValueBase), spike(1, statename.ValueFrustum), spike(1, statename.ValueTip), b.Air()} {
			if got := at(top.Add(cube.Pos{0, -i, 0})); got != want {
				t.Errorf("piece %d is %s %v, want %v", i, b.Name(got), b.States(got), b.States(want))
			}
		}
		if got := at(other.Side(cube.FaceDown)); got != b.Air() {
			t.Error("a sulfur spike grew under dripstone")
		}
		put(standing.Side(cube.FaceDown), stone)
		put(standing, spike(0, statename.ValueTip))
	})
	falls.unheld = true
	tk.run(func(r *world.Region) {
		tk.QueuedTick(r, top, spike(1, statename.ValueBase))
		tk.QueuedTick(r, standing, spike(0, statename.ValueTip))
	})
	if len(falls.fell) != 1 || falls.fell[0] != top || len(falls.broke) != 1 || falls.broke[0] != standing {
		t.Errorf("fell %v and broke %v, want %v and %v", falls.fell, falls.broke, top, standing)
	}
}
