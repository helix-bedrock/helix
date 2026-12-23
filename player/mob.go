package player

import (
	"encoding/json"
	"maps"
	"math"
	"reflect"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The engine side of mobs: the Host answers the mob runtime's questions (mob.Env), and Mob
// is a mob's entity, its packets and the hits between mobs and players. What a mob does is
// all in its definition, run by package mob.
//
// Mobs are saved with their chunk in BDS's actor format (mob_save.go); natural spawning is
// in mob_natural_spawn.go, monster spawners in block_spawner.go, despawning in mob/despawn.go. Mobs are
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
	s.setUpVillages(village.Vanilla())
	if err := s.loadTradeTables(); err != nil {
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
	// effectTable is the effects the mob's were last matched with (effectsRedefined).
	effectTable *map[int32]*Effect
	// hazards are the hazard blocks its box touched when it thought (thinkHazards).
	hazards thoughtHazards
	// surface is set for a mob the natural spawner put on the surface; the spawner counts
	// surface and underground mobs apart.
	surface bool
	// sentAttrs are the attributes viewers were last sent (mob_attrs.go).
	sentAttrs mobAttrs
	// sentBody is the body armour viewers were last sent (mob_attrs.go).
	sentBody ItemStack
	// sentProps are the property values viewers were last sent (mob_props.go).
	sentProps []definition.Value
	// sentData is the actor data viewers were last sent, so FlagsChanged sends only the keys
	// that changed, as BDS does.
	sentData protocol.EntityMetadata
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
	// chargedBlast is set while a charged creeper's blast hurts the mob, so its death drops its head.
	chargedBlast bool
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
	absorption, absorbed float32
	// trades are a villager's offers (container_trade.go), nil without a trade table.
	trades *villagerTrades
	// persisting are offers kept on the actor through a transformation into a mob without a
	// trade table (a villager turned zombie), and cured is set on a cured villager until its
	// trade table appears to take the cured discount (mob_cure.go).
	persisting *villagerTrades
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

// Type is the mob's entity type.
func (m *Mob) Type() string { return m.m.Type() }

// Health is the mob's health.
func (m *Mob) Health() float32 { return m.m.HealthValue() }

// SpawnMob adds a mob of the type with its feet at pos, as a spawned mob (its definition's
// minecraft:entity_spawned event runs). False if the type has no definition. Runs:
// anywhere.
func (s *Host) SpawnMob(d *world.Dimension, typ string, pos mgl32.Vec3, yaw float32) (*Mob, bool) {
	if s.mobs == nil {
		return nil, false
	}
	o, ok := s.newMob(typ, pos, yaw, definition.InitSpawned, "")
	if !ok {
		return nil, false
	}
	o.add(d)
	return o, true
}

// SpawnMobEvent is SpawnMob with event run in place of minecraft:entity_spawned, as
// /summon's spawn event does (minecraft:as_ranged_adult gives a drowned its trident). An
// empty event is SpawnMob. Runs: anywhere.
func (s *Host) SpawnMobEvent(d *world.Dimension, typ string, pos mgl32.Vec3, yaw float32, event string) (*Mob, bool) {
	if event == "" {
		return s.SpawnMob(d, typ, pos, yaw)
	}
	o, ok := s.newMob(typ, pos, yaw, definition.InitEvent, event)
	if !ok {
		return nil, false
	}
	o.add(d)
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
	}
	return o, true
}

// add puts a mob from newMob in the dimension at its current position.
func (o *Mob) add(d *world.Dimension) {
	// Set before the entity goes live: its region may tick it before Add returns.
	o.entity = d.NewEntity(o.config(o.start()))
	o.boxed()
	d.Add(o.entity)
}

// start is where the mob is put into the world, which its movement is sent from.
func (o *Mob) start() (mgl32.Vec3, world.Rotation) {
	pos := mglVec(o.m.Pos())
	_, yaw, head, _ := o.m.Rotation()
	rot := world.Rotation{Yaw: yaw, HeadYaw: head}
	o.moves.start(pos, rot, actorMoveDropped, actorMoveFar)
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
		Owner: o, Actor: true, Added: o.added, Spawn: o.spawnPackets, Move: o.movePacket, Physics: o.physics, Publish: o.publish, Serial: o.goals, Think: o.think, Input: o.apply, Save: o.saveEntity,
		TickAnywhere: o.isGlobal(), StaySeen: o.staySeen(),
	}
}

// staySeen keeps an ender dragon shown to a player once it was sent, however far it flies,
// as BDS does for its autonomous actors: the dragon is always autonomous, and BDS keeps such
// an actor on a client that has it until the actor is gone, not only while it is inside the
// player's entity disc. The client needs the dragon to show its boss bar and the End fog, so
// they stay for the whole fight. Nil (the disc only) for every other mob.
func (o *Mob) staySeen() func(*world.Entity) bool {
	if o.m.Type() != entityname.EnderDragon {
		return nil
	}
	return func(*world.Entity) bool { return true }
}

// isGlobal reports whether the mob is a global actor, as in BDS: it ticks every tick
// wherever it is, not only in a player's simulation zone. The ender dragon always is, so it
// flies while the players stand on the End's platform, further out than they simulate; any
// other mob is when it was loaded with the IsGlobal flag set.
func (o *Mob) isGlobal() bool {
	return o.global || o.m.Type() == entityname.EnderDragon
}

// savedGlobal reports whether an actor's saved data has BDS's IsGlobal flag set.
func savedGlobal(data map[string]any) bool {
	v, _ := data[actorKeyIsGlobal].(uint8)
	return v != 0
}

func vec(p mgl32.Vec3) behavior.Vec3 { return behavior.Vec3{X: p[0], Y: p[1], Z: p[2]} }

func mglVec(p behavior.Vec3) mgl32.Vec3 { return mgl32.Vec3{p.X, p.Y, p.Z} }

// metadata is the mob's actor data: flags, size, air, its target's unique ID (0 for none,
// as BDS writes it) and what its components wrote.
func (m *Mob) metadata() protocol.EntityMetadata {
	md := make(protocol.EntityMetadata, 16)
	m.fillMetadata(md)
	return md
}

// fillMetadata writes the mob's actor data (see metadata) into md, which should be empty.
func (m *Mob) fillMetadata(md protocol.EntityMetadata) {
	f := m.m.Flags()
	w, h := m.m.SyncedSize()
	air, maxAir := m.m.Air()
	md[protocol.EntityDataKeyFlags] = int64(f[0])    //nolint:gosec // a bit set sent as int64
	md[protocol.EntityDataKeyFlagsTwo] = int64(f[1]) //nolint:gosec // a bit set sent as int64
	md[protocol.EntityDataKeyWidth], md[protocol.EntityDataKeyHeight] = w, h
	md[protocol.EntityDataKeyScale] = m.m.Scale()
	md[protocol.EntityDataKeyAirSupply], md[protocol.EntityDataKeyAirSupplyMax] = air, maxAir
	md[protocol.EntityDataKeyTarget] = targetData(m.m.Target())
	md[protocol.EntityDataKeyVisibleMobEffects] = m.visibleEffects()
	// The ambient sound timing every BDS actor sends (actorDefaults); the client plays
	// the mob's ambient sound from it. minecraft:ambient_sound_interval overrides it below.
	md[protocol.EntityDataKeyAmbientSoundInterval] = float32(8)
	md[protocol.EntityDataKeyAmbientSoundIntervalRange] = float32(16)
	md[protocol.EntityDataKeyAmbientSoundEventName] = "ambient"
	if v, ok := mob.FlierAmbientInterval(m.m.Type()); ok {
		md[protocol.EntityDataKeyAmbientSoundInterval] = v
	}
	if v, ok := mob.ZombieAux(m.m.Type()); ok {
		md[protocol.EntityDataKeyAuxValueData] = v
	}
	for _, d := range m.m.ActorData() {
		md[uint32(d.Key)] = dataWireValue(uint32(d.Key), d.Value) //nolint:gosec // actor data keys are small
	}
	if m.stand != nil {
		md[protocol.EntityDataKeyPoseIndex] = m.stand.pose
	}
	m.witherData(md)
}

// targetData is a target as actor data 6: its unique ID, or 0 for none as BDS writes it.
// The client raises a skeleton's bow for any other value, so NoID (-1) must not go out.
func targetData(id behavior.ID) int64 {
	if id == behavior.NoID {
		return 0
	}
	return int64(id)
}

// spawnPackets show the mob. Not yet compared with what BDS sends.
func (m *Mob) spawnPackets(e *world.Entity) []packet.Packet {
	pitch, yaw, head, body := m.m.Rotation()
	if m.m.IsShulker() && m.shownOnce {
		yaw, head, body = 0, 0, 0
	}
	m.shownOnce = true
	a := m.currentAttrs()
	m.sentAttrs, m.sentBody = a, m.bodyItem()
	attrs := []protocol.AttributeValue{
		{Name: "minecraft:health", Value: m.m.HealthValue(), Max: a.maxHealth},
		{Name: attrMovementName, Value: a.speed, Max: math.MaxFloat32},
	}
	// A rider's client jumps a horse it steers by the horse's jump strength.
	if a.hasJump {
		attrs = append(attrs, protocol.AttributeValue{Name: attrJumpStrengthName, Value: a.jump, Max: max(a.jumpMax, a.jump)})
	}
	md := m.shownData()
	pks := m.spawnEquipment([]packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: m.m.Type(),
		Position: e.Position(), Velocity: mglVec(m.m.Body().Vel),
		Pitch: pitch, Yaw: yaw, HeadYaw: head, BodyYaw: body,
		Attributes: attrs, EntityMetadata: md, EntityLinks: m.rideLinks(e),
		EntityProperties: m.spawnProperties(),
	}})
	if m.wither != nil {
		// BDS 1.26.70 follows a wither's AddActor with its whole actor data again (recorded).
		// Without it a client that gets the wither back, after it left the client's range,
		// plays the charge-up again (shield and spin, reported in game): the client starts
		// a new wither charging and the spawning frames in the AddActor alone do not stop it.
		// Whether BDS does this for every mob was not recorded.
		pks = append(pks, &packet.SetActorData{EntityRuntimeID: e.RuntimeID(), EntityMetadata: md})
	}
	return pks
}

// movePacket sends its move with BDS's actor movement sync, head yaw included.
func (m *Mob) movePacket(e *world.Entity) packet.Packet {
	m.moves.update(e, mglVec(m.m.Body().Vel))
	return nil
}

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
		m.equipFromTable(e.Region())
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
	if w := m.wither; w != nil && w.spawn == 0 && w.dying == 0 && w.stun <= 1 && !m.m.Dead() {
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
	m.m.Tick()
	m.thinkHazards(r)
}

// apply does what the mob decided this tick, in the region's order (EntityConfig.Input): its queued
// effects, the void check, the shared hazards (fire, lava, contact blocks, landing) and the
// move of its entity.
func (m *Mob) apply(e *world.Entity) {
	if e.Region() == nil || m.gone {
		return
	}
	m.m.Apply()
	m.elderCurse(e.Region())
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
	if m.m.Dead() && m.m.Type() == entityname.EnderDragon {
		m.dragonDeathTick(e)
	}
	if m.ended {
		// A despawned mob (a creeper that blew up) leaves no experience, as in BDS.
		if r := e.Region(); r != nil && m.m.Dead() {
			m.dropExperience(r)
		} else if !m.m.Dead() {
			m.s.entityRemoved(e, RemoveDespawned)
		}
		m.remove(e)
		return
	}
	if m.needEquip {
		m.equipFromTable(e.Region())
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
	if m.m.Kinetic() != nil {
		m.tickKinetic(e.Region())
	}
	b := m.m.Body()
	pitch, yaw, head, _ := m.m.Rotation()
	if !e.Apply(world.Movement{Pos: mglVec(b.Pos), Rot: world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: head}, OnGround: b.OnGround, Tick: e.Tick()}) {
		m.m.SetPos(vec(e.Position()))
		b.Vel = behavior.Vec3{}
	}
	if m.m.TakeTeleport() {
		m.sendTeleport(e)
	}
}

// sendTeleport tells the mob's viewers it teleported, as BDS does with a
// MoveActorAbsolute marked as a teleport: the client snaps it there with its rotation, body
// included, instead of walking it over. The delta sync starts again from there. It is sent
// only when the place or rotation changed, so a mob held in place (a sleeping villager is
// teleported every tick) costs nothing.
func (m *Mob) sendTeleport(e *world.Entity) {
	pos, rot := e.Position(), e.Rotation()
	if pos == m.moves.pos && rotationByte(rot.Pitch) == rotationByte(m.moves.rot.Pitch) &&
		rotationByte(rot.Yaw) == rotationByte(m.moves.rot.Yaw) && rotationByte(rot.HeadYaw) == rotationByte(m.moves.rot.HeadYaw) {
		return
	}
	m.moves.pos, m.moves.rot, m.moves.ground = pos, rot, e.OnGround()
	flags := byte(packet.MoveFlagTeleport)
	if e.OnGround() {
		flags |= packet.MoveFlagOnGround
	}
	pk := &packet.MoveActorAbsolute{EntityRuntimeID: e.RuntimeID(), Flags: flags, Position: pos, Rotation: mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw}}
	e.EachSeer(func(p *world.Entity) { p.SendTo(pk) })
}

func (m *Mob) remove(e *world.Entity) {
	m.closeTrade()
	m.witherGone()
	m.dragonGone()
	m.m.Unlink()
	letOffAll(m)
	m.gone = true
	e.Remove()
}

// OutOfWorld removes the mob in the void.
func (m *Mob) OutOfWorld(_ *Host, e *world.Entity) { m.remove(e) }

// hurt takes damage from an attacker (nil for none), shows the hurt or death and pushes
// the mob away from the attacker. It reports the damage taken.
func (m *Mob) hurt(amount float32, by *Player, cause DamageCause) float32 {
	if m.entity == nil {
		// Not in the world yet: a plugin holding a mob its MobSpawnEvent was about.
		return 0
	}
	r := m.entity.Region()
	if r == nil || m.gone {
		return 0
	}
	if m.stand != nil {
		return m.standHurt(by, cause)
	}
	id := behavior.NoID
	if by != nil && by.entity != nil {
		id = behavior.ID(by.entity.UniqueID())
		m.lastPlayer = by
	}
	returned := m.fireballReturned(by)
	if returned {
		amount = returnedFireballDamage
	}
	m.joinBossParty(by)
	dealt := m.hurtBy(amount, id, cause)
	if returned {
		by.awardAchievement(protocol.AchievementReturnToSender)
	}
	if dealt <= 0 {
		return 0
	}
	if m.sniped(by, cause) {
		by.awardAchievement(protocol.AchievementSniperDuel)
	}
	if m.iceBalled(by) {
		by.awardAchievement(protocol.AchievementWhatGoesAroundComesAround)
	}
	if by != nil {
		by.hurtMob(m.m.ID())
	}
	if by != nil && by.entity != nil {
		away := m.entity.Position().Sub(by.feet())
		v := by.knockbackStep(mglVec(m.m.Body().Vel), away[0], away[2], by.Tuning(TuneKnockbackPush), by.Tuning(TuneKnockbackLift))
		m.m.Knock(vec(v))
		m.entity.Send(&packet.SetActorMotion{EntityRuntimeID: m.entity.RuntimeID(), Velocity: v, Tick: m.entity.Tick()})
	}
	return dealt
}

// hurtBy hurts the mob by the entity with ID by (behavior.NoID for none) and shows the
// hurt, or the death and its drops. It reports the damage taken, absorption's share too.
func (m *Mob) hurtBy(amount float32, by behavior.ID, cause DamageCause) float32 {
	return m.hurtWith(amount, by, cause, false)
}

// hurtWith is hurtBy, with the mob's hurt time skipped when ignoreCooldown is set.
func (m *Mob) hurtWith(amount float32, by behavior.ID, cause DamageCause, ignoreCooldown bool) float32 {
	r := m.entity.Region()
	if r == nil || m.gone {
		return 0
	}
	m.spikes(r, by, cause)
	tick := uint64(max(r.CurrentTick(), 0)) //nolint:gosec // clamped
	var dealt float32
	wasDying := m.m.DragonDying()
	m.absorbed = 0
	if ignoreCooldown {
		dealt = m.m.HurtIgnoringCooldown(amount, by, int(cause), tick)
	} else {
		dealt = m.m.Hurt(amount, by, int(cause), tick)
	}
	// A hurt that absorption took whole still landed.
	dealt += m.absorbed
	if dealt <= 0 {
		return 0
	}
	if cause == DamageFall && m.m.Type() == entityname.Pig {
		m.awardPigFall(r)
	}
	// BDS takes Absorption away once its health is used up.
	if m.absorption <= 0 {
		m.removeEffect(EffectAbsorption)
	}
	switch {
	case m.m.DragonDying() && !wasDying:
		// The hit that sends the dragon to die at the podium shows as its death already.
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventDeath))
		m.bossFact(r)
	case m.m.Type() == entityname.EnderDragon && cause == DamageSelfDestruct:
		// /kill is no hurt to the dragon: only the death event below is sent.
	default:
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventHurt))
	}
	if m.isGolem() {
		m.golemCracked(dealt)
	}
	m.effectsHurt(cause)
	m.thornsHurt(r, by, cause)
	m.witherHurt(r, dealt, by)
	if m.m.Dead() && !m.died {
		m.died = true
		m.effectsDied()
		if m.witherDied(cause) {
			m.bossFact(r)
			return dealt
		}
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventDeath))
		m.dropsOfDeath(r, cause)
		m.postDeathEvent(r)
		m.killFact(r, int64(by), cause)
		if k := m.killerMob(r); k != nil {
			k.CelebrateKill(r, m.m)
		}
		m.helpKiller(r, by)
	}
	return dealt
}

// feet is where the player stands: its entity's position is its eyes.
func (p *Player) feet() mgl32.Vec3 {
	return p.entity.Position().Sub(mgl32.Vec3{0, posHeight, 0})
}

// --- mob.Hooks ---

// Attack is the mob's melee hit: on a player its attack damage through the TakeHit system
// (scaled by the difficulty there), after its weapon's Knockback push and after-attack
// enchantments, then a push away from the mob; on another mob, attackMob.
func (m *Mob) Attack(_ *mob.Mob, target behavior.ID) (hit, killed bool) {
	// BDS swings and broadcasts ActorEvent 4 before it
	// looks at the target.
	m.swingEvent()
	r := m.entity.Region()
	if r == nil {
		return false, false
	}
	if m.isGolem() {
		defer m.golemSound(soundGolemThrow)
	}
	if o, ok := m.s.entityByID(r, target).(*Mob); ok {
		hit, killed = m.attackMob(o)
		if hit && m.isGolem() {
			m.golemThrowMob(o)
		}
		return hit, killed
	}
	p, ok := m.s.entityByID(r, target).(*Player)
	if !ok || p.entity == nil || p.dead() {
		return false, false
	}
	// BDS runs the weapon's after-attack enchantments (Fire Aspect, Bane) before the hurt, so
	// they land even when the hurt is refused; its Knockback push comes first.
	m.weaponKnockback(p)
	m.afterAttack(p)
	if !m.hitPlayer(r, p, m.meleeDamage(p), true) {
		return false, false
	}
	if m.isGolem() {
		m.golemThrowPlayer(p)
	}
	return true, p.dead()
}

// hitPlayer hurts p by damage through the TakeHit system, then, when knock is set, pushes it
// away from the mob with the weapon's extra knockback. False if the hit did nothing.
func (m *Mob) hitPlayer(r *world.Region, p *Player, damage float32, knock bool) bool {
	return m.hitPlayerCause(r, p, damage, DamageEntityAttack, knock)
}

// hitPlayerCause is hitPlayer with another cause than an entity attack (an evoker's fangs).
func (m *Mob) hitPlayerCause(r *world.Region, p *Player, damage float32, cause DamageCause, knock bool) bool {
	h := NewHit(p, damage, DamageSource{Cause: cause, Mob: m.m.Type(), By: m, Name: m.displayName()})
	if !p.s.game.sys.TakeHit(h) {
		return false
	}
	p.hurtByMob(m.m.ID())
	if knock && !p.dead() {
		feet := p.feet()
		away := feet.Sub(m.entity.Position())
		resist := max(1-p.attributes.get(attrKnockbackResistance), 0) * p.Tuning(TuneKnockbackTakenScale)
		def := hitPush{push: p.Tuning(TuneKnockbackPush), lift: p.Tuning(TuneKnockbackLift), liftCap: p.Tuning(TuneKnockbackCap), retain: p.Tuning(TuneKnockbackRetain)}
		k := m.hitKnockback(r, behavior.ID(p.entity.UniqueID()), feet, playerHeight, damage, def)
		vel := knockbackOf(p.move.velocity, away[0], away[2], k.push*resist, k.lift*resist, k.retain, p.Tuning(TuneKnockbackLiftScale), k.liftCap)
		p.move.velocity = vel
		p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
		p.flush()
	}
	return true
}

// attackMob is the mob's melee hit on another mob (a zombie on a villager): its attack
// damage as an entity attack from the mob, with the server's knockback tuning, as a
// player's hit on a mob pushes it; difficulty scales only hits on players.
func (m *Mob) attackMob(o *Mob) (hit, killed bool) {
	r := m.entity.Region()
	if o == m || o.entity == nil || o.Dead() || o.stand != nil || r == nil {
		return false, false
	}
	m.weaponKnockback(o) // before the hurt, as for a player target
	m.afterAttack(o)
	if !m.hitMob(r, o, m.meleeDamage(o), true) {
		return false, false
	}
	return true, o.Dead()
}

// hitMob hurts o by damage as an entity attack from the mob, then, when knock is set, pushes
// it with the server's knockback tuning. False if the hit did nothing.
func (m *Mob) hitMob(r *world.Region, o *Mob, damage float32, knock bool) bool {
	return m.hitMobCause(r, o, damage, DamageEntityAttack, knock)
}

// hitMobCause is hitMob with another cause than an entity attack (an evoker's fangs).
func (m *Mob) hitMobCause(r *world.Region, o *Mob, damage float32, cause DamageCause, knock bool) bool {
	dealt := o.hurtBy(damage, behavior.ID(m.entity.UniqueID()), cause)
	if dealt <= 0 {
		return false
	}
	if knock && !o.Dead() {
		s := m.s
		away := o.entity.Position().Sub(m.entity.Position())
		b := o.m.Box()
		def := hitPush{push: s.Tuning(TuneKnockbackPush), lift: s.Tuning(TuneKnockbackLift), liftCap: s.Tuning(TuneKnockbackCap), retain: s.Tuning(TuneKnockbackRetain)}
		k := m.hitKnockback(r, o.m.ID(), mgl32.Vec3{o.entity.Position()[0], b.Min.Y, o.entity.Position()[2]}, b.Max.Y-b.Min.Y, dealt, def)
		v := knockbackOf(mglVec(o.m.Body().Vel), away[0], away[2], k.push, k.lift, k.retain, s.Tuning(TuneKnockbackLiftScale), k.liftCap)
		o.m.Knock(vec(v))
		o.entity.Send(&packet.SetActorMotion{EntityRuntimeID: o.entity.RuntimeID(), Velocity: v, Tick: o.entity.Tick()})
	}
	return true
}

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
func (m *Mob) Sound(_ *mob.Mob, n int, at behavior.Vec3) {
	name := mob.SoundName(n)
	if name == "" || m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(soundEvent{name: name, pos: mglVec(at), extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID()}.packet())
}

// Splash implements mob.SplashHooks: the splash sound of the mob getting into water, with
// no entity type, to those who see it, matching BDS.
func (m *Mob) Splash(_ *mob.Mob, at behavior.Vec3, data int32) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(soundEvent{name: packet.SoundEventSplash, pos: mglVec(at), extra: data}.packet())
}

// ActorEvent sends an actor event about the mob to those who see it.
func (m *Mob) ActorEvent(_ *mob.Mob, id int) {
	if m.entity == nil || m.entity.Region() == nil || id < 0 || id > math.MaxUint8 {
		return
	}
	m.entity.Send(actorEvent(m.entity.RuntimeID(), uint8(id)))
}

// Hurt is damage the mob's own state deals it (drowning, burning, hurt_on_condition).
func (m *Mob) Hurt(_ *mob.Mob, amount float32, cause int) {
	if m.entity == nil {
		return
	}
	m.hurt(amount, nil, DamageCause(cause))
}

// FlagsChanged sends the keys of the mob's actor data that changed since viewers were last
// sent it, as BDS does (recorded on 1.26.70: after the AddActor, a wither's updates carry only
// its flags and its charge-up count). Spawning frames is shown in the AddActor only.
func (m *Mob) FlagsChanged(*mob.Mob) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	if m.mdScratch == nil {
		m.mdScratch = make(protocol.EntityMetadata, 16)
	}
	md := m.mdScratch
	clear(md)
	m.fillMetadata(md)
	delete(md, protocol.EntityDataKeySpawningFrames)
	if m.sentData == nil {
		m.sentData = protocol.EntityMetadata{}
	}
	// changed goes out in a packet, so it is made only when something changed.
	var changed protocol.EntityMetadata
	for k, v := range md {
		if old, ok := m.sentData[k]; !ok || !sameData(old, v) {
			if changed == nil {
				changed = protocol.EntityMetadata{}
			}
			changed[k] = v
			m.sentData[k] = v
		}
	}
	if len(changed) > 0 {
		m.entity.Send(actorData(m.entity.RuntimeID(), changed))
	}
}

// shownData is the mob's whole actor data for an AddActor. The first one is also what later
// changes are compared with; a later viewer's must not reset it, or earlier viewers would
// miss a change made since the last update.
func (m *Mob) shownData() protocol.EntityMetadata {
	md := m.metadata()
	if m.sentData == nil {
		m.sentData = maps.Clone(md)
	}
	return md
}

// sameData reports whether two actor data values are equal; values that cannot be compared
// with == (NBT maps, lists) are compared deeply.
func sameData(a, b any) bool {
	if a == nil || b == nil || !reflect.TypeOf(a).Comparable() || !reflect.TypeOf(b).Comparable() {
		return reflect.DeepEqual(a, b)
	}
	return a == b
}

// --- player hits mob ---

// useOnMob is a use on actor transaction aimed at a mob: an attack hits it with BDS's
// player attack damage (attribute, weapon, enchantments, effects, critical hit), a click
// does nothing yet. False if it was not aimed at a mob.
func (p *Player) useOnMob(d *protocol.UseItemOnEntityTransactionData) bool {
	o := p.mobNear(d.TargetEntityRuntimeID)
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

// attackMob is the player's melee attack on a mob, BDS's player attack: the abilities rule,
// the hit's parts, the mob's hurt, then the mace's smash and what the hit costs the attacker
// and its item, and the sound.
func (p *Player) attackMob(o *Mob) {
	if !p.abilities.Flag(AbilityAttackMobs) {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := p.entity.Position()
	h := p.s.game.sys.AttackParts(p, o)
	sound := packet.SoundEventAttackNoDamage
	if h != nil {
		critical := h.Critical()
		if o.hurt(h.addBonuses(h.Base), p, DamageEntityAttack) > 0 {
			sound = packet.SoundEventAttackStrong
			if critical {
				sound = packet.SoundEventAttackCritical
				o.entity.Send(&packet.Animate{ActionType: packet.AnimateActionCriticalHit, EntityRuntimeID: o.entity.RuntimeID(), Data: critEventData})
			}
			if k := h.Part(PartKnockback, 0); k != nil && !k.Off {
				o.pushExtra(p.entity.Rotation().Yaw, k.Value*k.Scale)
			}
			p.maceSmash(r, o.entity)
			h.attackerAfter(o)
		}
	}
	playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: pos, extra: -1, entity: entityname.Player}, p.viewer)
	p.flush()
}

// mobNear finds a mob near the player by its runtime ID, in the player's region.
func (p *Player) mobNear(id uint64) *Mob {
	r := p.entity.Region()
	if r == nil {
		return nil
	}
	pos := p.entity.Position()
	p.touching = r.AppendEntitiesIn(p.touching[:0], pos[0]-attackScan, pos[2]-attackScan, pos[0]+attackScan, pos[2]+attackScan)
	defer clear(p.touching)
	for _, e := range p.touching {
		if e.RuntimeID() != id {
			continue
		}
		if o, ok := e.Owner().(*Mob); ok && !o.gone && !o.m.Dead() {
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

// actorOf is the entity as the mob runtime sees it: players and mobs, nil for the rest. A
// mob is its snapshot, since it may be thinking on another core; players do not change
// while mobs think.
func actorOf(e *world.Entity) behavior.Actor {
	switch o := e.Owner().(type) {
	case *Player:
		if o.entity != nil {
			return playerActor{o}
		}
	case *Mob:
		if !o.gone {
			return o.m.Snapshot()
		}
	case *LeashKnot:
		if !o.gone {
			return knotActor{id: behavior.ID(e.UniqueID()), pos: vec(e.Position())}
		}
	}
	return nil
}

// entityByID is the owner of the entity with the unique ID in r, nil when there is none. It
// scans the region: a per-region index is still to come.
func (s *Host) entityByID(r *world.Region, id behavior.ID) any {
	if id == behavior.NoID {
		return nil
	}
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		if behavior.ID(e.UniqueID()) == id {
			return e.Owner()
		}
	}
	return nil
}

// Mob is the mob with the unique ID in r, for the changes mobs make to each other.
func (s *Host) Mob(r *world.Region, id behavior.ID) *mob.Mob {
	if o, ok := s.entityByID(r, id).(*Mob); ok && !o.gone {
		return o.m
	}
	return nil
}

// Boxes are the block's collision boxes at pos.
func (s *Host) Boxes(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	return s.boxesAt(r, pos, b)
}

// BoxesFor are the collision boxes the block has for the mob m: a mob stands on scaffolding,
// on powder snow when it walks on it or lands on it from high up, and against an end gateway.
func (s *Host) BoxesFor(r *world.Region, pos cube.Pos, b uint32, m *mob.Mob) []registry.Box {
	if props := s.reg.Blocks.Properties(b); !props.CollisionComputed {
		return props.CollisionAt(pos[0], pos[2])
	}
	box := m.Box()
	return s.boxesAsked(r, pos, b, &shapeAsker{
		lo: mgl32.Vec3{box.Min.X, box.Min.Y, box.Min.Z}, hi: mgl32.Vec3{box.Max.X, box.Max.Y, box.Max.Z},
		fallDistance: m.FallDistance(), descending: m.Flag(physics.FlagDescendThroughBlk),
		standsOnPowderSnow: m.WalksOnPowderSnow(),
		riding:             m.Vehicle() != behavior.NoID, carrying: len(m.Riders()) > 0,
	})
}

// Actor finds an entity by unique ID in r. It scans the region: a per-region index is
// still to come.
func (s *Host) Actor(r *world.Region, id behavior.ID) behavior.Actor {
	if id == behavior.NoID {
		return nil
	}
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		if behavior.ID(e.UniqueID()) == id {
			switch o := e.Owner().(type) {
			case *ItemActor:
				if !o.taken {
					return itemEntity{o}
				}
			case *Boat:
				// A boat holds the leads of the mobs tied to it (vehicle_boat_leash.go).
				if !o.gone {
					return boatActor{o}
				}
				return nil
			}
			return actorOf(e)
		}
	}
	return nil
}

// Entities appends the players and mobs whose boxes touch b.
func (s *Host) Entities(r *world.Region, dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	// Look a little wider than b: entity positions are their feet or eyes, not their box.
	// Mobs whose box misses b are left out by the world from the box their snapshot set.
	sc.list = r.AppendActorsTouching(sc.list, mglVec(b.Min), mglVec(b.Max), 2)
	for _, e := range sc.list {
		a := actorOf(e)
		if a == nil || a.ID() == self {
			continue
		}
		bx := a.Box()
		if bx.Min.X < b.Max.X && bx.Max.X > b.Min.X && bx.Min.Y < b.Max.Y && bx.Max.Y > b.Min.Y && bx.Min.Z < b.Max.Z && bx.Max.Z > b.Min.Z {
			dst = append(dst, a)
		}
	}
	return dst
}

// Collidables appends the boats and chest boats whose boxes touch b: they carry
// is_collidable but are not mobs, so Entities leaves them out.
func (s *Host) Collidables(r *world.Region, dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, b.Min.X-boatWidth, b.Min.Z-boatWidth, b.Max.X+boatWidth, b.Max.Z+boatWidth)
	for _, e := range sc.list {
		o, ok := e.Owner().(*Boat)
		if !ok || o.gone {
			continue
		}
		a := boatActor{o}
		if a.ID() == self {
			continue
		}
		bx := a.Box()
		if bx.Min.X < b.Max.X && bx.Max.X > b.Min.X && bx.Min.Y < b.Max.Y && bx.Max.Y > b.Min.Y && bx.Min.Z < b.Max.Z && bx.Max.Z > b.Min.Z {
			dst = append(dst, a)
		}
	}
	return dst
}

// Players appends the players in r. Players in other regions of the dimension are too far
// for any goal to reach.
func (s *Host) Players(r *world.Region, dst []behavior.Actor) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	for _, e := range sc.list {
		if p, ok := e.Owner().(*Player); ok && p.entity != nil {
			dst = append(dst, playerActor{p})
		}
	}
	return dst
}

// DimensionID is the dimension's BDS number.
func (s *Host) DimensionID(d *world.Dimension) int32 { return s.dimensionID(d) }

// DefaultGameMode is the level's game mode.
func (s *Host) DefaultGameMode() int { return int(s.level.GameMode) }

// Difficulty is the level's difficulty, 0 peaceful to 3 hard. Safe from any goroutine.
func (s *Host) Difficulty() int32 { return s.difficulty.Load() }

// MobGriefing is the mobgriefing game rule.
func (s *Host) MobGriefing() bool { return s.rules().MobGriefing }

// TNTExplodes is the tntexplodes game rule.
func (s *Host) TNTExplodes() bool { return s.rules().TNTExplodes }

// SkyDarken is the sky darkening from the clock and the overworld's weather.
func (s *Host) SkyDarken(r *world.Region) int32 {
	if s.clock == nil {
		return 0
	}
	return daytime.SkyDarken(s.clock.Time(), s.clock.Cycle(), s.Rain(r), s.Thunder(r))
}

// Rain is the overworld's rain level; other dimensions have none.
func (s *Host) Rain(r *world.Region) float32 {
	w := s.weather.Load()
	if w == nil || r != nil && r.Dimension() != s.overworld {
		return 0
	}
	return w.Rain()
}

// Thunder is the overworld's thunder level.
func (s *Host) Thunder(r *world.Region) float32 {
	w := s.weather.Load()
	if w == nil || r != nil && r.Dimension() != s.overworld {
		return 0
	}
	return w.Thunder()
}

// LevelEvent sends a level event with the block's network hash as data.
func (s *Host) LevelEvent(r *world.Region, id int32, p behavior.Vec3, block string) {
	var data int32
	if block != "" {
		if b, ok := s.reg.Blocks.StateID(block, nil); ok {
			data = int32(s.reg.Blocks.Hash(b)) //nolint:gosec // hashes are sent as int32
		}
	}
	pos := mglVec(p)
	levelEvent(r, world.BlockAt(pos), pos, id, data)
}

// BreakBlock breaks the block as a mob does (a zombie through a door): the block goes
// with its break particles. Its drops are not built yet.
func (s *Host) BreakBlock(r *world.Region, p behavior.Pos, _ behavior.ID) {
	at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	b, ok := r.Block(at, 0)
	if !ok || b == s.reg.Blocks.Air() {
		return
	}
	r.SetBlock(at, 0, s.reg.Blocks.Air())
	r.UpdateNeighbours(at)
	levelEvent(r, at, blockCenter(at), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
}

// MobDestroyBlock breaks the block the mob walked into, with its drops (mob.BlockBreaker).
func (s *Host) MobDestroyBlock(r *world.Region, p behavior.Pos, by *mob.Mob) {
	at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	b, ok := r.Block(at, 0)
	if !ok || b == s.reg.Blocks.Air() {
		return
	}
	s.FallBlock(r, at, b)
	if m, ok := s.entityByID(r, by.ID()).(*Mob); ok && !s.vibrationIgnored(r, gameEventBlockDestroy, nil, b, true) {
		r.PostGameEvent(world.GameEvent{ID: gameEventBlockDestroy, Pos: blockCenter(at), Source: m})
	}
}

// SetBlock places the block a goal chose (an enderman's held block, a sheep's grass).
func (s *Host) SetBlock(r *world.Region, p behavior.Pos, b behavior.PlacedBlock, _ behavior.ID) {
	if id, ok := b.Data.(uint32); ok && s.reg.Blocks.Name(id) == b.Name {
		at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
		r.SetBlock(at, 0, id)
		r.UpdateNeighbours(at)
		return
	}
	states := map[string]any(nil)
	if b.State != "" {
		states = map[string]any{b.State: b.Value}
	}
	id, ok := s.reg.Blocks.StateID(b.Name, states)
	if b.States != "" {
		// States as an entity file writes them go on top of the block's default state.
		var named map[string]any
		if id, ok = s.reg.Blocks.Block(b.Name); ok && json.Unmarshal([]byte(b.States), &named) == nil {
			for k, v := range named {
				switch n := v.(type) {
				case float64:
					id = s.withState(id, k, int32(n))
				case bool:
					id = s.withState(id, k, boolByte(n))
				default:
					id = s.withState(id, k, v)
				}
			}
		}
	}
	if !ok {
		// A block named without its state (a trail's snow_layer) is its default state.
		if id, ok = s.reg.Blocks.Block(b.Name); !ok {
			return
		}
	}
	if b.State == statename.TurtleEggCount && b.Value >= 0 && int(b.Value) < len(eggCounts) {
		id = s.withState(id, statename.TurtleEggCount, eggCounts[b.Value])
	}
	at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	r.SetBlock(at, 0, id)
	r.UpdateNeighbours(at)
}

// Particle spawns a named particle effect for the players near it.
func (s *Host) Particle(r *world.Region, name string, p behavior.Vec3) {
	r.SpawnParticle(name, mglVec(p))
}

// --- players as the mob runtime sees them ---

// playerActor is a player as a behavior.Actor. Runs: owner of the player's region, which
// is the region of the mobs asking.
type playerActor struct{ p *Player }

func (a playerActor) ID() behavior.ID    { return behavior.ID(a.p.entity.UniqueID()) }
func (a playerActor) Pos() behavior.Vec3 { return vec(a.p.feet()) }
func (a playerActor) Box() behavior.Box {
	f := a.p.feet()
	return behavior.Box{
		Min: behavior.Vec3{X: f[0] - playerWidth/2, Y: f[1], Z: f[2] - playerWidth/2},
		Max: behavior.Vec3{X: f[0] + playerWidth/2, Y: f[1] + playerHeight, Z: f[2] + playerWidth/2},
	}
}
func (a playerActor) Eyes() behavior.Vec3 { return vec(a.p.EyePosition()) }
func (a playerActor) Alive() bool         { return !a.p.dead() }
func (a playerActor) Removed() bool       { return false }
func (a playerActor) Pickable() bool      { return !a.p.dead() && !a.p.spectating() }

// Interacts matches BDS: not a spectator,
// dead or not.
func (a playerActor) Interacts() bool { return !a.p.spectating() }

// HasFamily is the is_family test on the player's type_family (player,
// mob), the same families mob filters give players.
func (a playerActor) HasFamily(f string) bool { return f == "player" || f == "mob" }
func (a playerActor) IsMob() bool             { return true }
func (a playerActor) IsPlayer() bool          { return true }

// Flag is one of the player's actor flags, as other players see them.
func (a playerActor) Flag(n int) bool {
	switch {
	case n < 0:
		return false
	case n < flagsPerSet:
		return uint64(a.p.actorFlags())>>n&1 != 0 //nolint:gosec // a bit set
	}
	return uint64(a.p.actorFlagsTwo())>>(n-flagsPerSet)&1 != 0 //nolint:gosec // a bit set
}
func (a playerActor) Type() string          { return registry.Player }
func (a playerActor) GameMode() int         { return int(a.p.gameMode) }
func (a playerActor) Riders() []behavior.ID { return nil }
func (a playerActor) Owner() behavior.ID    { return behavior.NoID }
func (a playerActor) Team() int             { return 0 }
func (a playerActor) Dimension() int        { return int(a.p.s.dimensionID(a.p.dim)) }
func (a playerActor) HeadRotation() (pitch, yaw float32) {
	r := a.p.entity.Rotation()
	return r.Pitch, r.HeadYaw
}
func (a playerActor) BodyYaw() float32 { return a.p.entity.Rotation().Yaw }

// Yaw is the player's ActorRotationComponent yaw, which controlled_by_player turns a
// ridden mob towards.
func (a playerActor) Yaw() float32 { return a.p.entity.Rotation().Yaw }

// Vehicle is the mob the player rides, NoID for none or another vehicle.
func (a playerActor) Vehicle() behavior.ID {
	if o, ok := a.p.vehicle.(*Mob); ok {
		return o.m.ID()
	}
	return behavior.NoID
}
func (a playerActor) Invulnerable() bool { return a.p.invulnerable() }
func (a playerActor) HasHealth() bool    { return true }

// Health and HasEffect are for the mobs' actor_health and has_mob_effect tests.
func (a playerActor) Health() float32 { return a.p.Health() }
func (a playerActor) HasEffect(id int32) bool {
	_, ok := a.p.Effect(id)
	return ok
}

// InWater and OnGround are for the mobs' in_water and on_ground tests: a drowned hunts a
// player by day only in water.
func (a playerActor) InWater() bool    { return a.p.move.inWater }
func (a playerActor) OnGround() bool   { return a.p.move.onGround }
func (a playerActor) Targetable() bool { return true }
func (a playerActor) Monster() bool    { return false }

// ArmourCoverage is the share of the armour slots that hold something.
func (a playerActor) ArmourCoverage() float32 {
	worn := 0
	for i := range a.p.inventory.armor {
		if !a.p.inventory.armor[i].Empty() {
			worn++
		}
	}
	return float32(worn) / float32(len(a.p.inventory.armor))
}
func (a playerActor) WearsHeadOf(string) bool           { return false }
func (a playerActor) Target() behavior.ID               { return behavior.NoID }
func (a playerActor) HijacksMount() bool                { return false }
func (a playerActor) LastHurtByMob() behavior.ID        { return a.p.hurts.by }
func (a playerActor) LastHurtMob() (behavior.ID, int32) { return a.p.hurts.mob, a.p.hurts.stamp }
func (a playerActor) BlocksSpace() bool                 { return false }
func (a playerActor) AttachPos(loc int) behavior.Vec3 {
	return vec(a.p.AttachPos(AttachPoint(loc))) //nolint:gosec // BDS's actor locations
}

// PosDelta implements mob.MovingActor: the player's last movement, as BDS sets posDelta from
// the client's input.
func (a playerActor) PosDelta() behavior.Vec3 { return vec(a.p.move.velocity) }

// PrevPos implements mob.MovingActor: where the player's feet were before its last movement.
func (a playerActor) PrevPos() behavior.Vec3 { return vec(a.p.feet().Sub(a.p.move.moved)) }

// LeftVehicle implements mob.VehicleLeaver.
func (a playerActor) LeftVehicle() behavior.ID {
	if e := a.p.leftVehicle; e != nil {
		return behavior.ID(e.UniqueID())
	}
	return behavior.NoID
}

// ForgetVehicle implements mob.VehicleLeaver.
func (a playerActor) ForgetVehicle() { a.p.leftVehicle = nil }

var (
	_ mob.Env           = (*Host)(nil)
	_ mob.VehicleLeaver = playerActor{}
	_ mob.Hooks         = (*Mob)(nil)
	_ mob.MovingActor   = playerActor{}
	_ behavior.Actor    = playerActor{}
)

// dataWireValue is an actor data value as the client reads its key: the colours are bytes
// (BDS's Color and Color2), which a client given an int drops, so a tamed wolf showed no
// collar.
func dataWireValue(key uint32, v any) any {
	if n, ok := v.(int32); ok && (key == protocol.EntityDataKeyColorIndex || key == protocol.EntityDataKeyColorTwoIndex) {
		return uint8(n) //nolint:gosec // colours are 0 to 15
	}
	return v
}

// HurtOther implements mob.HurtHooks (area_attack): an entity attack from the mob hits as its
// melee does, knockback included, as BDS's hurt with the mob as the source; any other cause
// only hurts.
func (m *Mob) HurtOther(_ *mob.Mob, target, by behavior.ID, cause int, amount float32) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	fromSelf := by == behavior.ID(m.entity.UniqueID())
	switch o := m.s.entityByID(r, target).(type) {
	case *Mob:
		if o == m || o.entity == nil || o.Dead() || o.stand != nil {
			return
		}
		if fromSelf && DamageCause(cause) == DamageEntityAttack {
			m.hitMob(r, o, amount, true)
			return
		}
		o.hurtBy(amount, by, DamageCause(cause))
	case *Player:
		if o.entity == nil || o.dead() {
			return
		}
		if fromSelf && DamageCause(cause) == DamageEntityAttack {
			m.hitPlayer(r, o, amount, true)
			return
		}
		src := DamageSource{Cause: DamageCause(cause)}
		if fromSelf {
			src.Mob, src.By = m.m.Type(), m
		}
		o.s.game.sys.TakeHit(NewHit(o, amount, src))
	}
}

var _ mob.HurtHooks = (*Mob)(nil)
