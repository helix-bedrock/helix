package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/block/egg"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Turtle eggs, matching BDS 1.26.60: cracking and hatching, stacking up to four, breaking
// one of a pile at a time, and being trampled.
//
//   - A tick on sand cracks the egg when the sun angle is in a short window before dawn, or
//     one time in 500. The third crack hatches a baby for each egg, its home the egg's block.
//   - A living entity standing on the eggs breaks one 1 time in 100 a tick; one landing on
//     them 1 time in 3, zombies apart. Turtles never do, nor anything with a box smaller
//     than 0.512, nor mobs with mobgriefing off or players without the mine ability.

const (
	nameTurtleEgg = egg.TurtleName

	eggSunFrom, eggSunTo = 0.65, 0.69
	eggOtherOdds         = 500
	eggStandOdds         = 100
	eggFallOdds          = 3
	eggTrampleVolume     = 0.512
	// The part of the block feet must be in to stand on the eggs.
	eggStandSide   = 0.3
	eggStandBottom = 0.4
)

// eggCounts and eggCracks are the values of the egg's states, in order.
var (
	eggCounts = [...]string{"one_egg", "two_egg", "three_egg", "four_egg"}
	eggCracks = [...]string{"no_cracks", "cracked", "max_cracked"}
)

// eggZombies are the mobs BDS counts as zombies, whose landing leaves eggs alone.
var eggZombies = map[string]bool{
	entityname.Zombie: true, entityname.Husk: true, entityname.Drowned: true,
	entityname.ZombieVillager: true, entityname.ZombieVillagerV2: true, entityname.Frostbite: true,
}

// eggState is the place of the egg's state in values.
func (s *Host) eggState(block uint32, key string, values []string) int {
	v, _ := s.reg.Blocks.States(block)[key].(string)
	for i, n := range values {
		if n == v {
			return i
		}
	}
	return 0
}

// TickEgg implements egg.TurtleEggs. Runs: owner of the region.
func (s *Host) TickEgg(r *world.Region, pos cube.Pos, block uint32) {
	sun := s.TimeOfDay()
	if (sun <= eggSunFrom || sun >= eggSunTo) && rand.IntN(eggOtherOdds) != 0 { //nolint:gosec // game randomness
		return
	}
	if c := s.eggState(block, statename.CrackedState, eggCracks[:]); c+1 < len(eggCracks) {
		playSound(r, pos, soundEvent{name: packet.SoundEventTurtleEggCrack, pos: blockVec(pos), extra: -1}, nil)
		if r.SetBlock(pos, 0, s.withState(block, statename.CrackedState, eggCracks[c+1])) {
			r.UpdateNeighbours(pos)
		}
		s.postBlockGameEvent(r, gameEventBlockChange, pos, nil, 0, false)
		return
	}
	s.hatchEggs(r, pos, block)
}

// hatchEggs turns the eggs into babies.
func (s *Host) hatchEggs(r *world.Region, pos cube.Pos, block uint32) {
	at := blockVec(pos)
	playSound(r, pos, soundEvent{name: packet.SoundEventTurtleEggHatched, pos: at, extra: -1}, nil)
	for range s.eggState(block, statename.TurtleEggCount, eggCounts[:]) + 1 {
		levelEvent(r, pos, at, packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(block))) //nolint:gosec // hashes are sent as int32
		baby, ok := s.newMob(entityname.Turtle, at, 0, definition.InitBorn, "")
		if !ok {
			continue
		}
		baby.m.SetPersistent()
		home := behavior.Pos{X: int32(pos[0]), Y: int32(pos[1]), Z: int32(pos[2])} //nolint:gosec // block positions fit
		baby.m.SetHomeAt(home, int(s.dimensionID(r.Dimension())))
		baby.spawn(r, SpawnHatch)
	}
	if r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
	s.postBlockGameEvent(r, gameEventBlockDestroy, pos, nil, 0, false)
}

// useTurtleEgg is a click on eggs with an egg in hand: one more on the pile, up to four.
func (p *Player) useTurtleEgg(r *world.Region, u *BlockUse) bool {
	s := p.s
	n := s.eggState(u.Block, statename.TurtleEggCount, eggCounts[:])
	if u.Item.Name != nameTurtleEgg || u.Item.Empty() || n+1 >= len(eggCounts) {
		return false
	}
	if !p.abilities.Flag(AbilityBuild) {
		return true
	}
	next := s.withState(u.Block, statename.TurtleEggCount, eggCounts[n+1])
	if next == u.Block || s.obstructed(r, u.Pos, u.Block) {
		return true
	}
	if g := s.game; g.placeEv.Has() {
		e := BlockPlaceEvent{Player: p, Pos: u.Pos, Block: next}
		g.placeEv.fire(&e)
		if e.Cancelled() {
			return true
		}
		next = e.Block
	}
	if !r.SetBlock(u.Pos, 0, next) {
		return true
	}
	r.UpdateNeighbours(u.Pos)
	p.useUpHeld()
	playSound(r, u.Pos, s.blockSound(packet.SoundEventPlace, blockCenter(u.Pos), next), nil)
	s.postBlockGameEvent(r, gameEventBlockPlace, u.Pos, p, next, true)
	if below, ok := r.Block(u.Pos.Side(cube.FaceDown), 0); ok && s.reg.Blocks.Name(below) == blockname.Sand {
		levelEvent(r, u.Pos, blockVec(u.Pos), packet.LevelEventParticleCropGrowth, int32(s.reg.Blocks.Hash(next))) //nolint:gosec // hashes are sent as int32
	}
	return true
}

// eggsLeft is what a pile becomes with one egg broken, after its sound: one egg fewer, or
// air. ok is false when block is no egg.
func (s *Host) eggsLeft(r *world.Region, pos cube.Pos, block uint32, sound string) (left uint32, ok bool) {
	if s.reg.Blocks.Name(block) != nameTurtleEgg {
		return 0, false
	}
	playSound(r, pos, soundEvent{name: sound, pos: blockVec(pos), extra: -1}, nil)
	if n := s.eggState(block, statename.TurtleEggCount, eggCounts[:]); n > 0 {
		return s.withState(block, statename.TurtleEggCount, eggCounts[n-1]), true
	}
	return s.reg.Blocks.Air(), true
}

// eggBroken is eggsLeft for a player's break: Silk Touch makes the crack sound.
func (p *Player) eggBroken(r *world.Region, pos cube.Pos, block uint32) (left uint32, ok bool) {
	sound := packet.SoundEventTurtleEggBreak
	if held := p.inventory.main[p.inventory.held]; held.Name != itemname.EnchantedBook && hasEnchant(held, enchantSilkTouch) {
		sound = packet.SoundEventTurtleEggCrack
	}
	return p.s.eggsLeft(r, pos, block, sound)
}

// standOnEggs is an entity on the ground with its feet (the middle of its box's bottom) on
// eggs. Runs: the region's owner, once a tick for each.
func (s *Host) standOnEggs(r *world.Region, feet mgl32.Vec3, volume float32, typ string, may bool) {
	pos := world.BlockAt(feet)
	c := blockVec(pos).Add(mgl32.Vec3{0.5, eggStandBottom, 0.5})
	if feet[1] < c[1] || abs32(feet[0]-c[0]) > eggStandSide || abs32(feet[2]-c[2]) > eggStandSide {
		return
	}
	s.trampleEggs(r, pos, volume, typ, may, eggStandOdds)
}

// landOnEggs is an entity landing with its feet on eggs.
func (s *Host) landOnEggs(r *world.Region, feet mgl32.Vec3, volume float32, typ string, may bool) {
	if !eggZombies[typ] {
		s.trampleEggs(r, world.BlockAt(feet.Sub(mgl32.Vec3{0, trampleDrop, 0})), volume, typ, may, eggFallOdds)
	}
}

// trampleEggs breaks one egg at pos 1 time in odds.
func (s *Host) trampleEggs(r *world.Region, pos cube.Pos, volume float32, typ string, may bool, odds int) {
	b, ok := r.Block(pos, 0)
	if !ok || s.reg.Blocks.Name(b) != nameTurtleEgg || volume < eggTrampleVolume || !may || typ == entityname.Turtle {
		return
	}
	if rand.IntN(odds) != 0 { //nolint:gosec // game randomness
		return
	}
	left, _ := s.eggsLeft(r, pos, b, packet.SoundEventTurtleEggBreak)
	if r.SetBlock(pos, 0, left) {
		r.UpdateNeighbours(pos)
	}
	s.postBlockGameEvent(r, gameEventBlockDestroy, pos, nil, 0, false)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
}

// tickEggs is a mob's tick and landing on eggs. Runs: Apply.
func (m *Mob) tickEggs(r *world.Region, feet mgl32.Vec3, landed bool) {
	box := m.m.Box()
	volume := (box.Max.X - box.Min.X) * (box.Max.Y - box.Min.Y) * (box.Max.Z - box.Min.Z)
	typ, may := m.m.Type(), m.s.rules().MobGriefing
	if landed {
		m.s.landOnEggs(r, feet, volume, typ, may)
	}
	m.s.standOnEggs(r, feet, volume, typ, may)
}
