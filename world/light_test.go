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

// TestPackWholeSub checks pack writes a whole sub chunk's light as setting each cell does.
func TestPackWholeSub(t *testing.T) {
	rnd := rand.New(rand.NewPCG(5, 6)) //nolint:gosec // a test
	vals := make([]uint8, 4096)
	for i := range vals {
		vals[i] = uint8(rnd.IntN(16)) //nolint:gosec // below 16
	}
	for _, sky := range []bool{true, false} {
		var got, want lightSub
		pack(&got, sky, vals)
		for i, v := range vals {
			want.set(sky, lightCell(i&15, i>>8, i>>4&15), v)
		}
		for i := range 4096 {
			if g, w := got.get(sky, i), want.get(sky, i); g != w {
				t.Fatalf("sky %v cell %d: got %d want %d", sky, i, g, w)
			}
		}
	}
}

// BenchmarkPack packs a sub chunk of mixed light. Must report 1 alloc/op (the array).
func BenchmarkPack(b *testing.B) {
	vals := make([]uint8, 4096)
	for i := range vals {
		vals[i] = uint8(i % 15) //nolint:gosec // below 16
	}
	b.ReportAllocs()
	for b.Loop() {
		var s lightSub
		pack(&s, true, vals)
	}
}

// BenchmarkLightColumnTerrain lights a chunk shaped like generated terrain: stone up to
// y 40-85, air above, two glowstone blocks.
func BenchmarkLightColumnTerrain(b *testing.B) {
	d, _ := lightTestChunk(b)
	r, _ := mcdb.Overworld.Range()
	c := chunk.New(d.conf.Blocks, r)
	stone, _ := d.conf.Blocks.StateID("minecraft:stone", nil)
	glow, _ := d.conf.Blocks.StateID("minecraft:glowstone", nil)
	for x := range uint8(16) {
		for z := range uint8(16) {
			for y := int16(-64); y < 40+int16(x)*3; y++ {
				c.SetBlock(x, y, z, 0, stone)
			}
		}
	}
	c.SetBlock(3, 90, 4, 0, glow)
	c.SetBlock(8, 10, 8, 0, glow)
	b.ReportAllocs()
	for b.Loop() {
		_ = d.lightColumn(c)
	}
}
