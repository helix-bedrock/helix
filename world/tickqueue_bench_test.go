package world

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/world/cube"
)

// fillQueue pushes n ticks at spread-out positions, times and priorities.
func fillQueue(q *tickQueue, rnd *rand.Rand, n int) {
	for range n {
		pos := cube.Pos{rnd.IntN(16), rnd.IntN(64) - 64, rnd.IntN(16)}
		q.push(pos, 1, uint32(rnd.IntN(3)), int64(rnd.IntN(40)), int32(rnd.IntN(3)-1)) //nolint:gosec // small
	}
}

// BenchmarkTickQueue pushes a chunk's worth of ticks and pops them all, as a busy chunk does.
func BenchmarkTickQueue(b *testing.B) {
	var q tickQueue
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a benchmark
	fillQueue(&q, rnd, 1000)
	for len(q.ticks) > 0 {
		q.pop()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		fillQueue(&q, rnd, 1000)
		for len(q.ticks) > 0 {
			q.pop()
		}
	}
}

// TestTickQueueHeap pushes, merges and removes ticks at random and checks every tick is found
// at its key and the queue pops in time, priority and push order.
func TestTickQueueHeap(t *testing.T) {
	var q tickQueue
	rnd := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // a test
	for round := range 50 {
		fillQueue(&q, rnd, 300)
		for range 50 {
			tk := q.ticks[rnd.IntN(len(q.ticks))]
			d := q.data[tk.slot]
			if _, i, ok := q.at(d.at.pos(), d.typ); !ok {
				t.Fatalf("round %d: tick %+v not found", round, d)
			} else if got := q.remove(i); got.pos != d.at.pos() || got.typ != d.typ || got.priority != tk.priority {
				t.Fatalf("round %d: removed %+v, want %+v", round, got, d)
			}
		}
		for _, tk := range q.ticks {
			d := q.data[tk.slot]
			if got, _, ok := q.at(d.at.pos(), d.typ); !ok || *got != tk {
				t.Fatalf("round %d: tick %+v found as %v", round, tk, got)
			}
		}
		last := q.ticks[0]
		q.pop()
		for range len(q.ticks) / 2 {
			next := q.ticks[0]
			q.pop()
			if next.before(&last) {
				t.Fatalf("round %d: %+v popped after %+v", round, next, last)
			}
			last = next
		}
	}
}
