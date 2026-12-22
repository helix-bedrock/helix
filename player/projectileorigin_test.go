package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A projectile that hits an entity tells the block at 0 0 0 it was hit, as BDS does: a hit
// on an entity names no block.
func TestProjectileEntityHitTellsOriginBlock(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var got []cube.Pos
	p.s.SetCircuitHooks(CircuitHooks{HitTarget: func(_ *world.Region, pos cube.Pos, _ mgl32.Vec3, _ bool) int32 {
		got = append(got, pos)
		return 0
	}})
	spec, _ := p.s.projectileSpec(nameSnowball, "")
	onRegion(d, func(r *world.Region) {
		at := mgl32.Vec3{3.5, 80, 4.5}
		thrown := p.s.SpawnProjectile(r.Dimension(), spec, at, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
		other := p.s.SpawnProjectile(r.Dimension(), spec, at, mgl32.Vec3{0, 0, -1}, spec.Power, nil)
		thrown.apply(r, thrown.entity, projectileHit{pos: at, projectile: other, entity: other.entity}, projectileHitEntity)
	})
	if len(got) != 1 || got[0] != (cube.Pos{}) {
		t.Fatalf("blocks told of the hit: %v, want only 0 0 0", got)
	}
}
