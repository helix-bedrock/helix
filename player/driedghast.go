package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"

	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The dried ghast, as BDS does it: in water each tick rehydrates it a stage and the tick at
// the last stage hatches a ghastling and removes the block, spawned or not; out of water each
// tick dries it a stage, down to 0. BDS spawns the happy ghast with minecraft:spawn_baby; a
// born one gets the same, as its entity_born runs that event.
const (
	stateRehydration   = "rehydration_level"
	driedGhastMaxStage = 3
	typeHappyGhast     = "minecraft:happy_ghast"
)

// TickDriedGhast implements driedghast.Blocks. Runs: owner of the region.
func (s *Host) TickDriedGhast(r *world.Region, pos cube.Pos, block uint32) {
	level, _ := s.reg.Blocks.States(block)[stateRehydration].(int32)
	wet := false
	if extra, ok := r.Block(pos, 1); ok && s.reg.Blocks.Properties(extra).Material == registry.MaterialWater {
		wet = true
	}
	switch {
	case wet && level >= driedGhastMaxStage:
		at := blockVec(pos)
		if baby, ok := s.newMob(typeHappyGhast, mgl32.Vec3{at[0] + 0.5, at[1], at[2] + 0.5}, 0, definition.InitBorn, ""); ok {
			baby.spawn(r, SpawnHatch)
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
	if next := s.withState(block, stateRehydration, level); next != block && r.SetBlock(pos, 0, next) {
		r.UpdateNeighbours(pos)
	}
}
