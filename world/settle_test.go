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

func (s sideSettler) Settle(_ mcdb.Dimension, _ mcdb.ChunkPos, _ *chunk.Column, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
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

// countSettler counts how often it is asked about edges, and decides none.
type countSettler struct {
	sideSettler
	asked *int
}

func (s countSettler) SettleEdges(_ *Region, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	*s.asked++
	return edge
}

// TestSettleEdgesAsksOnChange checks that a chunk's waiting edge is asked about on its first tick
// and again only when a chunk beside it loads, changes or unloads, and dropped after settleTicks.
func TestSettleEdgesAsksOnChange(t *testing.T) {
	r, _, _ := cacheRegion(t)
	asked := 0
	r.d.conf.Settler = countSettler{asked: &asked}
	c, side := r.chunks[mcdb.ChunkPos{0, 0}], r.chunks[mcdb.ChunkPos{1, 0}]
	c.settle = make([]chunk.ScheduledBlockUpdate, 1)
	steps := []struct {
		name string
		do   func()
	}{
		{"first tick", func() {}},
		{"side changed", func() { side.version++ }},
		{"side unloaded", func() { delete(r.chunks, side.pos) }},
		{"side loaded", func() { r.chunks[side.pos] = side }},
	}
	for i, s := range steps {
		s.do()
		for range 3 {
			r.settleEdges(c)
		}
		if asked != i+1 {
			t.Fatalf("%s: asked %d times in all, want %d", s.name, asked, i+1)
		}
	}
	for range settleTicks {
		r.settleEdges(c)
	}
	if c.settle != nil {
		t.Fatal("the edge is kept past settleTicks")
	}
}
