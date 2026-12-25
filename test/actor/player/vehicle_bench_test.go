package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The think steps that move a cart, a boat, TNT and an item through the blocks. Each round
// starts from the same place and speed, so every round does the same work.

func BenchmarkCartThink(b *testing.B) {
	for _, c := range []struct {
		name string
		x    float32
	}{{"rail", 10.5}, {"ground", 12.5}} {
		b.Run(c.name, func(b *testing.B) {
			w, y := playertest.OpenLine(b, blockname.GoldenRail, poweredRail(1))
			w.Freeze()
			m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{c.x, float32(y) + 0.5, 5.5})
			in := playertest.Minecart(m)
			w.Run(func(*world.Region) {
				b.ReportAllocs()
				for b.Loop() {
					m.SetVelocity(mgl32.Vec3{0.05, 0, 0.3})
					in.Think()
				}
				in.Forget()
			})
		})
	}
}

func BenchmarkBoatThink(b *testing.B) {
	w, y := playertest.OpenPool(b)
	w.Freeze()
	boat := w.LoadBoat(b, mgl32.Vec3{6.5, float32(y) + 3.5, 6.5}, nil)
	in := playertest.Boat(boat)
	w.Run(func(*world.Region) {
		b.ReportAllocs()
		for b.Loop() {
			in.Motion.Vel = mgl32.Vec3{0.1, -0.02, 0.1}
			in.Think()
		}
		in.Forget()
	})
}

func BenchmarkFallingBoxMove(b *testing.B) {
	w := playertest.Open(b, player.Start{Machines: true})
	w.Freeze()
	w.Run(func(r *world.Region) {
		y := regiontest.Surface(r, w.Blocks.Air(), 3, 8)
		// A wall and a door beside it: a box from the state and a worked out one.
		w.Set(b, r, cube.Pos{4, y, 8}, blockname.CobblestoneWall, nil)
		w.Set(b, r, cube.Pos{3, y, 9}, blockname.WoodenDoor, nil)
		var m shape.Loose
		b.ReportAllocs()
		for b.Loop() {
			vel := mgl32.Vec3{0.1, -player.LooseGravity, 0.1}
			w.HostIn.Shapes().Steps(r, mgl32.Vec3{3.5, float32(y) + player.TNTHalfSize, 8.5}, player.TNTHalfSize, &vel, &m)
		}
	})
}
