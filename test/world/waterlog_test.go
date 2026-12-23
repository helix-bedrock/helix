package world_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestWaterlogging runs a real region: a block that can hold water keeps a source it
// is placed in, and gives it back when it breaks; another block does not, and flowing
// water is not kept.
func TestWaterlogging(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	water, _ := reg.Blocks.Block(blockname.Water)
	flowing, ok := reg.Blocks.StateID(blockname.Water, map[string]any{statename.LiquidDepth: int32(3)})
	if !ok {
		t.Fatal("no flowing water")
	}
	fence, _ := reg.Blocks.Block(blockname.OakFence)
	stone, _ := reg.Blocks.Block(blockname.Stone)
	if !reg.Blocks.Properties(fence).CanContainLiquid {
		t.Fatal("a fence should hold water")
	}
	air := reg.Blocks.Air()
	at, other := cube.Pos{4, 0, 4}, cube.Pos{5, 0, 4}

	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		r.SetBlock(at, 0, water)
		r.SetBlock(at, 0, fence)
		if b, _ := r.Block(at, 1); b != water {
			t.Errorf("fence in water holds %d", b)
		}
		r.SetBlock(at, 0, air)
		if b, _ := r.Block(at, 0); b != water {
			t.Errorf("broken fence leaves %d", b)
		}
		if b, _ := r.Block(at, 1); b != air {
			t.Errorf("broken fence's second layer holds %d", b)
		}
		r.SetBlock(at, 0, fence)
		r.SetBlock(at, 0, stone)
		if b, _ := r.Block(at, 1); b != air {
			t.Errorf("stone keeps water: %d", b)
		}
		r.SetBlock(other, 0, flowing)
		r.SetBlock(other, 0, fence)
		if b, _ := r.Block(other, 1); b != air {
			t.Errorf("fence keeps flowing water: %d", b)
		}
	})
}
