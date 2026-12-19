package world

import (
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// sideSettler returns, as the liquid settler does for a sea chunk, n blocks on the
// chunk's side.
type sideSettler struct{ n int }

func (s sideSettler) Settle(_ mcdb.ChunkPos, _ *chunk.Column, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	for i := range s.n {
		edge = append(edge, chunk.ScheduledBlockUpdate{Pos: cube.Pos{0, i, 0}, Tick: 5})
	}
	return edge
}

func (sideSettler) SettleEdges(_ *Region, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	return edge
}

// TestSettleChunkEdge checks that settleChunk returns the settler's edge whole and
// exactly sized, and nil for none.
func TestSettleChunkEdge(t *testing.T) {
	d := &Dimension{conf: Config{Settler: sideSettler{n: 1920}}}
	for range 3 {
		edge := d.settleChunk(mcdb.ChunkPos{}, &chunk.Column{})
		if len(edge) != 1920 || cap(edge) > 1920*11/10 || edge[1919].Pos[1] != 1919 {
			t.Fatalf("edge len %d cap %d", len(edge), cap(edge))
		}
	}
	d.conf.Settler = sideSettler{}
	if edge := d.settleChunk(mcdb.ChunkPos{}, &chunk.Column{}); edge != nil {
		t.Fatalf("no edge: got %d", len(edge))
	}
}

// BenchmarkSettleChunk settles a sea chunk's 1,920 side blocks.
func BenchmarkSettleChunk(b *testing.B) {
	d := &Dimension{conf: Config{Settler: sideSettler{n: 1920}}}
	col := &chunk.Column{}
	b.ReportAllocs()
	for b.Loop() {
		_ = d.settleChunk(mcdb.ChunkPos{}, col)
	}
}
