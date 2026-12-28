package mob

import (
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob/molang"
)

// Breeding, growing up and leashes: the entity library's breedable, ageable and leashable
// components decide; this file gives them the mob and hands the engine what it must do
// (the baby, the experience, the lead item) through Hooks.
//
// BDS 1.26.60: a player's use on a mob tries the interaction components in a fixed order,
// interact, ageable, breedable, leashable, nameable (the provider table and
// on); the first that takes it wins. Mating (BreedableComponent) makes each baby
// with createBornActor (which always adds the persistent marker), then spawns
// seven heart particles and experience_reward's on_bred, each expression rounded.
// The heart particles are the client's and are not sent.

// SavedState is the state of its components a mob saves, BDS's AgeableComponent ("Age",
// "GrowthPaused", load) and BreedableComponent ("InLove", "LoveCause",
// "BreedCooldown", load) fields. Has* are false when the component was not there.
type SavedState struct {
	HasAge       bool
	Age          int32
	GrowthPaused bool
	HasBreed     bool
	InLove       int32
	Cooldown     int32
	LoveCause    int64
	// HasAnger is set when anger_level was there; Nuisances are its suspects as BDS saves
	// them (AngerLevelComponent "Nuisances", save, load).
	HasAnger  bool
	Nuisances []state.Nuisance
	// HasGenes is set when genetics was there; Genes are its alleles, gene by gene.
	HasGenes bool
	Genes    []state.Alleles
	// Clocks is what the components that count something had left.
	Clocks SavedClocks
}

// SaveState is what the mob's age and breeding components hold now.
func (m *Mob) SaveState() SavedState {
	var s SavedState
	if m.states == nil {
		if m.saved != nil {
			return *m.saved
		}
		return s
	}
	if a := m.states.Ageable; a != nil {
		s.HasAge, s.Age, s.GrowthPaused = true, a.Age(), a.Paused()
	}
	if b := m.states.Breedable; b != nil {
		s.HasBreed, s.InLove, s.Cooldown, s.LoveCause = true, b.Love(), b.Cooldown(), int64(b.LoveCause())
	}
	if a := m.states.AngerLevel; a != nil {
		s.HasAnger, s.Nuisances = true, a.Nuisances()
	}
	if g := m.states.Genetics; g != nil {
		s.HasGenes, s.Genes = true, g.Genes()
	}
	s.Clocks = m.saveClocks()
	return s
}

// RestoreState keeps a save's age and breeding state to put back once the definition's
// components are built. Runs: before the mob's first tick.
func (m *Mob) RestoreState(s SavedState) { m.saved = &s }

// applySaved puts the saved state into the components just built.
func (m *Mob) applySaved() {
	s := m.saved
	if s == nil || m.states == nil {
		return
	}
	m.saved = nil
	if a := m.states.Ageable; a != nil && s.HasAge {
		a.SetAge(s.Age)
		a.SetPaused(s.GrowthPaused)
		m.SetFlag(behavior.FlagBaby, a.Age() < 0)
	}
	if b := m.states.Breedable; b != nil && s.HasBreed {
		b.SetState(s.InLove, s.Cooldown, behavior.ID(s.LoveCause))
	}
	if a := m.states.AngerLevel; a != nil && s.HasAnger {
		a.Load(s.Nuisances)
	}
	if g := m.states.Genetics; g != nil && len(s.Genes) > 0 {
		g.SetGenes(s.Genes)
	}
	m.applyClocks(s.Clocks)
}

// CanMate reports that the mob can breed with partner, seen as its last-tick snapshot.
// Runs: the mob's think.
func (m *Mob) CanMate(partner behavior.Actor) bool {
	if m.states == nil || m.states.Breedable == nil {
		return false
	}
	ready := false
	if s, ok := partner.(*Snapshot); ok {
		ready = s.breedReady
	}
	return m.states.Breedable.CanMateWith(m, partner, ready)
}

// Breed is the breed goal mating the mob with partner; it waits for Apply.
func (m *Mob) Breed(partner behavior.Actor) {
	if partner != nil {
		m.do(op{kind: opBreed, id: partner.ID()})
	}
}

// mate is BreedableComponent's mate in Apply: the partner is checked again, both leave
// love, and each baby is made, followed by its experience.
func (m *Mob) mate(id behavior.ID) {
	if m.states == nil || m.states.Breedable == nil || m.hooks == nil || m.v.r == nil {
		return
	}
	pm := m.rt.Env.Mob(m.v.r, id)
	if pm == nil || pm.Dead() || pm.states == nil || pm.states.Breedable == nil {
		return
	}
	b := m.states.Breedable
	if !b.CanMate(m, pm, pm.states.Breedable) {
		return
	}
	m.births = b.Mate(&m.stateEnv, pm, pm.states.Breedable, m.environmentMet(b.Config().Environment), m.births[:0])
	for _, birth := range m.births {
		if baby := m.hooks.Born(m, birth); baby != nil {
			b.Born(&m.stateEnv, birth, baby)
			// The engine's baby is its new mob's snapshot.
			if s, ok := baby.(*Snapshot); ok && s.mob != nil {
				m.inherit(pm, s.mob)
			}
		}
		m.rewardBreeding()
	}
	if m.flags.Has(state.FlagPregnant) {
		m.rewardBreeding() // it lays its eggs later, but is rewarded for now
	}
	clear(m.births)
	pm.snapshot()
}

// rewardBreeding drops the experience of one breeding.
func (m *Mob) rewardBreeding() {
	if xp := m.BredExperience(); xp > 0 {
		m.hooks.Experience(m, xp)
	}
}

// BredExperience is experience_reward's on_bred; 0 without one.
func (m *Mob) BredExperience() int32 {
	if m.states == nil || m.states.ExperienceReward == nil {
		return 0
	}
	return m.rewardSum(m.states.ExperienceReward.OnBred)
}

// rewardSum is what experience_reward's expressions are worth together: each rounded to the
// nearest whole number, as on BDS. Molang that does not compile counts 0.
func (m *Mob) rewardSum(expressions []string) (sum int32) {
	for _, src := range expressions {
		if e, err := molang.Parse(src); err == nil {
			sum += int32(math.Round(float64(m.EvalMolang(e))))
		}
	}
	return max(sum, 0)
}

// Feed is a player using the held item on the mob for its ageable, then its breedable
// component, in BDS's order: a baby grows, an adult falls in love. It reports whether the
// mob took the item and what the item turns into ("" when it is used up). Runs: the mob's
// region, outside its think.
func (m *Mob) Feed(player behavior.Actor, h state.Hand) (result string, ok bool) {
	if m.states == nil || m.stateEnv.Self == nil || player == nil || m.Dead() {
		return "", false
	}
	if a := m.states.Ageable; a != nil {
		switch use, i := a.Feed(&m.stateEnv, player, h); use {
		case state.GrowthFed:
			// BDS's feed only moves the age and sends baby_eat, from
			// which the client plays the eating sound and particles, and not while growth is
			// paused. The baby flag stays: the next ageable tick grows the mob up and fires
			// grow_up, which takes off the baby component groups (scale included).
			if !a.Paused() {
				m.do(op{kind: opActorEvent, n: packet.ActorEventBabyEat})
			}
			return orResult(a.Config().FeedItems[i].Result, a.Config().TransformToItem), true
		case state.GrowthPause, state.GrowthReset:
			// BDS 1.26.60: the pause_growth or reset_growth sound, then level event 2009 at
			// the top of the mob's box with 99 for a pause and 100 for a resume.
			sound, data := soundPauseGrowth, int32(growthEventPause)
			if use == state.GrowthReset {
				sound, data = soundResetGrowth, growthEventReset
			}
			m.plainSound(sound, m.AttachPos(attachHead))
			top := m.body.Pos
			top.Y = m.body.Box.Max.Y
			m.LevelEventData(levelEventGrowth, top, data)
			return a.Config().TransformToItem, true
		}
	}
	if result, ok := m.healWith(h); ok {
		return result, true
	}
	if b := m.states.Breedable; b != nil {
		if i := b.Feed(&m.stateEnv, player, h); i >= 0 {
			return orResult(b.Config().BreedItems[i].Result, b.Config().TransformToItem), true
		}
	}
	return "", false
}

// The ageable pause and resume effects, as BDS 1.26.60 plays them.
const (
	soundPauseGrowth = "pause_growth"
	soundResetGrowth = "reset_growth"
	levelEventGrowth = packet.LevelEventParticleGenericSpawn
	growthEventPause = 99
	growthEventReset = 100
)

func orResult(item, def string) string {
	if item != "" {
		return item
	}
	return def
}

// environmentMet is breedable's environment_requirements: for each, at least count of its
// blocks within radius of the mob. The cube BDS searches was not read; a cube of the radius
// is used.
func (m *Mob) environmentMet(reqs []state.EnvironmentRequirement) bool {
	if m.v.r == nil {
		return len(reqs) == 0
	}
	at := blockOf(m.body.Pos)
	for _, rq := range reqs {
		n, rad := int32(0), int32(math.Ceil(float64(rq.Radius)))
		for x := at.X - rad; x <= at.X+rad && n < rq.Count; x++ {
			for y := at.Y - rad; y <= at.Y+rad && n < rq.Count; y++ {
				for z := at.Z - rad; z <= at.Z+rad && n < rq.Count; z++ {
					if m.blockMatches(behavior.Pos{X: x, Y: y, Z: z}, rq.Blocks) {
						n++
					}
				}
			}
		}
		if n < rq.Count {
			return false
		}
	}
	return true
}

// HeldItem is an item a player holds as the state components match it (state.Hand).
type HeldItem struct{ Name string }

// Matches reports that the item is the one a descriptor names: a name with or without its
// namespace and aux, an object with "item" or "name", or one of the old names vanilla's
// files still use.
func (h HeldItem) Matches(desc string) bool {
	if h.Name == "" {
		return false
	}
	desc = strings.TrimSpace(desc)
	if strings.HasPrefix(desc, "{") {
		var o struct{ Item, Name string }
		if json.Unmarshal([]byte(desc), &o) != nil {
			return false
		}
		desc = o.Item
		if desc == "" {
			desc = o.Name
		}
	}
	name, ok := itemWithoutAux(desc)
	if !ok {
		return false
	}
	name = strings.ToLower(name)
	if identifier.Short(name) == oldCarpet {
		return DyedCarpet(h.Name)
	}
	if alias, found := oldItemNames[identifier.Short(name)]; found {
		name = alias
	}
	return ns(name) == h.Name
}

// oldCarpet is the carpet's name from before each colour became its own item, still used
// by the llama's equippable. BDS keeps it as an alias with the colour as data, so with no
// data it takes all sixteen dyed carpets (not moss carpets).
const oldCarpet = "carpet"

// DyedCarpet reports one of the sixteen dyed carpets, which a llama wears.
func DyedCarpet(name string) bool {
	return slices.Contains(dyedCarpets[:], ns(name))
}

// dyedCarpets are the carpets of the sixteen dyes, each at its colour's number.
var dyedCarpets = [...]string{
	blockname.WhiteCarpet, blockname.OrangeCarpet, blockname.MagentaCarpet, blockname.LightBlueCarpet,
	blockname.YellowCarpet, blockname.LimeCarpet, blockname.PinkCarpet, blockname.GrayCarpet,
	blockname.LightGrayCarpet, blockname.CyanCarpet, blockname.PurpleCarpet, blockname.BlueCarpet,
	blockname.BrownCarpet, blockname.GreenCarpet, blockname.RedCarpet, blockname.BlackCarpet,
}

// carpetSuffix ends every carpet's name, after its colour.
const carpetSuffix = "_carpet"

// colorNumber is the colour (white 0 to black 15, as actor data has it) a word names.
func colorNumber(word string) (int32, bool) {
	i := slices.Index(dyedCarpets[:], ns(word+carpetSuffix))
	return int32(i), i >= 0 //nolint:gosec // below 16
}

// oldItemNames are the old item names vanilla's entity files still use, by their current
// names (BDS's item aliases).
var oldItemNames = map[string]string{
	"muttonraw":      itemname.Mutton,
	"muttoncooked":   itemname.CookedMutton,
	"appleenchanted": itemname.EnchantedGoldenApple,
	"fish":           itemname.Cod,
	"clownfish":      itemname.TropicalFish,
	"cooked_fish":    itemname.CookedCod,
	// The horse armour, by BDS 1.26.60's item alias table.
	"horsearmorleather":  itemname.LeatherHorseArmor,
	"horsearmoriron":     itemname.IronHorseArmor,
	"horsearmorgold":     itemname.GoldenHorseArmor,
	"horsearmordiamond":  itemname.DiamondHorseArmor,
	"turtle_shell_piece": itemname.TurtleScute,
	"carrotonastick":     itemname.CarrotOnAStick,
}

// --- leashes ---

// LeashHolder is the entity holding the mob's leash, NoID for none.
func (m *Mob) LeashHolder() behavior.ID { return m.leashHolder }

// SetLeashHolder ties the leash to an entity: the leashed flag and the holder actor data
// the client draws the lead with. Runs: the mob's region (its think included).
func (m *Mob) SetLeashHolder(id behavior.ID) {
	m.leashHolder = id
	m.SetFlag(behavior.FlagLeashed, id != behavior.NoID)
	m.setData(protocol.EntityDataKeyLeashHolder, int64(id))
}

// LeashInteraction is what a player's use with h would do to the mob's leash (the leashable
// component's interaction), without doing it: state.LeashNone when nothing. Runs: outside
// the mob's think.
func (m *Mob) LeashInteraction(player behavior.Actor, h state.Hand) state.LeashAction {
	if m.states == nil || m.states.Leashable == nil || m.stateEnv.Self == nil || player == nil || m.Dead() {
		return state.LeashNone
	}
	a, _ := m.states.Leashable.Interaction(&m.stateEnv, player, h)
	return a
}

// LeashInteract is a player leashing the mob with a lead, or taking off a lead it holds
// (LeashInteraction, then done): false when the mob cannot be leashed by that player now.
// Runs: outside the mob's think.
func (m *Mob) LeashInteract(player behavior.Actor, h state.Hand) (state.LeashAction, bool) {
	a := m.LeashInteraction(player, h)
	if a == state.LeashNone {
		return a, false
	}
	m.states.Leashable.Run(&m.stateEnv, a, player)
	name := packet.SoundEventLeadUnleash
	if a == state.LeashAttach {
		name = packet.SoundEventLeadLeash
	}
	m.plainSound(name, m.BodyCentre())
	return a, true
}

// LeashToHolder moves the mob's leash to another holder (a fence's knot), as
// BDS's leash knot does when it binds a mob.
func (m *Mob) LeashToHolder(id behavior.ID) {
	if m.leashHolder != behavior.NoID {
		m.SetLeashHolder(id)
	}
}

// LeashMaxDistance is the distance at which the leash breaks for a holder, from the preset
// it would use (10 without one).
func (m *Mob) LeashMaxDistance(holder behavior.Actor) float32 {
	if m.states == nil || m.states.Leashable == nil || m.stateEnv.Self == nil {
		return state.DefaultLeashPreset().MaxDistance
	}
	return m.states.Leashable.Preset(&m.stateEnv, holder).MaxDistance
}

// Leashable reports minecraft:leashable.
func (m *Mob) Leashable() bool { return m.states != nil && m.states.Leashable != nil }

// What opDropLeash is told: the lead drops, and the leash broke by itself.
const (
	leashDrops = 1 << iota
	leashBroke
)

// leashOff shows a leash that came off, and drops its lead.
func (m *Mob) leashOff(how int32) {
	if h, ok := m.hooks.(ActorEventDataHooks); ok {
		h.ActorEventData(m, packet.ActorEventLeashDestroyed, int32(flagByte(how&leashBroke != 0)))
	}
	if m.hooks != nil {
		m.hooks.LeashDropped(m, how&leashDrops != 0)
	}
}

// DropLeash takes the leash off as BDS, dropping the lead when asked. Clients learn of it from an actor
// event, which tells whether it broke; one that breaks with its lead is heard at the holder. Runs: the
// mob's region.
func (s stateMob) DropLeash(dropItem, broke bool) {
	if s.leashHolder == behavior.NoID {
		return
	}
	h := s.leashActor()
	s.SetLeashHolder(behavior.NoID)
	n := int32(0)
	if dropItem {
		n |= leashDrops
	}
	if broke {
		n |= leashBroke
	}
	s.do(op{kind: opDropLeash, n: n})
	if broke && dropItem && h != nil {
		s.plainSound(packet.SoundEventLeadBreak, boxCentre(h.Box()))
	}
}

// BreakLeash drops the mob's leash with its lead, as one whose holder is gone.
func (m *Mob) BreakLeash() { stateMob{m}.DropLeash(true, true) }

// Unleash drops the mob's leash, the lead with it when dropLead is set.
func (m *Mob) Unleash(dropLead bool) { stateMob{m}.DropLeash(dropLead, false) }

func (s stateMob) LeashHolder() behavior.ID      { return s.leashHolder }
func (s stateMob) SetLeashHolder(id behavior.ID) { s.Mob.SetLeashHolder(id) }

// Leash is the holder's box centre and the leash's maximum distance (behavior.Mob).
func (m *Mob) Leash() (behavior.Vec3, float32, bool) {
	h := m.leashActor()
	if h == nil {
		return behavior.Vec3{}, 0, false
	}
	return boxCentre(h.Box()), m.LeashMaxDistance(h), true
}

// LeashStretched reports the holder past the preset's hard distance.
func (m *Mob) LeashStretched() bool {
	h := m.leashActor()
	if h == nil || m.states == nil || m.states.Leashable == nil {
		return false
	}
	p := m.states.Leashable.Preset(&m.stateEnv, h)
	hp, mp := h.Pos(), m.body.Pos
	dx, dy, dz := hp.X-mp.X, hp.Y-mp.Y, hp.Z-mp.Z
	return dx*dx+dy*dy+dz*dz > p.HardDistance*p.HardDistance
}

func (m *Mob) leashActor() behavior.Actor {
	if m.leashHolder == behavior.NoID || m.v.r == nil {
		return nil
	}
	return m.rt.Env.Actor(m.v.r, m.leashHolder)
}

// BoxState answers the leash about the chunks a missing holder could be in: ticking when
// every chunk the box overlaps ticked this tick or the last.
func (c despawnChunks) BoxState(b behavior.Box) state.ChunkState {
	r := c.region()
	if r == nil {
		return state.ChunksMissing
	}
	out := state.ChunksTicking
	for x := floor32(b.Min.X) >> 4; x <= floor32(b.Max.X)>>4; x++ {
		for z := floor32(b.Min.Z) >> 4; z <= floor32(b.Max.Z)>>4; z++ {
			recent, ok := r.ChunkTicked(mcdb.ChunkPos{x, z})
			if !ok {
				return state.ChunksMissing
			}
			if !recent {
				out = state.ChunksLoaded
			}
		}
	}
	return out
}

var (
	_ behavior.Breeder  = (*Mob)(nil)
	_ state.Hand        = HeldItem{}
	_ state.LeashChunks = despawnChunks{}
)

// LeashableTo is minecraft:leashable_to: other mobs' leashes can be tied to this one.
func (m *Mob) LeashableTo() (state.LeashableToConfig, bool) {
	if m.states == nil || m.states.LeashableTo == nil {
		return state.LeashableToConfig{}, false
	}
	return *m.states.LeashableTo, true
}

// PushableByBlock reports minecraft:pushable_by_block (or the old pushable's
// is_pushable_by_piston): pistons move the mob only with it.
func (m *Mob) PushableByBlock() bool { return m.states != nil && m.states.PushableByBlock }
