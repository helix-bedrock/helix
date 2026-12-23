package world_test

import (
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

func TestAreas(t *testing.T) {
	if n := len(slices.Collect(world.Box(0, 0, 31, 31))); n != 4 {
		t.Errorf("Box: %d chunks, want 4", n)
	}
	if n := len(slices.Collect(world.Chunks(mcdb.ChunkPos{}, mcdb.ChunkPos{1, 0}))); n != 2 {
		t.Errorf("Chunks: %d chunks, want 2", n)
	}
	// The 3 by 3 around the origin but the chunks whose nearest block is
	// 16 blocks away on one axis and at least 1 on the other.
	got := slices.Collect(world.Radius(0, 0, 16))
	if len(got) != 6 || slices.Contains(got, mcdb.ChunkPos{1, -1}) {
		t.Errorf("Radius: %v", got)
	}
}

// TestTickets checks that tickets load their chunks without a player, that
// only a ticking ticket ticks them, and that releasing unloads them.
func TestTickets(t *testing.T) {
	reg := regtest.Vanilla(t)
	tt := &regiontest.TickLog{}
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker = tt })

	ticking := d.KeepLoaded(world.Box(0, 0, 31, 31), true)
	frozen := d.KeepLoaded(world.Box(160, 160, 191, 191), false)
	regiontest.Poll(t, "the tickets' chunks", func() bool { return regiontest.LoadedChunks(d) == 8 })

	stone, _ := reg.Blocks.Block(blockname.Stone)
	// Both in the middle of their ticket, so the chunks within 8 blocks
	// are loaded.
	a, b := cube.Pos{16, -55, 16}, cube.Pos{176, -55, 176}
	regiontest.Run(d, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		r.SetBlock(a, 0, stone)
		r.ScheduleTick(a, stone, 1, 0)
	})
	regiontest.Run(d, mcdb.ChunkPos{10, 10}, func(r *world.Region) {
		r.SetBlock(b, 0, stone)
		r.ScheduleTick(b, stone, 1, 0)
	})
	regiontest.Poll(t, "the ticking ticket's tick", func() bool { return slices.Contains(tt.Queued(), a) })
	time.Sleep(3 * world.TickDuration)
	if slices.Contains(tt.Queued(), b) {
		t.Error("a frozen ticket's chunk ticked")
	}

	ticking.Release()
	ticking.Release()
	regiontest.Poll(t, "the ticking ticket's chunks to unload", func() bool { return regiontest.LoadedChunks(d) == 4 })
	frozen.Release()
	regiontest.Poll(t, "every chunk to unload", func() bool { return regiontest.LoadedChunks(d) == 0 })
}
