package structure_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// site is a structure.Site that only sets blocks and remembers the block entities.
type site struct{ entities map[cube.Pos]map[string]any }

// Replace does nothing.
func (site) Replace(*world.Region, cube.Pos, uint32, uint32) {}

// Set sets the block.
func (site) Set(r *world.Region, pos cube.Pos, block uint32) { r.SetBlock(pos, 0, block) }

// SetBlockEntity remembers saved.
func (s site) SetBlockEntity(_ *world.Region, pos cube.Pos, saved map[string]any, _ structure.Turn) {
	s.entities[pos] = saved
}

// stones is a structure of size with stone in every cell.
func stones(t *testing.T, blocks *registry.Blocks, size [3]int32) *mcdb.StructureTemplate {
	t.Helper()
	stone, ok := blocks.Block(blockname.Stone)
	if !ok {
		t.Fatal("no stone")
	}
	s := mcdb.NewStructureTemplate(size, [3]int32{})
	s.Palette = []map[string]any{{nbtkey.BlockName: blockname.Stone, nbtkey.States: blocks.States(stone), nbtkey.Version: blocks.Version(stone)}}
	for i := range s.Layers[0] {
		s.Layers[0][i] = 0
	}
	return s
}

// TestAnimationResumes stops an animated load after every tick and goes on from what was
// saved: no cell is left out or placed twice.
func TestAnimationResumes(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	size := [3]int32{3, 5, 2}
	tpl := stones(t, reg.Blocks, size)
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		for _, mode := range []uint8{protocol.AnimationModeLayers, protocol.AnimationModeBlocks} {
			for _, total := range []int32{1, 7, 20, 100} {
				pl := structure.NewPlacement(reg.Blocks, nil, tpl, cube.Pos{4, 100, 4}, structure.Load{IncludeBlocks: true, AnimationMode: mode, AnimationTicks: total, Integrity: 100})
				for stop := range total {
					seen := map[cube.Pos]int{}
					count := func(placed []cube.Pos) {
						for _, pos := range placed {
							seen[pos]++
						}
					}
					run := pl.Animate(0)
					for range stop {
						run.Tick(r, site{}, count)
					}
					run = pl.Animate(run.Placed())
					// It may repeat the wait before the next cell, so it can end a little later.
					for i := int32(0); i < total && !run.Done(); i++ {
						run.Tick(r, site{}, count)
					}
					if !run.Done() || len(seen) != int(size[0]*size[1]*size[2]) {
						t.Errorf("mode %d over %d ticks, stopped at %d: done %v with %d cells", mode, total, stop, run.Done(), len(seen))
					}
					for pos, n := range seen {
						if n != 1 {
							t.Errorf("mode %d over %d ticks, stopped at %d: %v placed %d times", mode, total, stop, pos, n)
						}
					}
				}
			}
		}
	})
}

// TestPairTurns checks that a double chest's halves still point at each other when it is
// placed elsewhere and turned.
func TestPairTurns(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	tpl := stones(t, reg.Blocks, [3]int32{2, 1, 3})
	tpl.Origin = [3]int32{100, 60, -20}
	tpl.PositionData[0] = map[string]any{nbtkey.BlockEntityData: map[string]any{nbtkey.PairX: int32(101), nbtkey.PairZ: int32(-20)}}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		s := site{entities: map[cube.Pos]map[string]any{}}
		load := structure.Load{Turn: structure.Turn{Rotation: 1}, IncludeBlocks: true, Integrity: 100}
		structure.NewPlacement(reg.Blocks, nil, tpl, cube.Pos{8, 100, 8}, load).Place(r, s)
		saved := s.entities[cube.Pos{10, 100, 8}]
		if x, z := saved[nbtkey.PairX], saved[nbtkey.PairZ]; x != int32(10) || z != int32(9) {
			t.Errorf("partner at %v, %v, want 10, 9 (%v)", x, z, s.entities)
		}
	})
}
