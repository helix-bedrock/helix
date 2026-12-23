package player

import (
	"maps"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Near by BDS gives Ticks 0; at its far distance, three quarters of the dropped ticks.
func TestProjectileMoveTicks(t *testing.T) {
	s := ProjectileSpec{MoveDroppedTicks: 7, MoveFarDistance: 80}
	for _, c := range []struct {
		dist float32
		want int64
	}{{0, 0}, {10, 0}, {16, 1}, {40, 2}, {80, 5}, {500, 5}} {
		if got := moveTicks(s.MoveDroppedTicks, s.MoveFarDistance, c.dist); got != c.want {
			t.Errorf("at %v: %d, want %d", c.dist, got, c.want)
		}
	}
}

// The item throws itself, with no cooldown; a dispenser shoots it; a saved one comes back.
func TestIceBallThrowable(t *testing.T) {
	if throwable(nameIceBall) != nameIceBall || dispensedShots[nameIceBall].projectile != "" || !shoots(nameIceBall) {
		t.Error("the ice ball item is not thrown")
	}
	if _, _, cools := throwableCooldown(nameIceBall); cools {
		t.Error("the ice ball has a cooldown")
	}
}

func TestIceBallSavesAndLoads(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	spec, _ := p.s.projectileSpec(nameIceBall, "")
	onRegion(d, func(r *world.Region) {
		ball := p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, 300, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
		saved, ok := ball.saveEntity(ball.entity)
		if !ok || saved.Data["identifier"] != nameIceBall {
			t.Fatalf("saved %v", saved)
		}
		saved.ID = 78
		if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: saved.ID, Data: saved.Data}) {
			t.Fatal("did not load")
		}
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 0, 0, 16, 16) {
			if b, ok := e.Owner().(*Projectile); ok && e.UniqueID() == 78 {
				if b.spec.ID != nameIceBall || b.vel[2] <= 0 {
					t.Errorf("came back as %s flying %v", b.spec.ID, b.vel)
				}
				return
			}
		}
		t.Error("the loaded ice ball is not there")
	})
}

// TestProjectilesAreNeverMobs checks that a wither skull saved in flight comes back as a
// projectile, that one an older Helix saved as a mob is dropped, and that no projectile type
// can be made a mob, which a wither would take for a target.
func TestProjectilesAreNeverMobs(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.s.setUpMobs()
	for _, id := range []string{
		entityname.WitherSkull, entityname.WitherSkullDangerous, entityname.SmallFireball, entityname.Fireball,
		entityname.DragonFireball, entityname.ShulkerBullet, entityname.LlamaSpit, nameArrow,
	} {
		if !p.s.isProjectile(id) || p.s.CanSpawnMob(id) {
			t.Errorf("%s can be a mob", id)
		}
		if _, ok := p.s.SpawnMob(d, id, mgl32.Vec3{3.5, 300, 4.5}, 0); ok {
			t.Errorf("%s spawned as a mob", id)
		}
	}
	if p.s.isProjectile(entityname.Wither) || !p.s.CanSpawnMob(entityname.Wither) {
		t.Error("the wither is not a mob")
	}
	if p.s.CanSummon(entityname.WitherSkull) || !p.s.CanSummon(nameArrow) {
		t.Error("/summon does not follow is_summonable for projectiles")
	}
	spec, _ := p.s.ProjectileSpec(entityname.WitherSkullDangerous)
	onRegion(d, func(r *world.Region) {
		skull := p.s.SpawnProjectile(d, spec, mgl32.Vec3{3.5, 300, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
		saved, _ := skull.saveEntity(skull.entity)
		asMob := maps.Clone(saved.Data)
		asMob[nbtkey.Attributes] = []any{map[string]any{nbtkey.Name: attrHealthName}}
		if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: 78, Data: saved.Data}) || !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: 79, Data: asMob}) {
			t.Error("a saved skull was left in the chunk")
		}
		var buf [16]*world.Entity
		back := false
		for _, e := range r.AppendEntitiesIn(buf[:0], 0, 0, 16, 16) {
			switch e.UniqueID() {
			case 78:
				_, back = e.Owner().(*Projectile)
			case 79:
				t.Error("a skull saved as a mob came back")
			}
		}
		if !back {
			t.Error("the saved skull did not come back as a projectile")
		}
	})
}

// TestStuckArrowSavesAsBDS checks a stuck creative arrow saves BDS's keys (StuckToBlockPos,
// isCreative; BDS's trident save holds these, not Helix's old inGround, stuckAt, pickup) and
// comes back stuck in the same block, still only for creative players.
func TestStuckArrowSavesAsBDS(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	onRegion(d, func(r *world.Region) {
		a := p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, 300, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
		a.stuck, a.stuckAt, a.pickup = true, cube.Pos{3, 299, 4}, arrowPickupCreative
		saved, _ := a.saveEntity(a.entity)
		for _, k := range []string{projectileKeyInGround, projectileKeyStuckAt, projectileKeyPickup} {
			if _, has := saved.Data[k]; has {
				t.Errorf("saved Helix's old key %s", k)
			}
		}
		if at, ok := savedCubePos(saved.Data[projectileKeyStuckTo]); !ok || at != (cube.Pos{3, 299, 4}) || saved.Data[projectileKeyCreative] != uint8(1) {
			t.Fatalf("saved %v", saved.Data)
		}
		if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: 79, Data: saved.Data}) {
			t.Fatal("did not load")
		}
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 0, 0, 16, 16) {
			if b, ok := e.Owner().(*Projectile); ok && e.UniqueID() == 79 {
				if !b.stuck || b.stuckAt != (cube.Pos{3, 299, 4}) || b.pickup != arrowPickupCreative {
					t.Errorf("came back stuck %v at %v, pickup %v", b.stuck, b.stuckAt, b.pickup)
				}
				return
			}
		}
		t.Error("the loaded arrow is not there")
	})
}

// TestDragonFireballLeavesCloud checks a dragon fireball's hit leaves its definition's
// harming cloud where it is, shrinking over two minutes and touching every second.
func TestDragonFireballLeavesCloud(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	spec, _ := p.s.ProjectileSpec(entityname.DragonFireball)
	if spec.Cloud == nil || spec.Cloud.Potion != 23 || !spec.Cloud.InstantDelay || spec.Cloud.Duration != 2400 ||
		spec.Cloud.RadiusPerTick != -6.0/2400 {
		t.Fatalf("cloud spec %+v", spec.Cloud)
	}
	var ball *Projectile
	onRegion(d, func(r *world.Region) {
		y := surface(r, p.s.reg.Blocks.Air(), 3, 8)
		ball = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 3, 8.5}, mgl32.Vec3{0, -1, 0}, spec.Power, nil)
	})
	waitRegion(t, d, func(*world.Region) bool { return ball.gone })
	onRegion(d, func(r *world.Region) {
		var buf [16]*world.Entity
		for _, e := range r.AppendEntitiesIn(buf[:0], 0, 0, 16, 16) {
			if c, ok := e.Owner().(*AreaEffectCloud); ok {
				if c.potion != 23 || c.radius != 6 || c.reapplication != 20 || c.perTick != -6.0/2400 {
					t.Errorf("cloud potion %d radius %v delay %d per tick %v", c.potion, c.radius, c.reapplication, c.perTick)
				}
				return
			}
		}
		t.Error("no cloud where the fireball hit")
	})
}

// TestProjectileReachCurve is the growth of a target's box measured on BDS 1.26.70, by the tick
// of the flight.
func TestProjectileReachCurve(t *testing.T) {
	for age, want := range []float32{1: 0, 2: 0, 3: 0, 4: 0.05, 5: 0.1, 6: 0.15, 7: 0.2, 8: 0.25, 9: 0.3, 10: 0.3, 14: 0.3} {
		if age == 0 || age > 10 && age < 14 {
			continue
		}
		p := &Projectile{}
		p.age += int32(age)
		if got := p.reach(); mgl32.Abs(got-want) > 1e-6 {
			t.Errorf("tick %d grows %v, want %v", age, got, want)
		}
	}
}
