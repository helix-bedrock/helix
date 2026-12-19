package world

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// lightTestChunk returns a light table and an overworld chunk whose sub-chunks hold, on
// layer 0, a different number of distinct blocks each (1 to 600, so every index width),
// and on layer 1 water in a few cells of every other sub-chunk.
func lightTestChunk(tb testing.TB) (*Dimension, *chunk.Chunk) {
	tb.Helper()
	reg := vanillaRegistry(tb)
	r, _ := mcdb.Overworld.Range()
	d := &Dimension{conf: Config{Blocks: reg.Blocks, Dim: mcdb.Overworld}, r: r}
	d.light = newLightTable(d.conf)
	c := chunk.New(reg.Blocks, r)
	water, _ := reg.Blocks.StateID("minecraft:water", nil)
	rng := rand.New(rand.NewPCG(1, 2))
	kinds := []int{1, 2, 3, 5, 9, 17, 33, 65, 129, 257, 600}
	for i := range len(c.Sub()) - 4 {
		n := kinds[i%len(kinds)]
		base := uint32(rng.IntN(reg.Blocks.Count() - n)) //nolint:gosec // test
		for j := range 4096 {
			x, y, z := uint8(j&15), j>>8, uint8(j>>4&15)
			b := base + uint32(j%n) //nolint:gosec // test
			c.SetBlock(x, int16(i<<4+y)+int16(r[0]), z, 0, b)
			if i%2 == 1 && j%7 == 0 {
				c.SetBlock(x, int16(i<<4+y)+int16(r[0]), z, 1, water)
			}
		}
	}
	return d, c
}

// TestLayerFacts checks layerFacts against reading every block with At.
func TestLayerFacts(t *testing.T) {
	d, c := lightTestChunk(t)
	s := &lightScratch{}
	for i, sub := range c.Sub() {
		for li, st := range sub.Layers() {
			var got [4096]uint16
			d.light.layerFacts(&got, st, s)
			for y := range 16 {
				for z := range 16 {
					for x := range 16 {
						want := d.light.of(st.At(byte(x), byte(y), byte(z)))
						if g := got[y<<8|z<<4|x]; g != want {
							t.Fatalf("sub %d layer %d at %d %d %d: got %#x want %#x", i, li, x, y, z, g, want)
						}
					}
				}
			}
		}
	}
}

// BenchmarkLightColumn lights a chunk of mixed sub-chunks on its own.
func BenchmarkLightColumn(b *testing.B) {
	d, c := lightTestChunk(b)
	b.ReportAllocs()
	for b.Loop() {
		_ = d.lightColumn(c)
	}
}
