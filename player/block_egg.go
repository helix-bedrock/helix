package player

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/egg"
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
	// testEnumProperty is the one filter test on_spawn and particle_item_name use in vanilla.
	testEnumProperty = "enum_property"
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

// SpawnChanceSpec is a projectile's spawn_chance: the mobs a hit hatches.
type SpawnChanceSpec struct {
	FirstChance, SecondChance float32
	FirstCount, SecondCount   int32
	Baby                      bool
	Definition                string
	OnSpawn                   []EnumEvent
}

// EnumEvent is an event run when a property of the projectile has a value (an on_spawn
// entry), or an item picked so (a particle_item_name entry), in Name.
type EnumEvent struct {
	Name, Property, Value string
}

// spawnChanceComponent is on_hit's spawn_chance as written.
type spawnChanceComponent struct {
	FirstChance  float32 `json:"first_spawn_chance"`
	FirstCount   int32   `json:"first_spawn_count"`
	SecondChance float32 `json:"second_spawn_chance"`
	SecondCount  int32   `json:"second_spawn_count"`
	Baby         bool    `json:"spawn_baby"`
	Definition   string  `json:"spawn_definition"`
	OnSpawn      []struct {
		Event   string       `json:"event"`
		Filters enumProperty `json:"filters"`
	} `json:"on_spawn"`
}

// enumProperty is an enum_property filter.
type enumProperty struct {
	Test   string `json:"test"`
	Domain string `json:"domain"`
	Value  string `json:"value"`
}

// spec is the component read. Filters other than enum_property are not read: an entry
// with one never runs.
func (c spawnChanceComponent) spec() *SpawnChanceSpec {
	s := &SpawnChanceSpec{
		FirstChance: c.FirstChance, FirstCount: c.FirstCount, SecondChance: c.SecondChance, SecondCount: c.SecondCount,
		Baby: c.Baby, Definition: c.Definition,
	}
	for _, o := range c.OnSpawn {
		if o.Filters.Test == testEnumProperty {
			s.OnSpawn = append(s.OnSpawn, EnumEvent{Name: o.Event, Property: o.Filters.Domain, Value: o.Filters.Value})
		}
	}
	return s
}

// particleItems reads particle_item_name.
func particleItems(m map[string]enumProperty) []EnumEvent {
	var out []EnumEvent
	for item, f := range m {
		if f.Test == testEnumProperty {
			out = append(out, EnumEvent{Name: item, Property: f.Domain, Value: f.Value})
		}
	}
	return out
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
	name := t.crackItem()
	if !strings.HasPrefix(name, "minecraft:") {
		name = "minecraft:" + name
	}
	it, ok := t.s.reg.Items.ByName(name)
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
