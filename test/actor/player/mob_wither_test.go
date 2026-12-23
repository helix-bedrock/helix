package player_test

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestWitherSinksWithoutTarget checks that a wither with nothing to attack keeps its
// gravity and sinks to the ground, as a live BDS 1.26.70 wither does: it falls at
// (v-0.08)*0.588 per tick, a steady 0.1142 blocks per tick, and lands.
func TestWitherSinksWithoutTarget(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	o, ok := w.Host.SpawnMob(w.Dim, entityname.Wither, mgl32.Vec3{8.5, float32(y + 30), 8.5}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	w.Wait(t, func(*world.Region) bool { return playertest.Mob(o).EndWitherSpawn() })
	var fail string
	w.Wait(t, func(*world.Region) bool {
		b := playertest.Mob(o).Brain.Body()
		switch {
		case playertest.Mob(o).Brain.Target() != behavior.NoID:
			fail = "the wither found a target"
		case !playertest.Mob(o).Brain.Flag(nav.ActorHasGravity):
			fail = "the wither lost its gravity"
		case b.Vel.Y < -0.1145:
			fail = fmt.Sprintf("the wither fell faster than BDS: %v blocks per tick", b.Vel.Y)
		}
		return fail != "" || b.Vel.Y < -0.114
	})
	if fail != "" {
		t.Fatal(fail)
	}
	w.Wait(t, func(*world.Region) bool { return playertest.Mob(o).Brain.Body().OnGround })
}

// TestWitherTargetsLivestock checks that a visible cow is eligible for the middle head
// through the vanilla definition and the running region's goal selector.
func TestWitherTargetsLivestock(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	w.HostIn.Difficulty(player.DifficultyNormal)
	pos := mgl32.Vec3{10.5, float32(y + 1), 6.5}
	cow, ok := w.Host.SpawnMob(w.Dim, entityname.Cow, pos, 0)
	if !ok {
		t.Fatal("could not spawn cow")
	}
	pos[2] += 4
	boss, ok := w.Host.SpawnMob(w.Dim, entityname.Wither, pos, 0)
	if !ok {
		t.Fatal("could not spawn wither")
	}
	w.Wait(t, func(r *world.Region) bool {
		return playertest.Mob(boss).Brain.Target() == playertest.Mob(cow).Brain.ID()
	})
}
