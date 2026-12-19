package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestRespawnFallbackLeavesOverSpawn puts leaves on the world spawn with the spawnradius at 0:
// as BDS, the player respawns on dry ground within 16 blocks, not in the leaves.
func TestRespawnFallbackLeavesOverSpawn(t *testing.T) {
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.level.SpawnRadius = 0
	p.s.level.Spawn = [3]int32{8, int32(y), 8} //nolint:gosec // small test height
	leaves, ok := p.s.reg.Blocks.Block(blockname.OakLeaves)
	if !ok {
		t.Fatal("no oak leaves block")
	}
	var got mgl32.Vec3
	unset := 0
	onRegion(d, func(r *world.Region) {
		if !r.SetBlock(cube.Pos{8, y, 8}, 0, leaves) {
			unset++
		}
		got = p.worldRespawn(r)
	})
	if unset > 0 {
		t.Fatalf("%d leaves could not be placed", unset)
	}
	feet := got[1] - eyeHeight
	if int(got[0]) == 8 && int(got[2]) == 8 {
		t.Fatalf("respawned in the spawn's leaves at %v", got)
	}
	if dx, dz := got[0]-8.5, got[2]-8.5; dx*dx+dz*dz > fallbackRadius*fallbackRadius || floorInt(feet+0.01) != int32(y) {
		t.Fatalf("respawn %v is not on the ground within 16 blocks (ground top %d)", got, y)
	}
}

// TestRespawnFallbackKeepsYOutsideSurvival is the same leaves over the spawn for a creative
// player with the spawn 2 blocks above the ground: as BDS, the climbed column's Y is kept,
// one block above the spawn, instead of moving down onto the ground.
func TestRespawnFallbackKeepsYOutsideSurvival(t *testing.T) {
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.level.SpawnRadius = 0
	p.s.level.Spawn = [3]int32{8, int32(y + 2), 8} //nolint:gosec // small test height
	p.gameMode = GameModeCreative
	leaves, ok := p.s.reg.Blocks.Block(blockname.OakLeaves)
	if !ok {
		t.Fatal("no oak leaves block")
	}
	var got mgl32.Vec3
	onRegion(d, func(r *world.Region) {
		if !r.SetBlock(cube.Pos{8, y, 8}, 0, leaves) {
			t.Error("leaves could not be placed")
		}
		got = p.worldRespawn(r)
	})
	if int(got[0]) == 8 && int(got[2]) == 8 {
		t.Fatalf("respawned in the spawn's leaves at %v", got)
	}
	if feet := got[1] - eyeHeight; floorInt(feet+0.01) != int32(y+3) { //nolint:gosec // small test height
		t.Fatalf("respawn %v: feet not kept at the climbed Y %d", got, y+3)
	}
}

// TestRespawnBlockedBedKeepsHeight is a survival player whose bed, high above the ground, has
// leaves on the place above it: as BDS, the bed is kept, the climbing search runs around that
// place and the player comes back at its height over the ground within 16 blocks, to fall.
func TestRespawnBlockedBedKeepsHeight(t *testing.T) {
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.level.SpawnRadius = 10
	p.gameMode = GameModeSurvival
	p.spawn = spawnPointState{set: true, pos: cube.Pos{8, y + 10, 8}}
	leaves, ok := p.s.reg.Blocks.Block(blockname.OakLeaves)
	if !ok {
		t.Fatal("no oak leaves block")
	}
	var got mgl32.Vec3
	onRegion(d, func(r *world.Region) {
		if !r.SetBlock(cube.Pos{8, y + 11, 8}, 0, leaves) {
			t.Error("leaves could not be placed")
		}
		got = p.blockedBedRespawn(r)
	})
	if int(got[0]) == 8 && int(got[2]) == 8 {
		t.Fatalf("respawned in the leaves above the bed at %v", got)
	}
	if dx, dz := got[0]-8.5, got[2]-8.5; dx*dx+dz*dz > fallbackRadius*fallbackRadius {
		t.Fatalf("respawn %v is not within 16 blocks of the bed", got)
	}
	if feet := got[1] - eyeHeight; floorInt(feet+0.01) != int32(y+12) { //nolint:gosec // small test height
		t.Fatalf("respawn %v: feet not kept above the bed at %d", got, y+12)
	}
	if !p.spawn.set || p.spawn.stand != (cube.Pos{8, y + 11, 8}) {
		t.Fatalf("bed spawn not kept: %+v", p.spawn)
	}
}
