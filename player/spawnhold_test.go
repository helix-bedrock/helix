package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSpawnHold checks, a tick at a time, that a player's own spawn point declares the 15 by 15 chunks around it,
// that moving the point moves the area, and that losing it lets the area go.
func TestSpawnHold(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	p.s.overworld = d
	held := func(pos mcdb.ChunkPos) (ok bool) {
		onRegion(d, func(*world.Region) { ok = p.spawnHold != nil && d.Declared(pos) })
		return ok
	}
	if held(mcdb.ChunkPos{62, 62}) {
		t.Fatal("a player with no spawn point of its own holds chunks")
	}
	onRegion(d, func(*world.Region) {
		p.spawn = forcedSpawn(cube.Pos{1000, 70, 1000})
		p.tickSpawnHold()
	})
	waitRegion(t, d, func(*world.Region) bool {
		if p.spawnHold == nil {
			return false
		}
		b, ok := p.spawnHold.Box()
		return ok && b == [4]int32{55, 55, 69, 69} && p.spawnHold.Declared()
	})
	onRegion(d, func(*world.Region) {
		p.spawn = forcedSpawn(cube.Pos{-8, 70, 8})
		p.tickSpawnHold()
	})
	waitRegion(t, d, func(*world.Region) bool {
		if p.spawnHold == nil {
			return false
		}
		b, ok := p.spawnHold.Box()
		return ok && b == [4]int32{-8, -7, 6, 7} && !d.Declared(mcdb.ChunkPos{62, 62})
	})
	onRegion(d, func(*world.Region) {
		p.ClearSpawnPoint()
		p.tickSpawnHold()
	})
	waitRegion(t, d, func(*world.Region) bool { return p.spawnHold == nil && !d.Declared(mcdb.ChunkPos{0, 0}) })
}

// forcedSpawn is a /spawnpoint point at stand in the overworld.
func forcedSpawn(stand cube.Pos) spawnPointState {
	return spawnPointState{set: true, pos: noSpawnBlock, stand: stand, dim: spawnOverworld}
}
