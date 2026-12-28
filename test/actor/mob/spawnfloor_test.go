package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/regtest"
)

// TestSpawnFloors checks which blocks the natural spawner takes for a floor against Bedrock 1.26.70. Under a
// tree the ground is the first floor, so its mobs count among the surface's.
func TestSpawnFloors(t *testing.T) {
	reg := regtest.Vanilla(t).Blocks
	blocks, err := mob.NewSpawnBlocks(reg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		blockname.Stone: true, blockname.GrassBlock: true, blockname.SoulSand: true, blockname.Mud: true,
		blockname.AcaciaLeaves: false, blockname.Glass: false, blockname.UndyedShulkerBox: false,
	}
	seen := map[string]bool{}
	for id := range reg.Count() {
		name := reg.Name(uint32(id)) //nolint:gosec // a state count
		floor, listed := want[name]
		if !listed {
			continue
		}
		seen[name] = true
		if got := blocks.Block(uint32(id)).Flags&spawn.FlagSolid != 0; got != floor { //nolint:gosec // a state count
			t.Errorf("%s is a floor: %v, want %v", name, got, floor)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("found %d of %d blocks", len(seen), len(want))
	}
}
