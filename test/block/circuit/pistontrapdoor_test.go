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

const (
	// trapdoorOff is how far the trident sticks in from the trapdoor's edge facing the first
	// piston.
	trapdoorOff = 0.45
	// trapdoorTop is the height of a closed bottom trapdoor's top.
	trapdoorTop = 3.0 / 16
	// sideFrom and sideSpeed are where a side throw starts, in blocks across the lane, and its
	// speed in blocks per tick.
	sideFrom, sideSpeed = 2.5, 2.0
	// sideUpOpen and sideUpUnder are how high above the trapdoor a side throw starts: over the
	// open trapdoor, and under the second piston once the trapdoor was pulled below it.
	sideUpOpen, sideUpUnder = 1.4, 0.5
)

// mark is the point at height y in cell c where the trident is aimed: trapdoorOff in from the
// edge facing the first piston, centred across.
func (l trapdoorLane) mark(c cube.Pos, y float32) mgl32.Vec3 {
	at := mgl32.Vec3{float32(c[0]) + 0.5, y, float32(c[2]) + 0.5}
	switch {
	case l.step[0] > 0:
		at[0] = float32(c[0]) + trapdoorOff
	case l.step[0] < 0:
		at[0] = float32(c[0]+1) - trapdoorOff
	case l.step[2] > 0:
		at[2] = float32(c[2]) + trapdoorOff
	default:
		at[2] = float32(c[2]+1) - trapdoorOff
	}
	return at
}

// across is how far p is across the lane from the base cell's low side.
func (l trapdoorLane) across(p mgl32.Vec3) float32 {
	return (p[0]-float32(l.base[0]))*float32(l.side[0]) + (p[2]-float32(l.base[2]))*float32(l.side[2])
}

// trapdoorWant is where BDS has the trident a while after one step of the scene: along the
// push and up from the trapdoor's floor, or fallen into the void.
type trapdoorWant struct {
	// along and y are the trident's place, as along and up from the lane's base.
	along, y float32
	// fell is set when the trident has fallen out of the scene.
	fell bool
	// straight is set when it fell straight down at along.
	straight bool
}

// trapdoorStep is one step of the scene: a piston powered or unpowered, and where BDS has
// the tridents 30 ticks later.
type trapdoorStep struct {
	what string
	// first is set when the step powers the first piston, not the second.
	first bool
	// block is what is put at the piston's power: a redstone block or air.
	block string
	want  func(l trapdoorLane) trapdoorWant
	// fresh is where BDS has the trident put on the trapdoor after the first pull, nil
	// before it is there.
	fresh func(l trapdoorLane) trapdoorWant
}

// TestPistonTridentOnTrapdoor checks the setup of helix-bedrock/helix#70 against BDS 1.26.70
// (script add-on, every tick logged): a trident stuck in a trapdoor, which the second piston's
// slime column pulls over to the concrete and the first piston lifts.
func TestPistonTridentOnTrapdoor(t *testing.T) {
	runTrapdoorScene(t, append(trapdoorPull(), []trapdoorStep{
		{"first piston lifts the concrete", true, blockname.Air, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 0, y: 1}
			}
			return trapdoorWant{along: 0.375, y: trapdoorStuck}
		}, func(trapdoorLane) trapdoorWant { return trapdoorWant{along: trapdoorOff, y: trapdoorStuck} }},
		{"second piston pushes the slime", false, blockname.RedstoneBlock, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 0, y: 1}
			}
			return trapdoorWant{fell: true}
		}, func(trapdoorLane) trapdoorWant { return trapdoorWant{fell: true} }},
		{"second piston pulls the slime again", false, blockname.Air, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 1.125, y: 1}
			}
			return trapdoorWant{fell: true}
		}, func(trapdoorLane) trapdoorWant { return trapdoorWant{fell: true} }},
		{"second piston pushes the slime again", false, blockname.RedstoneBlock, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 3.125, y: 1}
			}
			return trapdoorWant{fell: true}
		}, func(trapdoorLane) trapdoorWant { return trapdoorWant{fell: true} }},
	}...))
}

// TestPistonTridentPushedBack is helix-bedrock/helix#70's third report against BDS 1.26.70:
// the second piston pulls the slime and trapdoor, a new trident goes onto the trapdoor, and
// the second piston pushes them back with the first piston never moved. The moving slime
// block stops every trident at its back face, so none is thrown: all fall straight down.
func TestPistonTridentPushedBack(t *testing.T) {
	// slimeBack is where BDS has every trident: its box against the moving slime's back face.
	const slimeBack = 0.875
	fall := func(trapdoorLane) trapdoorWant { return trapdoorWant{along: slimeBack, fell: true, straight: true} }
	runTrapdoorScene(t, append(trapdoorPull(), trapdoorStep{"second piston pushes the slime back", false, blockname.RedstoneBlock, fall, fall}))
}

// trapdoorStuck is the height of a trident stuck in the trapdoor's top.
const trapdoorStuck = 0.183

// trapdoorPull is the start of every scene: the second piston extends, then pulls the slime
// and trapdoor over to the concrete. A new trident goes onto the trapdoor after it.
func trapdoorPull() []trapdoorStep {
	return []trapdoorStep{
		{"second piston extends", false, blockname.RedstoneBlock, func(trapdoorLane) trapdoorWant {
			return trapdoorWant{along: 1 + trapdoorOff, y: trapdoorStuck}
		}, nil},
		{"second piston pulls the slime", false, blockname.Air, func(l trapdoorLane) trapdoorWant {
			if l.back {
				return trapdoorWant{along: 0, y: trapdoorStuck}
			}
			return trapdoorWant{along: 0.375, y: trapdoorStuck}
		}, nil},
	}
}

// runTrapdoorScene builds the scene in all four directions, throws the tridents and runs
// steps, checking each against BDS.
func runTrapdoorScene(t *testing.T, steps []trapdoorStep) {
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
	const off = trapdoorOff
	// throwOn throws a trident straight down from height y onto the trapdoor in cell c, off in
	// from its edge facing the first piston.
	throwOn := func(c cube.Pos, y float32, l trapdoorLane) *world.Entity {
		at := l.mark(c, y)
		return s.Host().SpawnProjectile(d, spec, at, mgl32.Vec3{0, -1, 0}, 1.5, nil).Entity()
	}
	// throwFromSide throws a trident the way a player beside the lane does: from sideFrom
	// blocks across and up cells above the trapdoor's top in cell c, at the same point.
	throwFromSide := func(c cube.Pos, up float32, l trapdoorLane) *world.Entity {
		to := l.mark(c, oy+trapdoorTop)
		from := to.Add(mgl32.Vec3{float32(l.side[0]), 0, float32(l.side[2])}.Mul(sideFrom)).Add(mgl32.Vec3{0, up, 0})
		return s.Host().SpawnProjectile(d, spec, from, to.Sub(from).Normalize(), sideSpeed, nil).Entity()
	}
	tridents := make([]*world.Entity, len(lanes))
	// sideFirst and sideFresh are the same tridents thrown from beside the lane, as a player
	// does: one with the first, one with the new trident.
	sideFirst, sideFresh := make([]*world.Entity, len(lanes)), make([]*world.Entity, len(lanes))
	// checkAcross checks where across the lane the side throws stuck.
	checkAcross := func(what string, set []*world.Entity, want float32) {
		for i, l := range lanes {
			var p mgl32.Vec3
			run(func(*world.Region) { p = set[i].Position() })
			if math.Abs(float64(l.across(p)-want)) > 1e-3 {
				t.Errorf("%s: %s side trident %.3f across, want %.3f", what, l.name, l.across(p), want)
			}
		}
	}
	run(func(r *world.Region) {
		for i, l := range lanes {
			place(r, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(cube.FaceDown)}, l.cell(0, 2))
			place(r, blockname.WhiteConcrete, nil, l.cell(0, 0))
			place(r, blockname.StickyPiston, map[string]any{statename.FacingDirection: l.facing}, l.cell(1, 1))
			place(r, blockname.Trapdoor, nil, l.cell(2, 0))
			place(r, blockname.Slime, nil, l.cell(3, 1))
			place(r, blockname.Slime, nil, l.cell(3, 0))
			place(r, blockname.RedstoneBlock, nil, firstPower(l))
			tridents[i] = throwOn(l.cell(2, 0), oy+4, l)
			sideFirst[i] = throwFromSide(l.cell(2, 0), sideUpOpen, l)
		}
	})
	// fresh are the tridents of helix-bedrock/helix#70's second report: put on the trapdoor
	// once the second piston has pulled it under itself.
	fresh := make([]*world.Entity, len(lanes))
	var trace []string
	// wait lets n ticks run. It counts the ticks it sees run, not the clock: a server that fell
	// behind skips tick numbers in which nothing moved.
	wait := func(n int) {
		var tick int64
		run(func(r *world.Region) { tick = r.CurrentTick() })
		last, ran := tick, 0
		servertest.WaitFor(t, "ticks", func() bool {
			run(func(r *world.Region) {
				now := r.CurrentTick()
				if now == last {
					return
				}
				last = now
				ran++
				line := fmt.Sprintf("t%d", now-tick)
				for i, l := range lanes {
					p := tridents[i].Position()
					line += fmt.Sprintf(" | %s %.3f %.3f %v", l.name, l.along(p), p[1]-oy, tridents[i].OnGround())
					if fresh[i] != nil {
						p = fresh[i].Position()
						line += fmt.Sprintf(" new %.3f %.3f %v", l.along(p), p[1]-oy, fresh[i].OnGround())
					}
				}
				trace = append(trace, line)
			})
			return ran >= n
		})
	}
	setPower := func(at func(trapdoorLane) cube.Pos, name string) {
		run(func(r *world.Region) {
			for _, l := range lanes {
				place(r, name, nil, at(l))
			}
		})
	}
	check := func(what string, set []*world.Entity, want func(l trapdoorLane) trapdoorWant) {
		for i, l := range lanes {
			var p mgl32.Vec3
			run(func(*world.Region) { p = set[i].Position() })
			w := want(l)
			fell := p[1] < oy-1
			miss := math.Abs(float64(l.along(p) - w.along))
			if fell != w.fell || (!w.fell || w.straight) && miss > 1e-3 || !w.fell && math.Abs(float64(p[1]-oy-w.y)) > 1e-2 {
				t.Errorf("%s: %s trident at %.3f, y %.3f; want %+v\n%s", what, l.name, l.along(p), p[1]-oy, w, strings.Join(trace[max(len(trace)-30, 0):], "\n"))
			}
		}
	}
	const stuck = trapdoorStuck
	// sideOpenAcross and sideUnderAcross are where across the lane BDS has the side throws
	// stuck.
	const sideOpenAcross, sideUnderAcross = 0.563, 0.590
	wait(40)
	check("stuck", tridents, func(trapdoorLane) trapdoorWant { return trapdoorWant{along: 1 + off, y: stuck} })
	check("stuck (side throw)", sideFirst, func(trapdoorLane) trapdoorWant { return trapdoorWant{along: 1 + off, y: stuck} })
	checkAcross("stuck (side throw)", sideFirst, sideOpenAcross)
	// firstPull is the step after which the new trident goes onto the trapdoor, now under the
	// second piston; freshHeight is where it is thrown from, below that piston.
	const firstPull, freshHeight = 1, 0.6
	for i, st := range steps {
		power := secondPower
		if st.first {
			power = firstPower
		}
		setPower(power, st.block)
		wait(30)
		check(st.what, tridents, st.want)
		check(st.what+" (side throw)", sideFirst, st.want)
		if st.fresh != nil {
			check(st.what+" (new trident)", fresh, st.fresh)
			check(st.what+" (new side throw)", sideFresh, st.fresh)
		}
		if i == firstPull {
			run(func(*world.Region) {
				for j, l := range lanes {
					fresh[j] = throwOn(l.cell(1, 0), oy+freshHeight, l)
					sideFresh[j] = throwFromSide(l.cell(1, 0), sideUpUnder, l)
				}
			})
			wait(5)
			check("new trident put on the pulled trapdoor", fresh, func(trapdoorLane) trapdoorWant { return trapdoorWant{along: off, y: stuck} })
			check("new side throw onto the pulled trapdoor", sideFresh, func(trapdoorLane) trapdoorWant { return trapdoorWant{along: off, y: stuck} })
			checkAcross("new side throw onto the pulled trapdoor", sideFresh, sideUnderAcross)
		}
	}
}
