package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// As BDS, a flying ender pearl keeps 0.4 of its sideways speed for each honey block its box
// is in, its fall is held at 0.12 a tick, and a box that only touches honey is not slowed.
func TestPearlSlowedInHoney(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var y int
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 3, 8) + 3
		setNamed(t, p, r, cube.Pos{3, y, 8}, blockname.HoneyBlock, nil)
		setNamed(t, p, r, cube.Pos{4, y, 8}, blockname.HoneyBlock, nil)
	})
	spec, ok := p.s.ProjectileSpec(nameEnderPearl)
	if !ok {
		t.Fatal("no ender pearl")
	}
	fy := float32(y)
	for _, c := range []struct {
		name string
		at   mgl32.Vec3
		keep float32
	}{
		// In the rim honey's own shape leaves free: in the cell, so slowed.
		{"rim", mgl32.Vec3{3.03, fy + 0.4, 8.5}, 0.4},
		// Across the border of the two honey blocks: slowed twice.
		{"two", mgl32.Vec3{4, fy + 0.4, 8.5}, 0.16},
		// Its box only touches the honey's top: not in it.
		{"touch", mgl32.Vec3{3.5, fy + 1, 8.5}, 1},
		// Away from honey.
		{"air", mgl32.Vec3{6.5, fy + 0.4, 8.5}, 1},
	} {
		var vel mgl32.Vec3
		onRegion(d, func(r *world.Region) {
			pearl := p.s.SpawnProjectile(r.Dimension(), spec, c.at, mgl32.Vec3{0, 0, 1}, 1, nil)
			pearl.vel = mgl32.Vec3{0.5, -0.5, 1}
			pearl.insideHoney(r, pearl.entity)
			vel = pearl.vel
			pearl.entity.Remove()
		})
		if math.Abs(float64(vel[0]-0.5*c.keep)) > 1e-5 || math.Abs(float64(vel[2]-c.keep)) > 1e-5 {
			t.Errorf("%s: speed %v, want x and z kept %v", c.name, vel, c.keep)
		}
		wantY := float32(-0.5)
		if c.keep < 1 {
			wantY = shape.HoneyMaxFall
		}
		if vel[1] != wantY {
			t.Errorf("%s: fall %v, want %v", c.name, vel[1], wantY)
		}
	}
}
