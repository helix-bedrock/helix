package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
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
