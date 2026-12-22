package player

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// refWalkRay is walkRay as it was before it kept a block's reads for the steps in it: every
// step read and worked out its block.
func (s *Host) refWalkRay(r *world.Region, cc *world.ChunkCache, e *Explosion, dir mgl32.Vec3, left float32, seen map[cube.Pos]struct{}, out []cube.Pos) []cube.Pos {
	blocks := s.reg.Blocks
	at := e.Pos
	for left > 0 {
		pos := world.BlockAt(at)
		b, ok := r.CachedBlock(cc, pos, 0)
		if !ok {
			break
		}
		if !e.AllowUnderwater {
			if extra, has := r.CachedBlock(cc, pos, 1); has && blocks.Properties(extra).Material == registry.MaterialWater {
				left = 0
			}
		}
		props := blocks.Properties(b)
		add := e.Fire
		liquid := props.Material == registry.MaterialWater || props.Material == registry.MaterialLava
		if b != blocks.Air() && (!e.AllowUnderwater || !liquid) {
			var resistance float32
			if !e.IgnoreResistance {
				resistance = props.ExplosionResistance
			}
			spared := e.Spares != nil && e.Spares(blocks.Name(b))
			if (e.Source != nil || e.CapResistance) && !spared {
				resistance = min(resistance, e.MaxResistance/sourceCap)
			}
			left -= (resistance + resistanceAdd) * resistanceShare
			add = left > 0 && !spared
		}
		if _, dup := seen[pos]; add && !dup {
			seen[pos] = struct{}{}
			out = append(out, pos)
		}
		at = at.Add(dir.Mul(explosionStep))
		left -= explosionFade
	}
	return out
}

// TestWalkRayMatchesReference walks every ray of many explosions through a jumble of stone,
// obsidian, water, lava, waterlogged blocks and air, with each explosion option, and checks
// the blocks found are the ones the per-step walk found, in the same order.
func TestWalkRayMatchesReference(t *testing.T) {
	t.Parallel()
	p, d := blastWorld(t)
	blocks := p.s.reg.Blocks
	names := []string{"minecraft:stone", "minecraft:obsidian", "minecraft:water", "minecraft:lava", "minecraft:oak_planks", "minecraft:glass"}
	palette := make([]uint32, 0, len(names))
	for _, n := range names {
		id, ok := blocks.Block(n)
		if !ok {
			t.Fatalf("no block %s", n)
		}
		palette = append(palette, id)
	}
	water := palette[2]
	rng := rand.New(rand.NewPCG(1, 2))
	onRegion(d, func(r *world.Region) {
		for x := 0; x < 16; x++ {
			for y := -60; y < -44; y++ {
				for z := 0; z < 16; z++ {
					pos := cube.Pos{x, y, z}
					if n := rng.IntN(len(palette) + 4); n < len(palette) {
						r.SetBlock(pos, 0, palette[n])
					} else {
						r.SetBlock(pos, 0, blocks.Air())
					}
					if rng.IntN(10) == 0 {
						r.SetBlock(pos, 1, water)
					}
				}
			}
		}
		spares := func(name string) bool { return name == "minecraft:obsidian" }
		runs, found := 0, 0
		for i := range 64 {
			e := NewExplosion(mgl32.Vec3{4 + rng.Float32()*8, -56 + rng.Float32()*8, 4 + rng.Float32()*8}, 2+rng.Float32()*6)
			e.AllowUnderwater, e.Fire, e.IgnoreResistance, e.CapResistance = i&1 != 0, i&2 != 0, i&4 != 0, i&8 != 0
			if i&16 != 0 {
				e.Spares = spares
			}
			e.MaxResistance = 30
			var cc, refCC world.ChunkCache
			seen, refSeen := map[cube.Pos]struct{}{}, map[cube.Pos]struct{}{}
			var out, ref []cube.Pos
			for x := range explosionGrid {
				for y := range explosionGrid {
					for z := range explosionGrid {
						if !onGridFace(x) && !onGridFace(y) && !onGridFace(z) {
							continue
						}
						dir := mgl32.Vec3{gridUnit(x), gridUnit(y), gridUnit(z)}
						dir = dir.Mul(1 / dir.Len())
						left := (rng.Float32()*explosionRandom + explosionBase) * e.Radius
						out = p.s.walkRay(r, &cc, e, dir, left, seen, out)
						ref = p.s.refWalkRay(r, &refCC, e, dir, left, refSeen, ref)
						runs++
					}
				}
			}
			found += len(ref)
			if !slices.Equal(out, ref) {
				t.Errorf("explosion %d: %d blocks, reference %d", i, len(out), len(ref))
			}
		}
		if runs == 0 || found == 0 {
			t.Errorf("%d rays found %d blocks", runs, found)
		}
	})
}

// BenchmarkWalkRay is one TNT's rays through stone.
func BenchmarkWalkRay(b *testing.B) {
	t := &testing.T{}
	p, d := blastWorld(t)
	stone, _ := p.s.reg.Blocks.Block("minecraft:stone")
	onRegion(d, func(r *world.Region) {
		for x := 0; x < 16; x++ {
			for y := -60; y < -50; y++ {
				for z := 0; z < 16; z++ {
					r.SetBlock(cube.Pos{x, y, z}, 0, stone)
				}
			}
		}
		e := NewExplosion(mgl32.Vec3{8.5, -52, 8.5}, 4)
		seen := map[cube.Pos]struct{}{}
		var out []cube.Pos
		var cc world.ChunkCache
		b.ReportAllocs()
		for b.Loop() {
			clear(seen)
			out = out[:0]
			for x := range explosionGrid {
				for y := range explosionGrid {
					for z := range explosionGrid {
						if !onGridFace(x) && !onGridFace(y) && !onGridFace(z) {
							continue
						}
						dir := mgl32.Vec3{gridUnit(x), gridUnit(y), gridUnit(z)}
						out = p.s.walkRay(r, &cc, e, dir.Mul(1/dir.Len()), 5, seen, out)
					}
				}
			}
		}
	})
}
