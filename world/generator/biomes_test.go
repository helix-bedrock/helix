package generator

import (
	"testing"

	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/worldgen/overworld"
)

// testBiomes gives a worldgen chunk with sections of one biome and mixed ones.
func testBiomes() *overworld.Chunk {
	wc := new(overworld.Chunk)
	for i := range wc.Biomes {
		sec := i >> 12
		wc.Biomes[i] = uint16(sec / 6) //nolint:gosec // small
		if sec%3 == 1 {
			wc.Biomes[i] = uint16((i >> 2 & 3) * (i >> 10 & 3)) //nolint:gosec // small
		}
	}
	return wc
}

// TestCopyBiomes checks every biome worldgen's chunks give against the copied chunk.
func TestCopyBiomes(t *testing.T) {
	c := chunk.New(regtest.Vanilla(t).Blocks, cube.Range{overworld.MinY, overworld.MaxY - 1})
	wc := testBiomes()
	copyBiomes(c, overworld.MinY, overworld.MaxY-1, wc)
	for y := overworld.MinY; y < overworld.MaxY; y++ {
		for i := range 256 {
			x, z := i&15, i>>4
			if got, want := c.Biome(uint8(x), int16(y), uint8(z)), wc.Biome(x, y, z); got != want { //nolint:gosec // small
				t.Fatalf("biome at %d %d %d is %d, want %d", x, y, z, got, want)
			}
		}
	}
	var one, mixed [256]uint16
	for i := range one {
		one[i], mixed[i] = 9, uint16(i&15>>2+i>>7) //nolint:gosec // small
	}
	for name, biomes := range map[string]*[256]uint16{"one": &one, "mixed": &mixed} {
		copyColumn(c, nil, biomes)
		for y := overworld.MinY; y < overworld.MaxY; y++ {
			for i, want := range biomes {
				if got := c.Biome(uint8(i&15), int16(y), uint8(i>>4)); got != uint32(want) { //nolint:gosec // small
					t.Fatalf("%s: biome at %d %d %d is %d, want %d", name, i&15, y, i>>4, got, want)
				}
			}
		}
	}
}

// TestCopyBlocks checks every block of both layers against worldgen's chunk.
func TestCopyBlocks(t *testing.T) {
	reg := regtest.Vanilla(t).Blocks
	air, water := reg.Air(), uint32(5)
	wc := new(overworld.Chunk)
	for i := range wc.Blocks {
		wc.Blocks[i] = uint16(air) //nolint:gosec // small
		if sec := i >> 12; sec < 9 && i%7 != 0 {
			wc.Blocks[i] = uint16(20 + i*sec%(1+sec*sec)) //nolint:gosec // small
		}
	}
	for i := range wc.Water {
		if i>>6%3 == 0 {
			wc.Water[i] = 0xf0f0_1111_0000_ffff
		}
	}
	c := chunk.New(reg, cube.Range{overworld.MinY, overworld.MaxY - 1})
	copyBlocks(c, overworld.MinY, overworld.MaxY-1, wc, air, water)
	for i, b := range wc.Blocks {
		x, y, z, over := uint8(i&15), int16(i>>8+overworld.MinY), uint8(i>>4&15), air //nolint:gosec // small
		if uint32(b) != air && wc.Waterlogged(int(x), int(y), int(z)) {
			over = water
		}
		if a, w := c.Block(x, y, z, 0), c.Block(x, y, z, 1); a != uint32(b) || w != over {
			t.Fatalf("block at %d %d %d is %d over %d, want %d over %d", x, y, z, a, w, b, over)
		}
	}
	end := chunk.New(reg, cube.Range{0, 255})
	copyColumn(end, wc.Blocks[:256<<8], new([256]uint16))
	for i, b := range wc.Blocks[:256<<8] {
		if got := end.Block(uint8(i&15), int16(i>>8), uint8(i>>4&15), 0); got != uint32(b) { //nolint:gosec // small
			t.Fatalf("End block %d is %d, want %d", i, got, b)
		}
	}
}

// BenchmarkCopyBiomes copies the biomes of one generated chunk.
func BenchmarkCopyBiomes(b *testing.B) {
	reg, wc := regtest.Vanilla(b).Blocks, testBiomes()
	b.ReportAllocs()
	for b.Loop() {
		copyBiomes(chunk.New(reg, cube.Range{overworld.MinY, overworld.MaxY - 1}), overworld.MinY, overworld.MaxY-1, wc)
	}
}
