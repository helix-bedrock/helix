package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// BenchmarkArrowFlight is one tick's search along an arrow's path: through air, and into a wall
// beside a door.
func BenchmarkArrowFlight(b *testing.B) {
	p, d := machineWorld(b)
	freeze(d)
	onRegion(d, func(r *world.Region) {
		y := surface(r, p.s.reg.Blocks.Air(), 3, 8)
		setNamed(b, p, r, cube.Pos{6, y, 8}, "minecraft:cobblestone_wall", nil)
		spec, ok := p.s.ProjectileSpec("minecraft:arrow")
		if !ok {
			b.Fatal("no arrow")
		}
		from := mgl32.Vec3{3.5, float32(y) + 0.5, 8.5}
		for _, c := range []struct {
			name string
			vel  mgl32.Vec3
		}{{"air", mgl32.Vec3{0.3, 2, 0.2}}, {"wall", mgl32.Vec3{3, 0, 0.1}}} {
			b.Run(c.name, func(b *testing.B) {
				t := p.s.newProjectile(spec, from, c.vel, c.vel.Len(), nil)
				b.ReportAllocs()
				for b.Loop() {
					t.vel = c.vel
					t.planFlight(r, from, from.Add(t.vel))
					t.turn()
				}
				if (t.plan.kind == projectileHitBlock) != (c.name == "wall") {
					b.Fatal("the flight went another way")
				}
			})
		}
	})
}
