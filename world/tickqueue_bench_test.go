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
