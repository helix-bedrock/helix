package player

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestNautilusCameraSteer steers a saddled zombie nautilus in water the way its rider
// does: level it swims forward without sinking, looking up it rises.
func TestNautilusCameraSteer(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	water, ok := p.s.reg.Blocks.Block("minecraft:water")
	if !ok {
		t.Fatal("no water")
	}
	var o *Mob
	onRegion(d, func(r *world.Region) {
		for x := 0; x <= 15; x++ {
			for z := 0; z <= 15; z++ {
				for dy := 1; dy <= 9; dy++ {
					r.SetBlock(cube.Pos{x, y + dy, z}, 0, water)
				}
			}
		}
		o, ok = p.s.SpawnMobEvent(d, "minecraft:zombie_nautilus", mgl32.Vec3{7.5, float32(y + 4), 1.5}, 0, "minecraft:spawn_tame")
	})
	if !ok {
		t.Fatal("no zombie nautilus")
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 5 })
	onRegion(d, func(*world.Region) {
		o.m.RunEvent("minecraft:on_saddled")
		o.m.RunEvent("minecraft:switch_to_player_controlled")
	})
	n = 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 5 })
	var fail string
	steer := func(pitch, yaw float32, ticks int) (dy, dz float32) {
		var from mgl32.Vec3
		n := 0
		waitRegion(t, d, func(*world.Region) bool {
			if n == 0 {
				if !o.m.Flag(state.FlagWASDFreeCameraControlled) {
					fail = "no free camera flag"
					return true
				}
				b := o.m.Pos()
				from = mgl32.Vec3{b.X, b.Y, b.Z}
			}
			o.m.Steer(pitch, yaw, 0, 1, false, -1)
			n++
			return n > ticks
		})
		var to mgl32.Vec3
		onRegion(d, func(*world.Region) { b := o.m.Pos(); to = mgl32.Vec3{b.X, b.Y, b.Z} })
		return to[1] - from[1], to[2] - from[2]
	}
	dy, dz := steer(0, 0, 20)
	if fail != "" {
		t.Fatal(fail)
	}
	if dz < 0.5 || dy < -0.3 || dy > 0.3 {
		t.Fatalf("level: moved %v forward, %v up", dz, dy)
	}
	// Back the way it came, so it stays in the pool.
	dy, _ = steer(-60, 180, 20)
	if dy < 0.4 {
		t.Fatalf("looking up: rose %v", dy)
	}
}

// TestNautilusFeed feeds a hurt tame zombie nautilus: a fish heals it, a fish bucket heals
// it and leaves the water bucket.
func TestNautilusFeed(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var o *Mob
	var ok bool
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, "minecraft:zombie_nautilus", mgl32.Vec3{7.5, float32(y + 1), 4.5}, 0, "minecraft:spawn_tame")
	})
	if !ok {
		t.Fatal("no zombie nautilus")
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 5 })
	var fail string
	onRegion(d, func(*world.Region) {
		o.m.SetHealth(5)
		for _, c := range []struct{ item, result string }{{"minecraft:cod", ""}, {"minecraft:cod_bucket", "water_bucket:0"}, {"minecraft:cooked_salmon", ""}} {
			before := o.m.HealthValue()
			result, ok := o.m.Feed(o.m, mob.HeldItem{Name: c.item})
			if !ok || result != c.result || o.m.HealthValue() <= before {
				fail += fmt.Sprintf("%s: ok %v, result %q, health %v to %v; ", c.item, ok, result, before, o.m.HealthValue())
			}
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
