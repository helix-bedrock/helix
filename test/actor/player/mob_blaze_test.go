package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestBlazeFallsSlowly drops a blaze from high up: it never picks up the speed a plain mob
// falls at, whether it has a target or not.
func TestBlazeFallsSlowly(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	var o *player.Mob
	w.Run(func(r *world.Region) {
		var ok bool
		if o, ok = w.Host.SpawnMobEvent(w.Dim, entityname.Blaze, mgl32.Vec3{8.5, float32(y + 30), 8.5}, 0, ""); !ok {
			t.Fatal("no blaze")
		}
	})
	var ticks int
	var worst float32
	w.Wait(t, func(*world.Region) bool {
		if playertest.Mob(o).Brain.OnGround() {
			return true
		}
		if v := playertest.Mob(o).Brain.Velocity().Y; v < worst {
			worst = v
		}
		ticks++
		return ticks > 60
	})
	// A plain mob passes 0.4 a tick within six ticks of falling.
	if worst < -0.4 {
		t.Fatalf("blaze falls at %v a tick", worst)
	}
}
