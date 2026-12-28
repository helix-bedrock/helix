package world

import (
	"testing"
	"time"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// ticksLeft is how many ticks from now the only tick waiting at pos runs.
func ticksLeft(t *testing.T, r *Region, pos cube.Pos) int32 {
	t.Helper()
	left := r.AppendTickDelays(nil, pos)
	if len(left) != 1 {
		t.Fatalf("%d ticks wait at %v, want 1", len(left), pos)
	}
	return left[0]
}

// TestRegionRunsEveryTickOnce sets the world's clock a little back or ahead between a region's
// ticks, as a tick that starts late makes it look: the region must neither run a tick twice nor
// leave one out. Set far off, the region jumps to it, and a waiting block tick still runs as
// many region ticks later as it was asked for. The clock stands between two looks: a tick the
// machine starts late would otherwise count as set off by that much more.
func TestRegionRunsEveryTickOnce(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDimWith(t, reg, t.TempDir(), func(c *Config) { c.Ticker = &testTicker{air: reg.Blocks.Air()} })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	held := d.KeepLoaded(Box(-16, -16, 31, 31), true)
	defer held.Release()
	waitFor(t, "the chunks", func() bool { return loadedChunks(d) == 9 })
	stone, _ := reg.Blocks.Block(blockname.Stone)
	at, origin := cube.Pos{1, -55, 1}, mcdb.ChunkPos{}
	// slips are how far the clock is set from the region's tick after each of its ticks.
	slips := []int64{0, -1, 1, 0, 3, -3, 2, -2, 1000, 0, -1, 1, -500, 0, -1, 4, 0}
	const delay = 100
	done := make(chan struct{})
	n := 0
	var tick int64
	var ticks uint64
	var look func(r *Region)
	look = func(r *Region) {
		if n == 0 {
			r.SetBlock(at, 0, stone)
			r.ScheduleTick(at, stone, delay, 0)
		} else {
			slip := slips[n-1]
			if r.ticks != ticks+1 {
				t.Errorf("look %d: %d region ticks since the last", n, r.ticks-ticks)
			}
			if left := ticksLeft(t, r, at); left != delay-int32(n) {
				t.Errorf("look %d, clock set by %d: the tick runs in %d, want %d", n, slip, left, delay-int32(n))
			}
			if took := r.CurrentTick() - tick; slip > -100 && slip < 100 && took != 1 {
				t.Errorf("look %d, clock set by %d: the region went on by %d ticks, want 1", n, slip, took)
			} else if (slip <= -100 || slip >= 100) && took != slip {
				t.Errorf("look %d, clock set by %d: the region went on by %d ticks", n, slip, took)
			}
		}
		if n == len(slips) {
			close(done)
			return
		}
		tick, ticks = r.CurrentTick(), r.ticks
		d.sched.clock.Store(&tickClock{tick: tick + slips[n], start: time.Now(), length: time.Hour})
		n++
		d.RunAt(origin, look)
	}
	d.RunAt(origin, look)
	select {
	case <-done:
	case <-time.After(testwait.Limit):
		t.Fatal("the looks never ended")
	}
}

// TestMergeKeepsTickDelays merges two regions that are at different world ticks: the ticks
// waiting in the one taken in keep how long they have left.
func TestMergeKeepsTickDelays(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	near, far := mcdb.ChunkPos{}, mcdb.ChunkPos{400, 400}
	for _, pos := range []mcdb.ChunkPos{near, far} {
		held := d.KeepLoaded(Chunks(pos), false)
		defer held.Release()
	}
	waitFor(t, "two regions", func() bool { return len(d.Regions()) == 2 && loadedChunks(d) == 2 })
	stone, _ := reg.Blocks.Block(blockname.Stone)
	at := cube.Pos{int(far[0])<<4 + 1, -55, int(far[1])<<4 + 1}
	runAt(t, d, far, func(r *Region) {
		r.SetBlock(at, 0, stone)
		r.ScheduleTick(at, stone, 40, 0)
	})
	d.mu.Lock()
	defer d.mu.Unlock()
	for d.ticking > 0 {
		d.mu.Unlock()
		time.Sleep(time.Millisecond)
		d.mu.Lock()
	}
	dst, src := d.sections[d.sectionOf(near)], d.sections[d.sectionOf(far)]
	q := &src.chunks[far].ticks
	typ := src.blockType(stone)
	before, _ := q.earliest(at, typ)
	left := before - src.simTick
	src.shiftTicks(3)
	src.simTick += 3
	d.absorb(dst, src)
	after, ok := dst.chunks[far].ticks.earliest(at, typ)
	if got := after - dst.simTick; !ok || got != left {
		t.Errorf("the tick has %d ticks left after the merge, want %d", got, left)
	}
}
