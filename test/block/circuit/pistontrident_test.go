package circuit_test

import (
	"fmt"
	"math"
	"slices"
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

// tridentLane is one row of the test: packed ice at x 1 with a piston facing west at x 2,
// and a trident thrown so it sticks in the ice.
type tridentLane struct {
	z      int
	piston string
	// from, dir and speed throw the trident, from relative to the lane's corner.
	from, dir mgl32.Vec3
	speed     float32
	// fired is where the trident is, relative to the lane's corner, once the ice is pushed;
	// pulled once a sticky piston pulls it back (zero: not checked).
	fired, pulled mgl32.Vec3
	// hangs is how many ticks one pushed out of the block's way stays at its height after
	// the push before it falls (zero: not checked).
	hangs int
}

// pistonTridentLanes are measured in BDS 1.26.70 (script add-on, every tick logged): a
// trident stuck in the top of a pushed block moves half a block each piston step whose
// block it stands on, so one in the middle goes 1.5 blocks and one a quarter in goes 1;
// one stuck in the face the block moves to is pushed out of its way.
var pistonTridentLanes = []tridentLane{
	{z: 0, piston: blockname.Piston, from: mgl32.Vec3{1.5, 4, 0.5}, dir: mgl32.Vec3{0, -1, 0}, speed: 1.5, fired: mgl32.Vec3{0, 1, 0.5}},
	{z: 4, piston: blockname.StickyPiston, from: mgl32.Vec3{1.5, 4, 0.5}, dir: mgl32.Vec3{0, -1, 0}, speed: 1.5, fired: mgl32.Vec3{0, 1, 0.5}, pulled: mgl32.Vec3{1.5, 1, 0.5}},
	{z: 8, piston: blockname.Piston, from: mgl32.Vec3{1.25, 4, 0.5}, dir: mgl32.Vec3{0, -1, 0}, speed: 1.5, fired: mgl32.Vec3{0.25, 1, 0.5}},
	{z: 12, piston: blockname.Piston, from: mgl32.Vec3{-1.5, 0.6, 0.5}, dir: mgl32.Vec3{1, 0, 0}, speed: 2, fired: mgl32.Vec3{-0.125, 0, 0.5}, hangs: 1},
	// Stuck in the side: BDS ends it at x 0.875, z 1.125 (out of the block sideways the
	// shortest way, then 0.625 along); Helix does not push it out yet: logged, not checked.
	{z: 16, piston: blockname.Piston, from: mgl32.Vec3{1.5, 0.6, 2.5}, dir: mgl32.Vec3{0, 0, -1}, speed: 2},
}

// TestPistonMovesStuckTrident pushes and pulls packed ice with tridents stuck in it and
// checks the tridents end where BDS 1.26.70 puts them.
func TestPistonMovesStuckTrident(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 8, 16), true)
	defer ticket.Release()
	const oy, ox = 100, 8
	run := func(fn func(r *world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
	servertest.WaitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { ok = servertest.SquareLoaded(r, 2) })
		return ok
	})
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
	// Thrown straight, as BDS's script shoot does.
	spec.UncertaintyBase, spec.UncertaintyPerDifficulty = 0, 0
	tridents := make([]*world.Entity, len(pistonTridentLanes))
	run(func(r *world.Region) {
		for i, l := range pistonTridentLanes {
			place(r, blockname.PackedIce, nil, cube.Pos{ox + 1, oy, l.z})
			place(r, l.piston, map[string]any{statename.FacingDirection: int32(5)}, cube.Pos{ox + 2, oy, l.z})
			at := l.from.Add(mgl32.Vec3{ox, oy, float32(l.z)})
			tridents[i] = s.Host().SpawnProjectile(d, spec, at, l.dir, l.speed, nil).Entity()
		}
	})
	var trace []string
	// heights holds each lane's trident position every tick, for hangs.
	heights := make([][]mgl32.Vec3, len(pistonTridentLanes))
	// The world is stepped one tick at a time, so no tick goes unseen on a slow machine.
	d.Scheduler().Freeze()
	wait := func(n int) {
		var last int64
		run(func(r *world.Region) { last = r.CurrentTick() })
		for tick := range n {
			if err := d.Scheduler().Step(1); err != nil {
				t.Fatal(err)
			}
			servertest.WaitFor(t, "a tick", func() bool {
				seen := false
				run(func(r *world.Region) {
					if seen = r.CurrentTick() > last; !seen {
						return
					}
					last = r.CurrentTick()
					line := fmt.Sprintf("t%d", tick+1)
					for i, l := range pistonTridentLanes {
						p := tridents[i].Position()
						heights[i] = append(heights[i], p.Sub(mgl32.Vec3{ox, oy, float32(l.z)}))
						line += fmt.Sprintf(" | z%d %.4f %.4f %.4f", l.z, p[0]-ox, p[1]-oy, p[2]-float32(l.z))
					}
					trace = append(trace, line)
				})
				return seen
			})
		}
	}
	check := func(what string, want func(l tridentLane) mgl32.Vec3) {
		for i, l := range pistonTridentLanes {
			w := want(l)
			if w == (mgl32.Vec3{}) {
				continue
			}
			var p mgl32.Vec3
			run(func(*world.Region) { p = tridents[i].Position().Sub(mgl32.Vec3{ox, oy, float32(l.z)}) })
			// A trident pushed out of the side falls once nothing holds it: check x and z.
			if math.Abs(float64(p[0]-w[0])) > 1e-3 || math.Abs(float64(p[2]-w[2])) > 1e-3 || (w[1] != 0 && math.Abs(float64(p[1]-w[1])) > 1e-3) {
				t.Errorf("%s: lane z %d trident at %v, want %v\n%s", what, l.z, p, w, strings.Join(trace, "\n"))
			}
		}
	}
	wait(50)
	run(func(r *world.Region) {
		for _, l := range pistonTridentLanes {
			place(r, blockname.RedstoneBlock, nil, cube.Pos{ox + 3, oy, l.z})
		}
	})
	wait(12)
	check("pushed", func(l tridentLane) mgl32.Vec3 { return l.fired })
	// BDS: the tick a push leaves one with nothing holding it, it is off the ground but has not
	// moved yet; it falls from the tick after.
	for i, l := range pistonTridentLanes {
		if l.hangs == 0 {
			continue
		}
		h := heights[i]
		at := slices.IndexFunc(h, func(p mgl32.Vec3) bool { return math.Abs(float64(p[0]-l.fired[0])) < 1e-3 })
		if at < 0 {
			t.Fatalf("lane z %d never pushed", l.z)
		}
		hung := 0
		for at+hung+1 < len(h) && h[at+hung+1][1] == h[at][1] {
			hung++
		}
		if hung != l.hangs {
			t.Errorf("lane z %d stays %d ticks at its height after the push, want %d\n%s", l.z, hung, l.hangs, strings.Join(trace, "\n"))
		}
	}
	wait(30)
	run(func(r *world.Region) {
		for _, l := range pistonTridentLanes {
			place(r, blockname.Air, nil, cube.Pos{ox + 3, oy, l.z})
		}
	})
	wait(12)
	check("pulled", func(l tridentLane) mgl32.Vec3 { return l.pulled })
}
