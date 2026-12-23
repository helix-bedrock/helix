package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The dried ghast, as BDS does it: in water each tick rehydrates it a stage and the tick at
// the last stage hatches a ghastling and removes the block, spawned or not; out of water each
// tick dries it a stage, down to 0. BDS spawns the happy ghast with minecraft:spawn_baby; a
// born one gets the same, as its entity_born runs that event.
const (
	driedGhastMaxStage = 3
	// particleDriedGhastHatch is the particle type BDS 1.26.60 shows at the block's centre
	// when the ghastling hatches.
	particleDriedGhastHatch = 53
)

// TickDriedGhast implements egg.DriedGhastBlocks. Runs: owner of the region.
func (s *Host) TickDriedGhast(r *world.Region, pos cube.Pos, block uint32) {
	level, _ := s.reg.Blocks.States(block)[statename.RehydrationLevel].(int32)
	wet := false
	if extra, ok := r.Block(pos, 1); ok && s.reg.Blocks.Properties(extra).Material == registry.MaterialWater {
		wet = true
	}
	switch {
	case wet && level >= driedGhastMaxStage:
		at := blockVec(pos)
		if baby, ok := s.newMob(entityname.HappyGhast, mgl32.Vec3{at[0] + 0.5, at[1], at[2] + 0.5}, 0, definition.InitBorn, ""); ok {
			baby.spawn(r, SpawnHatch)
			levelEvent(r, pos, blockCenter(pos), packet.LevelEventParticleLegacyEvent|particleDriedGhastHatch, 0)
		}
		if r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
			r.UpdateNeighbours(pos)
		}
	case wet:
		s.setDriedGhastStage(r, pos, block, level+1)
	case level > 0:
		s.setDriedGhastStage(r, pos, block, level-1)
	}
}

func (s *Host) setDriedGhastStage(r *world.Region, pos cube.Pos, block uint32, level int32) {
	if next := s.withState(block, statename.RehydrationLevel, level); next != block && r.SetBlock(pos, 0, next) {
		r.UpdateNeighbours(pos)
		// BDS 1.26.60 plays state_change at the block's centre with the block as data.
		playSound(r, pos, s.blockSound(packet.SoundEventStateChange, blockCenter(pos), next), nil)
	}
}
