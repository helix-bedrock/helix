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

// BenchmarkStuckArrow is one stuck arrow's tick among a pile of stuck arrows no player is near,
// as on a server where thousands lie about.
func BenchmarkStuckArrow(b *testing.B) {
	p, d := machineWorld(b)
	freeze(d)
	spec, ok := p.s.ProjectileSpec("minecraft:arrow")
	if !ok {
		b.Fatal("no arrow")
	}
	const pile, x, z = 2000, 14, 14
	arrows := make([]*Projectile, pile)
	var at cube.Pos
	var pos mgl32.Vec3
	onRegion(d, func(r *world.Region) {
		y := surface(r, p.s.reg.Blocks.Air(), x, z)
		at, pos = cube.Pos{x, y - 1, z}, mgl32.Vec3{x + 0.5, float32(y), z + 0.5}
		for i := range arrows {
			arrows[i] = p.s.newProjectile(spec, pos, mgl32.Vec3{0, -1, 0}, 1, nil)
			arrows[i].add(d)
		}
	})
	waitRegion(b, d, func(r *world.Region) bool { return arrows[pile-1].entity.Region() == r })
	onRegion(d, func(r *world.Region) {
		for _, t := range arrows {
			t.lie(at, pos)
		}
		t := arrows[0]
		if lo, hi, _ := p.BlastBox(); lo.Sub(mgl32.Vec3{3, 3, 3}).Sub(pos)[0] < 0 && pos.Sub(hi.Add(mgl32.Vec3{3, 3, 3}))[0] < 0 && lo[2]-3 < pos[2] && pos[2] < hi[2]+3 {
			b.Fatalf("player at %v by the pile", p.entity.Position())
		}
		if n := len(r.AppendEntitiesIn(nil, pos[0], pos[2], pos[0], pos[2])); n < pile {
			b.Fatalf("%d entities by the pile; want %d", n, pile)
		}
		b.ReportAllocs()
		for b.Loop() {
			t.stuckTicks = t.spec.ShakeTicks
			t.tickStuck(r, t.entity)
		}
		if !t.stuck || t.entity.Region() == nil {
			b.Fatal("the arrow came loose")
		}
	})
}
