package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Brittle ice, matching BDS 1.26.70: it cracks under mobs and players and never heals.
//
//   - Every tick a mob or player is on the ground with brittle ice as the block it stands
//     on, the ice cracks one stage (age 0 to 3) when: the mobGriefing rule is on, the
//     entity rides nothing, it has no minecraft:can_stand_on_brittle_ice (frostbite,
//     stray), and no tick is already queued at the block. Each crack queues a tick 24 ticks
//     on, which does nothing but holds off the next crack, so standing still breaks the ice
//     in four cracks about 24 ticks apart. Landing on it is the same as standing.
//   - A crack sets the next age (block_change game event). At age 3 the ice breaks into
//     air with no drops (block_destroy), and each of the six brittle ice blocks touching it
//     cracks one stage too, without passing it on.
//   - The cracked block shows breaking particles when it was uncracked or broke, then
//     plays the crack sound, or the break sound when it broke.
//   - The ice has no ticks, random ticks or melting of its own, and mining it leaves no
//     water. Water touching blue ice turns into it (the liquid package).

const (
	// brittleMaxAge is the last stage of brittle and frosted ice; one more crack breaks it.
	brittleMaxAge = 3
	// brittleWait is the tick a crack queues, during which no entity cracks the block.
	brittleWait = 24
)

// brittleCrackSides is the order BDS cracks the blocks around broken ice.
var brittleCrackSides = [...]cube.Face{cube.FaceUp, cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast}

// brittleAge is the ice's stage, ok false when block is no brittle ice.
func (s *Host) brittleAge(block uint32) (int32, bool) { return s.iceAge(block, blockname.BrittleIce) }

// iceAge is the stage of a cracking ice block (brittle or frosted ice), ok false when block
// is not name.
func (s *Host) iceAge(block uint32, name string) (int32, bool) {
	if s.reg.Blocks.Name(block) != name {
		return 0, false
	}
	age, _ := s.reg.Blocks.States(block)[statename.Age].(int32)
	return age, true
}

// standOnBrittleIce is an entity on the ground with its feet at feet: mob is whether it
// is a mob or player (BDS's mob actor types), riding whether it rides something, immune
// whether it has can_stand_on_brittle_ice. Runs: the region's owner, once a tick for each.
func (s *Host) standOnBrittleIce(r *world.Region, feet mgl32.Vec3, riding, immune bool) {
	pos := shape.StandingOn(feet)
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	age, ok := s.brittleAge(b)
	if !ok || riding || immune || !s.rules().MobGriefing || r.HasScheduledTick(pos, b) {
		return
	}
	s.crackBrittleIce(r, pos, b, age, true)
	after, _ := r.Block(pos, 0)
	_, still := s.brittleAge(after)
	def := s.reg.Blocks.Default(b)
	hash := int32(s.reg.Blocks.Hash(def)) //nolint:gosec // hashes are sent as int32
	if age == 0 || !still {
		levelEvent(r, pos, blockCenter(pos), packet.LevelEventParticlesDestroyBlockNoSound, hash)
	}
	sound := packet.SoundEventCrack
	if !still {
		sound = packet.SoundEventBreak
	}
	playSound(r, pos, soundEvent{name: sound, pos: blockVec(pos), extra: hash}, nil)
	r.ScheduleTick(pos, def, brittleWait, 0)
}

// crackBrittleIce moves the ice at pos one stage on, or breaks it at the last stage; a
// break with spread set cracks the brittle ice around it too.
func (s *Host) crackBrittleIce(r *world.Region, pos cube.Pos, block uint32, age int32, spread bool) {
	s.crackIce(r, pos, block, age, spread, blockname.BrittleIce, s.reg.Blocks.Air())
}

// crackIce is the crack step brittle and frosted ice share, matching BDS: the ice named name
// at pos moves one stage on, or at the last stage turns into replace (air for brittle ice,
// water for frosted ice); a break with spread set cracks the same ice around it once. The
// blocks around show breaking particles only when the ice turns into air.
func (s *Host) crackIce(r *world.Region, pos cube.Pos, block uint32, age int32, spread bool, name string, replace uint32) {
	if age < brittleMaxAge {
		if r.SetBlock(pos, 0, s.withState(block, statename.Age, age+1)) {
			r.UpdateNeighbours(pos)
		}
		s.postBlockGameEvent(r, gameevent.BlockChange, pos, nil, block, true)
		return
	}
	if r.SetBlock(pos, 0, replace) {
		r.UpdateNeighbours(pos)
	}
	s.postBlockGameEvent(r, gameevent.BlockDestroy, pos, nil, block, true)
	if !spread {
		return
	}
	for _, f := range brittleCrackSides {
		at := pos.Side(f)
		nb, ok := r.Block(at, 0)
		if !ok {
			continue
		}
		nage, ok := s.iceAge(nb, name)
		if !ok {
			continue
		}
		s.crackIce(r, at, nb, nage, false, name, replace)
		if replace != s.reg.Blocks.Air() {
			continue
		}
		after, _ := r.Block(at, 0)
		if _, still := s.iceAge(after, name); nage == 0 || !still {
			levelEvent(r, at, blockCenter(at), packet.LevelEventParticlesDestroyBlockNoSound, int32(s.reg.Blocks.Hash(s.reg.Blocks.Default(nb)))) //nolint:gosec // hashes are sent as int32
		}
	}
}

// tickBrittleIce is a mob's standing on brittle ice. Runs: Apply.
func (m *Mob) tickBrittleIce(r *world.Region, feet mgl32.Vec3) {
	m.s.standOnBrittleIce(r, feet, m.m.Vehicle() != behavior.NoID, m.m.CanStandOnBrittleIce())
}
