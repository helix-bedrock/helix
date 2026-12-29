package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestPetRestsBesideOwner: a tamed wolf that walks to its owner over flat ground rests 0.86 blocks away,
// as on BDS 1.26.70: its two blocks are measured to where the owner is held, not to the feet.
func TestPetRestsBesideOwner(t *testing.T) {
	t.Parallel()
	const rests, slack, far = 0.86, 0.1, 11.5
	const tamed = "minecraft:on_tame"
	w := playertest.OpenFloor(t)
	w.Freeze()
	feet := mgl32.Vec3{2.5, playertest.FloorY + 1, 8.5}
	owner, _ := w.Join(t, feet.Add(mgl32.Vec3{0, behavior.PlayerHeldHeight, 0}), nil)
	var wolf *player.Mob
	w.Run(func(*world.Region) {
		wolf, _ = w.Host.SpawnMob(w.Dim, entityname.Wolf, feet.Add(mgl32.Vec3{far, 0, 0}), 0)
	})
	if wolf == nil {
		t.Fatal("no wolf")
	}
	w.WaitTicks(t, 2)
	brain := playertest.Mob(wolf).Brain
	w.Run(func(*world.Region) {
		brain.RunEvent(tamed)
		brain.SetOwner(behavior.ID(owner.Entity().UniqueID()))
	})
	const still, limit = 20, 400
	var last mgl32.Vec3
	ticks, stood := 0, 0
	away := math.Inf(1)
	w.Wait(t, func(*world.Region) bool {
		at := wolf.Position()
		d := at.Sub(feet)
		away = math.Hypot(float64(d[0]), float64(d[2]))
		if stood++; at != last || away > far/2 {
			stood = 0
		}
		last = at
		ticks++
		return stood >= still || ticks > limit
	})
	if math.Abs(away-rests) > slack {
		t.Errorf("the wolf rests %.2f blocks from its owner after %d ticks, want %.2f", away, ticks, rests)
	}
}
