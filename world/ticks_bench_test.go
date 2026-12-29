package world

import (
	"math"
	"testing"
	"unsafe"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
)

// benchQueueTicks is a full chunk section's worth of waiting ticks: far more than a real
// contraption keeps, so the heap is deep and every swap writes the index.
const benchQueueTicks = 16 * 16 * 64

// fillBenchQueue fills q with one tick per position, due over the next 64 ticks.
func fillBenchQueue(q *tickQueue) {
	for i := range benchQueueTicks {
		pos := cube.Pos{i & 15, i >> 8, i >> 4 & 15}
		q.push(pos, 1, 1, int64(i%64), 0)
	}
}

// BenchmarkTickQueueCycle runs a big queue in steady state: each op takes the earliest tick
// and asks for it again later, as a clock does. Must report 0 allocs/op.
func BenchmarkTickQueueCycle(b *testing.B) {
	var q tickQueue
	fillBenchQueue(&q)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		at := q.timeOf(q.ticks[0])
		t := q.pop()
		q.push(t.pos, t.block, t.typ, at+64, 0)
	}
}

// BenchmarkTickQueueRepeat asks again for blocks already waiting, at earlier and later times,
// and runs a tick each time, as a contraption spamming one block does. Must report 0 allocs/op.
func BenchmarkTickQueueRepeat(b *testing.B) {
	var q tickQueue
	fillBenchQueue(&q)
	due := make([]scheduledTick, 0, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		j := i % benchQueueTicks
		pos := cube.Pos{j & 15, j >> 8, j >> 4 & 15}
		q.push(pos, 1, 1, int64(i%128)-32, 0)
		due = q.due(due[:0], math.MaxInt64, 1)
		q.drop(due[0])
	}
}

// BenchmarkTickQueueLoad loads a saved queue as generated terrain holds one: 2,800 pending
// fluid ticks in a chunk, the cost each chunk load pays.
func BenchmarkTickQueueLoad(b *testing.B) {
	saved := make([]chunk.ScheduledBlockUpdate, 2800)
	for i := range saved {
		saved[i] = chunk.ScheduledBlockUpdate{Pos: cube.Pos{i & 15, -64 + i>>8, i >> 4 & 15}, Block: 1, Tick: int64(i % 3)}
	}
	typeOf := func(uint32) uint32 { return 1 }
	inside := func(cube.Pos) bool { return true }
	b.ReportAllocs()
	for b.Loop() {
		var q tickQueue
		q.load(saved, 0, typeOf, inside)
		q.release(true) // its chunk unloads: the next load takes the memory again
	}
}

// BenchmarkTickQueueLoadKept is BenchmarkTickQueueLoad for a chunk that stays loaded: its
// bytes per op are what the queue of one chunk of generated terrain holds.
func BenchmarkTickQueueLoadKept(b *testing.B) {
	saved := make([]chunk.ScheduledBlockUpdate, 2800)
	for i := range saved {
		saved[i] = chunk.ScheduledBlockUpdate{Pos: cube.Pos{i & 15, -64 + i>>8, i >> 4 & 15}, Block: 1, Tick: int64(i % 3)}
	}
	typeOf := func(uint32) uint32 { return 1 }
	inside := func(cube.Pos) bool { return true }
	b.ReportAllocs()
	for b.Loop() {
		var q tickQueue
		q.load(saved, 0, typeOf, inside)
	}
}

// BenchmarkTickQueueChurn takes the earliest tick and asks for one at another block, as
// flowing liquid does: the keys taken out are not the ones put in, which is what leaves a hash
// index full of deleted entries. Must report 0 allocs/op.
func BenchmarkTickQueueChurn(b *testing.B) {
	var q tickQueue
	fillBenchQueue(&q)
	next := benchQueueTicks
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		at := q.timeOf(q.ticks[0])
		q.pop()
		i := next % (4 * benchQueueTicks)
		next++
		q.push(cube.Pos{i & 15, i >> 8, i >> 4 & 15}, 1, 1, at+64, 0)
	}
}

// BenchmarkTickQueueBacklog runs one tick of a queue a machine left a million ticks in, on 256
// blocks: 100 run and 100 are asked for. Must report 0 allocs/op.
func BenchmarkTickQueueBacklog(b *testing.B) {
	var q tickQueue
	for i := range 1_000_000 {
		q.push(cube.Pos{i & 15, 0, i >> 4 & 15}, 1, 1, int64(i/750), 0)
	}
	due := make([]scheduledTick, 0, maxQueuedTicks)
	b.ReportMetric(float64(8*cap(q.ticks)+int(unsafe.Sizeof(tickData{}))*cap(q.data)), "queueB")
	b.ReportAllocs()
	now := int64(2000)
	for b.Loop() {
		now++
		due = q.due(due[:0], now, maxQueuedTicks)
		for _, t := range due {
			q.drop(t)
			q.push(t.pos, t.block, t.typ, now+2, 0)
		}
	}
}

// BenchmarkTickQueueLoadBacklog loads and saves a queue of a million ticks on 256 blocks.
func BenchmarkTickQueueLoadBacklog(b *testing.B) {
	saved := make([]chunk.ScheduledBlockUpdate, 1_000_000)
	for i := range saved {
		saved[i] = chunk.ScheduledBlockUpdate{Pos: cube.Pos{i & 15, 0, i >> 4 & 15}, Block: 1, Tick: int64(i / 750)}
	}
	typeOf := func(uint32) uint32 { return 1 }
	inside := func(cube.Pos) bool { return true }
	b.Run("load", func(b *testing.B) {
		for b.Loop() {
			var q tickQueue
			q.load(saved, 0, typeOf, inside)
		}
	})
	b.Run("save", func(b *testing.B) {
		var q tickQueue
		q.load(saved, 0, typeOf, inside)
		for b.Loop() {
			q.save()
		}
	})
	b.Run("snapshot", func(b *testing.B) {
		var q tickQueue
		q.load(saved, 0, typeOf, inside)
		for b.Loop() {
			q.snapshot()
		}
	})
}
