package circuit_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// holdLane is one row of TestPistonTridentKeepsItsBlock: a piston facing along step with
// three blocks in front, and a trident stuck in the top of the middle block, off from the
// face that leads by off.
type holdLane struct {
	// name is the way the piston pushes, for the failure message.
	name string
	// facing is the piston's facing_direction state.
	facing int32
	// step is one block along the push.
	step cube.Pos
	// piston is the piston's block.
	piston cube.Pos
	// off is how far in from the middle block's leading face the trident sticks.
	off float32
	// keeps is set where BDS keeps the trident stuck to the block it first stuck in (now the
	// first pushed block) through the push, so it floats once the blocks under it are gone.
	keeps bool
}

// at is the block k blocks along the push from the piston.
func (l holdLane) at(k int) cube.Pos {
	return l.piston.Add(cube.Pos{l.step[0] * k, 0, l.step[2] * k})
}

// along is how far p is along the push, from the piston's back face.
func (l holdLane) along(p mgl32.Vec3) float32 {
	switch {
	case l.step[0] > 0:
		return p[0] - float32(l.piston[0])
	case l.step[0] < 0:
		return float32(l.piston[0]+1) - p[0]
	case l.step[2] > 0:
		return p[2] - float32(l.piston[2])
	}
	return float32(l.piston[2]+1) - p[2]
}

// TestPistonTridentKeepsItsBlock checks a stuck trident pushed on top of a line of blocks
// against BDS 1.26.70 (script add-on, every tick logged; helix-bedrock/helix#10): in every
// direction it goes 1.5 blocks, but pushed north or west it stays stuck to the block it
// first stuck in, as the block moving in fills that block at half way, and pushed south
// or east it falls for a tick and sticks in the block under it.
func TestPistonTridentKeepsItsBlock(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 8, 16), true)
	defer ticket.Release()
	const oy = 100
	run := func(fn func(r *world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
	servertest.WaitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { ok = servertest.SquareLoaded(r, 2) })
		return ok
	})
	lanes := make([]holdLane, 0, 8)
	for i, off := range []float32{0.1, 0.5} {
		lanes = append(lanes,
			holdLane{name: "east", facing: 4, step: cube.Pos{1, 0, 0}, piston: cube.Pos{2, oy, 2 + 4*i}, off: off},
			holdLane{name: "west", facing: 5, step: cube.Pos{-1, 0, 0}, piston: cube.Pos{14, oy, 10 + 4*i}, off: off, keeps: true},
			holdLane{name: "south", facing: 2, step: cube.Pos{0, 0, 1}, piston: cube.Pos{18 + 4*i, oy, 2}, off: off},
			holdLane{name: "north", facing: 3, step: cube.Pos{0, 0, -1}, piston: cube.Pos{18 + 4*i, oy, 28}, off: off, keeps: true},
		)
	}
	blocks := s.Registry().Blocks
	place := func(r *world.Region, name string, states map[string]any, p cube.Pos) {
		id, ok := blocks.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		all := map[string]any{}
		for k, v := range blocks.States(id) {
			all[k] = v
		}
		for k, v := range states {
			all[k] = v
		}
		if id, ok = blocks.StateID(name, all); !ok {
			t.Fatalf("no state %s %v", name, states)
		}
		r.SetBlock(p, 0, id)
		r.UpdateNeighbours(p)
	}
	spec, ok := s.Host().ProjectileSpec(entityname.ThrownTrident)
	if !ok {
		t.Fatal("no trident")
	}
	spec.UncertaintyBase, spec.UncertaintyPerDifficulty = 0, 0
	tridents := make([]*world.Entity, len(lanes))
	run(func(r *world.Region) {
		for i, l := range lanes {
			place(r, blockname.Piston, map[string]any{statename.FacingDirection: l.facing}, l.piston)
			for k := 1; k <= 3; k++ {
				place(r, blockname.Stone, nil, l.at(k))
			}
			mid := l.at(2)
			at := mgl32.Vec3{float32(mid[0]) + 0.5, oy + 4, float32(mid[2]) + 0.5}
			switch {
			case l.step[0] > 0:
				at[0] = float32(mid[0]+1) - l.off
			case l.step[0] < 0:
				at[0] = float32(mid[0]) + l.off
			case l.step[2] > 0:
				at[2] = float32(mid[2]+1) - l.off
			default:
				at[2] = float32(mid[2]) + l.off
			}
			tridents[i] = s.Host().SpawnProjectile(d, spec, at, mgl32.Vec3{0, -1, 0}, 1.5, nil).Entity()
		}
	})
	var trace []string
	wait := func(n int64) {
		var tick int64
		run(func(r *world.Region) { tick = r.CurrentTick() })
		last := tick
		servertest.WaitFor(t, "ticks", func() bool {
			var now int64
			run(func(r *world.Region) {
				if now = r.CurrentTick(); now == last {
					return
				}
				last = now
				line := fmt.Sprintf("t%d", now-tick)
				for i, l := range lanes {
					p := tridents[i].Position()
					line += fmt.Sprintf(" | %s%.1f %.3f %.3f", l.name, l.off, l.along(p), p[1]-oy)
				}
				trace = append(trace, line)
			})
			return now >= tick+n
		})
	}
	// check wants each trident along+off blocks along, at height y when stuck where it
	// was, else fallen below the top of the blocks.
	check := func(what string, along float32, stuck func(l holdLane) bool) {
		for i, l := range lanes {
			var p mgl32.Vec3
			run(func(*world.Region) { p = tridents[i].Position() })
			want := along - l.off
			fell := p[1] < oy+0.9
			if math.Abs(float64(l.along(p)-want)) > 1e-3 || fell == stuck(l) {
				t.Errorf("%s: %s %.1f trident at %.3f, y %.3f; want %.3f, stuck %v\n%s", what, l.name, l.off, l.along(p), p[1]-oy, want, stuck(l), strings.Join(trace[max(len(trace)-30, 0):], "\n"))
			}
		}
	}
	wait(40)
	check("stuck", 3, func(holdLane) bool { return true })
	run(func(r *world.Region) {
		for _, l := range lanes {
			place(r, blockname.RedstoneBlock, nil, l.at(-1))
		}
	})
	wait(15)
	check("pushed", 4.5, func(holdLane) bool { return true })
	// Break the blocks under it; the first pushed block, now where it first stuck, stays.
	run(func(r *world.Region) {
		for _, l := range lanes {
			place(r, blockname.Air, nil, l.at(3))
			place(r, blockname.Air, nil, l.at(4))
		}
	})
	wait(15)
	check("blocks under gone", 4.5, func(l holdLane) bool { return l.keeps })
	run(func(r *world.Region) {
		for _, l := range lanes {
			place(r, blockname.Air, nil, l.at(2))
		}
	})
	wait(15)
	check("first block gone", 4.5, func(holdLane) bool { return false })
}
