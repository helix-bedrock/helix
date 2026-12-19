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
