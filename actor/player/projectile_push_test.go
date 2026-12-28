package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// ghastPushScene is BDS 1.26.70's lane of a ghast shooting at a player: where the player stood,
// where the ghast was when it pushed in the two ticks after the shot (after its own move), where
// the fireball came out and its speed after each tick, measured.
var ghastPushScene = struct {
	owner, shotAt mgl32.Vec3
	ghastAt       []mgl32.Vec3
	vels          []mgl32.Vec3
}{
	owner:   mgl32.Vec3{76, 101, 40},
	shotAt:  mgl32.Vec3{82.308685, 105.772476, 43.033623},
	ghastAt: []mgl32.Vec3{{83.177216, 105.324242, 43.237156}, {83.173630, 105.378967, 43.018326}},
	vels:    []mgl32.Vec3{{-1.297894, -0.697105, -0.624111}, {-1.344492, -0.697105, -0.635031}, {-1.394492, -0.697105, -0.649056}},
}

// ghastAndFireball puts a ghast with no AI at the scene's first place and its fireball where it
// came out, both moved to the player's place, and returns them and the shift.
func ghastAndFireball(tb testing.TB, p *Player, d *world.Dimension) (*Mob, *Projectile, mgl32.Vec3) {
	sc := ghastPushScene
	spec, ok := p.s.ProjectileSpec(entityname.Fireball)
	if !ok {
		tb.Fatal("no fireball")
	}
	base := p.entity.Position().Sub(sc.owner)
	g, ok := p.s.SpawnMob(d, entityname.Ghast, base.Add(sc.ghastAt[0]), 0)
	if !ok {
		tb.Fatal("no ghast")
	}
	var f *Projectile
	onRegion(d, func(*world.Region) {
		g.m.SetFlag(mob.FlagNoAI, true)
		f = p.s.newProjectile(spec, base.Add(sc.shotAt), sc.vels[0], sc.vels[0].Len(), nil)
		f.vel, f.shooter, f.fromMob = sc.vels[0], g, true
		f.add(d)
	})
	return g, f, base
}

// TestGhastPushesItsFireball checks BDS's push of a new fireball by the ghast that shot it: the
// push mobs give each other, from where the ghast is after its move to where the fireball is
// before it flies, for as long as their boxes touch (two ticks), and none once apart.
func TestGhastPushesItsFireball(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	freeze(d)
	sc := ghastPushScene
	g, f, base := ghastAndFireball(t, p, d)
	for i, want := range append(sc.vels[1:], sc.vels[len(sc.vels)-1]) {
		onRegion(d, func(*world.Region) { g.Teleport(base.Add(sc.ghastAt[min(i, len(sc.ghastAt)-1)])) })
		waitTicks(t, d, 1)
		var got mgl32.Vec3
		onRegion(d, func(*world.Region) { got = f.vel })
		if !got.ApproxEqualThreshold(want, 1e-5) {
			t.Fatalf("tick %d: fireball speed %v, BDS %v", i+1, got, want)
		}
	}
}

// TestMobPushesOnlyPushableProjectiles checks that a mob pushes a projectile with
// minecraft:pushable_by_entity (a snowball) out of its body and leaves one without it (an arrow)
// alone, and that its push allocates nothing.
func TestMobPushesOnlyPushableProjectiles(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	freeze(d)
	snow, ok := p.s.ProjectileSpec(entityname.Snowball)
	arrow, ok2 := p.s.ProjectileSpec(entityname.Arrow)
	if !ok || !ok2 {
		t.Fatal("no snowball or arrow")
	}
	at := p.entity.Position().Add(mgl32.Vec3{3, 0, 3})
	z, ok := p.s.SpawnMob(d, entityname.Skeleton, at, 0)
	if !ok {
		t.Fatal("no skeleton")
	}
	var s, a *Projectile
	still := mgl32.Vec3{0, 1e-4, 0}
	onRegion(d, func(*world.Region) {
		z.m.SetFlag(mob.FlagNoAI, true)
		s = p.s.newProjectile(snow, at.Add(mgl32.Vec3{0.45, 0.5, 0}), still, still.Len(), nil)
		a = p.s.newProjectile(arrow, at.Add(mgl32.Vec3{-0.6, 0.5, 0}), still, still.Len(), nil)
		s.vel, a.vel = still, still
		s.add(d)
		a.add(d)
	})
	waitTicks(t, d, 1)
	onRegion(d, func(*world.Region) {
		if s.vel.X() <= 0 {
			t.Errorf("snowball not pushed away from the skeleton: speed %v", s.vel)
		}
		if a.vel.X() != 0 || a.vel.Z() != 0 {
			t.Errorf("arrow pushed: speed %v", a.vel)
		}
		s.vel = mgl32.Vec3{}
		near := testing.AllocsPerRun(100, z.m.Apply)
		z.Teleport(at.Add(mgl32.Vec3{0, 50, 0}))
		alone := testing.AllocsPerRun(100, z.m.Apply)
		if near != alone {
			t.Errorf("a mob's tick end allocates %v times with projectiles near, %v without", near, alone)
		}
	})
}
