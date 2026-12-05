package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Building an iron golem, matching BDS: placing a carved or lit pumpkin checks the
// pattern
//
//	~^~
//	###
//	~#~
//
// with ^ the pumpkin, # iron blocks and ~ air, standing upright with its arms along
// X or Z. A match spawns an iron golem with its minecraft:from_player event (so it
// never turns on players) at the bottom block's centre, then breaks the pattern's
// blocks with their break particles. The snow golem's pattern, a pumpkin on two snow
// blocks, is checked first; its golem has no event and stands 0.05 above the bottom snow
// block's centre. Not built yet: the copper golem and patterns lying on their side.

const (
	nameLitPumpkin = "minecraft:lit_pumpkin"
	nameIronBlock  = "minecraft:iron_block"
	nameSnowBlock  = "minecraft:snow"
	typeSnowGolem  = "minecraft:snow_golem"
	// snowGolemLift is how far above the bottom snow block the snow golem appears.
	snowGolemLift   = 0.05
	eventFromPlayer = "minecraft:from_player"
)

// buildGolem builds an iron golem if the pumpkin placed at head completes one.
func (s *Host) buildGolem(r *world.Region, head cube.Pos) {
	name := func(p cube.Pos) string {
		b, ok := r.Block(p, 0)
		if !ok {
			return ""
		}
		return s.reg.Blocks.Name(b)
	}
	if n := name(head); n != nameCarvedPumpkin && n != nameLitPumpkin {
		return
	}
	body, feet := head.Side(cube.FaceDown), head.Side(cube.FaceDown).Side(cube.FaceDown)
	if name(body) == nameSnowBlock && name(feet) == nameSnowBlock {
		s.buildSnowGolem(r, head, body, feet)
		return
	}
	if name(body) != nameIronBlock || name(feet) != nameIronBlock {
		return
	}
	for _, arm := range [2][2]cube.Face{{cube.FaceWest, cube.FaceEast}, {cube.FaceNorth, cube.FaceSouth}} {
		a, b := body.Side(arm[0]), body.Side(arm[1])
		if name(a) != nameIronBlock || name(b) != nameIronBlock {
			continue
		}
		air := s.reg.Blocks.Name(s.reg.Blocks.Air())
		if name(head.Side(arm[0])) != air || name(head.Side(arm[1])) != air || name(feet.Side(arm[0])) != air || name(feet.Side(arm[1])) != air {
			continue
		}
		pos := mgl32.Vec3{float32(feet[0]) + 0.5, float32(feet[1]), float32(feet[2]) + 0.5}
		o, ok := s.newMob(typeIronGolem, pos, 0, definition.InitEvent, eventFromPlayer)
		if !ok || !o.spawnAllowed(r, SpawnBuilt) {
			return
		}
		for _, p := range [5]cube.Pos{head, a, body, b, feet} {
			s.breakForGolem(r, p)
		}
		o.add(r.Dimension())
		return
	}
}

// buildSnowGolem spawns a snow golem for the pattern and breaks its blocks.
func (s *Host) buildSnowGolem(r *world.Region, head, body, feet cube.Pos) {
	pos := mgl32.Vec3{float32(feet[0]) + 0.5, float32(feet[1]) + snowGolemLift, float32(feet[2]) + 0.5}
	o, ok := s.newMob(typeSnowGolem, pos, 0, definition.InitSpawned, "")
	if !ok || !o.spawnAllowed(r, SpawnBuilt) {
		return
	}
	for _, p := range [3]cube.Pos{head, body, feet} {
		s.breakForGolem(r, p)
	}
	o.add(r.Dimension())
}

// breakForGolem turns a pattern block to air with its break particles.
func (s *Host) breakForGolem(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok || !r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
		return
	}
	r.UpdateNeighbours(pos)
	levelEvent(r, pos, blockCenter(pos), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
}
