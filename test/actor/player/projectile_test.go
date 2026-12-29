package player_test

import (
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Every kind reads its numbers from its definition.
func TestProjectileSpecs(t *testing.T) {
	_, in := playertest.OpenHost(t, nil)
	snow, ok := in.ProjectileSpec(entityname.Snowball, "")
	if !ok || snow.Power != 1.5 || snow.Gravity != 0.03 || snow.Inertia != projectile.Inertia || !snow.RemoveOnHit || snow.DamageOnly != "blaze" || !snow.Knockback {
		t.Errorf("snowball %+v", snow)
	}
	arrow, ok := in.PlayerArrow()
	if !ok || arrow.Power != 3 || arrow.Gravity != 0.05 || !arrow.Stick || arrow.ShakeTicks != 7 || !arrow.DestroyOnHit || !arrow.Bounce || arrow.PowerMultiplier != 2 || !arrow.CeilDamage {
		t.Errorf("player arrow %+v", arrow)
	}
	pearl, ok := in.ProjectileSpec(entityname.EnderPearl, "")
	if !ok || !pearl.TeleportOwner || pearl.Inertia != 1 || pearl.LiquidInertia != 1 || pearl.Gravity != 0.025 {
		t.Errorf("pearl %+v", pearl)
	}
	if _, ok := in.ProjectileSpec(entityname.Egg, ""); !ok {
		t.Error("no egg")
	}
}

// An arrow's damage is its speed times two, with Power, rounded up.
func TestProjectileDamage(t *testing.T) {
	_, in := playertest.OpenHost(t, nil)
	arrow, _ := in.PlayerArrow()
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test
	if got := arrow.Damage(rnd, 3, 0, false, 0); got != 6 {
		t.Errorf("full speed arrow %v, want 6", got)
	}
	if got := arrow.Damage(rnd, 3, 1, false, 0); got != 9 {
		t.Errorf("with Power I %v, want 9", got)
	}
	for range 50 {
		if got := arrow.Damage(rnd, 3, 0, true, 0); got < 6 || got > 11 {
			t.Fatalf("critical %v, want 6 to 11", got)
		}
	}
}

// The ray stops at a block's box and says which block.
func TestProjectileHitsTargetBlock(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	var y int
	at := cube.Pos{3, 0, 8}
	w.Run(func(r *world.Region) {
		y = regiontest.Surface(r, w.Blocks.Air(), 3, 8)
		at[1] = y
		w.Set(t, r, at, blockname.Target, nil)
	})
	hits := make(chan struct{}, 1)
	w.Host.SetCircuitHooks(player.CircuitHooks{HitTarget: func(_ *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32 {
		if pos == at && !arrow && hit[2] > 7.9 && hit[2] < 8.1 {
			select {
			case hits <- struct{}{}:
			default:
			}
		}
		return 1
	}})
	spec, _ := w.HostIn.ProjectileSpec(entityname.Snowball, "")
	var thrown *player.Projectile
	w.Run(func(r *world.Region) {
		thrown = w.Host.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 0.5, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
	})
	w.Wait(t, func(*world.Region) bool { return playertest.Projectile(thrown).Gone() })
	select {
	case <-hits:
	default:
		t.Error("the target block was not hit")
	}
}

// An arrow stays in a block, then falls when the block goes.
func TestArrowSticksThenFalls(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	var y int
	at := cube.Pos{3, 0, 8}
	w.Run(func(r *world.Region) {
		y = regiontest.Surface(r, w.Blocks.Air(), 3, 8)
		at[1] = y
		w.Set(t, r, at, blockname.Stone, nil)
	})
	spec, _ := w.HostIn.PlayerArrow()
	w.Freeze()
	var arrow *player.Projectile
	w.Run(func(r *world.Region) {
		arrow = w.Host.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 0.5, 4.5}, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
	})
	w.Wait(t, func(*world.Region) bool {
		in, stuck := arrow.Stuck()
		if stuck && in != at {
			t.Errorf("stuck in %v, want %v", in, at)
		}
		return stuck
	})
	w.Run(func(r *world.Region) { w.Set(t, r, at, blockname.Air, nil) })
	w.Wait(t, func(*world.Region) bool { _, stuck := arrow.Stuck(); return !stuck })
}

// As BDS's tick does, it waits at the edge of the loaded chunks with its speed.
func TestArrowStaysInLoadedChunks(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	var y int
	w.Run(func(r *world.Region) { y = regiontest.Surface(r, w.Blocks.Air(), 3, 8) })
	spec, _ := w.HostIn.PlayerArrow()
	var arrow *player.Projectile
	w.Run(func(r *world.Region) {
		arrow = w.Host.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, float32(y) + 100, 8.5}, mgl32.Vec3{1, 0, 0}, spec.Power, nil)
	})
	var last mgl32.Vec3
	still := 0
	w.Wait(t, func(*world.Region) bool {
		if pos := arrow.Entity().Position(); pos != last {
			last, still = pos, 0
			return false
		}
		still++
		return still > 3
	})
	w.Run(func(*world.Region) {
		_, stuck := arrow.Stuck()
		if gone := playertest.Projectile(arrow).Gone(); arrow.Velocity()[0] < 1 || stuck || gone {
			t.Errorf("waiting at %v: velocity %v, stuck %v, gone %v", last, arrow.Velocity(), stuck, gone)
		}
	})
}

// voidDepth is how far below the world an arrow is gone, in blocks.
const voidDepth = 16

// One falling into the void is gone.
func TestArrowGoneBelowWorld(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	spec, _ := w.HostIn.PlayerArrow()
	var arrow *player.Projectile
	w.Run(func(r *world.Region) {
		low := float32(r.Dimension().Range()[0]) - voidDepth - 1
		arrow = w.Host.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{3.5, low, 8.5}, mgl32.Vec3{0, -1, 0}, spec.Power, nil)
	})
	w.Wait(t, func(*world.Region) bool { return playertest.Projectile(arrow).Gone() })
}

// The definition's offset starts an arrow a little below the eyes.
func TestProjectileStartsBelowEyes(t *testing.T) {
	_, in := playertest.OpenHost(t, nil)
	spec, _ := in.PlayerArrow()
	got := spec.Start(mgl32.Vec3{0, 10, 0}, world.Rotation{Yaw: 90})
	if got[1] != 9.9 || got[0] != 0 || got[2] != 0 {
		t.Errorf("starts at %v", got)
	}
}

// An ice ball is all definition: a snowball's flight, damage only from its speed (rounded
// up), a push, its own particle and the land sound, and no effect on what it hits.
func TestIceBallSpec(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test
	_, in := playertest.OpenHost(t, nil)
	ice, ok := in.ProjectileSpec(entityname.IceBall, "")
	if !ok || ice.Power != 1.5 || ice.Gravity != 0.03 || ice.DamageMin != 0 || ice.DamageMax != 0 || ice.PowerMultiplier != 1.3 ||
		!ice.CeilDamage || !ice.Knockback || !ice.RemoveOnHit || ice.DamageOnly != "" || ice.Particle != "iceballbreak" ||
		ice.ParticleCount != 6 || !ice.ParticleOnEntity || !ice.ParticleOnOther || ice.HitSound != "land" || len(ice.HitEffects) != 0 {
		t.Errorf("ice ball %+v", ice)
	}
	if got := ice.Damage(rnd, 1.5, 0, false, 0); got != 2 {
		t.Errorf("thrown at full speed %v, want 2", got)
	}
	if got := ice.Damage(rnd, 0.5, 0, false, 0); got != 1 {
		t.Errorf("slow %v, want 1", got)
	}
}
