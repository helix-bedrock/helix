package world

import (
	"testing"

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
		at := q.ticks[0].time
		t := q.pop()
		q.push(t.pos, t.block, t.typ, at+64, 0)
	}
}

// BenchmarkTickQueueMerge asks again for ticks already waiting, at earlier and later times,
// as a contraption spamming one block does. Must report 0 allocs/op.
func BenchmarkTickQueueMerge(b *testing.B) {
	var q tickQueue
	fillBenchQueue(&q)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		j := i % benchQueueTicks
		pos := cube.Pos{j & 15, j >> 8, j >> 4 & 15}
		q.push(pos, 1, 1, int64(i%128)-32, 0)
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
	present := func(cube.Pos, uint32) bool { return true }
	b.ReportAllocs()
	for b.Loop() {
		var q tickQueue
		q.load(saved, 0, typeOf, present)
		q.release() // its chunk unloads: the next load takes the memory again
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
	present := func(cube.Pos, uint32) bool { return true }
	b.ReportAllocs()
	for b.Loop() {
		var q tickQueue
		q.load(saved, 0, typeOf, present)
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
		at := q.ticks[0].time
		q.pop()
		i := next % (4 * benchQueueTicks)
		next++
		q.push(cube.Pos{i & 15, i >> 8, i >> 4 & 15}, 1, 1, at+64, 0)
	}
}
