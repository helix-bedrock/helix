package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Cauldrons filling by themselves, as BDS 1.26.60: rain and snow (CauldronBlock's
// handlePrecipitation, called by the chunk tick's weather on the block under the
// rain's top) and stalactites dripping (the dripstone part of its queued tick, its
// accept check and fill; the search is the drip package's).
const (
	// cauldronSnowBelow is the temperature under which precipitation fills with powder snow.
	cauldronSnowBelow = 0.15
	// cauldronDripWater is how many levels a water drip adds; one is never taken past full.
	cauldronDripWater = 2
	// cauldronDripWaterMost is the level up to which a water drip adds all of cauldronDripWater.
	cauldronDripWaterMost = 4
)

// CauldronPrecipitation is BDS's handlePrecipitation: by chance against the downfall, rain
// adds a level of water and snow (below 0.15) a level of powder snow, to an empty cauldron or
// one of the same liquid with no potion and no dye that is not full. Runs: owner of the
// region.
func (s *Host) CauldronPrecipitation(r *world.Region, pos cube.Pos, downfall, temperature float32) {
	if rand.Float32()*0.5 > downfall { //nolint:gosec // gameplay chance, not a secret
		return
	}
	b, ok := r.Block(pos, 0)
	if !ok || s.reg.Blocks.Name(b) != blockname.Cauldron {
		return
	}
	c, ok := cauldronAt(r, pos)
	if !ok {
		return
	}
	snow := temperature < cauldronSnowBelow
	level, liquid := s.cauldronState(b)
	if level >= cauldronFull {
		return
	}
	if level > 0 && (c.potion >= 0 || liquid == statename.ValueLava || c.dyed || (liquid == statename.ValuePowderSnow) != snow) {
		return
	}
	liquid = statename.ValueWater
	if snow {
		liquid = statename.ValuePowderSnow
	}
	s.setCauldronLevel(r, pos, c, level+1, liquid)
	s.postBlockGameEvent(r, gameevent.BlockChange, pos, nil, 0, false)
}

// DripAccepts matches BDS: a cauldron with its block entity, no potion, and empty or
// holding water for a water drip.
func (s *Host) DripAccepts(r *world.Region, pos cube.Pos, lava bool) bool {
	c, ok := cauldronAt(r, pos)
	if !ok {
		return false
	}
	b, _ := r.Block(pos, 0)
	level, liquid := s.cauldronState(b)
	if level == 0 {
		return true
	}
	return c.potion < 0 && !lava && liquid == statename.ValueWater
}

// Drip fills a cauldron from a stalactite (as BDS, from the queued tick): lava fills
// it, water adds two levels up to full; the drip sound at the block, the level event and the
// block_change game event. A full water cauldron is left as it is, with no event.
func (s *Host) Drip(r *world.Region, pos cube.Pos, lava bool) {
	c, ok := cauldronAt(r, pos)
	if !ok {
		return
	}
	b, _ := r.Block(pos, 0)
	level, _ := s.cauldronState(b)
	sound, event, liquid := packet.SoundEventPointedDripstoneCauldronDripLava, int32(packet.LevelEventCauldronFillLava), statename.ValueLava
	to := int32(cauldronFull)
	if !lava {
		if level >= cauldronFull {
			return
		}
		sound, event, liquid = packet.SoundEventPointedDripstoneCauldronDripWater, packet.LevelEventCauldronFillWater, statename.ValueWater
		to = min(level, cauldronDripWaterMost) + cauldronDripWater
	}
	playSound(r, pos, soundEvent{name: sound, pos: mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}, extra: -1}, nil)
	s.setCauldronLevel(r, pos, c, to, liquid)
	s.cauldronEvent(r, pos, c, event)
	s.postBlockGameEvent(r, gameevent.BlockChange, pos, nil, 0, false)
}
