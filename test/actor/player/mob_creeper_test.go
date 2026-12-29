package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestCreeperLightsTickAfterTarget: a creeper with a target beside it is lit in the tick after the
// one it has it in, and is gone 31 ticks later, as measured on BDS 1.26.70: the tick it is lit in
// takes the first of its 30 ticks of fuse, and it blows up in the tick after the fuse is empty.
func TestCreeperLightsTickAfterTarget(t *testing.T) {
	t.Parallel()
	const litAfter, goneAfter, limit = 1, 31, 200
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	*w.In.Flush = func() {} // no client to flush to
	w.HostIn.SetUpMobs()
	w.Freeze()
	var creeper, cow *player.Mob
	w.Run(func(*world.Region) {
		creeper, _ = w.Host.SpawnMob(w.Dim, entityname.Creeper, mgl32.Vec3{10.5, float32(y + 1), 6.5}, 0)
		cow, _ = w.Host.SpawnMob(w.Dim, entityname.Cow, mgl32.Vec3{10.5, float32(y + 1), 8.5}, 0)
	})
	if creeper == nil || cow == nil {
		t.Fatal("no creeper or cow")
	}
	w.WaitTicks(t, 2)
	brain := playertest.Mob(creeper).Brain
	// Wait looks before the mobs tick: what it finds is what the tick before left.
	const had = 5 // settled by then
	tick, lit, gone := 0, 0, 0
	w.Wait(t, func(*world.Region) bool {
		if tick++; tick == had {
			brain.SetTarget(playertest.Mob(cow).Brain.ID())
			return false
		}
		if lit == 0 && brain.Flag(behavior.FlagIgnited) {
			lit = tick
		}
		if creeper.Entity().Region() == nil {
			gone = tick
		}
		return gone != 0 || tick > limit
	})
	if lit-had-1 != litAfter || gone-lit != goneAfter {
		t.Errorf("lit %d ticks after the one with the target, gone %d later; want %d and %d", lit-had-1, gone-lit, litAfter, goneAfter)
	}
}
