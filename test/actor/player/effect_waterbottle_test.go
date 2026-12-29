package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestWaterBottleHurts checks what a water bottle's splash and cloud take from a mob: one from
// those water hurts, nothing from others.
func TestWaterBottleHurts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		potion, mob string
		// loss is the health BDS takes.
		loss float32
	}{
		{entityname.SplashPotion, entityname.Blaze, 1},
		{entityname.SplashPotion, entityname.SnowGolem, 1},
		{entityname.SplashPotion, entityname.Strider, 1},
		{entityname.SplashPotion, entityname.Cow, 0},
		{entityname.LingeringPotion, entityname.Blaze, 1},
		{entityname.LingeringPotion, entityname.Cow, 0},
	} {
		t.Run(c.potion+" "+c.mob, func(t *testing.T) {
			t.Parallel()
			w := playertest.OpenFloor(t)
			m := w.Settled(t, c.mob)
			w.Run(func(r *world.Region) { dropPotion(t, w, r, c.potion, m.Position()) })
			low := m.Health()
			for range 20 {
				w.WaitTicks(t, 1)
				w.Run(func(*world.Region) { low = min(low, m.Health()) })
			}
			if m.MaxHealth()-low != c.loss {
				t.Errorf("lost %v health, want %v", m.MaxHealth()-low, c.loss)
			}
		})
	}
}

// TestWaterBottlePutsFireOut checks that a water bottle breaking on a burning mob and player puts
// their fire out.
func TestWaterBottlePutsFireOut(t *testing.T) {
	t.Parallel()
	const seconds = 10
	for _, potion := range []string{entityname.SplashPotion, entityname.LingeringPotion} {
		t.Run(potion, func(t *testing.T) {
			t.Parallel()
			w := playertest.OpenFloor(t)
			cow := w.Settled(t, entityname.Cow)
			p, _ := w.Join(t, w.Player.Entity().Position(), nil)
			w.Run(func(r *world.Region) {
				cow.SetOnFire(seconds)
				p.SetOnFire(seconds)
				dropPotion(t, w, r, potion, cow.Position())
			})
			w.WaitTicks(t, 20)
			w.Run(func(*world.Region) {
				if cow.OnFire() > 0 || p.OnFire() > 0 {
					t.Errorf("the cow burns for %d more ticks and the player for %d, want 0", cow.OnFire(), p.OnFire())
				}
			})
		})
	}
}

// dropPotion breaks a water bottle on what stands at at: a splash one summoned a little over it, a
// lingering one as the cloud it leaves.
func dropPotion(t *testing.T, w *playertest.World, r *world.Region, potion string, at mgl32.Vec3) {
	t.Helper()
	if potion == entityname.LingeringPotion {
		// Gone before it may touch the same mob again.
		w.Host.SpawnCloud(r, at, 0, player.CloudSpec{Duration: 30, Radius: 3, ReapplicationDelay: 40}, nil)
		return
	}
	if !w.Host.Summon(r, potion, at.Add(mgl32.Vec3{0, 3, 0}), 0, "", "") {
		t.Errorf("no %s", potion)
	}
}
