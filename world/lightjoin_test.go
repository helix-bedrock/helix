package world

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// joinLightAllSeeds is joinLight as it was before it seeded only the border cells light
// crosses: every border cell brighter than 1 on both sides starts the spread. Kept to
// check the two light the same.
func (r *Region) joinLightAllSeeds(c *Chunk) {
	w := r.light
	w.lastChunk = nil
	sides := [4]struct{ dx, dz int32 }{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	for _, sky := range [2]bool{true, false} {
		queued := false
		for _, s := range sides {
			nb := r.chunks[mcdb.ChunkPos{c.pos[0] + s.dx, c.pos[1] + s.dz}]
			if nb == nil || nb.light == nil {
				continue
			}
			for i := range c.light.subs {
				if uniformPair(&c.light.subs[i], &nb.light.subs[i], sky) {
					continue
				}
				baseY := i<<4 + r.d.r[0]
				for y := baseY; y < baseY+16 && y <= r.d.r[1]; y++ {
					for k := range 16 {
						var own, other cube.Pos
						ox, oz := int(c.pos[0])<<4, int(c.pos[1])<<4
						switch {
						case s.dx < 0:
							own, other = cube.Pos{ox, y, oz + k}, cube.Pos{ox - 1, y, oz + k}
						case s.dx > 0:
							own, other = cube.Pos{ox + 15, y, oz + k}, cube.Pos{ox + 16, y, oz + k}
						case s.dz < 0:
							own, other = cube.Pos{ox + k, y, oz}, cube.Pos{ox + k, y, oz - 1}
						default:
							own, other = cube.Pos{ox + k, y, oz + 15}, cube.Pos{ox + k, y, oz + 16}
						}
						for _, p := range [2]cube.Pos{own, other} {
							if l, ok := r.lightAt(sky, p); ok && l > 1 {
								w.buckets[l] = append(w.buckets[l], p)
								queued = true
							}
						}
					}
				}
			}
		}
		if queued {
			r.spreadLight(w, sky)
		}
	}
}

// lightJoinTerrain is a 3x3 grid of chunks shaped like terrain with caves, light sources
// and water, each lit alone.
func lightJoinTerrain(tb testing.TB, d *Dimension, seed uint64) map[mcdb.ChunkPos]*Chunk {
	tb.Helper()
	id := func(name string, props map[string]any) uint32 {
		v, ok := d.conf.Blocks.StateID(name, props)
		if !ok {
			tb.Fatalf("no block %s", name)
		}
		return v
	}
	stone, glow, water, leaves := id("minecraft:stone", nil), id("minecraft:glowstone", nil), id("minecraft:water", map[string]any{"liquid_depth": int32(0)}), id("minecraft:oak_leaves", map[string]any{"persistent_bit": uint8(0), "update_bit": uint8(0)})
	rng := rand.New(rand.NewPCG(seed, 7))
	chunks := map[mcdb.ChunkPos]*Chunk{}
	for cx := int32(-1); cx <= 1; cx++ {
		for cz := int32(-1); cz <= 1; cz++ {
			c := chunk.New(d.conf.Blocks, d.r)
			for x := range uint8(16) {
				for z := range uint8(16) {
					top := int16(40 + rng.IntN(30))
					for y := int16(d.r[0]); y < top; y++ {
						if y > 0 && y < 30 && rng.IntN(4) == 0 {
							continue // cave air
						}
						c.SetBlock(x, y, z, 0, stone)
					}
					if rng.IntN(9) == 0 {
						c.SetBlock(x, top+int16(rng.IntN(6)), z, 0, leaves)
					}
					if rng.IntN(5) == 0 {
						c.SetBlock(x, top, z, 0, water)
					}
				}
			}
			for range 6 {
				c.SetBlock(uint8(rng.IntN(16)), int16(rng.IntN(120)), uint8(rng.IntN(16)), 0, glow) //nolint:gosec // test
			}
			chunks[mcdb.ChunkPos{cx, cz}] = &Chunk{pos: mcdb.ChunkPos{cx, cz}, col: &chunk.Column{Chunk: c}, light: d.lightColumn(c)}
		}
	}
	return chunks
}

// TestJoinLightSameAsAllSeeds joins the chunks of terrain grids in random orders with both
// seedings and checks every cell gets the same sky and block light.
func TestJoinLightSameAsAllSeeds(t *testing.T) {
	d, _ := lightTestChunk(t)
	for seed := range uint64(6) {
		order := rand.New(rand.NewPCG(seed, 9)).Perm(9)
		var regions [2]*Region
		for v := range regions {
			chunks := lightJoinTerrain(t, d, seed)
			r := &Region{d: d, chunks: map[mcdb.ChunkPos]*Chunk{}, light: &lightWork{}}
			for _, i := range order {
				pos := mcdb.ChunkPos{int32(i/3 - 1), int32(i%3 - 1)} //nolint:gosec // test
				c := chunks[pos]
				r.chunks[pos] = c
				if v == 0 {
					r.joinLightAllSeeds(c)
				} else {
					r.joinLight(c)
				}
			}
			regions[v] = r
		}
		for x := -16; x < 32; x++ {
			for z := -16; z < 32; z++ {
				for y := d.r[0]; y <= d.r[1]; y++ {
					p := cube.Pos{x, y, z}
					for _, sky := range [2]bool{true, false} {
						a, _ := regions[0].lightAt(sky, p)
						b, _ := regions[1].lightAt(sky, p)
						if a != b {
							t.Fatalf("seed %d: %v sky=%v light %d with every seed, %d with crossing seeds", seed, p, sky, a, b)
						}
					}
				}
			}
		}
	}
}

// BenchmarkJoinLight joins the middle chunk of a terrain grid to the 8 around it, as a
// chunk arriving in a loaded area does.
func BenchmarkJoinLight(b *testing.B) {
	d, _ := lightTestChunk(b)
	chunks := lightJoinTerrain(b, d, 1)
	mid := mcdb.ChunkPos{0, 0}
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		r := &Region{d: d, chunks: map[mcdb.ChunkPos]*Chunk{}, light: &lightWork{}}
		for pos, c := range chunks {
			r.chunks[pos] = c
		}
		l := d.lightColumn(chunks[mid].col.Chunk)
		chunks[mid].light = l
		b.StartTimer()
		r.joinLight(chunks[mid])
	}
}
