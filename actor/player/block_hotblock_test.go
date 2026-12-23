package player

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/alloctest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// hurtingBlockNearCells is hurtingBlockNear reading every block of the search one by one, as
// it did before it checked palettes: the reference the palette search must match.
func (s *Host) hurtingBlockNearCells(r *world.Region, lo, hi mgl32.Vec3) bool {
	y := lo[1] - hotProbe
	y0, y1 := hotFloor(y-1), hotFloor(y+1)
	rg := r.Dimension().Range()
	y0, y1 = max(y0, rg.Min()), min(y1, rg.Max())
	var cc world.ChunkCache
	for x := hotFloor(lo[0] - 1); x <= hotFloor(hi[0]+1); x++ {
		for z := hotFloor(lo[2] - 1); z <= hotFloor(hi[2]+1); z++ {
			for yy := y0; yy <= y1; yy++ {
				b, ok := r.CachedBlock(&cc, cube.Pos{x, yy, z}, 0)
				if !ok {
					break
				}
				if s.hurts(b) {
					return true
				}
			}
		}
	}
	return false
}

// TestHurtingBlockNearMatchesCells scatters magma and cactus over chunk and sub chunk
// borders and checks boxes all around them: the palette search finds a hurting block exactly
// when reading every block does.
func TestHurtingBlockNearMatchesCells(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	rnd := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // test data
	names := []string{blockname.Magma, blockname.Cactus, blockname.Stone, blockname.Air}
	var found, missed int
	var bad string
	onRegion(d, func(r *world.Region) {
		for round := range 40 {
			if round%10 == 0 {
				// Clear the area, then scatter a few blocks over the borders.
				air, _ := p.s.reg.Blocks.Block(blockname.Air)
				for x := -20; x < 20; x++ {
					for z := -20; z < 20; z++ {
						for yy := y - 20; yy < y+20; yy++ {
							r.SetBlock(cube.Pos{x, yy, z}, 0, air)
						}
					}
				}
			}
			for range 6 {
				b, _ := p.s.reg.Blocks.Block(names[rnd.IntN(len(names))])
				r.SetBlock(cube.Pos{rnd.IntN(36) - 18, y - 18 + rnd.IntN(36), rnd.IntN(36) - 18}, 0, b)
			}
			for range 400 {
				lo := mgl32.Vec3{rnd.Float32()*36 - 18, float32(y-18) + rnd.Float32()*36, rnd.Float32()*36 - 18}
				hi := lo.Add(mgl32.Vec3{rnd.Float32() * 2, rnd.Float32() * 2, rnd.Float32() * 2})
				want := p.s.hurtingBlockNearCells(r, lo, hi)
				if got := p.s.hurtingBlockNear(r, lo, hi); got != want {
					bad = fmt.Sprintf("box %v..%v: hurting block near %v, want %v", lo, hi, got, want)
					return
				}
				if want {
					found++
				} else {
					missed++
				}
			}
		}
	})
	if bad != "" {
		t.Fatal(bad)
	}
	if found == 0 || missed == 0 {
		t.Fatalf("%d boxes near a hurting block, %d not: the test checks nothing", found, missed)
	}
}

// TestHurtingBlockNearCost times the hot-block search for a cow-sized box on stone, as every
// mob runs it each tick, with the palette search and with every block read (go test -v shows
// both). The palette search must not allocate, which the race detector hides (alloctest.RaceDetector). Not
// parallel: other tests' allocations would count too.
func TestHurtingBlockNearCost(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	lo := mgl32.Vec3{7.55, float32(y + 1), 7.55}
	hi := lo.Add(mgl32.Vec3{0.9, 1.3, 0.9})
	onRegion(d, func(r *world.Region) {
		allocs := alloctest.PerCall(func() { p.s.hurtingBlockNear(r, lo, hi) })
		palette := testing.Benchmark(func(b *testing.B) {
			for b.Loop() {
				p.s.hurtingBlockNear(r, lo, hi)
			}
		})
		cells := testing.Benchmark(func(b *testing.B) {
			for b.Loop() {
				p.s.hurtingBlockNearCells(r, lo, hi)
			}
		})
		t.Logf("palette search %d ns/op, %v allocs/op; every block %d ns/op", palette.NsPerOp(), allocs, cells.NsPerOp())
		if allocs != 0 && !alloctest.RaceDetector() {
			t.Errorf("palette search allocates %v times per op", allocs)
		}
	})
}
