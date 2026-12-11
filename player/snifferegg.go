package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The sniffer egg, as BDS does it: each of its ticks cracks it one step with a sound and
// particles, and the tick after the last crack hatches a baby sniffer.
const (
	snifferEggCrackStates = 3
)

// TickSnifferEgg implements snifferegg.Eggs. Runs: owner of the region.
func (s *Host) TickSnifferEgg(r *world.Region, pos cube.Pos, block uint32) {
	at := blockVec(pos)
	if c := s.eggState(block, statename.CrackedState, eggCracks[:]); c+1 < snifferEggCrackStates {
		next := s.withState(block, statename.CrackedState, eggCracks[c+1])
		if r.SetBlock(pos, 0, next) {
			r.UpdateNeighbours(pos)
		}
		levelEvent(r, pos, at, packet.LevelEventParticleTurtleEgg, int32(s.reg.Blocks.Hash(next))) //nolint:gosec // hashes are sent as int32
		playSound(r, pos, soundEvent{name: packet.SoundEventSnifferEggCrack, pos: at, extra: -1}, nil)
		return
	}
	centre := mgl32.Vec3{at[0] + 0.5, at[1], at[2] + 0.5}
	if baby, ok := s.newMob(entityname.Sniffer, centre, 0, definition.InitBorn, ""); ok {
		baby.spawn(r, SpawnHatch)
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventSnifferEggHatched, pos: at, extra: -1}, nil)
	if r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
}
