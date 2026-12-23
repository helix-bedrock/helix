package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSpawnHold checks, a tick at a time, that a player's own spawn point declares the 15 by 15 chunks around it,
// that moving the point moves the area, and that losing it lets the area go.
func TestSpawnHold(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	*w.HostIn.Overworld = w.Dim
	*w.In.Flush = func() {}
	p := w.Player
	held := func(pos mcdb.ChunkPos) (ok bool) {
		w.Run(func(*world.Region) { ok = w.In.SpawnHold() != nil && w.Dim.Declared(pos) })
		return ok
	}
	if held(mcdb.ChunkPos{62, 62}) {
		t.Fatal("a player with no spawn point of its own holds chunks")
	}
	w.Run(func(*world.Region) {
		p.SetSpawnPoint(forcedSpawn(cube.Pos{1000, 70, 1000}))
		w.In.TickSpawnHold()
	})
	w.Wait(t, func(*world.Region) bool {
		if w.In.SpawnHold() == nil {
			return false
		}
		b, ok := w.In.SpawnHold().Box()
		return ok && b == [4]int32{55, 55, 69, 69} && w.In.SpawnHold().Declared()
	})
	w.Run(func(*world.Region) {
		p.SetSpawnPoint(forcedSpawn(cube.Pos{-8, 70, 8}))
		w.In.TickSpawnHold()
	})
	w.Wait(t, func(*world.Region) bool {
		if w.In.SpawnHold() == nil {
			return false
		}
		b, ok := w.In.SpawnHold().Box()
		return ok && b == [4]int32{-8, -7, 6, 7} && !w.Dim.Declared(mcdb.ChunkPos{62, 62})
	})
	w.Run(func(*world.Region) {
		p.ClearSpawnPoint()
		w.In.TickSpawnHold()
	})
	w.Wait(t, func(*world.Region) bool { return w.In.SpawnHold() == nil && !w.Dim.Declared(mcdb.ChunkPos{0, 0}) })
}

// forcedSpawn is a /spawnpoint point at stand in the overworld.
func forcedSpawn(stand cube.Pos) player.SpawnPoint {
	return player.SpawnPoint{Stand: stand, Forced: true}
}
