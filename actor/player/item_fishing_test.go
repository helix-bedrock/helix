package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestHookPassesOwnMount checks a hook cast down by a rider flies past what they ride, and hooks the same mob once
// they are off it.
func TestHookPassesOwnMount(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	p.s.setUpMobs()
	at := p.entity.Position()
	var o *Mob
	onRegion(d, func(*world.Region) { o, _ = p.s.SpawnMobEvent(d, entityname.Horse, at, 0, "") })
	if o == nil {
		t.Fatal("no horse")
	}
	onRegion(d, func(r *world.Region) {
		h := &FishingHook{s: p.s, owner: p, vel: mgl32.Vec3{0, -1, 0}, gravity: true}
		from := at.Add(mgl32.Vec3{0, 2, 0})
		h.entity = r.Dimension().AddEntity(h.config(p.s.newUniqueID(), p.s.runtimeIDs.Add(1), from, h.rot))
		p.vehicle = o
		if h.hitCheck(r, from); h.target != nil {
			t.Error("the hook caught what its angler rides")
		}
		p.vehicle, h.target = nil, nil
		if h.hitCheck(r, from); h.target != Hookable(o) {
			t.Errorf("the hook caught %v, want the horse", h.target)
		}
	})
}

// castDown puts a hook of p's at from, flying down, and lets it look for a target once.
func castDown(r *world.Region, p *Player, from mgl32.Vec3) *FishingHook {
	h := &FishingHook{s: p.s, owner: p, vel: mgl32.Vec3{0, -1, 0}, gravity: true}
	h.entity = r.Dimension().AddEntity(h.config(p.s.newUniqueID(), p.s.runtimeIDs.Add(1), from, h.rot))
	h.hitCheck(r, from)
	return h
}

// TestHookCatches checks what a hook catches and pulls, as measured on BDS 1.26.70: boats, carts, armour stands and
// lit TNT, and that it sets off an End crystal.
func TestHookCatches(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	p.s.setUpMobs()
	waitRegion(t, d, func(r *world.Region) bool { return p.entity.Region() == r })
	at := p.entity.Position().Add(mgl32.Vec3{4, 0, 0})
	mob := func(id string) func() Hookable {
		return func() (l Hookable) {
			onRegion(d, func(*world.Region) { l, _ = p.s.SpawnMobEvent(d, id, at, 0, "") })
			return l
		}
	}
	for name, spawn := range map[string]func() Hookable{
		"boat":         func() Hookable { return p.s.SpawnBoat(d, 0, false, at, 0) },
		"minecart":     func() Hookable { return p.s.SpawnMinecart(d, entityname.Minecart, at) },
		"tnt":          func() Hookable { return p.s.SpawnTNT(d, at, 80, nil) },
		"armour stand": mob(entityname.ArmorStand),
		"crystal":      func() Hookable { return p.s.SpawnEndCrystal(d, at) },
	} {
		target := spawn()
		e := target.hookEntity()
		waitRegion(t, d, func(r *world.Region) bool { return e.Region() == r })
		onRegion(d, func(r *world.Region) {
			e.Apply(world.Movement{Pos: at})
			h := castDown(r, p, at.Add(mgl32.Vec3{0, 1.2, 0}))
			if h.target != target {
				t.Errorf("%s: not caught", name)
			}
			if crystal, ok := target.(*EndCrystal); ok {
				if !crystal.exploding {
					t.Error("the hook did not set the crystal off")
				}
			} else {
				h.retrieve(r)
				if v := target.Velocity(); v[0] >= 0 {
					t.Errorf("%s: reeled in at %v, want toward the angler", name, v)
				}
			}
			h.remove()
			e.Remove()
		})
	}
}

// TestHarmlessHitsPush checks what does no damage still hurts and pushes a mob, as BDS: a hook away from its angler, a
// snowball nobody threw away from where it came, none of them an iron golem.
func TestHarmlessHitsPush(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	p.s.setUpMobs()
	waitRegion(t, d, func(r *world.Region) bool { return p.entity.Region() == r })
	at := p.entity.Position().Add(mgl32.Vec3{4, 0, 0})
	for id, moved := range map[string]bool{entityname.Cow: true, entityname.IronGolem: false} {
		for _, name := range []string{"hook", "snowball"} {
			var m *Mob
			onRegion(d, func(*world.Region) { m, _ = p.s.SpawnMobEvent(d, id, at, 0, "") })
			if m == nil {
				t.Fatal("no mob")
			}
			onRegion(d, func(r *world.Region) {
				health := m.m.Health()
				if name == "hook" {
					castDown(r, p, at.Add(mgl32.Vec3{0, 1.4, 0})).remove()
				} else {
					spec, _ := p.s.projectileSpec(nameSnowball, "")
					p.s.SpawnProjectile(d, spec, at.Sub(mgl32.Vec3{2, 0, 0}), mgl32.Vec3{1, 0, 0}, spec.Power, nil).hitMob(m, at.Sub(mgl32.Vec3{2, 0, 0}))
				}
				if v := m.Velocity(); (v[0] > 0.3) != moved {
					t.Errorf("%s on %s: speed %v, pushed should be %v", name, id, v, moved)
				}
				if m.m.Health() != health {
					t.Errorf("%s on %s: did damage", name, id)
				}
				m.entity.Remove()
			})
		}
	}
}

// TestProjectilePushes has a player to the side hit a cow with one of each kind of projectile, and checks the
// way and the strength of the push against BDS 1.26.70: a hit without damage pushes away from the projectile,
// an egg far and hardly up, a fireball hurts and does not push.
func TestProjectilePushes(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	p.s.setUpMobs()
	waitRegion(t, d, func(r *world.Region) bool { return p.entity.Region() == r })
	at := p.entity.Position().Add(mgl32.Vec3{0, 0, 4})
	for _, c := range []struct {
		name  string
		want  mgl32.Vec3
		hurts bool
	}{
		{nameSnowball, mgl32.Vec3{0.4, 0.4, 0}, false},
		{nameEgg, mgl32.Vec3{1, 0.081, 0}, false},
		{entityname.Fireball, mgl32.Vec3{0, 0, 0}, true},
		{entityname.Arrow, mgl32.Vec3{0, 0.4, 0.4}, true},
	} {
		var m *Mob
		onRegion(d, func(*world.Region) { m, _ = p.s.SpawnMobEvent(d, entityname.Cow, at, 0, "") })
		onRegion(d, func(*world.Region) {
			health, rest := m.m.Health(), mgl32.Vec3{0, -0.0784, 0}
			m.m.SetVelocity(vec(rest))
			spec, ok := p.s.projectileSpec(c.name, "")
			if !ok {
				t.Fatal("no " + c.name)
			}
			p.s.SpawnProjectile(d, spec, at.Sub(mgl32.Vec3{2, 0, 0}), mgl32.Vec3{1, 0, 0}, 1, p).hitMob(m, at.Sub(mgl32.Vec3{2, 0, 0}))
			want := c.want
			if want == (mgl32.Vec3{}) {
				want = rest
			}
			if v := m.Velocity(); v.Sub(want).Len() > 0.002 {
				t.Errorf("%s: speed %v, want %v", c.name, v, want)
			}
			if hurt := m.m.Health() < health; hurt != c.hurts {
				t.Errorf("%s: hurt %v, want %v", c.name, hurt, c.hurts)
			}
			m.entity.Remove()
		})
	}
}

// TestProjectilePushesPlayer has projectiles fly at a player's middle and at the edge of their box. They push
// away from where they hit, not along their flight, as measured on BDS 1.26.70.
func TestProjectilePushesPlayer(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	waitRegion(t, d, func(r *world.Region) bool { return p.entity.Region() == r })
	freeze(d)
	for _, c := range []struct {
		name string
		side float32
		want mgl32.Vec3
	}{
		{nameSnowball, 0, mgl32.Vec3{0, 0.4, 0.4}},
		{nameSnowball, 0.29, mgl32.Vec3{-0.278, 0.4, 0.287}},
		{nameEgg, 0, mgl32.Vec3{0, 0.081, 1}},
		{nameEgg, 0.29, mgl32.Vec3{-0.695, 0.081, 0.719}},
		{entityname.Arrow, 0.29, mgl32.Vec3{-0.278, 0.4, 0.287}},
	} {
		runIn(t, d, func(r *world.Region) {
			spec, ok := p.s.projectileSpec(c.name, "")
			if !ok {
				t.Fatal("no " + c.name)
			}
			p.move.velocity = mgl32.Vec3{0, -0.0784, 0}
			shot := p.s.SpawnProjectile(d, spec, p.feet().Add(mgl32.Vec3{c.side, 0.9, -0.9}), mgl32.Vec3{0, 0, 1}, 1, nil)
			shot.vel = mgl32.Vec3{0, 0, 1}
			shot.fly(r, shot.entity)
			if v := p.move.velocity; v.Sub(c.want).Len() > 0.01 {
				t.Errorf("%s %v to the side: speed %v, want %v", c.name, c.side, v, c.want)
			}
		})
	}
}
