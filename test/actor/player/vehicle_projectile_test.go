package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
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
		"3.6 blocks":     {entityname.TntMinecart, 3.6, false},
		"3.7 blocks":     {entityname.TntMinecart, 3.7, true},
		"plain minecart": {entityname.Minecart, 10, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := openFloor(t)
			m := w.Host.SpawnMinecart(w.Dim, c.id, mgl32.Vec3{4.5, floorY + 1 + vehicle.CartOffset + c.height, 8.5})
			w.Wait(t, func(*world.Region) bool { return playertest.Minecart(m).Gone() || playertest.Minecart(m).Cart.OnGround })
			w.WaitTicks(t, 2)
			w.Run(func(*world.Region) {
				if playertest.Minecart(m).Gone() != c.gone {
					t.Errorf("gone %v, want %v", playertest.Minecart(m).Gone(), c.gone)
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
		"slow":             {entityname.ChestMinecart, 0.5, 0, false, ""},
		"fast":             {entityname.ChestMinecart, 6, 0, true, entityname.ChestMinecart},
		"plain at TNT":     {entityname.TntMinecart, 0.5, 0, false, ""},
		"burning at TNT":   {entityname.TntMinecart, 0.5, 100, true, ""},
		"burning at other": {entityname.Minecart, 0.5, 100, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := openFloor(t)
			m := w.Host.SpawnMinecart(w.Dim, c.id, mgl32.Vec3{4.5, floorY + 1 + vehicle.CartOffset, 8.5})
			w.Wait(t, func(*world.Region) bool { return playertest.Minecart(m).Cart.OnGround })
			spec, ok := w.HostIn.ProjectileSpec(entityname.Arrow, "")
			if !ok {
				t.Fatal("no arrow")
			}
			var a *player.Projectile
			w.Run(func(*world.Region) {
				w.HostIn.Rules().DoEntityDrops = true
				a = w.HostIn.NewProjectile(spec, mgl32.Vec3{4.5, floorY + 1.4, 7}, mgl32.Vec3{0, 0, 1}, c.speed, nil)
				a.SetVelocity(mgl32.Vec3{0, 0, c.speed})
				*playertest.Projectile(a).FireTicks = c.burn
				playertest.Projectile(a).Add(w.Dim)
			})
			w.Wait(t, func(*world.Region) bool { return playertest.Projectile(a).Gone() })
			w.WaitTicks(t, 2)
			w.Run(func(r *world.Region) {
				if playertest.Minecart(m).Gone() != c.gone {
					t.Errorf("gone %v, want %v", playertest.Minecart(m).Gone(), c.gone)
				}
				var got []string
				for _, e := range r.AppendEntitiesIn(nil, 0, 0, 15, 15) {
					if i, ok := e.Owner().(*player.ItemActor); ok && i.Stack().Name != blockname.Stone {
						got = append(got, i.Stack().Name)
					}
				}
				if c.drops != "" && (len(got) != 1 || got[0] != c.drops) {
					t.Errorf("dropped %v, want one %s", got, c.drops)
				}
			})
		})
	}
}
