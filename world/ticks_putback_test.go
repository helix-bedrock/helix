package world

import (
	"testing"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BenchmarkRunQueueBlocked runs a chunk at the edge of the loaded area: its 2,800 due fluid
// ticks all need a neighbour that is not loaded, so each run takes 100 and puts them back.
// Must report 0 allocs/op.
func BenchmarkRunQueueBlocked(b *testing.B) {
	r := &Region{chunks: map[mcdb.ChunkPos]*Chunk{}}
	c := &Chunk{}
	r.chunks[c.pos] = c
	for i := range 2800 {
		c.ticks.push(cube.Pos{i & 15, -64 + i>>8, i >> 4 & 15}, 1, 1, int64(i%3), 0)
	}
	now := int64(10)
	b.ReportAllocs()
	for b.Loop() {
		now++
		r.runQueue(c, &c.ticks, now)
	}
}
