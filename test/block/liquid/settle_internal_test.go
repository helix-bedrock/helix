package liquid_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSettleMixedMatchesBlocks checks that SettleSub's read-once path queues and keeps
// the same ticks, in the same order, as SettleBlock reading block by block, on random
// sub chunks of water, lava, air, stone, glass and waterlogged blocks on both layers.
func TestSettleMixedMatchesBlocks(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	l := liquid.New(reg.Blocks)
	water, _ := l.Block(liquid.Water, 0)
	flow, _ := l.Block(liquid.Water, 3)
	lava, _ := l.Block(liquid.Lava, 0)
	states := make([]uint32, 0, 2)
	for _, name := range []string{"minecraft:stone", "minecraft:glass"} {
		id, ok := reg.Blocks.StateID(name, nil)
		if !ok {
			t.Fatalf("no %s", name)
		}
		states = append(states, id)
	}
	air := reg.Blocks.Air()
	first := append([]uint32{air, water, flow, lava}, states...)
	second := []uint32{air, air, air, water}
	r, _ := mcdb.Overworld.Range()
	rng := rand.New(rand.NewPCG(1, 2))
	for round := range 20 {
		c := chunk.New(reg.Blocks, r)
		for x := range uint8(16) {
			for z := range uint8(16) {
				for y := int16(r[0]); y < int16(r[0])+48; y++ {
					c.SetBlock(x, y, z, 0, first[rng.IntN(len(first))])
					if b := second[rng.IntN(len(second))]; b != air {
						c.SetBlock(x, y, z, 1, b)
					}
				}
			}
		}
		if round%2 == 1 {
			c.Compact()
		}
		pos := mcdb.ChunkPos{-3, 5}
		col := &chunk.Column{Chunk: c, Tick: 100}
		col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: cube.Pos{-48 + 3, r[0] + 20, 80 + 4}, Block: water})
		queued := liquid.QueuedTicks(mcdb.Overworld, pos, col)
		ref := &chunk.Column{Chunk: c, Tick: 100, ScheduledBlocks: slices.Clone(col.ScheduledBlocks)}
		var gotEdge, wantEdge []chunk.ScheduledBlockUpdate
		for i, sub := range c.Sub()[:3] {
			baseY := c.SubY(int16(i))
			gotEdge = l.SettleSub(pos, col, sub, baseY, &queued, gotEdge)
			for y := range uint8(16) {
				for x := range uint8(16) {
					for z := range uint8(16) {
						wantEdge = l.SettleBlock(pos, ref, sub, x, baseY+int16(y), z, &queued, wantEdge)
					}
				}
			}
		}
		if !slices.Equal(col.ScheduledBlocks, ref.ScheduledBlocks) {
			t.Fatalf("round %d: queued %d ticks, want %d (or a different order)", round, len(col.ScheduledBlocks), len(ref.ScheduledBlocks))
		}
		if !slices.Equal(gotEdge, wantEdge) {
			t.Fatalf("round %d: kept %d edge ticks, want %d (or a different order)", round, len(gotEdge), len(wantEdge))
		}
		if len(col.ScheduledBlocks) < 100 || len(gotEdge) < 50 {
			t.Fatalf("round %d: too little liquid moved to test: %d queued, %d edge", round, len(col.ScheduledBlocks), len(gotEdge))
		}
	}
}
