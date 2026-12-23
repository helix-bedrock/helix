package player

import (
	"maps"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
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
	if n := name(head); n != blockname.CarvedPumpkin && n != blockname.LitPumpkin {
		return
	}
	body, feet := head.Side(cube.FaceDown), head.Side(cube.FaceDown).Side(cube.FaceDown)
	if name(body) == blockname.Snow && name(feet) == blockname.Snow {
		s.buildSnowGolem(r, head, body, feet)
		return
	}
	if s.buildCopperGolem(r, head, body, name(body)) {
		return
	}
	if name(body) != blockname.IronBlock || name(feet) != blockname.IronBlock {
		return
	}
	for _, arm := range [2][2]cube.Face{{cube.FaceWest, cube.FaceEast}, {cube.FaceNorth, cube.FaceSouth}} {
		a, b := body.Side(arm[0]), body.Side(arm[1])
		if name(a) != blockname.IronBlock || name(b) != blockname.IronBlock {
			continue
		}
		air := s.reg.Blocks.Name(s.reg.Blocks.Air())
		if name(head.Side(arm[0])) != air || name(head.Side(arm[1])) != air || name(feet.Side(arm[0])) != air || name(feet.Side(arm[1])) != air {
			continue
		}
		pos := mgl32.Vec3{float32(feet[0]) + 0.5, float32(feet[1]), float32(feet[2]) + 0.5}
		o, ok := s.newMob(entityname.IronGolem, pos, 0, definition.InitEvent, eventFromPlayer)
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
	o, ok := s.newMob(entityname.SnowGolem, pos, 0, definition.InitSpawned, "")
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

// The copper golem: a pumpkin on one copper block of any oxidation stage, waxed or not. The
// golem starts at the block's stage through its from_player event, the pumpkin breaks, and
// the block becomes a copper chest of the same stage and wax, facing as the pumpkin did.
// The pattern and events are the entity file's; that the golem itself never starts waxed
// and where the chest faces are assumed, not read from BDS.
const (
	copperChestName = "copper_chest"
)

// copperGolemEvents are the golem's spawn events by oxidation stage.
var copperGolemEvents = [...]string{
	"minecraft:from_player_default", "minecraft:from_player_exposed",
	"minecraft:from_player_weathered", "minecraft:from_player_oxidized",
}

// copperBlockStage is the stage of a full copper block and whether it is waxed; ok is false
// for any other block.
func copperBlockStage(name string) (stage int, waxed, ok bool) {
	base, found := strings.CutPrefix(name, "minecraft:")
	if !found {
		return 0, false, false
	}
	base, waxed = strings.CutPrefix(base, "waxed_")
	switch base {
	case "copper_block", "copper":
		return 0, waxed, true
	case "exposed_copper":
		return 1, waxed, true
	case "weathered_copper":
		return 2, waxed, true
	case "oxidized_copper":
		return 3, waxed, true
	}
	return 0, false, false
}

// buildCopperGolem builds a copper golem if body is a copper block under the pumpkin at head.
func (s *Host) buildCopperGolem(r *world.Region, head, body cube.Pos, bodyName string) bool {
	stage, waxed, ok := copperBlockStage(bodyName)
	if !ok {
		return false
	}
	blocks := s.reg.Blocks
	chestName := copperChestName
	if stage > 0 {
		chestName = copperStages[stage-1] + chestName
	}
	if waxed {
		chestName = "waxed_" + chestName
	}
	chest, ok := blocks.Block("minecraft:" + chestName)
	if !ok {
		return false
	}
	var yaw float32
	if pumpkin, ok := r.Block(head, 0); ok {
		if facing, ok := blocks.States(pumpkin)[statename.CardinalDirection].(string); ok {
			states := maps.Clone(blocks.States(chest))
			states[statename.CardinalDirection] = facing
			if id, ok := blocks.StateID("minecraft:"+chestName, states); ok {
				chest = id
			}
			yaw = map[string]float32{"south": 0, "west": 90, "north": 180, "east": -90}[facing]
		}
	}
	pos := mgl32.Vec3{float32(body[0]) + 0.5, float32(body[1]), float32(body[2]) + 0.5}
	o, ok := s.newMob(entityname.CopperGolem, pos, yaw, definition.InitEvent, copperGolemEvents[stage])
	if !ok || !o.spawnAllowed(r, SpawnBuilt) {
		return true
	}
	s.breakForGolem(r, head)
	if b, ok := r.Block(body, 0); ok {
		levelEvent(r, body, blockCenter(body), packet.LevelEventParticlesDestroyBlock, int32(blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
	}
	if r.SetBlock(body, 0, chest) {
		r.UpdateNeighbours(body)
	}
	o.add(r.Dimension())
	return true
}
