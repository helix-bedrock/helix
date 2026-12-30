package world_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// repeatingTicker asks again for every queued tick it is given, one tick later, the flood at
// floodPriority so that it runs before everything else due with it, and counts the ticks of
// the block at operator.
type repeatingTicker struct {
	regiontest.TickLog
	operator     cube.Pos
	operatorRuns atomic.Int64
	floodRuns    atomic.Int64
}

const (
	// floodPriority puts the flood's ticks before others due at the same time.
	floodPriority = -1
	// queueShare is how many due ticks BDS runs from one queue of a chunk a tick.
	queueShare = 100
)

func (k *repeatingTicker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if pos == k.operator {
		k.operatorRuns.Add(1)
		r.ScheduleTick(pos, block, 1, 0)
		return
	}
	k.floodRuns.Add(1)
	r.ScheduleTick(pos, block, 1, floodPriority)
}

// TestOperatorTicks floods a chunk with more queued ticks a tick than its queue runs, next to a
// repeating command block. In a world that gives operator blocks their ticks apart the
// command block runs every tick while the flood takes its usual share; without (as BDS) the
// flood, always earlier, starves it.
func TestOperatorTicks(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	stone, _ := blocks.Block(blockname.Stone)
	repeating, _ := blocks.Block(blockname.RepeatingCommandBlock)
	const (
		flood  = 2 * queueShare // more than one queue runs a tick
		passes = 40
	)
	for _, apart := range []uint64{uint64(attach.Operator), 0} {
		k := &repeatingTicker{operator: cube.Pos{15, 2, 15}}
		d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker, c.OperatorTicks = k, apart })
		hold := d.KeepLoaded(world.Box(-16, -16, 32, 32), true) // ticks run with their neighbours loaded
		regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
			_, ok := r.Block(k.operator, 0)
			return ok
		})
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
			for i := range flood {
				pos := cube.Pos{i % 16, 1 + i/256, i / 16 % 16}
				r.SetBlock(pos, 0, stone)
				r.ScheduleTick(pos, stone, 1, floodPriority)
			}
			r.SetBlock(k.operator, 0, repeating)
			r.ScheduleTick(k.operator, repeating, 1, 0)
		})
		// The first tick counted is the one after the ticks above were asked for.
		regiontest.WaitTicks(t, d, mcdb.ChunkPos{}, 1)
		ran0, first := k.operatorRuns.Load(), k.floodRuns.Load()
		most, last := int64(0), first
		start := time.Now()
		regiontest.Ticks(t, d, mcdb.ChunkPos{}, passes, func(*world.Region) {
			n := k.floodRuns.Load()
			most, last = max(most, n-last), n
		})
		took := time.Since(start)
		ran := k.operatorRuns.Load() - ran0
		floods := last - first
		t.Logf("operator ticks %x: command block ran %d times in %d ticks, flood %d, at most %d a tick (%v)", apart, ran, passes, floods, most, took)
		if apart != 0 && ran < passes-1 {
			t.Errorf("operator ticks apart: the command block ran %d times in %d ticks, want one a tick", ran, passes)
		}
		if apart == 0 && ran > passes/2 {
			t.Errorf("no operator ticks apart: the command block ran %d times in %d ticks, want it starved as on BDS", ran, passes)
		}
		// The flood takes the queue's share and no more, apart or not: a tick costs what it did.
		if most > queueShare || floods < passes*queueShare*9/10 {
			t.Errorf("operator ticks %x: %d flood ticks, at most %d a tick, want the queue's %d a tick", apart, floods, most, queueShare)
		}
		hold.Release()
	}
}

// TestOperatorTicksSaved saves a chunk with ticks waiting on both ticking queues and opens it
// again: each comes back to its own queue.
func TestOperatorTicksSaved(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	stone, _ := blocks.Block(blockname.Stone)
	repeating, _ := blocks.Block(blockname.RepeatingCommandBlock)
	dir := t.TempDir()
	operator, rest := cube.Pos{3, 2, 3}, cube.Pos{4, 2, 4}
	const later = 1000 // ticks: long after the world is closed
	edit := func(c *world.Config) { c.Ticker, c.OperatorTicks = &regiontest.TickLog{}, uint64(attach.Operator) }
	for round := range 2 {
		d, db := regiontest.OpenFlatIn(t, reg, dir, edit)
		hold := d.KeepLoaded(world.Box(-16, -16, 32, 32), true)
		regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
			_, ok := r.Block(operator, 0)
			return ok
		})
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
			if round == 0 {
				r.SetBlock(operator, 0, repeating)
				r.SetBlock(rest, 0, stone)
				r.ScheduleTick(operator, repeating, later, 0)
				r.ScheduleTick(rest, stone, later, 0)
			}
			if !r.HasScheduledTick(operator, repeating) || !r.HasScheduledTick(rest, stone) {
				t.Errorf("round %d: command block tick waits %v, stone's %v", round, r.HasScheduledTick(operator, repeating), r.HasScheduledTick(rest, stone))
			}
		})
		hold.Release()
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
