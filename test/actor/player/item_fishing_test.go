package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// openThrower opens a frozen world with mobs, whose player is found as the owner of what it throws.
func openThrower(t *testing.T) *playertest.World {
	t.Helper()
	w := playertest.Open(t, player.Start{Machines: true, Owned: true})
	w.Freeze()
	w.Wait(t, func(r *world.Region) bool { return w.Player.Entity().Region() == r })
	w.Run(func(*world.Region) {
		*w.In.Flush, *w.In.UniqueID = func() {}, w.Player.Entity().UniqueID()
		w.HostIn.SetUpMobs()
	})
	w.StartGlobal(t)
	return w
}

// TestHookPassesOwnMount checks a hook cast down by a rider flies past what they ride, and hooks the same mob once
// they are off it.
func TestHookPassesOwnMount(t *testing.T) {
	t.Parallel()
	w := openThrower(t)
	at := w.Player.Entity().Position()
	var o *player.Mob
	w.Run(func(*world.Region) { o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Horse, at, 0, "") })
	if o == nil {
		t.Fatal("no horse")
	}
	w.Run(func(r *world.Region) {
		h := w.HostIn.CastDown(r, w.Player, at.Add(mgl32.Vec3{0, 2, 0}))
		w.In.SetVehicle(o)
		if h.Look() != nil {
			t.Error("the hook caught what its angler rides")
		}
		w.In.SetVehicle(nil)
		if got := h.Look(); got != player.Hookable(o) {
			t.Errorf("the hook caught %v, want the horse", got)
		}
	})
}

// TestHookCatches checks what a hook catches and pulls, as measured on BDS 1.26.70: boats, carts, armour stands and
// lit TNT, and that it sets off an End crystal.
func TestHookCatches(t *testing.T) {
	t.Parallel()
	w := openThrower(t)
	at := w.Player.Entity().Position().Add(mgl32.Vec3{4, 0, 0})
	mob := func(id string) func() player.Hookable {
		return func() (l player.Hookable) {
			w.Run(func(*world.Region) { l, _ = w.Host.SpawnMobEvent(w.Dim, id, at, 0, "") })
			return l
		}
	}
	for name, spawn := range map[string]func() player.Hookable{
		"boat":         func() player.Hookable { return w.Host.SpawnBoat(w.Dim, 0, false, at, 0) },
		"minecart":     func() player.Hookable { return w.Host.SpawnMinecart(w.Dim, entityname.Minecart, at) },
		"tnt":          func() player.Hookable { return w.Host.SpawnTNT(w.Dim, at, 80, nil) },
		"armour stand": mob(entityname.ArmorStand),
	} {
		target := spawn()
		e := entityOf(t, target)
		w.Wait(t, func(r *world.Region) bool { return e.Region() == r })
		w.Run(func(r *world.Region) {
			e.Apply(world.Movement{Pos: at})
			h := w.HostIn.CastDown(r, w.Player, at.Add(mgl32.Vec3{0, 1.2, 0}))
			if h.Look() != target {
				t.Errorf("%s: not caught", name)
			}
			h.Retrieve()
			if v := target.Velocity(); v[0] >= 0 {
				t.Errorf("%s: reeled in at %v, want toward the angler", name, v)
			}
			h.Remove()
			e.Remove()
		})
	}
	crystal := w.Host.SpawnEndCrystal(w.Dim, at)
	w.Wait(t, func(r *world.Region) bool { return crystal.Entity().Region() == r })
	w.Run(func(r *world.Region) {
		if h := w.HostIn.CastDown(r, w.Player, at.Add(mgl32.Vec3{0, 1.2, 0})); h.Look() != player.Hookable(crystal) {
			t.Error("crystal: not caught")
		}
	})
	w.Wait(t, func(*world.Region) bool { return crystal.Entity().Region() == nil })
}

// entityOf is the entity of what a hook may catch.
func entityOf(t *testing.T, h player.Hookable) *world.Entity {
	t.Helper()
	e, ok := h.(interface{ Entity() *world.Entity })
	if !ok {
		t.Fatalf("%T has no entity", h)
	}
	return e.Entity()
}

// TestHarmlessHitsPush checks what does no damage still hurts and pushes a mob, as BDS: a hook away from its angler, a
// snowball nobody threw away from where it came, none of them an iron golem.
func TestHarmlessHitsPush(t *testing.T) {
	t.Parallel()
	w := openThrower(t)
	at := w.Player.Entity().Position().Add(mgl32.Vec3{4, 0, 0})
	for id, moved := range map[string]bool{entityname.Cow: true, entityname.IronGolem: false} {
		for _, name := range []string{"hook", "snowball"} {
			var m *player.Mob
			w.Run(func(*world.Region) { m, _ = w.Host.SpawnMobEvent(w.Dim, id, at, 0, "") })
			if m == nil {
				t.Fatal("no mob")
			}
			w.Run(func(r *world.Region) {
				health := playertest.Mob(m).Brain.Health()
				if name == "hook" {
					h := w.HostIn.CastDown(r, w.Player, at.Add(mgl32.Vec3{0, 1.4, 0}))
					h.Look()
					h.Remove()
				} else {
					spec, _ := w.HostIn.ProjectileSpec(entityname.Snowball, "")
					playertest.Projectile(w.Host.SpawnProjectile(w.Dim, spec, at.Sub(mgl32.Vec3{2, 0, 0}), mgl32.Vec3{1, 0, 0}, spec.Power, nil)).HitMob(m, at.Sub(mgl32.Vec3{2, 0, 0}))
				}
				if v := m.Velocity(); (v[0] > 0.3) != moved {
					t.Errorf("%s on %s: speed %v, pushed should be %v", name, id, v, moved)
				}
				if playertest.Mob(m).Brain.Health() != health {
					t.Errorf("%s on %s: did damage", name, id)
				}
				m.Entity().Remove()
			})
		}
	}
}

// TestProjectilePushes has a player to the side hit a cow with one of each kind of projectile, and checks the
// way and the strength of the push against BDS 1.26.70: a hit without damage pushes away from the projectile,
// an egg far and hardly up, a fireball hurts and does not push.
func TestProjectilePushes(t *testing.T) {
	t.Parallel()
	w := openThrower(t)
	at := w.Player.Entity().Position().Add(mgl32.Vec3{0, 0, 4})
	for _, c := range []struct {
		name  string
		want  mgl32.Vec3
		hurts bool
	}{
		{entityname.Snowball, mgl32.Vec3{0.4, 0.4, 0}, false},
		{entityname.Egg, mgl32.Vec3{1, 0.081, 0}, false},
		{entityname.Fireball, mgl32.Vec3{0, 0, 0}, true},
		{entityname.Arrow, mgl32.Vec3{0, 0.4, 0.4}, true},
	} {
		var m *player.Mob
		w.Run(func(*world.Region) { m, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Cow, at, 0, "") })
		w.Run(func(*world.Region) {
			health, rest := playertest.Mob(m).Brain.Health(), mgl32.Vec3{0, -0.0784, 0}
			m.SetVelocity(rest)
			spec, ok := w.HostIn.ProjectileSpec(c.name, "")
			if !ok {
				t.Fatal("no " + c.name)
			}
			playertest.Projectile(w.Host.SpawnProjectile(w.Dim, spec, at.Sub(mgl32.Vec3{2, 0, 0}), mgl32.Vec3{1, 0, 0}, 1, w.Player)).HitMob(m, at.Sub(mgl32.Vec3{2, 0, 0}))
			want := c.want
			if want == (mgl32.Vec3{}) {
				want = rest
			}
			if v := m.Velocity(); v.Sub(want).Len() > 0.002 {
				t.Errorf("%s: speed %v, want %v", c.name, v, want)
			}
			if hurt := playertest.Mob(m).Brain.Health() < health; hurt != c.hurts {
				t.Errorf("%s: hurt %v, want %v", c.name, hurt, c.hurts)
			}
			m.Entity().Remove()
		})
	}
}

// TestProjectilePushesPlayer has projectiles fly at a player's middle and at the edge of their box. They push
// away from where they hit, not along their flight, as measured on BDS 1.26.70.
func TestProjectilePushesPlayer(t *testing.T) {
	t.Parallel()
	w := openThrower(t)
	for _, c := range []struct {
		name string
		side float32
		want mgl32.Vec3
	}{
		{entityname.Snowball, 0, mgl32.Vec3{0, 0.4, 0.4}},
		{entityname.Snowball, 0.29, mgl32.Vec3{-0.278, 0.4, 0.287}},
		{entityname.Egg, 0, mgl32.Vec3{0, 0.081, 1}},
		{entityname.Egg, 0.29, mgl32.Vec3{-0.695, 0.081, 0.719}},
		{entityname.Arrow, 0.29, mgl32.Vec3{-0.278, 0.4, 0.287}},
	} {
		w.Run(func(r *world.Region) {
			spec, ok := w.HostIn.ProjectileSpec(c.name, "")
			if !ok {
				t.Fatal("no " + c.name)
			}
			// A chick out of an egg would stand in the way of the next shot.
			spec.Hatch = nil
			w.Player.SetVelocity(mgl32.Vec3{0, -0.0784, 0})
			shot := w.Host.SpawnProjectile(w.Dim, spec, w.Player.AttachPos(player.AttachFeet).Add(mgl32.Vec3{c.side, 0.9, -0.9}), mgl32.Vec3{0, 0, 1}, 1, nil)
			shot.SetVelocity(mgl32.Vec3{0, 0, 1})
			playertest.Projectile(shot).Fly(r)
			if v := w.Player.Velocity(); v.Sub(c.want).Len() > 0.01 {
				t.Errorf("%s %v to the side: speed %v, want %v", c.name, c.side, v, c.want)
			}
		})
	}
}
