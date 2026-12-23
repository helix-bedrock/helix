package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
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
			p, d, y := cartWorld(b, blockname.GoldenRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: uint8(1)})
			freeze(d)
			m := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{c.x, float32(y) + 0.5, 5.5})
			onRegion(d, func(*world.Region) {
				b.ReportAllocs()
				for b.Loop() {
					m.SetVelocity(mgl32.Vec3{0.05, 0, 0.3})
					m.think(m.entity)
				}
				m.next = thought{}
			})
		})
	}
}

func BenchmarkBoatThink(b *testing.B) {
	p, d, y := poolWorld(b)
	freeze(d)
	boat := loadSavedBoat(b, p, d, mgl32.Vec3{6.5, float32(y) + 3.5, 6.5}, nil)
	onRegion(d, func(*world.Region) {
		b.ReportAllocs()
		for b.Loop() {
			boat.motion.Vel = mgl32.Vec3{0.1, -0.02, 0.1}
			boat.think(boat.entity)
		}
		boat.next = thought{}
	})
}

func BenchmarkFallingBoxMove(b *testing.B) {
	p, d := machineWorld(b)
	freeze(d)
	onRegion(d, func(r *world.Region) {
		y := surface(r, p.s.reg.Blocks.Air(), 3, 8)
		// A wall and a door beside it: a box from the state and a worked out one.
		setNamed(b, p, r, cube.Pos{4, y, 8}, "minecraft:cobblestone_wall", nil)
		setNamed(b, p, r, cube.Pos{3, y, 9}, "minecraft:wooden_door", nil)
		b.ReportAllocs()
		for b.Loop() {
			vel := mgl32.Vec3{0.1, -looseGravity, 0.1}
			p.s.shapes().Steps(r, mgl32.Vec3{3.5, float32(y) + tntHalfSize, 8.5}, tntHalfSize, &vel)
		}
	})
}
