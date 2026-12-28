package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/egg"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// spawnBlocks is the engine side of frogspawn whose water never goes.
type spawnBlocks struct{ *player.Host }

func (spawnBlocks) FrogSpawnStays(*world.Region, cube.Pos, uint32) bool { return true }
func (spawnBlocks) BreakFrogSpawn(*world.Region, cube.Pos, uint32)      {}

// TestFrogSpawnHatches: frogspawn put down waits on the ticking queue for 3600 to 11999 ticks, then turns into
// two to six tadpoles, as on BDS 1.26.70 (32 of 42 hatched within 790 seconds, the first after 190).
func TestFrogSpawnHatches(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Water, nil)
	w.HostIn.SetUpMobs()
	pos := cube.Pos{10, y + 1, 5}
	spawn := blockState(t, w, blockname.FrogSpawn, nil)
	k := egg.NewFrogSpawnTicker(w.Blocks, spawnBlocks{w.Host}, nil)
	w.Run(func(r *world.Region) {
		r.SetBlock(pos, 0, spawn)
		k.Placed(r, pos, spawn, 0)
		if d := r.AppendTickDelays(nil, pos); len(d) == 0 || d[0] < 3600 || d[0] >= 12000 {
			t.Errorf("hatches in %v ticks", d)
		}
		k.QueuedTick(r, pos, spawn)
		if b, _ := r.Block(pos, 0); b != w.Blocks.Air() {
			t.Error("the frogspawn is still there")
		}
	})
	w.WaitTicks(t, 5)
	n := 0
	w.Run(func(r *world.Region) {
		for _, e := range r.AppendEntities(nil) {
			if m, ok := e.Owner().(*player.Mob); ok && m.Type() == entityname.Tadpole {
				n++
			}
		}
	})
	if n < 2 || n > 6 {
		t.Errorf("%d tadpoles, want 2 to 6", n)
	}
}
