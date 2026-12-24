package world_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// placedLog notes every block put down.
type placedLog struct {
	regiontest.TickLog
	placed []uint32 // on the region only
}

// Placed notes the block.
func (l *placedLog) Placed(_ *world.Region, _ cube.Pos, block uint32, _ uint8) {
	l.placed = append(l.placed, block)
}

// TestSetStateIsNoPlacement puts frosted ice down and cracks it a stage: only the first is a block
// put down, so the ice asks for one tick and not for another with every stage.
func TestSetStateIsNoPlacement(t *testing.T) {
	reg := regtest.Vanilla(t)
	ticker := &placedLog{}
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker = ticker })
	hold := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true)
	defer hold.Release()
	pos := cube.Pos{8, 0, 8}
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
		_, ok := r.Block(pos, 0)
		return ok
	})
	ice, _ := reg.Blocks.Block(blockname.FrostedIce)
	cracked, ok := reg.Blocks.StateID(blockname.FrostedIce, map[string]any{statename.Age: int32(1)})
	if !ok {
		t.Fatal("no cracked frosted ice")
	}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		r.SetBlock(pos, 0, ice)
		if !r.SetState(pos, cracked) {
			t.Error("the state was not set")
		}
		if now, _ := r.Block(pos, 0); now != cracked {
			t.Errorf("block %d after SetState, want %d", now, cracked)
		}
		if want := []uint32{ice}; !slices.Equal(ticker.placed, want) {
			t.Errorf("put down %v, want %v", ticker.placed, want)
		}
	})
}
