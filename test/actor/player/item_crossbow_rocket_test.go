package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestCrossbowRocketFliesThrough shoots a rocket from a crossbow at an iron golem in its
// way: as on BDS the rocket does not explode on the hit, it flies through the golem without
// hurting it and explodes only when its lifetime is up.
func TestCrossbowRocketFliesThrough(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	var golem *player.Mob
	w.Run(func(*world.Region) {
		golem, _ = w.Host.SpawnMobEvent(w.Dim, entityname.IronGolem, p.Entity().Position().Add(mgl32.Vec3{0, 0, 3}), 0, "")
		rocket, _ := w.Host.NewItem(itemname.FireworkRocket, 1, 0)
		p.Offhand().SetItem(0, rocket)
	})
	if golem == nil {
		t.Fatal("no golem")
	}
	w.WaitTicks(t, 3)
	crossbowLoad(t, w, player.ItemStack{Name: itemname.Crossbow, Count: 1})
	w.Run(func(*world.Region) { w.UseHeld(t, false) })
	var rocket *player.FireworkRocket
	passed, age := false, int32(0)
	n := 0
	w.Wait(t, func(r *world.Region) bool {
		n++
		if rocket == nil {
			for _, e := range r.AppendEntities(nil) {
				if f, ok := e.Owner().(*player.FireworkRocket); ok && f.Shot() {
					rocket = f
				}
			}
			return n > 40
		}
		if rocket.Entity().Region() == nil {
			return true
		}
		age = rocket.Age()
		passed = passed || rocket.Entity().Position()[2] > golem.Entity().Position()[2]+1
		return n > 200
	})
	if rocket == nil {
		t.Fatal("the crossbow shot no rocket")
	}
	if !passed || age < rocket.Lifetime() {
		t.Errorf("rocket passed the golem %v, exploded at age %d of lifetime %d", passed, age, rocket.Lifetime())
	}
}

// TestRocketHurtsMobByFeet lets a one-star rocket explode 3 blocks beside a cow: as on BDS
// the damage, 7 * sqrt((5 - d) / 5), takes the distance d to the cow's feet, not to the top
// of its box.
func TestRocketHurtsMobByFeet(t *testing.T) {
	t.Parallel()
	var cow *player.Mob
	d := float32(-1)
	// The distance where the rocket explodes, as the cow walks.
	w := playertest.OpenFloorWith(t, func(s *player.Setup) {
		if err := player.OnFirework(s, func(e *player.FireworkEvent) { d = cow.Entity().Position().Sub(e.Pos).Len() }, player.Normal); err != nil {
			t.Fatal(err)
		}
	})
	feet := mgl32.Vec3{3.5, playertest.FloorY + 1, 12.5}
	// The rocket starts this high above the floor: its 0.25 box clear of the floor block. One
	// whose box began inside the floor sank into it with a downward jitter, and its blast,
	// seen from inside a block, hurt nobody.
	const rocketAbove = 0.5
	var rocket *player.FireworkRocket
	w.Run(func(r *world.Region) {
		cow, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Cow, feet, 0, "")
		star, _ := w.Host.NewItem(itemname.FireworkStar, 1, 0)
		rocket = w.Host.LaunchFirework(r, feet.Add(mgl32.Vec3{3, rocketAbove, 0}), mgl32.Vec3{}, item.NewRocket(1, star), nil)
	})
	if cow == nil {
		t.Fatal("no cow")
	}
	brain := playertest.Mob(cow).Brain
	n := 0
	w.Wait(t, func(*world.Region) bool {
		n++
		return rocket.Entity().Region() == nil || n > 60
	})
	want := 7 * math.Sqrt(float64((5-d)/5))
	if lost := float64(brain.MaxHealth() - brain.HealthValue()); d < 0 || d > 4 || math.Abs(lost-want) > 1e-3 {
		t.Errorf("cow at %.3f from the blast lost %.4f, want %.4f", d, lost, want)
	}
}
