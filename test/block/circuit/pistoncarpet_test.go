package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// As BDS, a carpet on a slime or honey block a sticky piston pushes rides along and comes back
// with the pull: a block that loses its holder breaks a queued tick later, when the glue block is
// already moving under it (helix-bedrock/helix#70).
func TestPistonCarpetRidesGlue(t *testing.T) {
	t.Parallel()
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 8, 16), true)
	defer ticket.Release()
	run := func(fn func(r *world.Region)) { regiontest.Run(d, mcdb.ChunkPos{}, fn) }
	servertest.WaitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { ok = servertest.SquareLoaded(r, 2) })
		return ok
	})
	blocks := s.Registry().Blocks
	set := func(r *world.Region, name string, states map[string]any, p cube.Pos) {
		id, ok := blocks.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		all := blocks.States(blocks.Default(id))
		for k, v := range states {
			all[k] = v
		}
		if id, ok = blocks.StateID(name, all); !ok {
			t.Fatalf("no state %s %v", name, states)
		}
		r.SetBlock(p, 0, id)
		r.UpdateNeighbours(p)
	}
	nameAt := func(r *world.Region, p cube.Pos) string {
		b, _ := r.Block(p, 0)
		return blocks.Name(b)
	}
	const oy = 100
	// Each lane: power, sticky piston pushing east, two glue blocks, the carpet on the k-th one.
	type lane struct {
		glue string
		k    int
		base cube.Pos
	}
	// glueBlocks is how many glue blocks stand in front of each piston, the carpet on one of them.
	const glueBlocks = 2
	glues := []string{blockname.Slime, blockname.HoneyBlock}
	lanes := make([]lane, 0, glueBlocks*len(glues))
	for i, glue := range glues {
		for k := range glueBlocks {
			lanes = append(lanes, lane{glue, k, cube.Pos{0, oy, 4 * (glueBlocks*i + k)}})
		}
	}
	cell := func(l lane, n int) cube.Pos { return l.base.Add(cube.Pos{n, 0, 0}) }
	carpet := func(l lane, moved int) cube.Pos { return cell(l, 2+l.k+moved).Side(cube.FaceUp) }
	run(func(r *world.Region) {
		for _, l := range lanes {
			// A piston's facing_direction names the face its back is on: west pushes east.
			set(r, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(cube.FaceWest)}, cell(l, 1))
			set(r, l.glue, nil, cell(l, 2))
			set(r, l.glue, nil, cell(l, 3))
			set(r, blockname.WhiteCarpet, nil, carpet(l, 0))
		}
	})
	check := func(what string, moved int) {
		run(func(r *world.Region) {
			for _, l := range lanes {
				if n := nameAt(r, carpet(l, moved)); n != blockname.WhiteCarpet {
					t.Errorf("%s: %s lane, carpet on glue block %d: %s, want the carpet", what, l.glue, l.k+1, n)
				}
			}
		})
	}
	// settled holds once every lane's glue ends at cell n and the one past it is empty.
	settled := func(n int) func(r *world.Region) bool {
		return func(r *world.Region) bool {
			for _, l := range lanes {
				if nameAt(r, cell(l, n)) != l.glue || nameAt(r, cell(l, n+1)) != blockname.Air {
					return false
				}
			}
			return true
		}
	}
	run(func(r *world.Region) {
		for _, l := range lanes {
			set(r, blockname.RedstoneBlock, nil, l.base)
		}
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, settled(4))
	check("pushed", 1)
	run(func(r *world.Region) {
		for _, l := range lanes {
			set(r, blockname.Air, nil, l.base)
		}
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, settled(3))
	check("pulled", 0)
}
