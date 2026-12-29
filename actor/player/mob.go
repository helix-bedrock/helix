package player

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/physics"
	files "github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/aimassist"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// The engine side of mobs: the Host answers the mob runtime's questions (mob.Env), and Mob
// is a mob's entity, its packets and the hits between mobs and players. What a mob does is
// all in its definition, run by package mob.
//
// Mobs are saved with their chunk in BDS's actor format (mob_save.go); natural spawning is
// in mob_natural_spawn.go, monster spawners in block_spawner.go, despawning in actor/mob/despawn.go. Mobs are
// still hurt outside the Hit pipeline (no HitEvent); their armour is in mob_armor.go.

// topSupport is canProvideSupport on a block's top face, which a teleporting mob stands
// on: the attach table's answer, or blocking motion before it is loaded.
func (s *Host) topSupport(id uint32) bool {
	if s.attach == nil {
		return s.reg.Blocks.Properties(id).SolidMaterial
	}
	return s.attach.Supports(id, cube.FaceUp)
}

// entityScore is the score an entity other than a player has in an objective, for Molang's
// query.scoreboard. Runs: anywhere.
func (s *Host) entityScore(objective string, uniqueID int64) (int32, bool) {
	if s.board == nil {
		return 0, false
	}
	return s.board.Score(objective, scoreboard.EntityKey(uniqueID))
}

// setUpMobs reads every entity definition the mob runtime can run, at boot.
func (s *Host) setUpMobs() {
	blocks := mob.NewBlocks(s.reg.Blocks)
	blocks.SetTopSupport(s.topSupport)
	s.mobs = mob.NewRuntime(blocks, s, s.log)
	s.mobs.ItemRules = itemRules{s}
	s.mobs.Scores = s.entityScore
	s.actorShapes = map[string]actorShape{}
	for _, t := range s.reg.EntityTypes.All() {
		s.actorShapes[t.Name] = readActorShape(t.Definition)
		if t.Name == registry.Player {
			s.playerEvents = definitionEvents(t.Definition)
			s.insomnia = insomniaTicks(t.Definition)
			continue
		}
		if len(t.Definition) == 0 {
			continue
		}
		if err := s.mobs.Parse(t.Name, t.Definition); err != nil {
			s.log.Debug("entity definition not read", "type", t.Name, "err", err)
		}
	}
	s.propertySync = s.propertySyncPackets()
	pois, err := village.Vanilla()
	if err != nil {
		s.log.Error("points of interest not read", "err", err)
	}
	s.setUpVillages(pois)
	groups, err := raid.LoadGroups(files.Files())
	if err != nil {
		s.log.Error("raid waves not read", "err", err)
	}
	s.raidGroups = groups
	if s.tradeTables, err = trade.Load(s.mobs.ParseFilter, s.log); err != nil {
		s.log.Error("trade tables not read", "err", err)
	}
	if err := s.setUpSpawning(); err != nil {
		s.log.Error("natural mob spawning off", "err", err)
	}
}

// CanSpawnMob reports whether typ has a definition the mob runtime runs. A projectile's is
// not one: SpawnProjectile makes those.
func (s *Host) CanSpawnMob(typ string) bool {
	return s.mobs != nil && s.mobs.Has(typ) && !s.isProjectile(typ)
}

// Mob is a mob in the world: its entity and the mob runtime's state. Runs: owner of its
// entity.
type Mob struct {
	// shownOnce is set once the mob has been shown: a shulker shown again faces straight,
	// as BDS shows it after a player comes back or the world loads.
	shownOnce bool
	// global is set for a mob loaded with BDS's IsGlobal flag: it ticks wherever it is, as
	// the ender dragon always does (isGlobal).
	global bool

	s      *Host
	entity *world.Entity
	// portal is the mob's portal cooldown and arrival (mob_portal.go).
	portal mobPortal
	// frost is its Frost Walker's last tick (item_frostwalk.go).
	frost frostWalk
	// armorKB is what its armour has put on its knockback resistance (combat_armormods.go).
	armorKB armorKnockback
	m       *mob.Mob
	moves   actorMoves
	// ears are what it hears vibrations with, nil for a mob that does not (mob_hearing.go).
	ears *mobEars
	// effectTable is the effects the mob's were last matched with (effectsRedefined).
	effectTable *map[int32]*Effect
	// hazards are the hazard blocks its box touched when it thought (thinkHazards).
	hazards thoughtHazards
	// inLava is set while it touches lava, where water puts no fire out.
	inLava bool
	// surface is set for a mob the natural spawner put on the surface; the spawner counts
	// surface and underground mobs apart.
	surface bool
	// sentAttrs are the attributes viewers were last sent (mob_props.go).
	sentAttrs mobAttrs
	// sentBody is the body armour viewers were last sent (mob_props.go).
	sentBody ItemStack
	// sentProps are the property values viewers were last sent (mob_props.go).
	sentProps []definition.Value
	// sentData is the actor data viewers were last sent, so FlagsChanged sends only the keys
	// that changed, as BDS does.
	sentData protocol.EntityMetadata
	// aimTarget is the mob's kind as a target of aim assist, none until one is used.
	aimTarget aimassist.Index
	// mdScratch is FlagsChanged's reused map for the mob's whole actor data.
	mdScratch protocol.EntityMetadata
	// died is set once the death event went out.
	died bool
	gone bool
	// ended is set by think when the mob's death has run its course; apply removes it.
	ended bool
	// items is the mob's real equipment (mob_equip.go); needEquip is set until a created
	// mob has rolled its equipment table. lastPlayer is the last player to hurt it.
	items      mobItems
	needEquip  bool
	lastPlayer *Player
	// blast is the source of the blast whose hurt is being run on the mob, nil outside one: a charged
	// creeper's kill drops the mob's head, a wither's leaves a wither rose.
	blast *DamageSource
	// saved is the data the mob was loaded from: fields Helix does not run yet are written
	// back unchanged (mob_save.go).
	saved map[string]any
	// saveKeys is how many keys the mob's last save had, to size the next save's map.
	saveKeys int
	// naturalSpawn is set for a mob the natural spawner or a monster spawner made (BDS's
	// natural spawn flag).
	naturalSpawn bool
	// awayIDs are the riders out of the game whose seats on the mob wait for them
	// (vehicle_keep_seat.go).
	awayIDs []int64
	// wither is a wither's own state, nil for any other mob (mob_wither.go).
	wither *witherBoss
	// strider is a strider's ride through lava, for the achievement.
	strider striderRide
	// dragonBar is an ender dragon's boss bar, nil until its first tick and on every other mob.
	dragonBar *mobBossBar
	// witherNew is set on a wither that just appeared until its first tick starts it.
	witherNew bool
	// seen is set once its first tick ran, from when players see it; early are the sounds it made
	// before that, as its first event does, which play then.
	seen  bool
	early []*packet.LevelSoundEvent
	// struckBy is the projectile whose hit is being run on the mob, "" outside one.
	struckBy string
	// party is the players who hurt the boss (wither, ender dragon), told of its death. Nil on
	// every other mob.
	party []*Player
	// stand is an armour stand's own state, nil for any other mob (entity_armorstand.go).
	stand *armorStand
	// effectBy is who is behind the instant effect being taken, empty for no one.
	effectBy DamageSource
	// absorption is the mob's absorption attribute (Absorption's extra health); absorbed is
	// what the hurt being run took off it (mob_effects.go).
	absorption float32
	// trades are a villager's offers (container_trade.go), nil without a trade table.
	trades *villagerTrades
	// persisting are offers kept on the actor through a transformation into a mob without a
	// trade table (a villager turned zombie), and cured is set on a cured villager until its
	// trade table appears to take the cured discount (mob_cure.go).
	persisting *trade.Offers
	cured      bool
	// horseInv and horseView are the window slots of a horse container and who has them
	// open (mob_horse.go).
	horseInv  *Inventory
	horseView *horseHolder
	// inventoryDropped is set once the death drop of minecraft:inventory ran (mob_horse.go).
	inventoryDropped bool
	// deathDrops keeps what the mob drops as it dies for the MobDeathEvent; deathXP is the
	// experience a listener set (deathXPSet).
	deathDrops *[]deathDrop
	deathXP    int32
	deathXPSet bool
	// sculkTaken is set when a sculk catalyst took the mob's death: it drops no experience and
	// no other catalyst takes it.
	sculkTaken bool
	// putOff is the unique ID of the boat or minecart a command took the mob off, until it has
	// moved clear of it: that vehicle does not pull it back in before.
	putOff int64
}

// Entity returns the mob's entity.
func (m *Mob) Entity() *world.Entity { return m.entity }

// depenetration returns its body's depenetration state (see depenKeeper).
func (m *Mob) depenetration() *physics.Depenetration { return m.m.Body().Depen() }

// Type is the mob's entity type.
func (m *Mob) Type() string { return m.m.Type() }

// Health is the mob's health.
func (m *Mob) Health() float32 { return m.m.HealthValue() }

// SpawnMob adds a mob of the type with its feet at pos, as a spawned mob (its definition's
// minecraft:entity_spawned event runs). False if the type has no definition. Runs: as
// w's Add does.
func (s *Host) SpawnMob(w world.Place, typ string, pos mgl32.Vec3, yaw float32) (*Mob, bool) {
	if s.mobs == nil {
		return nil, false
	}
	o, ok := s.newMob(typ, pos, yaw, definition.InitSpawned, "")
	if !ok {
		return nil, false
	}
	o.add(w)
	return o, true
}

// SpawnMobEvent is SpawnMob with event run in place of minecraft:entity_spawned, as
// /summon's spawn event does (minecraft:as_ranged_adult gives a drowned its trident). An
// empty event is SpawnMob. Runs: as w's Add does.
func (s *Host) SpawnMobEvent(w world.Place, typ string, pos mgl32.Vec3, yaw float32, event string) (*Mob, bool) {
	if event == "" {
		return s.SpawnMob(w, typ, pos, yaw)
	}
	o, ok := s.newMob(typ, pos, yaw, definition.InitEvent, event)
	if !ok {
		return nil, false
	}
	o.add(w)
	return o, true
}

// newMob makes a mob that is not in the world yet: its definition runs once add puts it
// there. initEvent is the event to start with when method is definition.InitEvent.
func (s *Host) newMob(typ string, pos mgl32.Vec3, yaw float32, method definition.InitMethod, initEvent string) (*Mob, bool) {
	uid := s.newUniqueID()
	return s.newMobID(uid, typ, pos, yaw, method, initEvent)
}

// newMobID is newMob with the unique ID given, as a saved mob keeps its own.
func (s *Host) newMobID(uid int64, typ string, pos mgl32.Vec3, yaw float32, method definition.InitMethod, initEvent string) (*Mob, bool) {
	if !s.CanSpawnMob(typ) {
		return nil, false
	}
	o := &Mob{s: s, needEquip: method != definition.InitLoaded}
	o.items.drop = typeDropChances(typ)
	rid := s.runtimeIDs.Add(1)
	m, err := s.mobs.NewWithEvent(typ, uid, rid, vec(pos), yaw, o, method, initEvent)
	if err != nil {
		return nil, false
	}
	o.m = m
	if typ == entityname.Wither && method != definition.InitLoaded {
		o.witherNew = true
	}
	if typ == armorStandID {
		o.stand = &armorStand{}
		// An armour stand has always one-way collision, as BDS.
		m.Body().Depen().AlwaysOneWay()
	}
	return o, true
}

// add puts a mob from newMob in w at its current position.
func (o *Mob) add(w world.Place) {
	// Set before the entity goes live: its region may tick it before Add returns.
	o.entity = w.NewEntity(o.config(o.start()))
	o.boxed()
	w.Add(o.entity)
}

// start is where the mob is put into the world, which its movement is sent from.
func (o *Mob) start() (mgl32.Vec3, world.Rotation) {
	pos := mglVec(o.m.Pos())
	_, yaw, head, _ := o.m.Rotation()
	rot := world.Rotation{Yaw: yaw, HeadYaw: head}
	o.moves.start(pos, rot, o.moveDropped(), actorMoveFar)
	o.moves.head = true
	return pos, rot
}

// boxed keeps the entity's box the mob's own.
func (o *Mob) boxed() {
	e := o.entity
	o.m.SetBoxListener(func(b behavior.Box) { e.SetActorBox(mglVec(b.Min), mglVec(b.Max)) })
}

// config is the mob's entity, saved with its chunk.
func (o *Mob) config(pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: int64(o.m.ID()), RuntimeID: o.m.RuntimeID(), Pos: pos, Rot: rot,
		Owner: o, Target: targetKind(o), Actor: true, Added: o.added, Spawn: o.spawnPackets, Move: o.movePacket, Physics: o.physics, Publish: o.publish, Serial: o.goals, Think: o.think, Input: o.apply, Late: o.burn, Save: o.saveEntity,
		TickAnywhere: o.isGlobal(), StaySeen: o.staySeen(), Hear: o.hearing(),
	}
}

// staySeen keeps an ender dragon shown to a player once it was sent, however far it flies,
// as BDS does for its autonomous actors: the dragon is always autonomous, and BDS keeps such
// an actor on a client that has it until the actor is gone, not only while it is inside the
// player's entity disc. The client needs the dragon to show its boss bar and the End fog, so
// they stay for the whole fight. Nil (the disc only) for every other mob.
func (o *Mob) staySeen() func(*world.Entity) bool {
	if !o.isDragon() {
		return nil
	}
	return func(*world.Entity) bool { return true }
}

// isGlobal reports whether the mob is a global actor, as in BDS: it ticks every tick
// wherever it is, not only in a player's simulation zone. The ender dragon always is, so it
// flies while the players stand on the End's platform, further out than they simulate; any
// other mob is when it was loaded with the IsGlobal flag set.
func (o *Mob) isGlobal() bool {
	return o.global || o.isDragon()
}

// moveDropped is how many ticks a move of the mob may wait for a far player: none for the ender
// dragon, whose moves BDS sends every tick however far it is.
func (o *Mob) moveDropped() int32 {
	if o.isDragon() {
		return 0
	}
	return actorMoveDropped
}

// savedGlobal reports whether an actor's saved data has BDS's IsGlobal flag set.
func savedGlobal(data map[string]any) bool {
	v, _ := data[actorKeyIsGlobal].(uint8)
	return v != 0
}

func vec(p mgl32.Vec3) behavior.Vec3 { return behavior.Vec3{X: p[0], Y: p[1], Z: p[2]} }

func mglVec(p behavior.Vec3) mgl32.Vec3 { return mgl32.Vec3{p.X, p.Y, p.Z} }

// added builds the mob from its definition and spawn event once it is in the world, so who sees
// it is told at once what it is: as on BDS 1.26.70, where the first packet of a baby has its
// scale and flag, before its first tick.
func (m *Mob) added(e *world.Entity) {
	if m.gone {
		return
	}
	m.m.Build(e.Region())
	if m.isWither() && m.witherNew {
		m.witherNew = false
		m.witherSpawned()
	}
	if m.needEquip {
		m.equipFromTable()
	}
}

// physics moves the mob by what it decided last tick: the physics phase, maybe on another
// core while other mobs move too. It changes only the mob; the rest waits for apply.
func (m *Mob) physics(e *world.Entity) {
	m.ended = false
	r := e.Region()
	if r == nil || m.gone {
		return
	}
	m.ended = m.m.TickPhysics(r)
}

// publish shows the other mobs where the mob moved to before they think.
func (m *Mob) publish(*world.Entity) {
	if !m.gone {
		m.m.Publish()
	}
}

// goals runs the mob's goal selector, one mob at a time on the region's goroutine.
func (m *Mob) goals(e *world.Entity) {
	if e.Region() == nil || m.gone {
		return
	}
	if w := m.wither; w != nil && w.Flies() && !m.m.Dead() {
		m.witherFly(m.s.Actor(e.Region(), m.m.Target()))
	}
	m.m.Goals()
}

// think runs the mob's AI after every mob has moved: the think phase, maybe on another core
// while other mobs think too. It changes only the mob; the rest waits for apply.
func (m *Mob) think(e *world.Entity) {
	r := e.Region()
	if r == nil || m.gone {
		return
	}
	if m.m.Tick() {
		m.ended = true
	}
	m.thinkHazards(r)
}

// apply does what the mob decided this tick, in the region's order (EntityConfig.Input): its queued
// effects, the void check, the shared hazards (fire, lava, contact blocks, landing) and the
// move of its entity.
func (m *Mob) apply(e *world.Entity) {
	if e.Region() == nil || m.gone {
		return
	}
	if m.leavesPeace() {
		m.s.entityRemoved(e, RemoveDespawned)
		m.remove(e)
		return
	}
	m.playEarly(e)
	m.m.Apply()
	m.elderCurse(e.Region())
	m.ears.tick(m, e.Region())
	m.syncHands()
	m.syncAttrs()
	m.syncProperties()
	if m.m.Seats() != nil {
		settleRiders(m)
		checkRidden(m, e.Region())
	}
	if !m.m.Dead() && len(*m.m.Effects()) > 0 {
		m.tickEffects()
	}
	if !m.m.Dead() {
		m.tickWitch()
	}
	if m.m.Type() == entityname.Strider {
		m.tickStriderRide(e.Region())
	}
	if m.tickWither(e.Region()); m.gone {
		return
	}
	m.tickDragonBar(e.Region())
	if m.m.Dead() && m.m.LeashHolder() != behavior.NoID {
		m.dropLeashOnDeath(e.Region())
	}
	if m.m.Dead() {
		// A death that skipped hurt (health set to 0) drops the inventory here; it runs once.
		m.dropInventoryOnDeath(e.Region())
	}
	if m.m.Dead() && m.isDragon() {
		m.dragonDeathTick(e)
	}
	if m.ended {
		// A despawned mob (a creeper that blew up) leaves no experience, as in BDS.
		if r := e.Region(); r != nil && m.m.Dead() {
			m.dropExperience(r)
		} else if !m.m.Dead() {
			m.takeChildren(r)
			m.s.entityRemoved(e, RemoveDespawned)
		}
		m.remove(e)
		return
	}
	if m.needEquip {
		m.equipFromTable()
	}
	if m.s.checkVoid(e); m.gone || e.Region() == nil || m.m.Dead() {
		return
	}
	// A mob still arriving from a portal stands where the other side's numbers put it,
	// often inside rock, so nothing there hurts it yet.
	if m.portal.arrival == nil {
		if m.tickHazards(e.Region()); m.gone || e.Region() == nil {
			return
		}
	}
	if m.tickPortal(e.Region()); m.gone || e.Region() == nil {
		return
	}
	if m.stand != nil {
		m.tickArmorStand(e.Region())
	}
	m.tickTrades(e.Region())
	m.tickAimTarget(e.Region())
	if m.m.Kinetic() != nil {
		m.tickKinetic(e.Region())
	}
	b := m.m.Body()
	pitch, yaw, head, _ := m.m.Rotation()
	if !moveVehicle(m, world.Movement{Pos: mglVec(b.Pos), Rot: world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: head}, OnGround: b.OnGround, Tick: e.Tick()}) {
		m.m.SetPos(vec(e.Position()))
		b.Vel = behavior.Vec3{}
	}
	if m.m.TakeTeleport() {
		m.sendTeleport(e)
	}
}

func (m *Mob) remove(e *world.Entity) {
	m.closeTrade()
	if m.wither != nil {
		m.bossBarGone(&m.wither.bar) // the wither takes its boss bar from everyone
	}
	m.dragonGone()
	m.m.Unlink()
	letOffAll(m)
	m.gone = true
	m.leaveVillage(e.Region(), nil)
	e.Remove()
}

// OutOfWorld removes the mob in the void.
func (m *Mob) OutOfWorld(_ *Host, e *world.Entity) { m.remove(e) }

// Ignite is a melee hit's can_spread_on_fire: the target, a player or a mob, burns for at
// least seconds.
func (m *Mob) Ignite(_ *mob.Mob, target behavior.ID, seconds int32) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	switch e := m.s.entityByID(r, target).(type) {
	case *Mob:
		e.SetOnFire(seconds)
	case *Player:
		e.SetOnFire(seconds)
	}
}

// Swing is the attack goals' swing. BDS's melee goal swings and sends ActorEvent 4 (data
// 0) only while the mob holds an item (1.26.60); the hit itself sends one more (swingEvent).
func (m *Mob) Swing(*mob.Mob) {
	if !m.m.Equipment(mob.EquipMainhand).Empty() {
		m.swingEvent()
	}
}

// swingEvent shows the mob's arm swing: ActorEvent 4 with data 0, which BDS broadcasts from
// BDS's callers. Mobs ignore the player's Animate swing.
func (m *Mob) swingEvent() {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(&packet.ActorEvent{EntityRuntimeID: m.entity.RuntimeID(), EventType: packet.ActorEventStartAttacking})
}

// Sound plays a level sound event the mob made, for those who see it.
func (m *Mob) Sound(_ *mob.Mob, name string, at behavior.Vec3) {
	m.soundNamed(name, at)
}

// soundNamed plays the level sound event of the name; before players see the mob, it waits until
// they do.
func (m *Mob) soundNamed(name string, at behavior.Vec3) {
	if name == "" {
		return
	}
	pk := soundEvent{name: name, pos: mglVec(at), extra: -1, entity: m.m.Type(), actor: int64(m.m.ID()), baby: m.m.Baby()}.packet()
	switch {
	case !m.seen:
		m.early = append(m.early, pk)
	case m.entity.Region() != nil:
		m.entity.Send(pk)
	}
}

// playEarly plays the sounds the mob made before players saw it. Runs: Apply.
func (m *Mob) playEarly(e *world.Entity) {
	if m.seen {
		return
	}
	m.seen = true
	for _, pk := range m.early {
		e.Send(pk)
	}
	m.early = nil
}

// Splash implements mob.SplashHooks: the mob's splash as it gets into water, to those who
// see it, matching BDS.
func (m *Mob) Splash(_ *mob.Mob, at behavior.Vec3, data int32) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(soundEvent{name: packet.SoundEventSplash, pos: mglVec(at), extra: data, entity: m.m.Type()}.packet())
}

// ActorEvent sends an actor event about the mob, with its data, to those who see it.
func (m *Mob) ActorEvent(_ *mob.Mob, id int, data int32) {
	if m.entity == nil || m.entity.Region() == nil || id < 0 || id > math.MaxUint8 {
		return
	}
	m.entity.Send(actorEventData(m.entity.RuntimeID(), uint8(id), data))
}

// --- player hits mob ---

// useOnMob is a use on actor transaction aimed at a mob: an attack hits it with BDS's
// player attack damage (attribute, weapon, enchantments, effects, critical hit), a click
// does nothing yet. False if it was not aimed at a mob.
func (p *Player) useOnMob(d *protocol.UseItemOnEntityTransactionData) bool {
	o := p.mobNear(d.TargetEntityRuntimeID)
	if o == nil && d.ActionType == protocol.UseItemOnEntityActionInteract {
		o = p.dyingOrLiveNPC(d.TargetEntityRuntimeID)
	}
	if o == nil {
		return false
	}
	if d.ActionType == protocol.UseItemOnEntityActionInteract && o.stand != nil {
		p.interactArmorStand(o, d)
		return true
	}
	if d.ActionType == protocol.UseItemOnEntityActionInteract {
		p.interactMob(o, d)
		return true
	}
	if d.ActionType != protocol.UseItemOnEntityActionAttack {
		return true
	}
	if !p.selectSlot(d.HotBarSlot, d.HeldItem.Stack.NetworkID) {
		p.sendHeld()
		p.flush()
		return true
	}
	pos := p.entity.Position()
	limit := float32(attackRange)
	if p.creative() {
		limit = attackRangeCreative
	}
	if pos.Sub(d.Position).Len() > attackFromRange || pos.Sub(o.entity.Position()).Len() > limit {
		return true
	}
	p.attackMob(o)
	return true
}

// mobNear finds a living mob near the player by its runtime ID, in the player's region.
func (p *Player) mobNear(id uint64) *Mob {
	if o := p.mobIn(id, attackScan); o != nil && !o.m.Dead() {
		return o
	}
	return nil
}

// mobIn finds a mob, dying ones too, at most far blocks along each axis from the player by its runtime ID, in
// the player's region.
func (p *Player) mobIn(id uint64, far float32) *Mob {
	r := p.entity.Region()
	if r == nil {
		return nil
	}
	pos := p.entity.Position()
	p.touching = r.AppendEntitiesIn(p.touching[:0], pos[0]-far, pos[2]-far, pos[0]+far, pos[2]+far)
	defer clear(p.touching)
	for _, e := range p.touching {
		if e.RuntimeID() != id {
			continue
		}
		if o, ok := e.Owner().(*Mob); ok && !o.gone {
			return o
		}
	}
	return nil
}

// --- mob.Env ---

// mobScratch is a buffer for entity scans of the mob runtime. Scans run while many mobs
// think at once, so each takes its own from the Host's pool and gives it back.
type mobScratch struct {
	list []*world.Entity
	pool *sync.Pool
}

func (s *Host) scratch() *mobScratch {
	if sc, ok := s.mobScratch.Get().(*mobScratch); ok {
		return sc
	}
	return &mobScratch{pool: &s.mobScratch}
}

func (sc *mobScratch) done() {
	clear(sc.list)
	sc.list = sc.list[:0]
	sc.pool.Put(sc)
}

var (
	_ mob.Env           = (*Host)(nil)
	_ mob.VehicleLeaver = playerActor{}
	_ mob.Hooks         = (*Mob)(nil)
	_ mob.MovingActor   = playerActor{}
	_ behavior.Actor    = playerActor{}
)

var _ mob.HurtHooks = (*Mob)(nil)
