package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// An arrow stuck in a falling block that hangs in the air makes it look whether it falls; a
// snowball, a block with something under it and other blocks do not, as on BDS 1.26.70.
func TestStuckArrowWakesFallingBlock(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		block, projectile string
		held, want        bool
	}{
		{blockname.Sand, nameArrow, false, true},
		{blockname.DragonEgg, nameArrow, false, true},
		{blockname.SuspiciousSand, nameArrow, false, true},
		{blockname.PointedDripstone, nameArrow, false, true},
		{blockname.Sand, nameArrow, true, false},
		{blockname.Stone, nameArrow, false, false},
		{blockname.Sand, nameSnowball, false, false},
	} {
		p, d := machineWorld(t)
		table, err := fall.New(p.s.reg.Blocks, func(uint32, cube.Face) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		p.s.SetFalling(table)
		group := ""
		if c.projectile == nameArrow {
			group = arrowGroupPlayer
		}
		spec, _ := p.s.projectileSpec(c.projectile, group)
		at := cube.Pos{3, 100, 8}
		var shot *Projectile
		var woken bool
		onRegion(d, func(r *world.Region) {
			setNamed(t, p, r, at, c.block, nil)
			if c.held {
				setNamed(t, p, r, at.Side(cube.FaceDown), blockname.Stone, nil)
			}
			shot = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, 103, 8.5}, mgl32.Vec3{0, -1, 0}, spec.Power, nil)
		})
		waitRegion(t, d, func(r *world.Region) bool {
			b, _ := r.Block(at, 0)
			woken = woken || r.HasScheduledTick(at, b)
			return woken || shot.gone || shot.stuckTicks > 2
		})
		if woken != c.want {
			t.Errorf("%s in %s, held %v: woken %v, want %v", c.projectile, c.block, c.held, woken, c.want)
		}
	}
}

// Suspicious sand breaks where it lands and leaves nothing, as on BDS 1.26.70.
func TestSuspiciousSandCrumbles(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	table, err := fall.New(p.s.reg.Blocks, func(uint32, cube.Face) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	p.s.SetFalling(table)
	at := cube.Pos{3, 100, 8}
	var f *FallingBlock
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at.Side(cube.FaceDown), blockname.Stone, nil)
		b, _ := p.s.reg.Blocks.Block(blockname.SuspiciousSand)
		f = p.s.SpawnFallingBlock(d, blockCenter(at.Side(cube.FaceUp)), b)
	})
	waitRegion(t, d, func(*world.Region) bool { return f.landed || f.gone })
	onRegion(d, func(r *world.Region) {
		if b, _ := r.Block(at, 0); b != p.s.reg.Blocks.Air() || !f.landed {
			t.Errorf("landed on %s, landed %v, want air", p.s.reg.Blocks.Name(b), f.landed)
		}
	})
}

// A falling block stops an arrow and a snowball, and the arrow stuck in a block that starts to
// fall is gone with it; a trident let go is not, as on BDS 1.26.70.
func TestProjectileHitsFallingBlock(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	b, _ := p.s.reg.Blocks.Block(blockname.Sand)
	f := p.s.SpawnFallingBlock(d, mgl32.Vec3{3.5, 200, 8.5}, b)
	waitRegion(t, d, func(r *world.Region) bool {
		if f.time == 0 {
			return false
		}
		at := f.entity.Position()
		for id, want := range map[string]bool{nameArrow: true, nameSnowball: true, entityname.ThrownTrident: false} {
			spec, _ := p.s.projectileSpec(id, "")
			shot := p.s.SpawnProjectile(d, spec, at.Add(mgl32.Vec3{0, 0.6, 0}), mgl32.Vec3{0, 1, 0}, 0, nil)
			from := shot.entity.Position()
			shot.planFlight(r, from, from)
			hit, kind := shot.nearestHit()
			if got := kind == projectileHitEntity && hit.falling; got != want {
				t.Errorf("%s hits the falling block: %v, want %v", id, got, want)
				continue
			}
			if want {
				if shot.apply(r, shot.entity, hit, kind); !shot.gone {
					t.Errorf("%s stays after hitting a falling block", id)
				}
			}
		}
		return true
	})
}
