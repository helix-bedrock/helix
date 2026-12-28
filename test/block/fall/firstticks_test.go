package fall_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// spring is a generator that hangs gravel in the air of every chunk, with water beside it whose tick
// it queues, as generation does where an aquifer opens into a cave.
type spring struct {
	world.Generator
	water, gravel uint32
}

// springAt is where a spring puts its water in a chunk; the gravel hangs over the block east of it.
func springAt(pos mcdb.ChunkPos) cube.Pos {
	return cube.Pos{int(pos[0])*16 + 8, 0, int(pos[1])*16 + 8}
}

func (g spring) GenerateColumn(pos mcdb.ChunkPos, col *chunk.Column) error {
	at := springAt(pos)
	over := at.Add(cube.Pos{1, 1})
	col.Chunk.SetBlock(uint8(at[0]&15), int16(at[1]), uint8(at[2]&15), 0, g.water)         //nolint:gosec // in range
	col.Chunk.SetBlock(uint8(over[0]&15), int16(over[1]), uint8(over[2]&15), 0, g.gravel) //nolint:gosec // in range
	col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: at, Block: g.water, Tick: 1})
	return nil
}

// flow is a ticker whose water runs one block east at each tick, or back when it is there.
type flow struct {
	regiontest.TickLog
	water, air uint32
}

func (f *flow) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	f.TickLog.QueuedTick(r, pos, block)
	next, to := pos.Side(cube.FaceEast), f.water
	if b, _ := r.Block(next, 0); b == f.water {
		to = f.air
	}
	if r.SetBlock(next, 0, to) {
		r.UpdateNeighbours(next)
	}
}

// TestGeneratedWaterLeavesGravelUp checks gravel stays up as water that generation set going runs
// under it, and falls when the same water runs later.
func TestGeneratedWaterLeavesGravelUp(t *testing.T) {
	reg := regtest.Vanilla(t)
	table, err := fall.New(reg.Blocks, nil)
	if err != nil {
		t.Fatal(err)
	}
	water, _ := reg.Blocks.Block(blockname.Water)
	gravel, _ := reg.Blocks.Block(blockname.Gravel)
	fell := 0
	start := func(*world.Region, cube.Pos, uint32) bool { fell++; return false }
	fl := &flow{water: water, air: reg.Blocks.Air()}
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) {
		c.Generator = spring{c.Generator, water, gravel}
		c.Ticker = fall.NewTicker(table, start, nil, fl)
	})
	pos := mcdb.ChunkPos{}
	// A block ticks once the chunks around it are loaded.
	area := make([]mcdb.ChunkPos, 0, 9)
	for x := range int32(3) {
		for z := range int32(3) {
			area = append(area, mcdb.ChunkPos{pos[0] + x - 1, pos[1] + z - 1})
		}
	}
	ticket := d.KeepLoaded(world.Chunks(area...), true)
	defer ticket.Release()
	falls := func() (n int) {
		regiontest.Run(d, pos, func(*world.Region) { n = fell })
		return n
	}
	regiontest.Poll(t, "the generated water to run", func() bool { return len(fl.Queued()) > 0 })
	regiontest.WaitTicks(t, d, pos, 20)
	if n := falls(); n != 0 {
		t.Fatalf("gravel started to fall %d times from generated water, want never", n)
	}
	regiontest.Run(d, pos, func(r *world.Region) { r.ScheduleTick(springAt(pos), water, 1, 0) })
	regiontest.Poll(t, "the gravel to fall", func() bool { return falls() > 0 })
}
