package world

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
)

// testTicker records the ticks it is given; every block but air takes
// random ticks.
type testTicker struct {
	air uint32
	mu  sync.Mutex
	// tried counts the layer 0 blocks asked about for a random tick.
	tried  int
	queued []cube.Pos
	random []cube.Pos
}

func (tt *testTicker) RandomTicks(block uint32, layer uint8) bool {
	if layer == 0 {
		tt.mu.Lock()
		tt.tried++
		tt.mu.Unlock()
	}
	return block != tt.air
}

func (tt *testTicker) RandomTick(_ *Region, pos cube.Pos, _ uint32, _ uint8) {
	tt.mu.Lock()
	tt.random = append(tt.random, pos)
	tt.mu.Unlock()
}

func (tt *testTicker) QueuedTick(_ *Region, pos cube.Pos, _ uint32) {
	tt.mu.Lock()
	tt.queued = append(tt.queued, pos)
	tt.mu.Unlock()
}

func (*testTicker) Placed(*Region, cube.Pos, uint32, uint8) {}

func (*testTicker) NeighbourChanged(*Region, cube.Pos, cube.Pos, uint32, uint8) {}

func (tt *testTicker) queuedTicks() []cube.Pos {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	return append([]cube.Pos(nil), tt.queued...)
}

func TestTickQueueOrder(t *testing.T) {
	var q tickQueue
	q.push(cube.Pos{1}, 0, 0, 5, 0)
	q.push(cube.Pos{2}, 0, 0, 3, 1)
	q.push(cube.Pos{3}, 0, 0, 3, -1)
	q.push(cube.Pos{4}, 0, 0, 5, 0)
	q.push(cube.Pos{5}, 0, 0, 3, 1)
	var got []int
	for len(q.ticks) > 0 {
		got = append(got, q.pop().pos[0])
	}
	want := []int{3, 2, 5, 1, 4}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

// TestBlockTicks checks queued ticks (order, the block check, the cap of
// 100 a tick), random ticks (BDS's count) and that queues are saved.
func TestBlockTicks(t *testing.T) {
	reg := vanillaRegistry(t)
	dir := t.TempDir()
	tt := &testTicker{air: reg.Blocks.Air()}
	d, db := openDimWith(t, reg, dir, func(c *Config) { c.Ticker = tt })
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	stone, _ := reg.Blocks.Block(blockname.Stone)
	dirt, _ := reg.Blocks.Block(blockname.Dirt)
	a, b := cube.Pos{1, -55, 1}, cube.Pos{2, -55, 2}
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		r.SetBlock(a, 0, stone)
		r.SetBlock(b, 0, stone)
		r.ScheduleTick(a, stone, 2, 0)
		r.ScheduleTick(b, stone, 2, -1)
		r.ScheduleTick(a, dirt, 1, 0) // another block: never runs
	})
	waitFor(t, "the queued ticks", func() bool { return len(tt.queuedTicks()) >= 2 })
	time.Sleep(3 * TickDuration)
	if got := tt.queuedTicks(); len(got) != 2 || got[0] != b || got[1] != a {
		t.Fatalf("queued ticks %v, want %v then %v", got, b, a)
	}

	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		c := r.chunks[mcdb.ChunkPos{}]
		for i := range 150 {
			c.ticks.push(cube.Pos{i % 16, -40, i / 16}, stone, r.blockType(stone), c.ticks.clock, 0)
		}
		r.runQueue(c, &c.ticks, c.ticks.clock+1)
		if len(c.ticks.ticks) != 50 {
			t.Errorf("%d ticks left after one run, want 50", len(c.ticks.ticks))
		}
		c.ticks = tickQueue{clock: c.ticks.clock}

		// A block asking every tick for a tick 30 ticks away, as lava told of a change every
		// tick does, ticks every tick once the first 30 have passed, as in BDS (helix#31).
		tt.mu.Lock()
		tt.queued = nil
		tt.mu.Unlock()
		lava := cube.Pos{3, r.d.r[0], 3}
		floor, _ := r.Block(lava, 0)
		for range 60 {
			r.ScheduleTick(lava, floor, 30, 0)
			r.runQueue(c, &c.ticks, c.ticks.clock+1)
		}
		tt.mu.Lock()
		if n := len(tt.queued); n != 31 {
			t.Errorf("%d ticks ran from the first delay on, want 31", n)
		}
		tt.mu.Unlock()
		c.ticks = tickQueue{clock: c.ticks.clock}

		// The flat world has blocks in its bottom sub chunk only: BDS
		// rounds 1 * 2.5 down to 2 random ticks, times the speed 3.
		tt.mu.Lock()
		tt.random, tt.tried = nil, 0
		tt.mu.Unlock()
		r.randomTicks(c, 3)
		tt.mu.Lock()
		got, tried := append([]cube.Pos(nil), tt.random...), tt.tried
		tt.mu.Unlock()
		if tried != 6 {
			t.Errorf("%d random tick positions at speed 3, want 6", tried)
		}
		for _, p := range got {
			if p[0] < 0 || p[0] > 15 || p[2] < 0 || p[2] > 15 || p[1] < -64 || p[1] > -49 {
				t.Errorf("random tick at %v, outside the bottom sub chunk", p)
			}
		}
		r.ScheduleTick(a, stone, 100000, 0)
	})
	v.Close()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	d, db = openDimWith(t, reg, dir, func(c *Config) { c.Ticker = tt })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		if !r.HasScheduledTick(a, stone) {
			t.Error("the scheduled tick was not saved")
		}
	})
}

func TestTickQueueRebase(t *testing.T) {
	var q tickQueue
	q.load([]chunk.ScheduledBlockUpdate{{Pos: cube.Pos{1, 2, 3}, Block: 7, Tick: 10020}}, 10000, func(b uint32) uint32 { return b }, func(cube.Pos, uint32) bool { return true })
	q.rebase(20000)
	if q.clock != 10000 || q.ticks[0].time != 10020 {
		t.Errorf("a clock behind the world moved: %d, %d", q.clock, q.ticks[0].time)
	}
	q.rebase(500)
	if q.clock != 500 || q.ticks[0].time != 520 {
		t.Errorf("after the world tick went back: clock %d, tick at %d, want 500 and 520", q.clock, q.ticks[0].time)
	}
}

// TestTickQueueMerge checks a queue keeps one entry per position and type that runs at every
// distinct time asked for, as BDS runs every tick asked for (helix#31), and that asking again
// and again never grows it past maxPendingTicks times.
func TestTickQueueMerge(t *testing.T) {
	var q tickQueue
	for i := range 1000 {
		q.push(cube.Pos{1, 2, 3}, 7, 7, int64(14-i%5), 0)
	}
	q.push(cube.Pos{1, 2, 3}, 8, 9, 12, 0)
	if len(q.ticks) != 2 || len(q.index) != 2 {
		t.Fatalf("%d ticks, %d keys, want 2", len(q.ticks), len(q.index))
	}
	if got := q.save(); len(got) != 6 {
		t.Errorf("saved %d ticks, want 6", len(got))
	}
	var times []int64
	for len(q.ticks) > 0 {
		at := q.ticks[0].time
		if n := q.next(); n.typ == 7 {
			times = append(times, at)
		}
	}
	if !slices.Equal(times, []int64{10, 11, 12, 13, 14}) {
		t.Errorf("type 7 ticks ran at %v, want 10 to 14", times)
	}
	for i := range 1000 {
		q.push(cube.Pos{1, 2, 3}, 7, 7, int64(i), 0)
	}
	if got := len(q.pending[q.ticks[0].slot]); got != maxPendingTicks {
		t.Errorf("%d times waiting, want %d", got, maxPendingTicks)
	}
	if p := q.pending[q.ticks[0].slot]; p[len(p)-1] != 999 {
		t.Errorf("last time waiting %d, want 999", p[len(p)-1])
	}
}

// chainTicker sets off a chain of neighbour updates that never ends by itself: each told block
// tells its own neighbours again, as a plugin's block behaviour could.
type chainTicker struct {
	*testTicker
	told, max, deepest int
}

func (c *chainTicker) NeighbourChanged(r *Region, pos, _ cube.Pos, _ uint32, layer uint8) {
	if layer != 0 || c.told >= c.max {
		return
	}
	c.told++
	c.deepest = max(c.deepest, r.updateDepth)
	r.UpdateNeighbours(pos)
}

// TestUpdateNeighboursDeepChain checks a chain far deeper than any vanilla one never nests past
// maxUpdateDepth, runs to its end and leaves nothing waiting.
func TestUpdateNeighboursDeepChain(t *testing.T) {
	reg := vanillaRegistry(t)
	c := &chainTicker{testTicker: &testTicker{air: reg.Blocks.Air()}, max: 50 * maxUpdateDepth}
	d, db := openDimWith(t, reg, t.TempDir(), func(conf *Config) { conf.Ticker = c })
	defer func() { _ = d.Close(); _ = db.Close() }()
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		r.UpdateNeighbours(cube.Pos{8, -62, 8})
		if c.told != c.max || c.deepest > maxUpdateDepth || r.updateDepth != 0 || len(r.deferred) != 0 {
			t.Errorf("told %d of %d, deepest %d, depth %d, %d waiting", c.told, c.max, c.deepest, r.updateDepth, len(r.deferred))
		}
	})
}

// TestTickNeighboursLoaded checks the 3 by 3 mask runQueue reads once against
// neighboursLoaded, for every block column of a chunk and every set of loaded neighbours.
func TestTickNeighboursLoaded(t *testing.T) {
	c := mcdb.ChunkPos{-2, 3}
	for mask := range uint16(1 << 9) {
		r := &Region{chunks: map[mcdb.ChunkPos]*Chunk{}}
		for i := range int32(9) {
			if mask&(1<<i) != 0 {
				r.chunks[mcdb.ChunkPos{c[0] + i%3 - 1, c[1] + i/3 - 1}] = &Chunk{}
			}
		}
		around := r.loadedAround(c)
		if around != mask {
			t.Fatalf("loadedAround = %09b, want %09b", around, mask)
		}
		for x := range 16 {
			for z := range 16 {
				pos := cube.Pos{int(c[0])<<4 | x, 5, int(c[1])<<4 | z}
				if got, want := tickNeighboursLoaded(around, c, pos), r.neighboursLoaded(pos, tickNeighbourhood); got != want {
					t.Fatalf("mask %09b at %v: %v, want %v", mask, pos, got, want)
				}
			}
		}
	}
}

// BenchmarkTickNeighboursLoaded checks a chunk's worth of due ticks against the loaded
// chunks around them, as runQueue does for its 100 ticks a tick.
func BenchmarkTickNeighboursLoaded(b *testing.B) {
	r := &Region{chunks: map[mcdb.ChunkPos]*Chunk{}}
	for x := int32(-5); x <= 5; x++ {
		for z := int32(-5); z <= 5; z++ {
			r.chunks[mcdb.ChunkPos{x, z}] = &Chunk{}
		}
	}
	c := mcdb.ChunkPos{1, 1}
	b.Run("each", func(b *testing.B) {
		for b.Loop() {
			for i := range 100 {
				r.neighboursLoaded(cube.Pos{16 + i%16, 5, 16 + i/7%16}, tickNeighbourhood)
			}
		}
	})
	b.Run("mask", func(b *testing.B) {
		for b.Loop() {
			around := r.loadedAround(c)
			for i := range 100 {
				tickNeighboursLoaded(around, c, cube.Pos{16 + i%16, 5, 16 + i/7%16})
			}
		}
	})
}
