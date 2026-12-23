package player

import (
	"strings"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
)

// Infested blocks (infested stone, cobblestone, the stone bricks and deepslate): breaking one
// lets out a silverfish, after its drops, as BDS's infested block does after a break:
//   - a survival or adventure player's break, an explosion and a mob breaking blocks (the
//     wither) let one out; a creative player's break and one with Silk Touch do not;
//   - with doTileDrops off none comes out;
//   - one silverfish, at the block's lowest corner, facing yaw 0, and it never despawns.
// Not checked against BDS: /fill and /setblock replacing one, and the 1.26.70 build (read
// in 1.21.3).

// infestedPrefix starts the name of every infested block.
const infestedPrefix = identifier.Prefix + "infested_"

// infestedBlock reports whether name is an infested block.
func infestedBlock(name string) bool {
	return strings.HasPrefix(name, infestedPrefix)
}

// releaseSilverfish lets the silverfish out of block, broken at pos, when it is an infested
// block and the game rules let it. Runs: owner of the region.
func (s *Host) releaseSilverfish(r *world.Region, pos cube.Pos, block uint32) {
	if !s.rules().DoTileDrops || !infestedBlock(s.reg.Blocks.Name(block)) {
		return
	}
	s.spawnMobFor(r, entityname.Silverfish, blockVec(pos), 0, SpawnInfested)
}
