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

// Every kind reads its numbers from its definition.
func TestProjectileSpecs(t *testing.T) {
	p := testPlayer(t)
	snow, ok := p.s.projectileSpec(nameSnowball, "")
	if !ok || snow.Power != 1.5 || snow.Gravity != 0.03 || snow.Inertia != projectileInertia || !snow.RemoveOnHit || snow.DamageOnly != "blaze" || !snow.Knockback {
		t.Errorf("snowball %+v", snow)
	}
	arrow, ok := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	if !ok || arrow.Power != 3 || arrow.Gravity != 0.05 || !arrow.Stick || arrow.ShakeTicks != 7 || !arrow.DestroyOnHit || !arrow.Bounce || arrow.PowerMultiplier != 2 || !arrow.CeilDamage {
		t.Errorf("player arrow %+v", arrow)
	}
	pearl, ok := p.s.projectileSpec(nameEnderPearl, "")
	if !ok || !pearl.TeleportOwner || pearl.Inertia != 1 || pearl.LiquidInertia != 1 || pearl.Gravity != 0.025 {
		t.Errorf("pearl %+v", pearl)
	}
	if _, ok := p.s.projectileSpec(nameEgg, ""); !ok {
		t.Error("no egg")
	}
}

// A bow's draw follows BDS's sum: too short does nothing, a second is 0.33, a full draw 1.
func TestBowPull(t *testing.T) {
	for _, c := range []struct {
		ticks int32
		want  float32
	}{{0, 0}, {20, 1}, {40, 1}, {10, 0.41666666}} {
		if got := bowPull(c.ticks); got != c.want {
			t.Errorf("%d ticks: %v, want %v", c.ticks, got, c.want)
		}
	}
	if bowPull(1) >= bowMinPull {
		t.Error("one tick shoots")
	}
}

// An arrow's damage is its speed times two, with Power, rounded up.
func TestProjectileDamage(t *testing.T) {
	p := testPlayer(t)
	arrow, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	if got := projectileDamage(arrow, 3, 0, false); got != 6 {
		t.Errorf("full speed arrow %v, want 6", got)
	}
	if got := projectileDamage(arrow, 3, 1, false); got != 9 {
		t.Errorf("with Power I %v, want 9", got)
	}
	for range 50 {
		if got := projectileDamage(arrow, 3, 0, true); got < 6 || got > 11 {
			t.Fatalf("critical %v, want 6 to 11", got)
		}
	}
}

// The ray stops at a block's box and says which block.
func TestProjectileHitsTargetBlock(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var y int
	at := cube.Pos{3, 0, 8}
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 3, 8)
		at[1] = y
		setNamed(t, p, r, at, "minecraft:target", nil)
	})
	hits := make(chan struct{}, 1)
	p.s.SetCircuitHooks(CircuitHooks{HitTarget: func(_ *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32 {
		if pos == at && !arrow && hit[2] > 7.9 && hit[2] < 8.1 {
			select {
			case hits <- struct{}{}:
			default:
			}
		}
		return 1
	}})
	spec, _ := p.s.projectileSpec(nameSnowball, "")
	var thrown *Projectile
	onRegion(d, func(r *world.Region) {
		thrown = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 0.5, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
	})
	waitRegion(t, d, func(*world.Region) bool { return thrown.gone })
	select {
	case <-hits:
	default:
		t.Error("the target block was not hit")
	}
}

// An arrow stays in a block, then falls when the block goes.
func TestArrowSticksThenFalls(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var y int
	at := cube.Pos{3, 0, 8}
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 3, 8)
		at[1] = y
		setNamed(t, p, r, at, "minecraft:stone", nil)
	})
	spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	var arrow *Projectile
	onRegion(d, func(r *world.Region) {
		arrow = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 0.5, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
	})
	waitRegion(t, d, func(*world.Region) bool {
		if arrow.stuck && arrow.stuckAt != at {
			t.Errorf("stuck in %v, want %v", arrow.stuckAt, at)
		}
		return arrow.stuck
	})
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, at, "minecraft:air", nil) })
	waitRegion(t, d, func(*world.Region) bool { return !arrow.stuck })
}

// As BDS's tick does, it waits at the edge of the loaded chunks with its speed.
func TestArrowStaysInLoadedChunks(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var y int
	onRegion(d, func(r *world.Region) { y = surface(r, p.s.reg.Blocks.Air(), 3, 8) })
	spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	var arrow *Projectile
	onRegion(d, func(r *world.Region) {
		arrow = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 100, 8.5}, mgl32.Vec3{1, 0, 0}, spec.Power, nil)
	})
	var last mgl32.Vec3
	still := 0
	waitRegion(t, d, func(*world.Region) bool {
		if pos := arrow.Entity().Position(); pos != last {
			last, still = pos, 0
			return false
		}
		still++
		return still > 3 && !arrow.waiting
	})
	onRegion(d, func(*world.Region) {
		if arrow.Velocity()[0] < 1 || arrow.stuck || arrow.gone {
			t.Errorf("waiting at %v: velocity %v, stuck %v, gone %v", last, arrow.Velocity(), arrow.stuck, arrow.gone)
		}
	})
}

// One falling into the void is gone.
func TestArrowGoneBelowWorld(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	var arrow *Projectile
	onRegion(d, func(r *world.Region) {
		low := float32(r.Dimension().Range()[0]) - voidDepth - 1
		arrow = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, low, 8.5}, mgl32.Vec3{0, -1, 0}, spec.Power, nil)
	})
	waitRegion(t, d, func(*world.Region) bool { return arrow.gone })
}

// A new one stays where it starts for its first tick, so players first see it there.
func TestProjectileWaitsItsFirstTick(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	at := mgl32.Vec3{3.5, 200, 4.5}
	arrow := &Projectile{s: p.s, spec: spec, vel: mgl32.Vec3{0, 0, 3}, waiting: true}
	arrow.entity = d.AddEntity(arrow.config(990001, 990001, at, world.Rotation{}))
	onRegion(d, func(*world.Region) {
		if arrow.waiting && arrow.entity.Position() != at {
			t.Errorf("moved to %v while waiting", arrow.entity.Position())
		}
	})
	waitRegion(t, d, func(*world.Region) bool { return arrow.entity.Position() != at })
}

// The definition's offset starts an arrow a little below the eyes.
func TestProjectileStartsBelowEyes(t *testing.T) {
	p := testPlayer(t)
	spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	got := projectileEyes(spec, mgl32.Vec3{0, 10, 0}, world.Rotation{Yaw: 90})
	if got[1] != 9.9 || got[0] != 0 || got[2] != 0 {
		t.Errorf("starts at %v", got)
	}
}

// Near by BDS gives Ticks 0; at its far distance, three quarters of the dropped ticks.
func TestProjectileMoveTicks(t *testing.T) {
	s := ProjectileSpec{MoveDroppedTicks: 7, MoveFarDistance: 80}
	for _, c := range []struct {
		dist float32
		want int64
	}{{0, 0}, {10, 0}, {16, 1}, {40, 2}, {80, 5}, {500, 5}} {
		if got := s.moveTicks(c.dist); got != c.want {
			t.Errorf("at %v: %d, want %d", c.dist, got, c.want)
		}
	}
}

// A projectile that hit a box must count as in it, or it falls out the next tick. Hits land on
// a face, and rounding can put them just off it.
func TestProjectileHitStaysInBox(t *testing.T) {
	lo, hi := mgl32.Vec3{10, 64, 30}, mgl32.Vec3{11, 65, 31}
	for i := range 20000 {
		f := float32(i) / 20000
		from := mgl32.Vec3{10 + f, 65.03 + 3*f, 30.7 - f/2}
		to := from.Add(mgl32.Vec3{0.05 - f/10, -0.1 - 3*f, f/10 - 0.05})
		at, hits := segmentEntersBox(from, to, lo, hi)
		if !hits {
			continue
		}
		pos := clampToBox(from.Add(to.Sub(from).Mul(float32(at))), lo, hi)
		if !insideBox(pos, lo, hi) {
			t.Fatalf("hit %v counts as outside its box", pos)
		}
	}
	if insideBox(mgl32.Vec3{10.5, 65.01, 30.5}, lo, hi) {
		t.Error("a point above the block counts as inside")
	}
}

// An ice ball is all definition: a snowball's flight, damage only from its speed (rounded
// up), a push, its own particle and the land sound, and no effect on what it hits.
func TestIceBallSpec(t *testing.T) {
	p := testPlayer(t)
	ice, ok := p.s.projectileSpec(nameIceBall, "")
	if !ok || ice.Power != 1.5 || ice.Gravity != 0.03 || ice.DamageMin != 0 || ice.DamageMax != 0 || ice.PowerMultiplier != 1.3 ||
		!ice.CeilDamage || !ice.Knockback || !ice.RemoveOnHit || ice.DamageOnly != "" || ice.Particle != "iceballbreak" ||
		ice.ParticleCount != 6 || !ice.ParticleOnEntity || !ice.ParticleOnOther || ice.HitSound != "land" || len(ice.HitEffects) != 0 {
		t.Errorf("ice ball %+v", ice)
	}
	if got := projectileDamage(ice, 1.5, 0, false); got != 2 {
		t.Errorf("thrown at full speed %v, want 2", got)
	}
	if got := projectileDamage(ice, 0.5, 0, false); got != 1 {
		t.Errorf("slow %v, want 1", got)
	}
}

// The item throws itself, with no cooldown; a dispenser shoots it; a saved one comes back.
func TestIceBallThrowable(t *testing.T) {
	if throwable(nameIceBall) != nameIceBall || dispensedProjectile(nameIceBall) != nameIceBall {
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
