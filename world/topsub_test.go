package world

import (
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTopSubFollowsWrites checks that the kept highest sub chunk moves with block writes
// and that ColumnTop reads the same with and without it.
func TestTopSubFollowsWrites(t *testing.T) {
	r, stone, _ := cacheRegion(t)
	c := r.chunks[mcdb.ChunkPos{0, 0}]
	stop := func(b, _ uint32) bool { return b != r.d.conf.Blocks.Air() }
	base := r.scanTopSub(c, len(c.col.Chunk.Sub())-1)
	if got := r.topSub(c); got != base {
		t.Fatalf("topSub %d, scan %d", got, base)
	}
	cached, _ := r.ColumnTop(0, 0, stop)
	c.topVersion = 0
	if plain, _ := r.ColumnTop(0, 0, stop); plain != cached {
		t.Fatalf("ColumnTop %d with the kept top, %d without", cached, plain)
	}
	r.topSub(c)
	// A write through the region moves the chunk's version: the kept top is dropped.
	high := cube.Pos{0, 100, 0}
	c.col.Chunk.SetBlock(0, int16(high[1]), 0, 0, stone)
	c.version++
	if _, ok := c.knownTop(); ok {
		t.Fatal("top still known after a block write")
	}
	want := r.scanTopSub(c, len(c.col.Chunk.Sub())-1)
	if want == base {
		t.Fatal("write did not raise the top")
	}
	if got := r.topSub(c); got != want {
		t.Fatalf("topSub after write %d, want %d", got, want)
	}
	if y, _ := r.ColumnTop(0, 0, stop); y != high[1]+1 {
		t.Fatalf("ColumnTop after write %d, want %d", y, high[1]+1)
	}
}

// BenchmarkColumnTop finds the top of a column in chunks with one block at the bottom, as
// weather's rain height does once per chunk per tick.
func BenchmarkColumnTop(b *testing.B) {
	r, stone, _ := cacheRegion(b)
	stop := func(b, _ uint32) bool { return b != r.d.conf.Blocks.Air() }
	// A region's worth of chunks, each its own memory, with the surface at y 64.
	all := make([]*Chunk, 0, 400)
	for x := range int32(20) {
		for z := range int32(20) {
			pos := mcdb.ChunkPos{x, z}
			c := chunk.New(r.d.conf.Blocks, r.d.r)
			c.SetBlock(0, 64, 0, 0, stone)
			r.chunks[pos] = &Chunk{pos: pos, col: &chunk.Column{Chunk: c}}
			all = append(all, r.chunks[pos])
		}
	}
	run := func(name string, keep bool) {
		b.Run(name, func(b *testing.B) {
			for _, c := range all {
				c.topVersion = 0
				if keep {
					r.topSub(c)
				}
			}
			for b.Loop() {
				for _, c := range all {
					_, _ = r.ColumnTop(int(c.pos[0])<<4, int(c.pos[1])<<4, stop)
				}
			}
		})
	}
	run("scan", false)
	run("kept", true)
	b.Run("topSub/scan", func(b *testing.B) {
		for b.Loop() {
			for _, c := range all {
				_ = r.scanTopSub(c, len(c.col.Chunk.Sub())-1)
			}
		}
	})
	b.Run("topSub/kept", func(b *testing.B) {
		for b.Loop() {
			for _, c := range all {
				_ = r.topSub(c)
			}
		}
	})
}
