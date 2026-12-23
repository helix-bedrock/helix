package player_test

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestNautilusCameraSteer steers a saddled zombie nautilus in water the way its rider
// does: level it swims forward without sinking, looking up it rises.
func TestNautilusCameraSteer(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	water, ok := w.Blocks.Block(blockname.Water)
	if !ok {
		t.Fatal("no water")
	}
	var o *player.Mob
	w.Run(func(r *world.Region) {
		for x := 0; x <= 15; x++ {
			for z := 0; z <= 15; z++ {
				for dy := 1; dy <= 9; dy++ {
					r.SetBlock(cube.Pos{x, y + dy, z}, 0, water)
				}
			}
		}
		o, ok = w.Host.SpawnMobEvent(w.Dim, entityname.ZombieNautilus, mgl32.Vec3{7.5, float32(y + 4), 1.5}, 0, "minecraft:spawn_tame")
	})
	if !ok {
		t.Fatal("no zombie nautilus")
	}
	n := 0
	w.Wait(t, func(*world.Region) bool { n++; return n > 5 })
	w.Run(func(*world.Region) {
		playertest.Mob(o).Brain.RunEvent("minecraft:on_saddled")
		playertest.Mob(o).Brain.RunEvent("minecraft:switch_to_player_controlled")
	})
	n = 0
	w.Wait(t, func(*world.Region) bool { n++; return n > 5 })
	var fail string
	steer := func(pitch, yaw float32, ticks int) (dy, dz float32) {
		var from mgl32.Vec3
		n := 0
		w.Wait(t, func(*world.Region) bool {
			if n == 0 {
				if !playertest.Mob(o).Brain.Flag(state.FlagWASDFreeCameraControlled) {
					fail = "no free camera flag"
					return true
				}
				b := playertest.Mob(o).Brain.Pos()
				from = mgl32.Vec3{b.X, b.Y, b.Z}
			}
			playertest.Mob(o).Brain.Steer(pitch, yaw, 0, 1, false, -1)
			n++
			return n > ticks
		})
		var to mgl32.Vec3
		w.Run(func(*world.Region) { b := playertest.Mob(o).Brain.Pos(); to = mgl32.Vec3{b.X, b.Y, b.Z} })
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
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	var o *player.Mob
	var ok bool
	w.Run(func(*world.Region) {
		o, ok = w.Host.SpawnMobEvent(w.Dim, entityname.ZombieNautilus, mgl32.Vec3{7.5, float32(y + 1), 4.5}, 0, "minecraft:spawn_tame")
	})
	if !ok {
		t.Fatal("no zombie nautilus")
	}
	n := 0
	w.Wait(t, func(*world.Region) bool { n++; return n > 5 })
	var fail string
	w.Run(func(*world.Region) {
		playertest.Mob(o).Brain.SetHealth(5)
		for _, c := range []struct{ item, result string }{{itemname.Cod, ""}, {itemname.CodBucket, "water_bucket:0"}, {itemname.CookedSalmon, ""}} {
			before := playertest.Mob(o).Brain.HealthValue()
			result, ok := playertest.Mob(o).Brain.Feed(playertest.Mob(o).Brain, mob.HeldItem{Name: c.item})
			if !ok || result != c.result || playertest.Mob(o).Brain.HealthValue() <= before {
				fail += fmt.Sprintf("%s: ok %v, result %q, health %v to %v; ", c.item, ok, result, before, playertest.Mob(o).Brain.HealthValue())
			}
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
