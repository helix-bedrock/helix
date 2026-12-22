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
	for name, biome := range map[string]func(x, z int) uint32{
		"one": func(int, int) uint32 { return 9 }, "mixed": func(x, z int) uint32 { return uint32(x>>2 + z>>3) }, //nolint:gosec // small
	} {
		copyColumn(c, 0, 0, nil, biome)
		for y := overworld.MinY; y < overworld.MaxY; y++ {
			for i := range 256 {
				x, z := i&15, i>>4
				if got, want := c.Biome(uint8(x), int16(y), uint8(z)), biome(x, z); got != want { //nolint:gosec // small
					t.Fatalf("%s: biome at %d %d %d is %d, want %d", name, x, y, z, got, want)
				}
			}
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
