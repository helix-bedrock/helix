package player

import (
	"testing"

	"github.com/helix-bedrock/helix/game/respawn"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestRespawnFallbackLeavesOverSpawn puts leaves on the world spawn with the spawnradius at 0:
// as BDS, the player respawns on dry ground within 16 blocks, not in the leaves.
func TestRespawnFallbackLeavesOverSpawn(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.ruleSet.Load().SpawnRadius = 0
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
	feet := got[1] - posHeight
	if int(got[0]) == 8 && int(got[2]) == 8 {
		t.Fatalf("respawned in the spawn's leaves at %v", got)
	}
	ground := int32(y) //nolint:gosec // small test height
	if int(got[0]) == 10 && got[2] >= 0 && got[2] < 16 {
		ground++ // on top of cartWorld's row of stone
	}
	if dx, dz := got[0]-8.5, got[2]-8.5; dx*dx+dz*dz > respawn.FallbackRadius*respawn.FallbackRadius || floorInt(feet+0.01) != ground {
		t.Fatalf("respawn %v is not on the ground within 16 blocks (ground top %d)", got, ground)
	}
}

// TestRespawnFallbackKeepsYOutsideSurvival is the same leaves over the spawn for a creative
// player with the spawn 2 blocks above the ground: as BDS, the climbed column's Y is kept,
// one block above the spawn, instead of moving down onto the ground.
func TestRespawnFallbackKeepsYOutsideSurvival(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.ruleSet.Load().SpawnRadius = 0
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
	if feet := got[1] - posHeight; floorInt(feet+0.01) != int32(y+3) { //nolint:gosec // small test height
		t.Fatalf("respawn %v: feet not kept at the climbed Y %d", got, y+3)
	}
}

// TestRespawnBlockedBedKeepsHeight is a survival player whose bed, high above the ground, has
// leaves on the place above it: as BDS, the bed is kept, the climbing search runs around that
// place and the player comes back at its height over the ground within 16 blocks, to fall.
func TestRespawnBlockedBedKeepsHeight(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.ruleSet.Load().SpawnRadius = 10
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
		got = p.bedSearch(r, cube.Pos{8, y + 11, 8})
	})
	if int(got[0]) == 8 && int(got[2]) == 8 {
		t.Fatalf("respawned in the leaves above the bed at %v", got)
	}
	if dx, dz := got[0]-8.5, got[2]-8.5; dx*dx+dz*dz > respawn.FallbackRadius*respawn.FallbackRadius {
		t.Fatalf("respawn %v is not within 16 blocks of the bed", got)
	}
	if feet := got[1] - posHeight; floorInt(feet+0.01) != int32(y+12) { //nolint:gosec // small test height
		t.Fatalf("respawn %v: feet not kept above the bed at %d", got, y+12)
	}
}

// TestRespawnBedLeavesSpotSearched is a survival player whose bed, high above the ground, is
// covered by leaves with air above them: BDS lets the spot in the leaves on top of the bed be
// the place to get up, but its respawn check rejects standing on leaves, so the climbing search
// finds a column over the ground within 16 blocks and the player keeps the height above the
// leaves there.
func TestRespawnBedLeavesSpotSearched(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.ruleSet.Load().SpawnRadius = 10
	p.gameMode = GameModeSurvival
	by := y + 20
	p.spawn = spawnPointState{set: true, pos: cube.Pos{8, by, 8}, stand: cube.Pos{8, by, 8}}
	var got mgl32.Vec3
	var ok bool
	onRegion(d, func(r *world.Region) {
		for x := 6; x <= 10; x++ {
			for z := 6; z <= 11; z++ {
				for ly := by; ly <= by+1; ly++ {
					setNamed(t, p, r, cube.Pos{x, ly, z}, blockname.OakLeaves, nil)
				}
			}
		}
		setNamed(t, p, r, cube.Pos{8, by, 8}, blockname.Bed, map[string]any{"direction": int32(0), "head_piece_bit": uint8(1)})
		setNamed(t, p, r, cube.Pos{8, by, 7}, blockname.Bed, map[string]any{"direction": int32(0), "head_piece_bit": uint8(0)})
		got, ok = p.bedRespawn(r)
	})
	if !ok || !p.spawn.set {
		t.Fatalf("bed spawn not kept: %v %+v", ok, p.spawn)
	}
	if x, z := int(got[0]), int(got[2]); x >= 6 && x <= 10 && z >= 6 && z <= 11 {
		t.Fatalf("respawned on the leaves at %v", got)
	}
	if feet := got[1] - posHeight; floorInt(feet+0.01) != int32(by+2) { //nolint:gosec // small test height
		t.Fatalf("respawn %v: feet not kept at %d", got, by+2)
	}
}

// TestRespawnBedTowerOnSavedSpot is a survival player who set the spawn standing beside the
// bed, with leaves on the bed's other side and a tower since built where the player stood: as
// BDS, the respawn starts at that saved place and climbs the tower, so the player comes back
// on top of it instead of searching to the side.
func TestRespawnBedTowerOnSavedSpot(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.overworld = d
	p.s.ruleSet.Load().SpawnRadius = 10
	p.gameMode = GameModeSurvival
	stand := cube.Pos{9, y + 1, 8}
	p.spawn = spawnPointState{set: true, pos: cube.Pos{8, y + 1, 8}, stand: stand}
	var got mgl32.Vec3
	var ok bool
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{8, y + 1, 8}, blockname.Bed, map[string]any{"direction": int32(0), "head_piece_bit": uint8(1)})
		setNamed(t, p, r, cube.Pos{8, y + 1, 7}, blockname.Bed, map[string]any{"direction": int32(0), "head_piece_bit": uint8(0)})
		for z := 6; z <= 9; z++ {
			setNamed(t, p, r, cube.Pos{7, y + 1, z}, blockname.OakLeaves, nil)
		}
		for ty := y + 1; ty <= y+6; ty++ {
			setNamed(t, p, r, cube.Pos{9, ty, 8}, blockname.Stone, nil)
		}
		got, ok = p.bedRespawn(r)
	})
	if !ok {
		t.Fatal("bed spawn not kept")
	}
	if int(got[0]) != 9 || int(got[2]) != 8 {
		t.Fatalf("respawn %v is not on the tower at 9, 8", got)
	}
	if feet := got[1] - posHeight; floorInt(feet+0.01) != int32(y+7) { //nolint:gosec // small test height
		t.Fatalf("respawn %v: feet not on top of the tower at %d", got, y+7)
	}
	if p.spawn.stand != stand {
		t.Fatalf("saved place moved to %v", p.spawn.stand)
	}
}
