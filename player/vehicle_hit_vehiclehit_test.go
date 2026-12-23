package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/world"
)

// TestTNTCartFalls drops TNT minecarts as measured on BDS 1.26.70: one that lands in the tick
// after it fell more than 3.5 blocks goes off, one that fell less does not, and a plain cart
// never does.
func TestTNTCartFalls(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		id     string
		height float32
		gone   bool
	}{
		"3.6 blocks":     {nameTNTMinecart, 3.6, false},
		"3.7 blocks":     {nameTNTMinecart, 3.7, true},
		"plain minecart": {nameMinecart, 10, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, d := chargeScene(t, func(*Setup) {})
			m := p.s.SpawnMinecart(d, c.id, mgl32.Vec3{4.5, chargeFloor + 1 + vehicle.CartOffset + c.height, 8.5})
			waitRegion(t, d, func(*world.Region) bool { return m.gone || m.cart.OnGround })
			waitTicks(t, d, 2)
			onRegion(d, func(*world.Region) {
				if m.gone != c.gone {
					t.Errorf("gone %v, want %v", m.gone, c.gone)
				}
			})
		})
	}
}

// TestProjectileHitsCart shoots arrows at minecarts: a fast one breaks a cart, which leaves
// itself as one item, a burning one sets off a TNT minecart and a plain one does not.
func TestProjectileHitsCart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		id    string
		speed float32
		burn  int32
		gone  bool
		drops string
	}{
		"slow":             {nameChestMinecart, 0.5, 0, false, ""},
		"fast":             {nameChestMinecart, 6, 0, true, nameChestMinecart},
		"plain at TNT":     {nameTNTMinecart, 0.5, 0, false, ""},
		"burning at TNT":   {nameTNTMinecart, 0.5, 100, true, ""},
		"burning at other": {nameMinecart, 0.5, 100, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, d := chargeScene(t, func(*Setup) {})
			m := p.s.SpawnMinecart(d, c.id, mgl32.Vec3{4.5, chargeFloor + 1 + vehicle.CartOffset, 8.5})
			waitRegion(t, d, func(*world.Region) bool { return m.cart.OnGround })
			spec, ok := p.s.projectileSpec(nameArrow, "")
			if !ok {
				t.Fatal("no arrow")
			}
			var a *Projectile
			onRegion(d, func(*world.Region) {
				a = p.s.newProjectile(spec, mgl32.Vec3{4.5, chargeFloor + 1.4, 7}, mgl32.Vec3{0, 0, 1}, c.speed, nil)
				a.vel = mgl32.Vec3{0, 0, c.speed}
				a.fireTicks = c.burn
				a.add(d)
			})
			waitRegion(t, d, func(*world.Region) bool { return a.gone })
			waitTicks(t, d, 2)
			onRegion(d, func(r *world.Region) {
				if m.gone != c.gone {
					t.Errorf("gone %v, want %v", m.gone, c.gone)
				}
				var got []string
				for _, e := range r.AppendEntitiesIn(nil, 0, 0, 15, 15) {
					if i, ok := e.Owner().(*ItemActor); ok && i.stack.Name != blockname.Stone {
						got = append(got, i.stack.Name)
					}
				}
				if c.drops != "" && (len(got) != 1 || got[0] != c.drops) {
					t.Errorf("dropped %v, want one %s", got, c.drops)
				}
			})
		})
	}
}
