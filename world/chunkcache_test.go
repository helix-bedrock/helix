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
	// fresh is a new cache per read, as wire's checks start one per neighbour change, after
	// the region's own read the chunk.
	_, _ = r.Block(cube.Pos{5, 1, 5}, 0)
	read("fresh", func(p cube.Pos) uint32 { var cc ChunkCache; v, _ := r.CachedBlock(&cc, p, 0); return v })
}

// TestChunkAtCache checks that Block, through the region's own cache, stops finding a chunk
// once it leaves the region and reads the chunk loaded in its place.
func TestChunkAtCache(t *testing.T) {
	r, stone, dirt := cacheRegion(t)
	if b, ok := r.Block(cube.Pos{0, 0, 0}, 0); !ok || b != stone {
		t.Fatalf("chunk 0: %d %v", b, ok)
	}
	delete(r.chunks, mcdb.ChunkPos{0, 0})
	r.chunkDrops++
	if _, ok := r.Block(cube.Pos{0, 0, 0}, 0); ok {
		t.Fatal("chunk read through the cache after it left")
	}
	c := chunk.New(r.d.conf.Blocks, r.d.r)
	c.SetBlock(0, 0, 0, 0, dirt)
	r.chunks[mcdb.ChunkPos{0, 0}] = &Chunk{pos: mcdb.ChunkPos{0, 0}, col: &chunk.Column{Chunk: c}}
	if b, ok := r.Block(cube.Pos{0, 0, 0}, 0); !ok || b != dirt {
		t.Fatalf("chunk loaded again: %d %v", b, ok)
	}
	r.parallel.Store(true)
	if b, ok := r.Block(cube.Pos{16, 0, 0}, 0); !ok || b != dirt {
		t.Fatalf("in parallel: %d %v", b, ok)
	}
}

// BenchmarkBlockNearby reads the 27 blocks around a block, as a liquid or redstone tick does,
// at blocks spread over two chunks. Must report 0 allocs/op.
func BenchmarkBlockNearby(b *testing.B) {
	r, _, _ := cacheRegion(b)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		x := 1 + i%30
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for dz := 1; dz <= 3; dz++ {
					_, _ = r.Block(cube.Pos{x + dx, 10 + dy, dz}, 0)
				}
			}
		}
	}
}
