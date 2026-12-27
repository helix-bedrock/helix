package circuit_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestPistonPushDownGrounds pushes a block down onto flying projectiles above a floor: the
// push that the floor stops sets them on the ground, so they stay on the floor with no speed
// and hit nothing, as on BDS 1.26.70 (helix-bedrock/helix#70).
func TestPistonPushDownGrounds(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 8, 16), true)
	defer ticket.Release()
	const oy, oz = 100, 8
	// at is how high above its floor each projectile starts, and speed its sideways speed: high
	// enough that the falling ones are still in the air when the push reaches them.
	at, speed := float32(1.6), float32(0.002)
	kinds := []string{entityname.WindChargeProjectile, entityname.Snowball, entityname.Arrow}
	run := func(fn func(r *world.Region)) { regiontest.Run(d, mcdb.ChunkPos{}, fn) }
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
	lane := func(i int) int { return 1 + i*3 }
	shots := make([]*player.Projectile, len(kinds))
	run(func(r *world.Region) {
		// A projectile that never stuck lies where the world's origin block holds it, which
		// is solid in BDS's world, as here.
		place(r, blockname.Stone, nil, cube.Pos{})
		for i, k := range kinds {
			x := lane(i)
			place(r, blockname.Stone, nil, cube.Pos{x, oy, oz})
			place(r, blockname.Stone, nil, cube.Pos{x, oy + 2, oz})
			place(r, blockname.Piston, map[string]any{statename.FacingDirection: int32(cube.FaceDown)}, cube.Pos{x, oy + 3, oz})
			spec, ok := s.Host().ProjectileSpec(k)
			if !ok {
				t.Fatalf("no %s", k)
			}
			spec.UncertaintyBase, spec.UncertaintyPerDifficulty = 0, 0
			from := mgl32.Vec3{float32(x) + 0.5, oy + at, oz + 0.5}
			shots[i] = s.Host().SpawnProjectile(d, spec, from, mgl32.Vec3{1, 0, 0}, speed, nil)
		}
	})
	d.Scheduler().Freeze()
	var trace []string
	step := func(tick int) {
		var last int64
		run(func(r *world.Region) { last = r.CurrentTick() })
		if err := d.Scheduler().Step(1); err != nil {
			t.Fatal(err)
		}
		servertest.WaitFor(t, "a tick", func() bool {
			seen := false
			run(func(r *world.Region) {
				if seen = r.CurrentTick() > last; seen {
					line := fmt.Sprintf("t%d", tick)
					for i, sh := range shots {
						e := sh.Entity()
						line += fmt.Sprintf(" | %s %v %.4f v %v g %v", kinds[i], e != nil && e.Region() != nil, e.Position()[1]-oy, sh.Velocity(), e.OnGround())
					}
					trace = append(trace, line)
				}
			})
			return seen
		})
	}
	step(1)
	run(func(r *world.Region) {
		for i := range kinds {
			place(r, blockname.RedstoneBlock, nil, cube.Pos{lane(i) + 1, oy + 3, oz})
		}
	})
	// BDS has them on the floor from tick 5 to the end of its watch (tick 15).
	const settled, watch = 8, 15
	for tick := 2; tick <= watch; tick++ {
		step(tick)
		if tick < settled {
			continue
		}
		run(func(r *world.Region) {
			for i, sh := range shots {
				e := sh.Entity()
				if p := e.Position(); e.Region() == nil || p[1] != oy+1 || sh.Velocity() != (mgl32.Vec3{}) || !e.OnGround() {
					t.Fatalf("tick %d: %s at y %.4f, speed %v, on ground %v, in world %v; want on the floor, still\n%s",
						tick, kinds[i], p[1]-oy, sh.Velocity(), e.OnGround(), e.Region() != nil, strings.Join(trace, "\n"))
				}
			}
		})
	}
}
