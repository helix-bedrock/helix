package player

import (
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/loose"
	"github.com/helix-bedrock/helix/block/egg"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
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
	eggCounts = [...]string{statename.ValueOneEgg, statename.ValueTwoEgg, statename.ValueThreeEgg, statename.ValueFourEgg}
	eggCracks = [...]string{statename.ValueNoCracks, statename.ValueCracked, statename.ValueMaxCracked}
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
		s.postBlockGameEvent(r, gameevent.BlockChange, pos, nil, 0, false)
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
	s.postBlockGameEvent(r, gameevent.BlockDestroy, pos, nil, 0, false)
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
	s.postBlockGameEvent(r, gameevent.BlockPlace, u.Pos, p, next, true)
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
	if p.minesSilky() {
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
	if !ok || s.reg.Blocks.Name(b) != nameTurtleEgg || volume < eggTrampleVolume || !may || mobClasses[typ].sparesEggs {
		return
	}
	if rand.IntN(odds) != 0 { //nolint:gosec // game randomness
		return
	}
	left, _ := s.eggsLeft(r, pos, b, packet.SoundEventTurtleEggBreak)
	if r.SetBlock(pos, 0, left) {
		r.UpdateNeighbours(pos)
	}
	s.postBlockGameEvent(r, gameevent.BlockDestroy, pos, nil, 0, false)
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

// The sniffer egg, as BDS does it: each of its ticks cracks it one step with a sound and
// particles, and the tick after the last crack hatches a baby sniffer.
const (
	snifferEggCrackStates = 3
)

// TickSnifferEgg implements egg.SnifferEggs. Runs: owner of the region.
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

// The dried ghast, as BDS does it: in water each tick rehydrates it a stage and the tick at
// the last stage hatches a ghastling and removes the block, spawned or not; out of water each
// tick dries it a stage, down to 0. BDS spawns the happy ghast with minecraft:spawn_baby; a
// born one gets the same, as its entity_born runs that event.
const driedGhastMaxStage = 3

// TickDriedGhast implements egg.DriedGhastBlocks. Runs: owner of the region.
func (s *Host) TickDriedGhast(r *world.Region, pos cube.Pos, block uint32) {
	level, _ := s.reg.Blocks.States(block)[statename.RehydrationLevel].(int32)
	wet := false
	if extra, ok := r.Block(pos, 1); ok && s.reg.Blocks.Properties(extra).Material == registry.MaterialWater {
		wet = true
	}
	switch {
	case wet && level >= driedGhastMaxStage:
		// As measured on BDS, the ghastling starts on top of the block's shape, and no particles show.
		at := blockVec(pos).Add(mgl32.Vec3{0.5, 0, 0.5})
		props := s.reg.Blocks.Properties(block)
		for _, b := range props.CollisionAt(pos[0], pos[2]) {
			at[1] = max(at[1], float32(pos[1])+b[4])
		}
		if baby, ok := s.newMob(entityname.HappyGhast, at, 0, definition.InitBorn, ""); ok {
			baby.spawn(r, SpawnHatch)
			playSound(r, pos, soundEvent{name: packet.SoundEventSpawn, pos: blockCenter(pos), extra: -1, entity: baby.m.Type(), baby: baby.m.Baby()}, nil)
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
	if next := s.withState(block, statename.RehydrationLevel, level); next != block && r.SetState(pos, next) {
		r.UpdateNeighbours(pos)
		// As measured on BDS: at the block's centre, with the block it was as data.
		playSound(r, pos, s.blockSound(packet.SoundEventStateChange, blockCenter(pos), block), nil)
	}
}

// Eggs, as BDS 1.26.60:
//
//   - the egg, the brown egg and the blue egg all throw minecraft:egg; the brown egg's
//     runs minecraft:spawn_warm on it and the blue egg's minecraft:spawn_cold, which set its
//     minecraft:climate_variant;
//   - on any hit, the projectile's spawn_chance: a random float at or under
//     first_spawn_chance hatches first_spawn_count, and then one at or under
//     second_spawn_chance makes that second_spawn_count instead; each is spawn_definition,
//     a baby (minecraft:entity_born) when spawn_baby, at the projectile, lifted to the top of
//     the collision box of the block it is in, facing its yaw; each then runs the on_spawn
//     events whose filters pass, with the projectile as "other";
//   - particle_on_hit's particle_item_name picks the item of its iconcrack particles by the
//     projectile's properties.

// The colour eggs and their climate variants.
const (
	climateTemperate = "temperate"
	climateWarm      = "warm"
	climateCold      = "cold"

	// propClimate is the climate variant property egg filters test.
	propClimate = "minecraft:climate_variant"
	// particleNameIconCrack is particle_on_hit's item crack particle.
	particleNameIconCrack = "iconcrack"
)

// eggClimate is the climate variant an egg item gives the egg it throws, empty for an item
// that is not an egg.
func eggClimate(item string) string {
	switch item {
	case nameEgg:
		return climateTemperate
	case itemname.BrownEgg:
		return climateWarm
	case itemname.BlueEgg:
		return climateCold
	}
	return ""
}

// property is the projectile's value of an enum property: only an egg's climate variant
// is kept.
func (t *Projectile) property(name string) string {
	if name == propClimate {
		if t.climate == "" {
			return climateTemperate
		}
		return t.climate
	}
	return ""
}

// hatch is spawn_chance on a hit at pos.
func (t *Projectile) hatch(r *world.Region, pos mgl32.Vec3) {
	h := t.spec.Hatch
	if h == nil || h.Definition == "" {
		return
	}
	if h.FirstChance < rand.Float32() { //nolint:gosec // game randomness
		return
	}
	n := h.FirstCount
	if h.SecondChance >= rand.Float32() { //nolint:gosec // game randomness
		n = h.SecondCount
	}
	at := world.BlockAt(pos)
	if b, ok := r.Block(at, 0); ok {
		if lo, hi, has := boxBounds(t.s.shapes().At(r, at, b)); has && lo[1] < hi[1] {
			pos[1] = float32(at[1]) + hi[1]
		}
	}
	method := definition.InitSpawned
	if h.Baby {
		method = definition.InitBorn
	}
	for range n {
		o, ok := t.s.newMob(h.Definition, pos, t.rot.Yaw, method, "")
		if !ok || !o.spawn(r, SpawnHatch) {
			continue
		}
		for _, e := range h.OnSpawn {
			if t.property(e.Property) == e.Value {
				o.m.RunEvent(e.Name)
			}
		}
	}
}

// crackItem is the item of the projectile's iconcrack particles: the first of
// particle_item_name whose filter passes, else the item named as the projectile.
func (t *Projectile) crackItem() string {
	for _, p := range t.spec.ParticleItems {
		if t.property(p.Property) == p.Value {
			return p.Name
		}
	}
	return t.spec.ID
}

// crackParticles are iconcrack particles of the projectile's item at pos.
func (t *Projectile) crackParticles(r *world.Region, pos mgl32.Vec3) {
	it, ok := t.s.reg.Items.ByName(identifier.Full(t.crackItem()))
	if !ok {
		return
	}
	for range t.spec.ParticleCount {
		levelEvent(r, world.BlockAt(pos), pos, packet.LevelEventParticleGenericSpawn, int32(it.ID)<<16|particleIconCrack)
	}
}

// entityProperties are the projectile's client_sync properties for its AddActor: an egg's
// climate variant shows the brown or blue egg; others keep their defaults.
func (t *Projectile) entityProperties() protocol.EntityProperties {
	var out protocol.EntityProperties
	def, ok := t.s.mobs.Definition(t.spec.ID)
	if !ok {
		return out
	}
	var i uint32
	for _, p := range def.Description.Properties {
		if !p.ClientSync {
			continue
		}
		if p.Type == definition.PropertyEnum {
			v := t.property(p.Name)
			if v == "" {
				v = p.Default.String
			}
			out.IntegerProperties = append(out.IntegerProperties, protocol.IntegerEntityProperty{Index: i, Value: int32(max(slices.Index(p.Values, v), 0))}) //nolint:gosec // few values
		}
		i++
	}
	return out
}

// Frogspawn, as BDS does it: put on water it is heard, it hatches tadpolesLeast tadpoles and up to
// tadpolesMore-1 more, each half a block under its bottom and anywhere across it, and a falling block that comes
// into it breaks it.
const (
	tadpolesLeast = 2
	tadpolesMore  = 5
	tadpoleSink   = 0.5
)

// FrogSpawnLaid implements egg.FrogSpawnBlocks. Runs: owner of the region.
func (s *Host) FrogSpawnLaid(r *world.Region, pos cube.Pos) {
	playSound(r, pos, soundEvent{name: packet.SoundEventLaySpawn, pos: blockVec(pos), extra: -1}, nil)
}

// HatchFrogSpawn implements egg.FrogSpawnBlocks. Runs: owner of the region.
func (s *Host) HatchFrogSpawn(r *world.Region, pos cube.Pos, block uint32) {
	playSound(r, pos, soundEvent{name: packet.SoundEventFrogspawnHatched, pos: blockVec(pos), extra: -1}, nil)
	for range tadpolesLeast + r.Rand().IntN(tadpolesMore) {
		levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(block))) //nolint:gosec // hashes are sent as int32
		at := blockVec(pos).Add(mgl32.Vec3{r.Rand().Float32(), -tadpoleSink, r.Rand().Float32()})
		if baby, ok := s.newMob(entityname.Tadpole, at, 0, definition.InitBorn, ""); ok {
			baby.m.SetPersistent()
			baby.spawn(r, SpawnHatch)
		}
	}
	s.clearFrogSpawn(r, pos)
}

// clearFrogSpawn takes frogspawn that hatched or was broken away.
func (s *Host) clearFrogSpawn(r *world.Region, pos cube.Pos) {
	if r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
	s.postBlockGameEvent(r, gameevent.BlockDestroy, pos, nil, 0, false)
}

// breakFrogSpawn breaks the frogspawn the falling block's box at pos is in. Runs: owner.
func (f *FallingBlock) breakFrogSpawn(r *world.Region, pos mgl32.Vec3) {
	lo, hi := loose.Box(pos, fallingHalf)
	first, last := world.BlockAt(lo), world.BlockAt(hi)
	for x := first[0]; x <= last[0]; x++ {
		for z := first[2]; z <= last[2]; z++ {
			for y := first[1]; y <= last[1]; y++ {
				f.s.crushFrogSpawn(r, cube.Pos{x, y, z})
			}
		}
	}
}

// crushFrogSpawn breaks the block at pos if it is frogspawn.
func (s *Host) crushFrogSpawn(r *world.Region, at cube.Pos) {
	b, ok := r.Block(at, 0)
	if !ok || s.reg.Blocks.Name(b) != egg.FrogSpawnName {
		return
	}
	playSound(r, at, soundEvent{name: packet.SoundEventFrogspawnBreak, pos: blockVec(at), extra: -1}, nil)
	levelEvent(r, at, blockVec(at), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
	s.clearFrogSpawn(r, at)
}
