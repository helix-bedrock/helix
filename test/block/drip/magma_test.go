package drip_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// recordFalls notes what the icicle melting asks of the player side.
type recordFalls struct {
	fell, broke []cube.Pos
	// unheld is set where no block holds a piece.
	unheld bool
	// weak are the block states that hold nothing.
	weak map[uint32]bool
}

func (f *recordFalls) Supports(b uint32, _ cube.Face) bool { return !f.unheld && !f.weak[b] }
func (f *recordFalls) FallStalactite(_ *world.Region, pos cube.Pos, _ uint32, _ float32) bool {
	f.fell = append(f.fell, pos)
	return true
}
func (f *recordFalls) Break(_ *world.Region, pos cube.Pos, _ uint32) { f.broke = append(f.broke, pos) }

// TestMagmaMelts checks magma melting the block on it: a neighbour that may melt wakes the
// magma and water right above does not; ice melts into water, a snow layer loses a layer
// and its last layer goes, a hanging icicle tip falls and a root piece stays.
func TestMagmaMelts(t *testing.T) {
	b, tk, falls := testWorld(t)
	magma, _ := b.Block(blockname.Magma)
	ice, _ := b.Block(blockname.Ice)
	water, _ := b.Block(blockname.Water)
	snow := func(h int32) uint32 {
		id, ok := b.StateID(blockname.SnowLayer, map[string]any{statename.Height: h, "covered_bit": uint8(0)})
		if !ok {
			t.Fatal("no snow layer state")
		}
		return id
	}
	icicle := func(hanging, attached uint8) uint32 {
		id, ok := b.StateID(blockname.Icicle, map[string]any{statename.Hanging: hanging, statename.DripstoneThickness: statename.ValueTip, statename.AttachedBit: attached})
		if !ok {
			t.Fatal("no icicle state")
		}
		return id
	}
	const y = -59
	var fail string
	tk.run(func(r *world.Region) {
		put, at := putAt(r), blockAt(r)
		// melt ticks the magma at pos until the block above changes.
		melt := func(pos cube.Pos) uint32 {
			before := at(pos.Side(cube.FaceUp))
			for range 400 {
				tk.TickMagma(r, pos, magma)
				if now := at(pos.Side(cube.FaceUp)); now != before {
					return now
				}
			}
			return before
		}

		p := cube.Pos{2, y, 2}
		put(p, magma)
		put(p.Side(cube.FaceUp), water)
		if r.HasScheduledTick(p, magma) {
			fail = "water above woke the magma"
			return
		}
		put(p.Side(cube.FaceUp), ice)
		if !r.HasScheduledTick(p, magma) {
			fail = "ice above did not wake the magma"
			return
		}
		if got := melt(p); got != water {
			fail = "ice did not melt into water"
			return
		}

		p = cube.Pos{5, y, 5}
		put(p, magma)
		put(p.Side(cube.FaceUp), snow(2))
		if got := melt(p); got != snow(1) {
			fail = "snow did not lose a layer"
			return
		}
		put(p.Side(cube.FaceUp), snow(0))
		if got := melt(p); got != b.Air() {
			fail = "the last snow layer stayed"
			return
		}

		p = cube.Pos{8, y, 8}
		put(p, magma)
		put(p.Side(cube.FaceUp), icicle(0, 1))
		for range 400 {
			tk.TickMagma(r, p, magma)
		}
		if len(falls.fell)+len(falls.broke) != 0 {
			fail = "a root icicle melted"
			return
		}
		put(p.Side(cube.FaceUp), icicle(1, 0))
		for i := 0; i < 400 && len(falls.fell) == 0; i++ {
			tk.TickMagma(r, p, magma)
		}
		if len(falls.fell) == 0 || falls.fell[0] != p.Side(cube.FaceUp) {
			fail = "a hanging icicle tip did not fall"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
