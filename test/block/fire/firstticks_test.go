package fire_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// lavaLake is a generator that puts lava among planks in every chunk and queues its tick, as
// generation does for the lava lakes of caves.
type lavaLake struct {
	world.Generator
	lava, planks uint32
}

// lavaPlace is where a lavaLake puts its lava in a chunk.
func lavaPlace(pos mcdb.ChunkPos) cube.Pos {
	return cube.Pos{int(pos[0])*16 + 8, 0, int(pos[1])*16 + 8}
}

func (l lavaLake) GenerateColumn(pos mcdb.ChunkPos, col *chunk.Column) error {
	at := lavaPlace(pos)
	for _, side := range []cube.Pos{{-1, 0}, {1, 0}, {0, 0, -1}, {0, 0, 1}} {
		p := at.Add(side)
		col.Chunk.SetBlock(uint8(p[0]&15), int16(p[1]), uint8(p[2]&15), 0, l.planks) //nolint:gosec // in range
	}
	col.Chunk.SetBlock(uint8(at[0]&15), int16(at[1]), uint8(at[2]&15), 0, l.lava) //nolint:gosec // in range
	col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: at, Block: l.lava, Tick: 1})
	return nil
}

// TestGeneratedLavaLightsNothing checks the tick generation queued for lava lights no fire, and a
// later one does.
func TestGeneratedLavaLightsNothing(t *testing.T) {
	reg := regtest.Vanilla(t)
	support, err := attach.New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	lava, _ := reg.Blocks.Block(blockname.Lava)
	planks, _ := reg.Blocks.Block(blockname.OakPlanks)
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) {
		c.Generator = lavaLake{c.Generator, lava, planks}
		c.Ticker = fire.NewTicker(reg, support, fire.Rules{DoFireTick: true}, nil, &regiontest.TickLog{})
	})
	d.SetRandomTickSpeed(0)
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
	at := lavaPlace(pos)
	fires := func() (n int) {
		regiontest.Run(d, pos, func(r *world.Region) {
			for x := -2; x <= 2; x++ {
				for y := -2; y <= 2; y++ {
					for z := -2; z <= 2; z++ {
						if b, _ := r.Block(at.Add(cube.Pos{x, y, z}), 0); reg.Blocks.Name(b) == blockname.Fire {
							n++
						}
					}
				}
			}
		})
		return n
	}
	first := true
	regiontest.Poll(t, "the first ticks to end", func() bool {
		regiontest.Run(d, pos, func(r *world.Region) {
			ticked, _ := r.ChunkTicked(pos)
			first = !ticked || r.InFirstTicks(at)
		})
		if n := fires(); n != 0 {
			t.Fatalf("%d fires from the generated tick, want none", n)
		}
		return !first
	})
	regiontest.Poll(t, "a later tick to light a fire", func() bool {
		regiontest.Run(d, pos, func(r *world.Region) { r.ScheduleTick(at, lava, 1, 0) })
		return fires() > 0
	})
}
