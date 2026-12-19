package world

import (
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// cacheRegion returns a ticking region holding chunks (0, 0) and (1, 0), stone at y 0
// in the first and dirt in the second.
func cacheRegion(tb testing.TB) (r *Region, stone, dirt uint32) {
	tb.Helper()
	reg := vanillaRegistry(tb)
	rng, _ := mcdb.Overworld.Range()
	r = &Region{d: &Dimension{r: rng, conf: Config{Blocks: reg.Blocks}}, chunks: map[mcdb.ChunkPos]*Chunk{}}
	r.ticking.Store(true)
	stone, _ = reg.Blocks.StateID("minecraft:stone", nil)
	dirt, _ = reg.Blocks.StateID("minecraft:dirt", nil)
	for i, b := range []uint32{stone, dirt} {
		c := chunk.New(reg.Blocks, rng)
		c.SetBlock(0, 0, 0, 0, b)
		pos := mcdb.ChunkPos{int32(i), 0}
		r.chunks[pos] = &Chunk{pos: pos, col: &chunk.Column{Chunk: c}}
	}
	return r, stone, dirt
}

// TestChunkCache checks that CachedBlock reads as Block does, across chunks, and stops
// finding a chunk once it leaves the region.
func TestChunkCache(t *testing.T) {
	r, stone, dirt := cacheRegion(t)
	var cc ChunkCache
	for range 2 {
		if b, ok := r.CachedBlock(&cc, cube.Pos{0, 0, 0}, 0); !ok || b != stone {
			t.Fatalf("chunk 0: %d %v", b, ok)
		}
		if b, ok := r.CachedBlock(&cc, cube.Pos{16, 0, 0}, 0); !ok || b != dirt {
			t.Fatalf("chunk 1: %d %v", b, ok)
		}
	}
	if _, ok := r.CachedBlock(&cc, cube.Pos{0, 0, 16}, 0); ok {
		t.Fatal("unloaded chunk read")
	}
	if b, ok := r.CachedBlock(&cc, cube.Pos{0, 1000, 0}, 0); !ok || b != r.d.conf.Blocks.Air() {
		t.Fatalf("above the world: %d %v", b, ok)
	}
	r.CachedBlock(&cc, cube.Pos{0, 0, 0}, 0)
	delete(r.chunks, mcdb.ChunkPos{0, 0})
	r.chunkDrops++
	if _, ok := r.CachedBlock(&cc, cube.Pos{0, 0, 0}, 0); ok {
		t.Fatal("chunk read through the cache after it left")
	}
	r.ticking.Store(false)
	if _, ok := r.CachedBlock(&cc, cube.Pos{16, 0, 0}, 0); ok {
		t.Fatal("read from a region that is not ticking")
	}
}

// BenchmarkCachedBlock reads the 27 cells around a block, as a mob's collision does.
func BenchmarkCachedBlock(b *testing.B) {
	r, _, _ := cacheRegion(b)
	// A region's worth of other chunks, so the map is as big as a real one.
	for x := range int32(20) {
		for z := int32(1); z <= 20; z++ {
			r.chunks[mcdb.ChunkPos{x, z}] = r.chunks[mcdb.ChunkPos{0, 0}]
		}
	}
	read := func(name string, fn func(p cube.Pos) uint32) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				for x := 4; x <= 6; x++ {
					for y := 0; y <= 2; y++ {
						for z := 4; z <= 6; z++ {
							_ = fn(cube.Pos{x, y, z})
						}
					}
				}
			}
		})
	}
	read("map", func(p cube.Pos) uint32 { v, _ := r.Block(p, 0); return v })
	var cc ChunkCache
	read("cache", func(p cube.Pos) uint32 { v, _ := r.CachedBlock(&cc, p, 0); return v })
}
