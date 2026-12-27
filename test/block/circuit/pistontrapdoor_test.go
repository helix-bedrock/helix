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

// trapdoorLane is one copy of the scene of TestPistonTridentOnTrapdoor, built along step:
// cell 0 has a sticky piston facing down two blocks up with concrete under its arm, cell 1 a
// sticky piston one block up facing along step, cell 2 a closed bottom trapdoor under that
// piston's arm and cell 3 a two-high slime column.
type trapdoorLane struct {
	// name is the way the second piston pushes, for the failure message.
	name string
	// facing is the second piston's facing_direction state.
	facing int32
	// step is one block along the second piston's push.
	step cube.Pos
	// side is one block across the push, where the second piston's power goes.
	side cube.Pos
	// base is cell 0 at the trapdoor's height.
	base cube.Pos
	// back is set for the pushes toward -x or -z, where BDS keeps the trident stuck to the
	// trapdoor's old cell while the slime fills it.
	back bool
}

// cell is the block k cells along the push and dy up from the lane's base.
func (l trapdoorLane) cell(k, dy int) cube.Pos {
	return l.base.Add(cube.Pos{l.step[0] * k, dy, l.step[2] * k})
}

// along is how far p is along the push from the concrete's leading face.
func (l trapdoorLane) along(p mgl32.Vec3) float32 {
	face := l.cell(1, 0)
	if l.back {
		face = l.cell(0, 0)
	}
	return (p[0]-float32(face[0]))*float32(l.step[0]) + (p[2]-float32(face[2]))*float32(l.step[2])
}

// trapdoorWant is where BDS has the trident a while after one step of the scene: along the
// push and up from the trapdoor's floor, or fallen into the void.
type trapdoorWant struct {
	// along and y are the trident's place, as along and up from the lane's base.
	along, y float32
	// fell is set when the trident has fallen out of the scene.
	fell bool
}

// TestPistonTridentOnTrapdoor checks the setup of helix-bedrock/helix#70 against BDS 1.26.70
// (script add-on, every tick logged): a trident stuck in a trapdoor, which the second piston's
// slime column pulls over to the concrete and the first piston lifts.
func TestPistonTridentOnTrapdoor(t *testing.T) {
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
	lanes := []trapdoorLane{
		{name: "north", facing: 3, step: cube.Pos{0, 0, -1}, side: cube.Pos{1, 0, 0}, base: cube.Pos{4, oy, 12}, back: true},
		{name: "south", facing: 2, step: cube.Pos{0, 0, 1}, side: cube.Pos{1, 0, 0}, base: cube.Pos{10, oy, 4}},
		{name: "east", facing: 4, step: cube.Pos{1, 0, 0}, side: cube.Pos{0, 0, 1}, base: cube.Pos{16, oy, 4}},
		{name: "west", facing: 5, step: cube.Pos{-1, 0, 0}, side: cube.Pos{0, 0, 1}, base: cube.Pos{28, oy, 10}, back: true},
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
	firstPower := func(l trapdoorLane) cube.Pos { return l.cell(0, 3) }
	secondPower := func(l trapdoorLane) cube.Pos { return l.cell(1, 1).Add(l.side) }
	spec, ok := s.Host().ProjectileSpec(entityname.ThrownTrident)
	if !ok {
		t.Fatal("no trident")
	}
	spec.UncertaintyBase, spec.UncertaintyPerDifficulty = 0, 0
	// off is how far the trident sticks in from the trapdoor's edge facing the first piston.
	const off = 0.45
	tridents := make([]*world.Entity, len(lanes))
	run(func(r *world.Region) {
		for i, l := range lanes {
			place(r, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(cube.FaceDown)}, l.cell(0, 2))
			place(r, blockname.WhiteConcrete, nil, l.cell(0, 0))
			place(r, blockname.StickyPiston, map[string]any{statename.FacingDirection: l.facing}, l.cell(1, 1))
			place(r, blockname.Trapdoor, nil, l.cell(2, 0))
			place(r, blockname.Slime, nil, l.cell(3, 1))
			place(r, blockname.Slime, nil, l.cell(3, 0))
			place(r, blockname.RedstoneBlock, nil, firstPower(l))
			c := l.cell(2, 0)
			at := mgl32.Vec3{float32(c[0]) + 0.5, oy + 4, float32(c[2]) + 0.5}
			switch {
			case l.step[0] > 0:
				at[0] = float32(c[0]) + off
			case l.step[0] < 0:
				at[0] = float32(c[0]+1) - off
			case l.step[2] > 0:
				at[2] = float32(c[2]) + off
			default:
				at[2] = float32(c[2]+1) - off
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
					line += fmt.Sprintf(" | %s %.3f %.3f %v", l.name, l.along(p), p[1]-oy, tridents[i].OnGround())
				}
				trace = append(trace, line)
			})
			return now >= tick+n
		})
	}
	setPower := func(at func(trapdoorLane) cube.Pos, name string) {
		run(func(r *world.Region) {
			for _, l := range lanes {
				place(r, name, nil, at(l))
			}
		})
	}
	check := func(what string, want func(l trapdoorLane) trapdoorWant) {
		for i, l := range lanes {
			var p mgl32.Vec3
			run(func(*world.Region) { p = tridents[i].Position() })
			w := want(l)
			fell := p[1] < oy-1
			if fell != w.fell || !w.fell && (math.Abs(float64(l.along(p)-w.along)) > 1e-3 || math.Abs(float64(p[1]-oy-w.y)) > 1e-2) {
				t.Errorf("%s: %s trident at %.3f, y %.3f; want %+v\n%s", what, l.name, l.along(p), p[1]-oy, w, strings.Join(trace[max(len(trace)-30, 0):], "\n"))
			}
		}
	}
	// stuck is the trident stuck in the trapdoor's top.
	const stuck = 0.183
	wait(40)
	check("stuck", func(trapdoorLane) trapdoorWant { return trapdoorWant{along: 1 + off, y: stuck} })
	steps := []struct {
		what  string
		power func(trapdoorLane) cube.Pos
		block string
		want  func(l trapdoorLane) trapdoorWant
	}{
		{"second piston extends", secondPower, blockname.RedstoneBlock, func(trapdoorLane) trapdoorWant { return trapdoorWant{along: 1 + off, y: stuck} }},
		{"second piston pulls the slime", secondPower, blockname.Air, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 0, y: stuck}
			}
			return trapdoorWant{along: 0.375, y: stuck}
		}},
		{"first piston lifts the concrete", firstPower, blockname.Air, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 0, y: 1}
			}
			return trapdoorWant{along: 0.375, y: stuck}
		}},
		{"second piston pushes the slime", secondPower, blockname.RedstoneBlock, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 0, y: 1}
			}
			return trapdoorWant{fell: true}
		}},
		{"second piston pulls the slime again", secondPower, blockname.Air, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 1.125, y: 1}
			}
			return trapdoorWant{fell: true}
		}},
		{"second piston pushes the slime again", secondPower, blockname.RedstoneBlock, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 3.125, y: 1}
			}
			return trapdoorWant{fell: true}
		}},
	}
	for _, st := range steps {
		setPower(st.power, st.block)
		wait(30)
		check(st.what, st.want)
	}
}
