package liquid_test

import (
	"testing"

	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// settleColumn returns liquids and a column at chunk (2, -3) holding a sea: stone up to
// y 30, water above it to y 62 with an air pocket under the surface, and, when saved is
// set, a saved tick on every water block from y 31 to 41: 2,816, about as many as a
// chunk of generated terrain saves.
func settleColumn(tb testing.TB, saved bool) (*liquid.Liquids, *chunk.Column, uint32) {
	tb.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		tb.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		tb.Fatal(err)
	}
	liq := liquid.New(reg.Blocks)
	water, _ := liq.Block(liquid.Water, 0)
	stone, ok := reg.Blocks.StateID("minecraft:stone", nil)
	if !ok {
		tb.Fatal("no stone")
	}
	r, _ := mcdb.Overworld.Range()
	c := chunk.New(reg.Blocks, r)
	col := &chunk.Column{Chunk: c}
	for x := range uint8(16) {
		for z := range uint8(16) {
			for y := int16(r[0]); y <= 62; y++ {
				b := water
				if y <= 30 {
					b = stone
				}
				c.SetBlock(x, y, z, 0, b)
				if saved && y > 30 && y <= 41 {
					col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: cube.Pos{32 + int(x), int(y), -48 + int(z)}, Block: water})
				}
			}
		}
	}
	c.SetBlock(5, 50, 5, 0, reg.Blocks.Air())
	return liq, col, water
}

// TestSettleSkipsSavedTicks checks that Settle queues the water beside the air pocket but
// not a block whose saved tick already waits, and returns the water on the chunk's sides.
func TestSettleSkipsSavedTicks(t *testing.T) {
	liq, col, water := settleColumn(t, false)
	col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: cube.Pos{32 + 4, 50, -48 + 5}, Block: water})
	edge := liq.Settle(mcdb.ChunkPos{2, -3}, col, nil)
	queued := map[cube.Pos]int{}
	for _, u := range col.ScheduledBlocks {
		queued[u.Pos]++
	}
	for _, p := range []cube.Pos{{32 + 6, 50, -48 + 5}, {32 + 5, 51, -48 + 5}, {32 + 5, 50, -48 + 4}} {
		if queued[p] != 1 {
			t.Errorf("water at %v beside the pocket queued %d times, want 1", p, queued[p])
		}
	}
	if p := (cube.Pos{32 + 4, 50, -48 + 5}); queued[p] != 1 {
		t.Errorf("water with a saved tick queued %d times, want only the saved one", queued[p])
	}
	if len(edge) == 0 {
		t.Error("no water on the chunk's sides returned")
	}
}

// BenchmarkSettleSea settles a loaded sea chunk with a layer of saved ticks.
func BenchmarkSettleSea(b *testing.B) {
	liq, col, _ := settleColumn(b, true)
	saved := col.ScheduledBlocks
	var edge []chunk.ScheduledBlockUpdate
	b.ReportAllocs()
	for b.Loop() {
		col.ScheduledBlocks = saved[:len(saved):len(saved)]
		edge = liq.Settle(mcdb.ChunkPos{2, -3}, col, edge[:0])
	}
}
