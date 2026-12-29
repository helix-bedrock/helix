package mob

import (
	"encoding/json"
	"maps"
	"math"
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/world"
)

// Mob state: the definition's state components (ageable, breedable, angry, healable,
// breathable, burns_in_daylight, hurt_on_condition, despawn and the rest), run by the entity
// library's state package once per tick while the mob thinks. What they do to the mob itself
// happens at once; hurting it waits for Apply. A despawned mob is removed as in BDS:
// no death, no drops. Burning down is the engine's, shared with players
// (FireTicks, SetFireTicks).

// stateTester is the state components' tester of self and other: for the mob alone, the
// one boxed once in selfTester, as it never changes.
func (m *Mob) stateTester(self, other behavior.Actor) definition.Tester {
	if s, ok := self.(stateMob); ok && s.Mob == m && other == nil && m.selfTester != nil {
		return m.selfTester
	}
	return tester{m: m, self: self, other: other}
}

// readStates builds the state components from the definition. A component whose JSON did not
// change keeps its state, unless an event added its group again (c.Readded), which starts it
// afresh as BDS does.
func (m *Mob) readStates(c component.Context, comps definition.Group) {
	if m.stateEnv.Self == nil {
		m.stateEnv = state.Env{
			World: goalWorld{&m.v}, Self: stateMob{m}, Events: m.inst,
			Tester:       m.stateTester,
			HasFamily:    func(a behavior.Actor, f string) bool { return slices.Contains(families(a), f) },
			BlockMatches: m.blockMatches,
			Crops:        crops{m},
			Flockmate:    m.flockmate,
			Alert:        m.alertFriend,
			Trace:        m.trace,
		}
		m.selfTester = tester{m: m, self: m.stateEnv.Self}
	}
	prev := m.states
	s, errs := component.States(c, &m.stateEnv, m.states, m.stateComps, comps)
	for _, err := range errs {
		m.rt.Log.Debug("mob state", "type", m.typ, "err", err)
	}
	m.states = s
	m.hotMarkers = readHotMarkers(s)
	m.beginTransform(prev)
	m.stateComps = maps.Clone(comps)
	m.buildItems()
	m.applySaved()
	m.homeFromSpawn()
	m.applyPendingHome()
}

// stateTick runs what a mob does once as it arrives (its sound, the events of its genes) before
// its own tick, and reports whether it despawned.
// Runs: think.
func (m *Mob) stateTick() bool {
	if m.despawned {
		return true
	}
	m.rollPickUp()
	if m.arrival != behavior.NoSound {
		if !m.flags.Has(behavior.FlagSilent) {
			sound := m.arrival
			if sound == soundSpawn && m.headInWater() {
				sound = soundInWater
			}
			m.PlaySoundAt(sound, m.AttachPos(attachHead))
		}
		m.arrival = behavior.NoSound
	}
	if m.geneEvents && m.states != nil && m.states.Genetics != nil {
		// A new mob's genes, random or its parents', run their variants' birth events (a
		// goat's born_default adds its milking interaction).
		m.geneEvents = false
		if p := m.parents; p != nil {
			m.parents = nil
			m.states.Genetics.FromParents(&m.stateEnv, p[0], p[1])
		} else {
			m.states.Genetics.FireEvents(&m.stateEnv)
		}
	}
	return m.despawned
}

// systemTick runs the state components and the sensors, in the order the entity library keeps
// for both, and reports whether the mob despawned. Runs: think, after the controls, where BDS
// runs their systems.
func (m *Mob) systemTick() bool {
	m.SetFlag(FlagBreathing, true)
	if m.states == nil {
		m.sensors.Tick(&m.sensorEnv)
	} else if m.states.Tick(&m.stateEnv, state.TickInput{
		Chunks: despawnChunks{m}, LeashChunks: despawnChunks{m}, Actions: stateActions{m}, CelebrationSound: true,
		Sensors: m.sensors, SensorEnv: &m.sensorEnv, Splashed: m.splash.on,
	}) {
		m.transformNow()
	}
	return m.despawned
}

// transformNow asks for the mob its minecraft:transformation turns it into. Making the new entity
// is the engine's (TransformHooks), at Apply. Asked once: the engine removes the mob, or leaves it
// if it cannot make the new one.
func (m *Mob) transformNow() {
	if m.transforming {
		return
	}
	m.transforming = true
	m.do(op{kind: opTransform})
}

// transformTick runs the minecraft:transformation of a dying mob, the one state component that
// goes on then: a villager a zombie killed rises as a zombie villager. Runs: think.
func (m *Mob) transformTick() {
	if m.states != nil && m.states.Transformation != nil && m.states.Transformation.Tick(&m.stateEnv) {
		m.transformNow()
	}
}

// FireTicks is how long the mob still burns.
func (m *Mob) FireTicks() int32 { return m.fireTicks }

// SetFireTicks sets how long the mob burns, and its on-fire flag with it. Runs: Apply, or
// the engine's tick of the mob.
func (m *Mob) SetFireTicks(n int32) {
	m.fireTicks = max(n, 0)
	m.SetFlag(flagOnFire, m.fireTicks > 0)
}

// FireImmune reports minecraft:fire_immune.
func (m *Mob) FireImmune() bool { return m.flags.Has(behavior.FlagFireImmune) }

// Wet is in water, or in the rain under the open sky: what puts a mob's fire out.
func (m *Mob) Wet() bool { return stateMob{m}.InWaterOrRain() }

// splashState is the water of a thrown water bottle on a mob, which counts as touching water for
// one tick of the mob.
type splashState struct {
	// on is set from the bottle until the mob has had a whole tick with it.
	on bool
	// seen is set once the mob's own tick has run with the water on it.
	seen bool
}

// Splash puts a water bottle's water on the mob: its next tick touches water. Runs: the mob's
// region, outside the thinking.
func (m *Mob) Splash() { m.splash = splashState{on: true} }

// TouchesWater is Wet, or a water bottle's water on the mob: what hurts a blaze or an enderman
// and puts a fire out.
func (m *Mob) TouchesWater() bool { return m.splash.on || m.Wet() }

// Despawned reports whether the mob despawned, to be removed without dying.
func (m *Mob) Despawned() bool { return m.despawned }

// TakesChildren reports that the mobs it holds the leash of go with it when it despawns, the
// remove_child_entities of its minecraft:despawn or minecraft:instant_despawn.
func (m *Mob) TakesChildren() bool {
	c := m.states
	return c != nil && (c.Despawn != nil && c.Despawn.Config().RemoveChildEntities ||
		c.InstantDespawn != nil && c.InstantDespawn.RemoveChildEntities)
}

// blockMatches reports the block at p named by one of the descriptors.
func (m *Mob) blockMatches(p behavior.Pos, blocks []string) bool {
	if m.v.r == nil {
		return false
	}
	name := m.rt.Blocks.reg.Name(m.v.block(p, 0))
	return slices.ContainsFunc(blocks, func(d string) bool { return ns(d) == name })
}

// CanSeeSky matches BDS's sky test at a block: false in a dimension without sky light (the
// Nether and the End), whose chunks are never sky-lit, so block light near a mob there never
// lets it burn; otherwise true at or above the top of the build range and where the
// column's chunk is not loaded, false below the world, and else at or above the column's
// height map.
func CanSeeSky(r *world.Region, at cube.Pos) bool {
	if r == nil || !r.Dimension().HasSkyLight() {
		return false
	}
	rg := r.Dimension().Range()
	switch {
	case at[1] > rg[1]:
		return true
	case at[1] < rg[0]:
		return false
	}
	h, ok := r.Height(at[0], at[2])
	return !ok || at[1] >= h
}

// despawnChunks answers the despawn rules about the chunks around the mob.
type despawnChunks struct{ m *Mob }

func (c despawnChunks) region() *world.Region { return c.m.v.r }

// TickRange is the dimension's simulation distance.
func (c despawnChunks) TickRange() int32 {
	r := c.region()
	if r == nil {
		return 0
	}
	return r.Dimension().SimulationDistance()
}

// Loaded reports every chunk within n chunks of p held by the mob's region.
func (c despawnChunks) Loaded(p behavior.Pos, n int32) bool {
	r := c.region()
	if r == nil {
		return false
	}
	cx, cz := p.X>>4, p.Z>>4
	for x := cx - n; x <= cx+n; x++ {
		for z := cz - n; z <= cz+n; z++ {
			if _, ok := r.ChunkTicked(mcdb.ChunkPos{x, z}); !ok {
				return false
			}
		}
	}
	return true
}

// UntickedNeighbour reports a chunk within n chunks of p that did not tick this tick or the
// one before: the edge of every simulation zone.
func (c despawnChunks) UntickedNeighbour(p behavior.Pos, n int32) bool {
	r := c.region()
	if r == nil {
		return false
	}
	cx, cz := p.X>>4, p.Z>>4
	for x := cx - n; x <= cx+n; x++ {
		for z := cz - n; z <= cz+n; z++ {
			if recent, _ := r.ChunkTicked(mcdb.ChunkPos{x, z}); !recent {
				return true
			}
		}
	}
	return false
}

// stateMob is the mob as the library's state components see it. state.Mob.Hurt clashes with
// mob.Mob.Hurt, so it is a separate type. Equipment, effects, leashes, riding, items and
// particles are not hooked up yet and answer as absent.
type stateMob struct{ *Mob }

func (s stateMob) Health() (health, maxHealth int32) {
	return int32(math.Ceil(float64(s.hp.Value()))), int32(math.Ceil(float64(s.hp.Max())))
}
func (s stateMob) ResetNoActionTime() { s.noActionTime = 0 }

// Despawn marks the mob despawned; its entity is removed when its tick is applied.
func (s stateMob) Despawn() { s.despawned = true }

// Heal adds health up to the maximum.
func (s stateMob) Heal(n int32) {
	if n > 0 && !s.Dead() {
		s.hp.SetValue(s.hp.Value() + float32(n))
	}
}

// ActorEvent sends an actor event about the mob, at Apply.
func (s stateMob) ActorEvent(id int) { s.do(op{kind: opActorEvent, n: int32(id)}) } //nolint:gosec // an event number

// Hurt deals damage of a cause to the mob itself, at Apply, through the engine's hurt.
func (s stateMob) Hurt(cause int, amount float32) {
	s.do(op{kind: opHurt, n: int32(cause), amount: amount}) //nolint:gosec // a cause number
}

// SetOnFire sets the mob burning for at least that many seconds.
func (s stateMob) SetOnFire(seconds int32) {
	if s.flags.Has(behavior.FlagFireImmune) || seconds <= 0 {
		return
	}
	s.SetFireTicks(max(s.fireTicks, seconds*ticksPerSecond))
}

// CanSeeDaylight matches BDS's daylight test of burns_in_daylight: day in the mob's
// dimension, then the brightness at two thirds of its height (the dimension's brightness
// ramp, less the rain dimming) above half, then the sky seen from the block level with the
// top of its box. The Nether and the End have no sky light: no block there sees the sky, so
// mobs never burn there, however bright the block light.
func (s stateMob) CanSeeDaylight() bool {
	r := s.v.r
	if r == nil {
		return false
	}
	darken := s.rt.Env.SkyDarken(r)
	if darken >= dayDarken {
		return false
	}
	bright, at := s.brightness(r, darken)
	if bright <= DaylightMinBrightness {
		return false
	}
	top := int(math.Round(float64(s.body.Box.Max.Y)))
	return CanSeeSky(r, cube.Pos{at[0], top, at[2]})
}

// brightness is how bright it is where the mob stands, 0 to 1, and the block that was read: its
// actor brightness, less the rain dimming. darken is the sky's darkening.
func (s stateMob) brightness(r *world.Region, darken int32) (float32, cube.Pos) {
	p := s.body.Pos
	bright, at := goalWorld{&s.v}.actorBrightness(p.X, p.Y-s.body.YOffset, p.Z, s.body.Height)
	if s.rt.Env.Rain(r) > rainingAbove && s.rt.Env.BiomeRains(r, at) {
		bright -= float32(darken) / MaxLight
	}
	return bright, at
}

// idleTick counts one more tick since the mob last did something, for the despawn rules: three
// for a monster in bright light, which so goes three times as soon.
func (m *Mob) idleTick() {
	m.noActionTime++
	if r := m.v.r; r != nil && m.monster {
		if bright, _ := (stateMob{m}).brightness(r, m.rt.Env.SkyDarken(r)); bright > DaylightMinBrightness {
			m.noActionTime += brightIdleTicks
		}
	}
}

// brightIdleTicks is what bright light adds to a monster's idle time each tick, besides the tick itself.
const brightIdleTicks = 2

// floorInt is v rounded down to a block coordinate.
func floorInt(v float32) int { return int(math.Floor(float64(v))) }

// actorBrightness is BDS's brightness of an actor, 0 to 1, and the block it was read in: the
// dimension's brightness ramp in the block at brightnessProbeHeight of the actor's height above
// its box bottom, in the column of x and z. bottom is the box bottom, height the box height.
func (w goalWorld) actorBrightness(x, bottom, z, height float32) (float32, cube.Pos) {
	at := cube.Pos{floorInt(x), floorInt(bottom + brightnessProbeHeight*height), floorInt(z)}
	return w.Brightness(behavior.Pos{X: int32(at[0]), Y: int32(at[1]), Z: int32(at[2])}), at //nolint:gosec // block coordinates fit int32
}

// Daylight test constants, matching BDS.
const (
	// dayDarken is the sky darkening (0 to 11) from which it is night: day is below it.
	dayDarken = 4
	// brightnessProbeHeight is the share of an actor's height, above its box bottom, at
	// which its brightness is read: by the daylight test and the is_brightness filter.
	brightnessProbeHeight = 0.66
	// DaylightMinBrightness is the ramped brightness (0 to 1) the daylight test must
	// exceed, strictly: in the overworld raw light 12 passes, 11 does not.
	DaylightMinBrightness = 0.5
	// rainingAbove is the dimension's rain level (0 to 1) above which it counts as
	// raining for the daylight test's rain dimming.
	rainingAbove = 0.2
	// MaxLight is the highest light level; the rain dimming is the sky darkening over it.
	MaxLight = 15
)

// InWaterOrRain matches BDS: in water, or rain falling on
// the block at the top of the mob's box (BDS wants the biome's
// precipitation warm enough to be rain).
func (s stateMob) InWaterOrRain() bool {
	if s.InWater() {
		return true
	}
	top := s.body.Pos
	top.Y += s.body.Height
	return s.RainingAt(blockOf(top))
}

// InPowderSnow reports powder snow at the mob's feet.
func (s stateMob) InPowderSnow() bool {
	return s.v.r != nil && s.rt.Blocks.reg.Name(s.v.block(blockOf(s.body.Pos), 0)) == blockname.PowderSnow
}

// Breath is what is at the mob's breathing point (attach location 7), against the
// breathable component's block lists, as BDS reads the medium there and not at the eyes.
func (s stateMob) Breath(breathe, nonBreathe []string) state.Medium {
	if s.v.r == nil {
		return state.MediumAir
	}
	p := blockOf(s.breathing())
	id := s.v.block(p, 0)
	name := s.rt.Blocks.reg.Name(id)
	switch {
	case slices.ContainsFunc(breathe, func(d string) bool { return ns(d) == name }):
		return state.MediumBreathable
	case slices.ContainsFunc(nonBreathe, func(d string) bool { return ns(d) == name }):
		return state.MediumNotBreathable
	}
	if s.rt.Blocks.reg.Properties(id).Material == materialBubbleColumn {
		// BDS counts a bubble column as air before it looks at the water it holds.
		return state.MediumAir
	}
	switch s.rt.Blocks.reg.Properties(s.v.liquid(p)).Material {
	case materialWater:
		return state.MediumWater
	case materialLava:
		return state.MediumLava
	}
	if s.rt.Blocks.Full(id) && s.rt.Blocks.reg.Properties(id).SolidMaterial {
		return state.MediumSolid
	}
	return state.MediumAir
}

// SetAirSupply keeps the air supply and shows it to those who see the mob.
func (s stateMob) SetAirSupply(air, maxAir int16) {
	if s.air == air && s.maxAir == maxAir {
		return
	}
	s.air, s.maxAir = air, maxAir
	s.flagsChanged()
}

// Particles matches BDS, which the server never sends: BDS
// 1.26.60's taming and love only broadcast their actor events (7, 21) and the
// client draws the hearts from those.
func (stateMob) Particles(int, int) {}

// SlotEmpty reports nothing in the equipment slot with the name ("slot.armor.head"); an
// unknown name reads as empty.
func (s stateMob) SlotEmpty(slot string) bool {
	i, ok := EquipSlotByName(slot)
	return !ok || s.Equipment(i).Empty()
}

// Respiration is the highest Respiration level of the worn armour, from the engine that
// keeps the enchantments.
func (s stateMob) Respiration() int32 {
	if h, ok := s.hooks.(ArmorEnchantHooks); ok {
		return h.Respiration(s.Mob)
	}
	return 0
}

// StopRiding takes the mob off its vehicle at Apply.
func (s stateMob) StopRiding() { s.GiveUpRiding() }

// GameEvent posts the game event with the BDS name at p, at Apply. The source is always the
// mob itself here.
func (s stateMob) GameEvent(name string, _ behavior.ID, p behavior.Vec3) {
	if name != "" {
		s.postGameEvent(name, p)
	}
}

// blockOf is the block a position is in.
func blockOf(v behavior.Vec3) behavior.Pos {
	return behavior.Pos{X: int32(math.Floor(float64(v.X))), Y: int32(math.Floor(float64(v.Y))), Z: int32(math.Floor(float64(v.Z)))}
}

var _ state.Mob = stateMob{}

// Air is the mob's air supply and its maximum; BDS's 300 for both until breathable sets them.
func (m *Mob) Air() (air, maxAir int16) {
	if m.maxAir == 0 {
		return defaultAir, defaultAir
	}
	return m.air, m.maxAir
}

// defaultAir is BDS's air supply for a mob without breathable.
const defaultAir = 300

// Interact is a player using an item on the mob, as BDS's InteractComponent: the first of
// minecraft:interact's interactions the player may run (cooldown over, on_interact's filters
// passing with the player as other) runs, starting its cooldown and firing on_interact, and
// its JSON comes back for the engine's item work. False when none applies. Runs: the mob's
// region.
func (m *Mob) Interact(player behavior.Actor) (json.RawMessage, bool) {
	if m.states == nil || m.states.Interact == nil || m.stateEnv.Self == nil || player == nil {
		return nil, false
	}
	in := m.states.Interact
	i := in.Find(&m.stateEnv, player)
	if i < 0 {
		return nil, false
	}
	raw := in.Config().Interactions[i].Raw
	if m.refusesGift(raw, player, m.stateEnv.World.CurrentTick()) {
		return nil, false
	}
	in.Run(&m.stateEnv, i, player)
	return raw, true
}

// CanAttack matches BDS for the state components (minecraft:angry asks it before
// staying angry). It answered false for everything before, so an angry mob calmed down on
// its first tick, and a spider re-angered by hurt_by_target flipped calm and angry every
// tick, rebuilding its goals and leaping again in mid-air. A forced check (an anger a
// plugin or command forces) leaves out the game mode test; that reading of forced is
// assumed, not traced.
func (s stateMob) CanAttack(a behavior.Actor, forced bool) bool {
	if forced {
		return a != nil && a.Alive() && a.ID() != s.id
	}
	return s.Mob.CanAttack(a)
}

// beginTransform plays begin_transform_sound when minecraft:transformation was just added
// (a zombie villager's "remedy" as its cure starts): from the middle of its body and with no
// actor type, as BDS sends it.
func (m *Mob) beginTransform(prev *state.Set) {
	t := m.states.Transformation
	if t == nil || prev != nil && prev.Transformation == t {
		return
	}
	for _, name := range t.Config().BeginTransformSound {
		if SoundKnown(name) {
			m.plainSound(name, m.BodyCentre())
		}
	}
}

// ExplodeHooks is what an engine that runs mob explosions implements on its Hooks: an
// explosion caused by m at at, which minecraft:explode asked for. It runs in m's Apply,
// before the mob is removed.
type ExplodeHooks interface {
	Explode(m *Mob, at behavior.Vec3, e state.Explosion)
}

// TransformHooks is what an engine that turns mobs into other mobs implements on its Hooks:
// minecraft:transformation came due. The engine
// makes the new entity from c and removes m. It runs in m's Apply.
type TransformHooks interface {
	Transform(m *Mob, c state.TransformationConfig)
	// PlainSound plays the level sound event at at, as no one's own.
	PlainSound(m *Mob, name string, at behavior.Vec3)
}

// stateActions are the state components' hands (state.Actions). What they do to anything
// but the mob is queued for Apply. Teleports, trail blocks and spawn_entity are in
// actions.go.
type stateActions struct{ m *Mob }

// Hurt hurts the target: the mob itself at once in its queue, anything else (area_attack)
// through the engine's HurtHooks in Apply.
func (a stateActions) Hurt(target behavior.Actor, by behavior.ID, cause int, amount float32) {
	if target == nil {
		return
	}
	if target.ID() == a.m.id {
		a.m.do(op{kind: opHurt, n: int32(cause), amount: amount}) //nolint:gosec // causes are small
		return
	}
	a.m.do(op{kind: opHurtOther, id: target.ID(), other: by, n: int32(cause), amount: amount}) //nolint:gosec // causes are small
}

// HurtHooks is what an engine that lets mobs hurt others outside melee (area_attack)
// implements on its Hooks: hurt the entity with the ID by amount with the BDS damage cause,
// from by (NoID for no attacker). It runs in the mob's Apply.
type HurtHooks interface {
	HurtOther(m *Mob, target, by behavior.ID, cause int, amount float32)
}

// Explode queues the explosion for Apply. A mob explodes at most once (it despawns).
func (a stateActions) Explode(at behavior.Vec3, e state.Explosion) {
	a.m.blast = e
	a.m.do(op{kind: opExplode, at: at})
}

// TNTExplodes is the tntexplodes game rule.
func (a stateActions) TNTExplodes() bool { return a.m.rt.Env.TNTExplodes() }

// SetInitOther makes a the "other" of the mob's init event: the mob it transformed from,
// whose families and components minecraft:entity_transformed tests (a cured villager keeps
// its profession). Call it before the mob is first ticked. Runs: owner.
func (m *Mob) SetInitOther(a behavior.Actor) { m.initOther = a }

// SetTransformTimer sets the ticks left of the mob's minecraft:transformation, such as a
// zombie villager's cure; false without one. Runs: owner, outside think.
func (m *Mob) SetTransformTimer(ticks int32) bool {
	if m.states == nil || m.states.Transformation == nil {
		return false
	}
	m.states.Transformation.SetTimer(ticks)
	return true
}
