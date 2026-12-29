package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/protocol/packet"
)

// A mob's tick has two halves. The thinking half is TickPhysics (physics, world.EntityConfig
// Physics), Publish, Goals (Serial) and Tick (navigation, the controls, the state components and
// the sensors, Think); the region
// runs each over every mob before the next, as BDS runs its systems. Goals runs one mob at a
// time, newest first, and changes other mobs' AI state at once, as BDS's goal system does.
// The other phases run many mobs at once on different cores in a crowded region, so there a
// mob changes only itself, sees every other entity as its Snapshot (taken after its
// TickPhysics, after its Goals, and at the end of its Apply), and queues whatever it does to
// anything else. Apply is the other half: it runs on the region's goroutine, mobs in runtime
// ID order, and does the queued work in the order it was asked for. One core or many, the
// results are the same.

// opKind is what a queued op does.
type opKind uint8

const (
	opSound opKind = iota
	opSwing
	opAttack
	// opRam is opAttack by a ram.
	opRam
	opLevelEvent
	opBreakBlock
	opSetBlock
	opParticle
	opSetMobTarget
	opMobEvent
	opSetSlot
	opDropItem
	opPickUp
	opTakeOne
	opActorEvent
	opHurt
	opShoot
	opBreed
	opDropLeash
	opDwellerTick
	opDoor
	opDoorEvent
	opCarried
	opExplode
	opTransform
	opLovePartner
	opLoveLeader
	opWilling
	opUseBreedFood
	opSpawnBaby
	opSonicHit
	opKnockback
	opLevelEventXYZ
	opJoinCaravan
	opLeaveCaravan
	opHurtBy
	opRaidBlock
	// opFarm is a farmer's work (farmer.go).
	opFarm
	opSpawnProjectile
	opDropLoot
	// opGiftDropped tells the engine that the mob dropped a gift for the entity id.
	opGiftDropped
	// opLaunchFirework sets off a rocket at at, its star of firework.
	opLaunchFirework
	// opRaidAlarm is a bell sending the mob in while its village may be raided.
	opRaidAlarm
	// opStampWork tells the village the mob worked.
	opStampWork
	opSetVelocityOf
	opRemoveActor
	opMakeJump
	opAlertFriend
	opLevelEventData
	opSetMingle
	opDropHorn
	opGiveEffect
	opRemoveEffect
	opClearEffects
	opDrinkPotion
	opStartRiding
	opSpringTrap
	opStopRiding
	opEjectRiders
	opAddRiders
	opTeleport
	opSpawnEntry
	opGameEvent
	// opSplash plays the splash sound at at with data n ([SplashHooks]).
	opSplash
	// opPlainSound plays the sound called name as no one's own ([TransformHooks]).
	opPlainSound
	opPlaceBlock
	opSummon
	opTellOwner
	opThrowItem
	opAwardOwner
	opSlimeSplit
	opShulkerCopy
	opHurtOther
	opFeed
	opBlockEvent
	// opParticleType shows a particle type by name (emit_particle).
	opParticleType
	opGrowCrop
	opBarterLoot
	opBarterDone
	opTrample
	// opHoldContainer opens (n 1) or lets go of the container at pos; opTransport is the
	// container's side of a take or place (n 1); opStopOffer ends id's flower offer.
	opHoldContainer
	opTransport
	opStopOffer
	// opDragonBreath leaves the dragon's breath cloud at at, amount wide, for n ticks;
	opDragonBreath
)

// ShowHooks is what an engine that shows a mob's hand item for trade_interest implements on
// its Hooks: the item in the mob's main hand changed for show only.
type ShowHooks interface {
	Carried(m *Mob)
}

// op is one queued change. Only the fields its kind uses are set.
type op struct {
	kind opKind
	n    int32
	// data is the data of opActorEvent's event.
	data   int32
	id     behavior.ID
	other  behavior.ID
	at     behavior.Vec3
	pos    behavior.Pos
	name   string
	placed behavior.PlacedBlock
	then   behavior.AttackResult
	amount float32
	// item is the stack of the item ops (items.go).
	item behavior.Item
	// knock is the push of opKnockback.
	knock behavior.Knockback
	// dir is the aim of opSpawnProjectile and the velocity of opThrowItem.
	dir behavior.Vec3
	// mingle is the MingleComponent of opSetMingle.
	mingle behavior.MingleState
	// effect is the effect of opGiveEffect, its ID in n or by its name.
	effect effect.Instance
	// summon is the entity of opSummon.
	summon *behavior.Summon
	// firework is the star of opLaunchFirework.
	firework FireworkColours
	// spawn is the minecraft:spawn_entity entry of opSpawnEntry.
	spawn *state.SpawnEntry
}

// do runs o now, or queues it for Apply while the mob thinks. While the goals run one mob
// at a time, an op that changes another mob's AI state runs now, as in BDS.
func (m *Mob) do(o op) {
	if m.thinking && (!m.serial || !landsAtOnce(o.kind)) {
		m.ops = append(m.ops, o)
		return
	}
	m.run(o)
}

// landsAtOnce reports the ops that only change another mob's AI state: run at once while
// the goals run one mob at a time. Hurting, items, spawning and the world still wait for
// Apply.
func landsAtOnce(k opKind) bool {
	switch k {
	case opSetMobTarget, opLovePartner, opLoveLeader, opWilling, opJoinCaravan, opLeaveCaravan,
		opSetMingle, opMobEvent:
		return true
	}
	return false
}

// flagsChanged tells those who see the mob its flags changed: once, at Apply, while thinking.
func (m *Mob) flagsChanged() {
	if m.thinking {
		m.flagsDirty = true
		return
	}
	if m.hooks != nil && m.v.r != nil {
		m.hooks.FlagsChanged(m)
	}
}

// Apply does what the mob queued while it thought, in the order it asked, then takes the
// snapshot other mobs see next tick. Runs: the region's goroutine, after the think phase.
func (m *Mob) Apply() {
	for i := range m.ops {
		m.run(m.ops[i])
		m.ops[i] = op{}
	}
	m.ops = m.ops[:0]
	m.tickRiders()
	m.pushActors()
	if m.flagsDirty {
		m.flagsDirty = false
		m.flagsChanged()
	}
	m.snapshot()
}

// run does one op.
func (m *Mob) run(o op) {
	r, env := m.v.r, m.rt.Env
	if r == nil {
		if o.kind == opAttack && o.then != nil {
			o.then.AttackResult(o.id, false, false)
		}
		return
	}
	switch o.kind {
	case opSound:
		name := o.name
		if name == "" {
			name = SoundName(int(o.n))
		}
		m.traceSound(name, o.at)
		if m.hooks != nil {
			m.hooks.Sound(m, name, o.at)
		}
	case opSwing:
		m.traceOp(&o, "swing", !m.Dead())
		if m.hooks != nil && !m.Dead() {
			m.hooks.Swing(m)
		}
	case opAttack, opRam:
		hit, killed := false, false
		m.ramming = o.kind == opRam
		if m.hooks != nil && !m.Dead() {
			m.rollDamage()
			hit, killed = m.hooks.Attack(m, o.id)
			m.hooks.Sound(m, packet.SoundEventAttack, m.BodyCentre()) // whatever came of the hit
		}
		m.ramming = false
		if hit {
			m.lastHurtMob = o.id
			m.lastHurtStamp++
			m.noActionTime = 0
		}
		m.traceOp(&o, "attack", hit)
		if own := m.class.struck; own != nil {
			own(m)
		}
		if killed {
			m.traceOp(&o, "killed target", true)
		}
		if _, melee := o.then.(*behavior.Melee); melee && !m.Dead() {
			m.meleeEffect(o.id)
		}
		if o.then != nil {
			o.then.AttackResult(o.id, hit, killed)
		}
	case opLevelEvent:
		env.LevelEvent(r, o.n, o.at, o.name)
	case opTrample:
		m.trample(r, o.pos)
	case opHoldContainer:
		if e, ok := env.(TransportEnv); ok {
			e.HoldContainer(r, o.pos, o.n != 0)
		}
	case opTransport:
		if e, ok := env.(TransportEnv); ok {
			e.DoTransport(r, o.pos, o.item, m.transport.rules, o.n != 0)
		}
	case opStopOffer:
		if o.id == m.id {
			m.stopOffer(o.n)
		} else if t := mobOf(env.Actor(r, o.id)); t != nil {
			t.stopOffer(o.n)
		}
	case opBreakBlock:
		env.BreakBlock(r, o.pos, o.id)
	case opSetBlock:
		env.SetBlock(r, o.pos, o.placed, o.id)
	case opParticle:
		env.Particle(r, o.name, o.at)
	case opSetMobTarget:
		if t := env.Mob(r, o.id); t != nil {
			t.SetTarget(o.other)
			t.snapshot()
		}
	case opShoot:
		m.traceOp(&o, "shoot", true)
		if m.hooks != nil && !m.Dead() {
			m.hooks.Shoot(m, o.id, o.name, o.n, o.amount, int(o.other))
		}
	case opActorEvent:
		if m.hooks != nil {
			m.hooks.ActorEvent(m, int(o.n), o.data)
		}
	case opHurt:
		if m.hooks != nil {
			m.hooks.Hurt(m, o.amount, int(o.n))
		}
	case opBreed:
		m.mate(o.id)
	case opLovePartner, opLoveLeader, opWilling, opUseBreedFood, opSpawnBaby:
		m.runLoveOp(&o)
	case opDropLeash:
		m.leashOff(o.n)
	case opCarried:
		if h, ok := m.hooks.(ShowHooks); ok {
			h.Carried(m)
		}
	case opTransform:
		m.traceOp(&o, "transform", true)
		m.transforming = false
		if h, ok := m.hooks.(TransformHooks); ok && m.states != nil && m.states.Transformation != nil {
			h.Transform(m, m.states.Transformation.Config())
		}
	case opPlainSound:
		if h, ok := m.hooks.(TransformHooks); ok {
			h.PlainSound(m, o.name, o.at)
		}
	case opExplode:
		m.traceOp(&o, "explode", true)
		if h, ok := m.hooks.(ExplodeHooks); ok {
			h.Explode(m, o.at, m.blast)
		}
	case opRaidAlarm:
		if mgr := m.rt.Villages.Manager(r); mgr != nil {
			mgr.SoundAlarm(r, m.id)
		}
	case opStampWork:
		if mgr := m.rt.Villages.Manager(r); mgr != nil {
			mgr.Worked(m.id, r.CurrentTick())
		}
	case opDwellerTick:
		m.runDwellerTick(r)
	case opDoor:
		env.SetDoorOpen(r, o.pos, o.n != 0)
	case opDoorEvent:
		env.LevelEventData(r, o.n, o.at, int32(o.amount))
	case opSetSlot, opDropItem, opPickUp, opTakeOne, opThrowItem, opAwardOwner:
		m.runItemOp(r, &o)
	case opBarterLoot, opBarterDone:
		m.runBarterOp(&o)
	case opSonicHit, opKnockback, opLevelEventXYZ:
		m.runWardenOp(&o)
	case opJoinCaravan, opLeaveCaravan:
		m.runCaravanOp(&o)
	case opHurtBy:
		if h, ok := m.hooks.(GuardianHooks); ok && !m.Dead() {
			h.HurtBy(m, o.id, int(o.n), o.amount)
		}
	case opParticleType:
		if e, ok := env.(ParticleTypeEnv); ok {
			e.ParticleType(r, o.name, o.at)
		}
	case opBlockEvent:
		if e, ok := env.(BlockEventEnv); ok && !m.Dead() {
			e.BlockEvent(r, o.pos, o.name, m)
		}
	case opGrowCrop:
		if e, ok := env.(CropEnv); ok && !m.Dead() {
			e.GrowCrop(r, o.pos, m)
		}
	case opFarm:
		m.runFarmOp(r, &o)
	case opRaidBlock:
		if e, ok := env.(GardenEnv); ok {
			e.RaidBlock(r, o.pos, m.id)
		}
	case opSpawnProjectile, opDropLoot, opGiftDropped, opLaunchFirework, opSetVelocityOf, opRemoveActor, opMakeJump, opAlertFriend, opLevelEventData,
		opSetMingle, opDropHorn:
		m.runOtherOp(&o)
	case opGiveEffect, opRemoveEffect, opClearEffects, opDrinkPotion:
		m.runEffectOp(&o)
	case opSpringTrap:
		m.springTrap(o.id)
	case opStartRiding, opStopRiding, opEjectRiders, opAddRiders:
		m.runRideOp(&o)
	case opTeleport, opSpawnEntry, opGameEvent, opPlaceBlock, opSummon, opSplash:
		m.runActionOp(&o)
	case opFeed:
		if h, ok := m.hooks.(FeedHooks); ok {
			h.Feed(m, o.item)
		}
	case opDragonBreath:
		if h, ok := m.hooks.(DragonHooks); ok && !m.Dead() {
			h.SpawnDragonBreath(m, o.at, o.amount, o.n)
		}
	case opTellOwner:
		env.PetSleeps(r, m.owner, m)
	case opSlimeSplit:
		m.slimeSplit()
	case opShulkerCopy:
		m.shulkerCopy()
	case opHurtOther:
		if h, ok := m.hooks.(HurtHooks); ok && !m.Dead() {
			h.HurtOther(m, o.id, o.other, int(o.n), o.amount)
		}
	case opMobEvent:
		if t := env.Mob(r, o.id); t != nil {
			t.v.r = r
			t.Event(o.name, o.other)
			t.snapshot()
		}
	}
}

// Snapshot is a mob as the other mobs see it while they think: a copy taken when its last
// Apply ended, and again by Publish once it has moved this tick. Valid until its next Apply.
type Snapshot struct {
	// mob is the mob it was taken of, for Apply-time work such as pushing; never read
	// while mobs think.
	mob           *Mob
	id            behavior.ID
	typ           string
	pos, eyes     behavior.Vec3
	head          behavior.Vec3 // head attach point
	box           behavior.Box
	alive         bool
	flags         path.ActorFlags
	headPitch     float32
	headYaw       float32
	bodyYaw       float32
	yaw           float32
	monster       bool
	target        behavior.ID
	lastHurtBy    behavior.ID
	lastHurtMob   behavior.ID
	lastHurtStamp int32
	group         int32
	strength      int32
	hasStrength   bool
	dimension     int
	families      []string
	comps         definition.Group
	// looks are for other mobs' variant and colour tests.
	looks  looks
	health float32
	// effects are the IDs of its effects, for other mobs' has_mob_effect tests.
	effects []int32
	inWater bool
	// offering and offerTicks are its flower offer.
	offering   bool
	offerTicks int32
	underWater bool
	inLava     bool
	onGround   bool
	// breedReady is minecraft:breedable present and not cooling down, for other mobs'
	// CanMate.
	breedReady bool
	// trusted and hasTrust are the trust component's set (tame.go).
	trusted  []behavior.ID
	hasTrust bool
	// chasing and the caravan fields are pack.go's.
	chasing                  bool
	inCaravan                bool
	caravanHead, caravanTail behavior.ID
	// leashHolder is the entity holding the mob's leash, NoID for none; named is whether it has a
	// name tag. Both are for filter tests of other mobs.
	leashHolder behavior.ID
	named       bool
	// raider is set for a mob that takes part in raids, for other mobs' is_raider tests.
	raider bool
	// equip is the equipment, for other mobs' has_equipment tests.
	equip [EquipSlots]behavior.Item
	// lovePartner, loveLeader, willing and breedFood are the make_love state (love.go).
	lovePartner                    behavior.ID
	loveLeader, willing, breedFood bool
	// vel and prevPos are StateVectorComponent's posDelta and posPrev (mingle.go).
	vel, prevPos behavior.Vec3
	// mingle is MingleComponent, set when hasMingle is.
	mingle    behavior.MingleState
	hasMingle bool
	// riders and vehicle are the mob's riding; rideable, seatCount, rideMaxWidth and
	// rideFamilies its rideable rules, for find_mount.
	riders       []behavior.ID
	vehicle      behavior.ID
	rideable     bool
	seatCount    int
	rideMaxWidth float32
	rideFamilies []string
	// shares is the mob's shareables and inventory as share_items reads them from other
	// mobs (share.go), with inv a copy of the inventory; hasShares is set with shareables.
	shares    behavior.Items
	inv       inventory
	hasShares bool
}

// SetBoxListener has fn told the mob's box each time its snapshot is taken, and once now, so
// the engine can keep a copy for its area searches. Nil stops it. Runs: owner, not while the
// mob thinks.
func (m *Mob) SetBoxListener(fn func(behavior.Box)) {
	m.onBox = fn
	if fn != nil {
		fn(m.snap.box)
	}
}

// Snapshot returns the mob as others see it this tick.
func (m *Mob) Snapshot() *Snapshot { return &m.snap }

// snapshot copies the parts of the mob others read. It reuses the families slice.
func (m *Mob) snapshot() {
	s := &m.snap
	s.mob = m
	s.id, s.typ = m.id, m.typ
	s.pos, s.eyes, s.box = m.body.Pos, m.Eyes(), m.body.Box
	s.head = m.AttachPos(attachHead)
	if m.onBox != nil {
		m.onBox(s.box)
	}
	s.vel, s.prevPos = m.body.Vel, m.body.PrevPos
	s.mingle, s.hasMingle = m.mingle, m.hasMingle
	s.alive = !m.Dead()
	s.flags = m.flags
	s.headPitch, s.headYaw, s.bodyYaw, s.yaw = m.pitch, m.headYaw, m.bodyYaw, m.yaw
	s.monster = m.Monster()
	s.target, s.lastHurtBy, s.lastHurtMob, s.lastHurtStamp = m.target, m.lastHurtBy, m.lastHurtMob, m.lastHurtStamp
	s.group = m.GroupSize()
	s.strength, s.hasStrength = m.Strength()
	s.dimension = m.Dimension()
	s.families = append(s.families[:0], m.families...)
	s.comps = m.inst.Components()
	s.looks = looksOf(m, nil)
	s.health = m.hp.Value()
	s.effects = s.effects[:0]
	for _, e := range m.effects {
		s.effects = append(s.effects, e.ID)
	}
	s.inWater, s.underWater, s.inLava, s.onGround = m.InWater(), m.UnderWater(), m.InLava(), m.OnGround()
	s.equip = m.equip
	s.lovePartner, s.loveLeader, s.willing = m.love.partner, m.love.leader, m.love.willing
	s.breedFood = m.breedFoodSlot() >= 0
	s.breedReady = m.states != nil && m.states.Breedable != nil && m.states.Breedable.Cooldown() <= 0
	s.trusted, s.hasTrust = m.trusted, m.hasTrust()
	s.chasing, s.inCaravan, s.caravanHead, s.caravanTail = m.chasing, m.InCaravan(), m.caravanHead, m.caravanTail
	s.leashHolder, s.named = m.leashHolder, m.Named()
	s.raider = m.raider()
	s.riders, s.vehicle = append(s.riders[:0], m.ride.riders...), m.ride.vehicle
	s.offering, s.offerTicks = m.transport.offering, m.transport.offerTicks
	s.rideable = m.ride.seats != nil
	s.seatCount, s.rideMaxWidth = m.ride.rules.SeatCount, m.ride.rules.MaxWidth
	s.rideFamilies = append(s.rideFamilies[:0], m.ride.rules.Families...)
	m.snapshotShares(s)
}

// ID is the entity's unique ID.
func (s *Snapshot) ID() behavior.ID { return s.id }

// Pos is the entity's position.
func (s *Snapshot) Pos() behavior.Vec3 { return s.pos }

// Box is the entity's collision box.
func (s *Snapshot) Box() behavior.Box { return s.box }

// Eyes is the entity's eye position.
func (s *Snapshot) Eyes() behavior.Vec3 { return s.eyes }

// Alive reports that the entity is not removed and has health left.
func (s *Snapshot) Alive() bool { return s.alive }

// Removed reports that the entity is being removed.
func (s *Snapshot) Removed() bool { return false }

// Pickable is false for entities goals must skip.
func (s *Snapshot) Pickable() bool { return s.alive }

// Interacts reports that the entity can be interacted with: true for every mob, dead or not.
func (s *Snapshot) Interacts() bool { return true }

// IsMob reports that the entity is a mob (player or AI mob).
func (s *Snapshot) IsMob() bool { return true }

// IsPlayer reports that the entity is a player.
func (s *Snapshot) IsPlayer() bool { return false }

// Flag reports whether the entity has an actor flag.
func (s *Snapshot) Flag(n int) bool { return s.flags.Has(n) }

// Type is the entity's identifier, for the same-type checks.
func (s *Snapshot) Type() string { return s.typ }

// GameMode is the player's game mode, or -1 for other entities.
func (s *Snapshot) GameMode() int { return -1 }

// Riders are the entities riding this one.
func (s *Snapshot) Riders() []behavior.ID { return s.riders }

// Vehicle is the entity this one rides, or NoID.
func (s *Snapshot) Vehicle() behavior.ID { return s.vehicle }

// Owner is the entity's owner, or NoID.
func (s *Snapshot) Owner() behavior.ID { return behavior.NoID }

// Team is the entity's team, 0 for none.
func (s *Snapshot) Team() int { return 0 }

// Dimension is the entity's dimension ID.
func (s *Snapshot) Dimension() int { return s.dimension }

// HeadRotation is the head pitch and yaw in degrees.
func (s *Snapshot) HeadRotation() (pitch, yaw float32) { return s.headPitch, s.headYaw }

// BodyYaw is the body rotation in degrees.
func (s *Snapshot) BodyYaw() float32 { return s.bodyYaw }

// Yaw is the mob's ActorRotationComponent yaw, as entity's goals read it
// from other actors.
func (s *Snapshot) Yaw() float32 { return s.yaw }

// Invulnerable reports the creative invulnerable ability.
func (s *Snapshot) Invulnerable() bool { return false }

// HasHealth reports that the entity has a health attribute.
func (s *Snapshot) HasHealth() bool { return true }

// Targetable is false for entities that cannot be targeted.
func (s *Snapshot) Targetable() bool { return !s.flags.Has(behavior.FlagCannotTarget) }

// Monster reports the hostile-kind component that peaceful removes.
func (s *Snapshot) Monster() bool { return s.monster }

// ArmourCoverage is the share of armour slots that are filled, 0 to 1.
func (s *Snapshot) ArmourCoverage() float32 { return 0 }

// WearsHeadOf reports a player wearing the head of the mob type.
func (s *Snapshot) WearsHeadOf(string) bool { return false }

// Target is the entity's target, NoID for none.
func (s *Snapshot) Target() behavior.ID { return s.target }

// HijacksMount reports a rider that steers its mount itself.
func (s *Snapshot) HijacksMount() bool { return false }

// LastHurtByMob is the mob that last hurt this entity, NoID for none.
func (s *Snapshot) LastHurtByMob() behavior.ID { return s.lastHurtBy }

// LastHurtMob is the mob this entity last hurt and the time stamp of that hit, which changes with every hit.
func (s *Snapshot) LastHurtMob() (behavior.ID, int32) { return s.lastHurtMob, s.lastHurtStamp }

// BlocksSpace reports that nothing can teleport into the entity (boats, shulkers).
func (s *Snapshot) BlocksSpace() bool { return false }

// AttachPos is the position of an actor location.
func (s *Snapshot) AttachPos(loc int) behavior.Vec3 {
	switch loc {
	case attachFeet:
		return s.pos
	case attachBody, attachWeapon:
		return behavior.Vec3{X: (s.box.Min.X + s.box.Max.X) * 0.5, Y: (s.box.Min.Y + s.box.Max.Y) * 0.5, Z: (s.box.Min.Z + s.box.Max.Z) * 0.5}
	case attachHead:
		return s.head
	}
	return s.eyes
}

// Families is the mob's type_family list.
func (s *Snapshot) Families() []string { return s.families }

var _ behavior.Actor = (*Snapshot)(nil)

// Thing is an actor that is neither a player nor a mob as the mob runtime sees it: a leash
// knot, a lightning bolt, a projectile a mob pushes. It has no health and does nothing; the
// engine's type embeds it and gives what differs.
type Thing struct {
	// UID is its unique ID, At its position, Bounds its box and Kind its entity identifier.
	UID    behavior.ID
	At     behavior.Vec3
	Bounds behavior.Box
	Kind   string
	// Hurtable is set when it may be hurt.
	Hurtable bool
}

// ID is its unique ID.
func (a *Thing) ID() behavior.ID { return a.UID }

// Pos is its position.
func (a *Thing) Pos() behavior.Vec3 { return a.At }

// Box is its box.
func (a *Thing) Box() behavior.Box { return a.Bounds }

// Eyes is its position: it has no eyes.
func (a *Thing) Eyes() behavior.Vec3 { return a.At }

// Alive is true: it stays while it is found.
func (a *Thing) Alive() bool { return true }

// Removed is false, as Alive.
func (a *Thing) Removed() bool { return false }

// Pickable is false: nothing aims at it.
func (a *Thing) Pickable() bool { return false }

// Interacts is true.
func (a *Thing) Interacts() bool { return true }

// IsMob is false.
func (a *Thing) IsMob() bool { return false }

// IsPlayer is false.
func (a *Thing) IsPlayer() bool { return false }

// Flag is false for every flag.
func (a *Thing) Flag(int) bool { return false }

// Type is its entity identifier.
func (a *Thing) Type() string { return a.Kind }

// GameMode is -1: it is no player.
func (a *Thing) GameMode() int { return -1 }

// Riders is none.
func (a *Thing) Riders() []behavior.ID { return nil }

// Vehicle is none.
func (a *Thing) Vehicle() behavior.ID { return behavior.NoID }

// Owner is none.
func (a *Thing) Owner() behavior.ID { return behavior.NoID }

// Team is none.
func (a *Thing) Team() int { return 0 }

// Dimension is the Overworld's: no question about it reads it.
func (a *Thing) Dimension() int { return 0 }

// HeadRotation is level.
func (a *Thing) HeadRotation() (pitch, yaw float32) { return 0, 0 }

// BodyYaw is 0.
func (a *Thing) BodyYaw() float32 { return 0 }

// Invulnerable is set unless Hurtable.
func (a *Thing) Invulnerable() bool { return !a.Hurtable }

// HasHealth is false.
func (a *Thing) HasHealth() bool { return false }

// Targetable is false.
func (a *Thing) Targetable() bool { return false }

// Monster is false.
func (a *Thing) Monster() bool { return false }

// ArmourCoverage is 0: it wears nothing.
func (a *Thing) ArmourCoverage() float32 { return 0 }

// WearsHeadOf is false.
func (a *Thing) WearsHeadOf(string) bool { return false }

// Target is none.
func (a *Thing) Target() behavior.ID { return behavior.NoID }

// HijacksMount is false.
func (a *Thing) HijacksMount() bool { return false }

// LastHurtByMob is none.
func (a *Thing) LastHurtByMob() behavior.ID { return behavior.NoID }

// LastHurtMob is none.
func (a *Thing) LastHurtMob() (behavior.ID, int32) { return behavior.NoID, 0 }

// BlocksSpace is false.
func (a *Thing) BlocksSpace() bool { return false }

// AttachPos is its position.
func (a *Thing) AttachPos(int) behavior.Vec3 { return a.At }

var _ behavior.Actor = (*Thing)(nil)
