package liquid_test

import (
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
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
	edge := liq.Settle(mcdb.Overworld, mcdb.ChunkPos{2, -3}, col, nil)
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
	col.Chunk.Compact() // as a saved or generated chunk's palettes are
	saved := col.ScheduledBlocks
	var edge []chunk.ScheduledBlockUpdate
	b.ReportAllocs()
	for b.Loop() {
		col.ScheduledBlocks = saved[:len(saved):len(saved)]
		edge = liq.Settle(mcdb.Overworld, mcdb.ChunkPos{2, -3}, col, edge[:0])
	}
}

// settleWorld returns liquids and a flat world with the chunks within 2 of (0, 0) loaded,
// and a function running fn on the region of chunk (0, 0).
func settleWorld(tb testing.TB) (*liquid.Liquids, func(fn func(*world.Region))) {
	tb.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		tb.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		tb.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		tb.Fatal(err)
	}
	liq := liquid.New(reg.Blocks)
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator, conf.Ticker = db, reg.Blocks, reg.Biomes, flat, liq
	d, err := world.New(conf)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = d.Close() })
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	tb.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		tb.Fatal("zone never loaded")
	}
	return liq, func(fn func(*world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
}

// edgeWater returns water on every side block of chunk (cx, cz) at y, as Settle returns it.
func edgeWater(water uint32, cx, cz, y int) []chunk.ScheduledBlockUpdate {
	var edge []chunk.ScheduledBlockUpdate
	for x := range 16 {
		for z := range 16 {
			if x == 0 || x == 15 || z == 0 || z == 15 {
				edge = append(edge, chunk.ScheduledBlockUpdate{Pos: cube.Pos{cx<<4 | x, y, cz<<4 | z}, Block: water, Tick: 5})
			}
		}
	}
	return edge
}

// TestSettleEdges checks that edge water whose next chunk is not loaded waits, in order,
// and edge water beside loaded open air gets its tick.
func TestSettleEdges(t *testing.T) {
	liq, run := settleWorld(t)
	water, _ := liq.Block(liquid.Water, 0)
	run(func(r *world.Region) {
		far := edgeWater(water, 1000, 1000, -60)
		want := slices.Clone(far)
		if got := liq.SettleEdges(r, far); !slices.Equal(got, want) {
			t.Errorf("far chunk: %d of %d waiting, want all in order", len(got), len(want))
		}
		// Find a loaded chunk whose east neighbour is not loaded: its east side waits,
		// its west side (open air in the next chunk) is queued.
		cx := 0
		for r.ChunkLoaded(mcdb.ChunkPos{int32(cx + 1), 0}) {
			cx++
		}
		if !r.ChunkLoaded(mcdb.ChunkPos{int32(cx - 1), 0}) {
			t.Skip("no loaded west neighbour")
		}
		edge := edgeWater(water, cx, 0, -60)
		got := liq.SettleEdges(r, edge)
		if p := (cube.Pos{cx<<4 | 15, -60, 5}); !slices.ContainsFunc(got, func(u chunk.ScheduledBlockUpdate) bool { return u.Pos == p }) {
			t.Errorf("east side water at %v beside an unloaded chunk does not wait", p)
		}
		for _, u := range got {
			if u.Pos[0]&15 == 0 && u.Pos[2]&15 != 0 && u.Pos[2]&15 != 15 {
				t.Errorf("%v waits, but its west chunk is loaded", u.Pos)
			}
		}
		if p := (cube.Pos{cx << 4, -60, 5}); !r.HasScheduledTick(p, water) {
			t.Errorf("west side water at %v not queued", p)
		}
	})
}

// BenchmarkSettleEdgesUnloaded asks about the edge of a sea chunk whose neighbours are
// not loaded, as a chunk on the edge of the loaded area does every tick.
func BenchmarkSettleEdgesUnloaded(b *testing.B) {
	liq, run := settleWorld(b)
	water, _ := liq.Block(liquid.Water, 0)
	var edge []chunk.ScheduledBlockUpdate
	for y := 31; y <= 62; y++ {
		edge = append(edge, edgeWater(water, 1000, 1000, y)...)
	}
	run(func(r *world.Region) {
		b.ReportAllocs()
		for b.Loop() {
			edge = liq.SettleEdges(r, edge)
		}
	})
}

// BenchmarkSettleEdgesLoaded asks about the edge of a chunk whose four neighbours are
// loaded and closed (water against dirt): every side read finds its chunk.
func BenchmarkSettleEdgesLoaded(b *testing.B) {
	liq, run := settleWorld(b)
	water, _ := liq.Block(liquid.Water, 0)
	base := make([]chunk.ScheduledBlockUpdate, 0, 16*60)
	for range 16 {
		base = append(base, edgeWater(water, 0, 0, -62)...)
	}
	edge := make([]chunk.ScheduledBlockUpdate, len(base))
	run(func(r *world.Region) {
		b.ReportAllocs()
		for b.Loop() {
			copy(edge, base)
			if left := liq.SettleEdges(r, edge); len(left) != 0 {
				b.Fatalf("%d edge blocks wait, want none", len(left))
			}
		}
	})
}

// BenchmarkTickSource runs the queued tick of a settled water source in the middle of a
// pool, what every source a loaded chunk settles costs.
func BenchmarkTickSource(b *testing.B) {
	liq, run := settleWorld(b)
	run(func(r *world.Region) {
		water, ok := liq.Block(liquid.Water, 0)
		if !ok {
			b.Error("no water")
			return
		}
		const y = 10
		for x := 2; x < 11; x++ {
			for z := 2; z < 11; z++ {
				r.SetBlock(cube.Pos{x, y - 1, z}, 0, water)
				r.SetBlock(cube.Pos{x, y, z}, 0, water)
			}
		}
		pos := cube.Pos{6, y, 6}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			liq.QueuedTick(r, pos, water)
		}
		b.StopTimer()
	})
}
