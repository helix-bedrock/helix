package world

import (
	"testing"

	"github.com/helix-bedrock/world/mcdb"
)

// BenchmarkEncodeNetChunk makes the network form of a terrain chunk, which the chunk keeps
// while it is loaded.
func BenchmarkEncodeNetChunk(b *testing.B) {
	d, _ := lightTestChunk(b)
	pos := mcdb.ChunkPos{0, 0}
	c := lightJoinTerrain(b, d, 1)[pos].col.Chunk
	b.ReportAllocs()
	for b.Loop() {
		encodeNetChunk(pos, mcdb.Overworld, c, nil, nil, d.light)
	}
}
