package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// GrowCrop is a mob's minecraft:grows_crop growing the crop at p, matching BDS 1.26.60: a cave
// vine grows as bone meal grows it (berries), any other crop one growth step, and the crop
// growth particles show either way. A growth with no block state (a sweet berry bush past its
// last) leaves the block as it is. Runs: owner of the region.
func (s *Host) GrowCrop(r *world.Region, p behavior.Pos, _ *mob.Mob) {
	pos := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	if isCaveVineName(s.reg.Blocks.Name(b)) {
		if s.farm != nil {
			s.farm.Fertilize(r, pos, false, false)
		}
	} else {
		g, _ := s.reg.Blocks.States(b)[statename.Growth].(int32)
		if grown := s.withState(b, statename.Growth, g+1); grown != b && r.SetBlock(pos, 0, grown) {
			r.UpdateNeighbours(pos)
		}
	}
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticleCropGrowth, 0)
}

// isCaveVineName reports a cave vine, with or without berries.
func isCaveVineName(name string) bool {
	switch name {
	case blockname.CaveVines, blockname.CaveVinesBodyWithBerries, blockname.CaveVinesHeadWithBerries:
		return true
	}
	return false
}

// The mob hooks the hive and crop code answer.
var (
	_ mob.BlockEventEnv = (*Host)(nil)
	_ mob.CropEnv       = (*Host)(nil)
)
