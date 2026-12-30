// Package mob runs mobs from their entity definitions with the entity library: the
// definition's components become the mob's goals, navigation, move control and physics,
// ticked in BDS's order. Nothing here knows any mob by name: a zombie and a cow differ only
// in their definition, as in BDS.
//
// Sensors and event components run (sensors.go), and the mob state components (state.go);
// loot and saving are not hooked up yet. The player package's Mob actor owns the entity, packets and damage.
//
// API: advanced (mobs follow Minecraft versions).
package mob

import (
	"encoding/json"
	"fmt"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/goal"
	"github.com/helix-bedrock/entity/move"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/entity/sensor"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/entity/trace"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/actor/mob/bat"
	"github.com/helix-bedrock/helix/actor/mob/blaze"
	"github.com/helix-bedrock/helix/actor/mob/camel"
	"github.com/helix-bedrock/helix/actor/mob/creeper"
	"github.com/helix-bedrock/helix/actor/mob/horse"
	"github.com/helix-bedrock/helix/actor/mob/molang"
	"github.com/helix-bedrock/helix/actor/mob/npc"
	"github.com/helix-bedrock/helix/actor/mob/panda"
	"github.com/helix-bedrock/helix/actor/mob/shulker"
	"github.com/helix-bedrock/helix/actor/mob/wolf"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"
)

// BDS's actor flag numbers the runtime sets itself.
const (
	FlagNoAI       = protocol.EntityDataFlagNoAI
	FlagCanClimb   = protocol.EntityDataFlagClimb
	FlagCanWalk    = protocol.EntityDataFlagWalk
	FlagBreathing  = protocol.EntityDataFlagBreathing
	FlagHasGravity = protocol.EntityDataFlagHasGravity
	FlagCollision  = protocol.EntityDataFlagHasCollision
)

// BDS's defaults for a mob without the components that set them.
const (
	defaultMaxAutoStep = 0.5625
	striderAutoStep    = 0.5    // low enough that it jumps to leave a lava pool
	endermanAutoStep   = 1.0625 // a whole block
	defaultAirSpeed    = 0.02
	// defaultLiquidSpeed is the underwater and lava movement every BDS mob
	// registers (Mob attribute setup); definitions may override it.
	defaultLiquidSpeed = 0.02
	// DefaultFollowRange is follow_range's base in blocks.
	DefaultFollowRange = 16
	// defaultHealth is the health and maximum until the health component is read.
	defaultHealth = 10
	// boundlessHealth is the health of a mob whose definition has no health component, which has no
	// maximum.
	boundlessHealth = 20
	// hurtTicks is how long a mob only takes damage above its last hurt.
	hurtTicks = 10
	// DeathTicks is how long a dead mob stays before it is removed and drops its experience.
	DeathTicks = 21
)

// Mob is one mob: its definition state, goals, navigation and body. It is used only from its
// entity's tick: Tick in the think phase, the rest on the region's goroutine.
type Mob struct {
	rt    *Runtime
	hooks Hooks
	typ   string
	// walk is the C++ class's walk target kind (behavior.WalkKindOf).
	walk behavior.WalkKind
	id   behavior.ID
	rid  uint64

	inst *definition.Instance
	// geneEvents is set until a new (not loaded) mob's genetics have run their birth events.
	geneEvents bool
	// arrival is the sound a new mob makes on its first tick, NoSound for none: a born one's birth, a
	// spawned one's spawn. One that starts with an event is silent.
	arrival int
	// parents are a baby's parents' genes, until it takes its own from them.
	parents *[2]*state.Genetics
	// savedHealth is a restored health the first rebuild puts in place of the default, 0 for none.
	savedHealth float32
	// rolled are the attributes rolled from their components (attrroll.go).
	rolled [rollCount]rolledAttr
	// blends are the parents' attributes a baby blends into its first roll.
	blends   [rollCount]attrBlend
	families []string
	// monster is whether families has "monster": asked for by every mob, every tick.
	monster bool
	// molangVars are the variable. variables Molang expressions set on the mob, by full
	// lower-case name (variable.x); nil until the first one.
	molangVars molang.Variables
	// treasure is what the last search for treasure found, nil without one (tame.go).
	treasure *treasureSites
	sel      goal.Selector
	nv       *nav.Navigation
	navigate navigator
	finder   *path.Finder
	movement component.Movement
	hasMove  bool
	ctl      move.Control
	// trace records what the mob does each tick while someone watches it (trace.go);
	// tracePathAt is the path length and node last recorded.
	trace       *trace.Log
	tracePathAt [2]int
	// traceGround and traceFeet are the blocks last recorded as stood on and stood in.
	traceGround, traceFeet path.Pos
	look                   move.Look
	jump                   move.Jump
	// jumpCtl is BDS's JumpControlComponent (jump.static or jump.dynamic).
	jumpCtl bool
	// slimer is movement.jump's slime move control state.
	slimer move.Slimer
	// swimDir is a squid's swim direction and squidPitch its body pitch;
	// see the package squid.
	swimDir    behavior.Vec3
	squidPitch float32
	lookSet    bool
	body       physics.Body
	// ride is the mob's riding (ride.go).
	ride riding
	// steer is a rider's steering and the dash (steer.go).
	steer steering
	// imitateNear is a parrot's scratch space for the monsters it imitates.
	imitateNear []behavior.Actor
	// boost is minecraft:boostable's state.
	boost boosting
	flags path.ActorFlags
	// ctlMoving is the move controls' moving, which the next physics move reads; flags holds
	// the moving flag clients see.
	ctlMoving bool
	// panicking is BDS's IsPanickingFlagComponent: set while the panic
	// goal runs, read by the is_panicking filter, never sent.
	panicking bool
	// doors is minecraft:annotation.open_door's state, nil without the component.
	doors *nav.OpenDoors
	// breaking is minecraft:annotation.break_door's state, breakCfg its settings.
	breaking *nav.DoorBreaking
	breakCfg nav.BreakDoors
	// teleported is set by Teleport until the engine sends the move (TakeTeleport).
	teleported bool

	pitch, yaw, headYaw, bodyYaw float32
	prevPitch, prevYaw           float32
	// stillTicks and lastHeadYaw are BDS's body control state: how long the head has stayed
	// within 15 degrees of lastHeadYaw (control.go).
	stillTicks  int32
	lastHeadYaw float32
	// life is the ticks left of a limited lifetime, 0 without one (summon.go).
	life int32
	// bat is a bat's resting.
	bat bat.Rest
	// npc is what an NPC says and looks like, nil for any other mob; it is set once, as the mob is made.
	npc *npc.State
	// camel is how a camel was last seen sitting.
	camel camel.Seat
	// class is what the mob has from its type's own class.
	class *class
	// defW and defH are the definition's collision size in blocks before the scale, as the
	// actor data sends it; the body's size is these times the scale (setSize).
	defW, defH float32

	// hp is the health attribute: its value the health, its default maximum the health at
	// full before Health Boost, whose modifier raises its maximum (attributes.go).
	hp attribute.Instance
	// speedAttr is the movement attribute, its base the rolled speed and its modifiers
	// sprinting, effects, freezing, boosting and drinking (movement.go).
	speedAttr attribute.Instance
	// followRange and knockback are follow_range and knockback_resistance; luck is
	// minecraft:luck, which every mob carries and nothing in vanilla reads (attributes.go).
	followRange, knockback, luck attribute.Instance
	// attack is minecraft:attack_damage, its range the attack component's damage and its value what the
	// last swing rolled in it (rollDamage). For most mobs that is one value, so the Strength and
	// Weakness modifiers on it change nothing and the Attack hooks work the damage out (attributes.go).
	attack attribute.Instance
	// underwaterSpeed is minecraft:underwater_movement's value, in blocks a tick.
	underwaterSpeed float32
	// jumpStrength is minecraft:horse.jump_strength, which the client of a rider steering
	// the horse jumps by; hasJumpStrength is false without the component.
	jumpStrength, jumpStrengthMax float32
	hasJumpStrength               bool
	// hitBoxes is minecraft:custom_hit_test as actor data (showdata.go), nil without it.
	hitBoxes map[string]any
	// lavaSpeed is minecraft:lava_movement's value, in blocks a tick.
	lavaSpeed float32
	hasAttack bool
	// attackEffect is minecraft:attack's effect_name, effect_duration (in ticks) and
	// effect_amplifier, given by the melee goals' hit.
	attackEffect attackEffect

	target, lastHurtBy, lastHurtMob behavior.ID
	// lastHurtByPlayer is BDS's mLastHurtByPlayerId: the last player that
	// hurt the mob.
	lastHurtByPlayer behavior.ID
	lastHurtTick     uint64
	// lastHurtByTime is BDS's mLastHurtByMobTime: the ticks lastHurtBy is still kept
	// (hurt.go).
	lastHurtByTime int32
	lastHurtStamp  int32
	lastHurtAmount float32
	hurtTime       int32
	// hurtSwallowed is whether the hurt time took the last hurt whole.
	hurtSwallowed bool
	// inWall is how long its breathing point has been in a block.
	inWall WallTime
	// graze is a horse's grazing.
	graze horse.Graze
	// ramming is set while a ram's hit is carried out.
	ramming bool
	// playerHitTime counts down from playerHitTicks after a player hurt the mob: Molang's
	// query.last_hit_by_player.
	playerHitTime int32
	// farPlayer is the player whose shot is hitting the mob from outside its region, where no actor is found by
	// ID; NoID for none (SetFarPlayer).
	farPlayer behavior.ID
	// equip is what the mob holds and wears (equipment.go); charged and chargeAmount its
	// crossbow's state.
	equip [EquipSlots]behavior.Item
	// items are the item components (items.go): hasItems is set once they are built, inv is
	// minecraft:inventory's slots, equipState minecraft:equip_item's waiting stack, and
	// canPickUp the spawn roll pickup_based_on_chance reads.
	items    behavior.Items
	hasItems bool
	inv      inventory
	// love is the make_love state (love.go).
	love       love
	equipState behavior.EquipState
	// admireState and barterState are minecraft:admire_item's and minecraft:barter's
	// state (barter.go); barterLoot is the one item BarterLoot gives.
	admireState             behavior.AdmireState
	barterState             behavior.BarterState
	barterLoot              [1]behavior.Item
	canPickUp, canPickUpSet bool
	charged                 bool
	chargeAmount            int8
	// pushNear is scratch space for the actors pushActors finds.
	pushNear []behavior.Actor
	// pushQuery is the world pushActors hands the push, kept here so the push allocates nothing.
	pushQuery pushQuery
	// selfTester is the state components' tester of the mob alone (readStates).
	selfTester definition.Tester
	// shulkerNear is scratch space for the actors physWorld.shulkerBoxes looks through.
	shulkerNear []behavior.Actor
	// standBoxes is scratch space for StandingOn.
	standBoxes []path.Box
	lastCause  int
	deathTime  int32
	// wither is the state of the wither's goals (families.go).
	wither witherState
	// drag is an ender dragon's own state, nil for every other mob.
	drag *dragonState
	// horseDead is set once the horse class's death ran (tame.go).
	horseDead  bool
	persistent bool
	// nameTag is the mob's name (BDS's setNameTag), "" for none.
	nameTag string
	// suspect is the suspect_tracking location; sonicCooldown the warden's sonic boom
	// cooldown, set when hasSonicCooldown is (warden.go).
	suspect          suspicion
	sonicCooldown    uint64
	hasSonicCooldown bool
	// nextTouch is the tick from which a touch makes the warden angry again.
	nextTouch uint64
	// heardTick is the tick of the last vibration it heard, set when hasHeard is.
	heardTick uint64
	hasHeard  bool
	// shotTick is the tick of the last vibration of a projectile it heard, set when hasShot is.
	shotTick uint64
	hasShot  bool
	// trusted are the IDs the trust component holds (tame.go).
	trusted []behavior.ID
	// chasing, targetLeader, caravanHead and caravanTail are play's, follow_target_captain's
	// and follow_caravan's state (pack.go).
	chasing                                bool
	targetLeader, caravanHead, caravanTail behavior.ID
	// hurtThisTick and wasHurt are BDS 1.26.60's hurt flags (wasHurt is copied from
	// hurtThisTick each tick); pushedBy is who last pushed the mob
	// (projectile.go, host.go).
	hurtThisTick, wasHurt bool
	pushedBy              behavior.ID
	hasPushedBy           bool
	// panda is a panda's sitting transition and roll.
	panda panda.Pose
	// customBox is set while a goal's own box stands in for the mob's size;
	// hurtAt is the tick of the last hurt that landed;
	// fallImmune is the mob's fall damage immunity; ramHorn is the ram's horn dropper
	// flag; mingle is the mingle goal's state, set when hasMingle is (host.go, ram.go, mingle.go).
	customBox, fallImmune, ramHorn bool
	hurtAt                         uint64
	mingle                         behavior.MingleState
	hasMingle                      bool
	// effects are the mob's effects (effects.go).
	effects effect.List
	// leashHolder is the entity holding the mob's leash, NoID for none (breed.go).
	leashHolder behavior.ID
	// owner is the entity that tamed the mob, NoID for none; madTime
	// counts the ticks of a refused horse's rear-up (tame.go).
	owner   behavior.ID
	madTime int32
	// standTime is the horse's HorseStandCounterComponent: 1 when it rears up, counted
	// on until the stand ends.
	standTime int32
	// standFalls is a standing horse going down, moved by its rider's client.
	standFalls bool
	// savedInts are a loaded or newborn mob's colour, variant and mark variant, each used
	// once when its component is first applied (RestoreIntData).
	savedInts []DataValue
	// wolf is a wolf's wet and shake state.
	wolf wolf.Shake
	// strengthDef is the minecraft:strength last read, nil without one (horse.go).
	strengthDef json.RawMessage
	// saved is the age and breeding state a save holds, put back once the components are
	// built; births is scratch space for a mating's babies.
	saved *SavedState
	// savedTimer is minecraft:timer's part of it, kept until the sensors are built.
	savedTimer *sensor.TimerProgress
	births     []state.Birth
	// pendingHome is a home set before the components were built (a loaded mob, a bee a
	// hive lets out), put on minecraft:home once they are (home.go).
	pendingHome    behavior.Pos
	pendingHomeDim int
	hasPendingHome bool
	// states are the definition's state components (state.go), stateEnv what they run with,
	// stateComps the components they were read from. despawned is set when the mob despawned.
	states *state.Set
	// hotMarkers caches the markers read every tick (trust, freeze_immune), set with states.
	hotMarkers hotMarkerBits
	stateEnv   state.Env
	stateComps definition.Group
	despawned  bool
	// fireTicks is how long the mob still burns (the engine counts it down and burns it, as
	// it does a player); air and maxAir its air supply.
	fireTicks int32
	// splash is the water of a thrown water bottle on the mob (Splash).
	splash splashState
	// freeze is the freeze strength, 0 to 1 (freeze.go).
	freeze      float32
	air, maxAir int16
	// sensors are the definition's sensors and event components (sensors.go), sensorEnv what
	// they run with, sensorComps the components they were read from.
	sensors     *sensor.Set
	sensorEnv   sensor.Env
	sensorComps definition.Group
	// swell is the creeper's swell.
	swell creeper.Swell
	// transforming is set while a due transformation waits for Apply.
	transforming bool
	// blast is the explosion its minecraft:explode queued for Apply.
	blast        state.Explosion
	noActionTime int32
	// ticks is the mob's age in ticks since it was loaded, which sets where in its sway a
	// swimming mob is.
	ticks int32
	// dolphin is movement.dolphin's state.
	dolphin move.Dolphin
	// sway is movement.sway's settings, read with the movement component.
	sway move.Sway
	// prefPath is minecraft:preferred_path for the pathfinder, nil for BDS's default;
	// breakable is the blocks minecraft:break_blocks breaks, nil without it.
	// dyn and hopper are minecraft:jump.dynamic's jump kinds and the hop control's state;
	// hasDyn is set when the mob has jump.dynamic. wasOnGround is OnGround before the
	// last move.
	dyn         move.Dynamic
	hopper      move.Hopper
	hasDyn      bool
	wasOnGround bool
	// entered is whether the body was readied for its first move (physics.Body.Enter); a loaded
	// mob's is as it was saved.
	entered   bool
	prefPath  *path.PreferredPath
	breakable func(path.Block) bool
	// bushHurts is sensorHurt for the pathfinder, nil without a damage sensor.
	bushHurts func(path.Block, path.Pos) (hurts, ok bool)
	// outlineBuf is the outline of the block breakBlocksTick looks at.
	outlineBuf [1]outline
	// avoid is the navigation's blocks_to_avoid for the pathfinder, nil without any.
	avoid func(path.Block) bool
	// onHotBlock is BDS's on-hot-block flag (SetOnHotBlock).
	onHotBlock bool
	// hijackable is CanBeHijackedByPassengerComponent, which mount_pathing adds while it
	// runs; persistSit is PersistSitComponent, which look_at_player's sit variant adds
	// (actions.go). Neither is read by Helix yet.
	hijackable, persistSit bool
	// aggroedByPlayer is EnderMan's mAggroedByPlayer: a player's hit made it angry.
	aggroedByPlayer bool
	// growlIn is how many ticks are left until a zombified piglin growls, 0 for no growl.
	growlIn int32
	// shulker is where a shulker sits (shulker.go).
	shulker   shulker.State
	moveTrack moveTrack
	// data is the actor data the components wrote (data.go).
	data []DataValue
	// scale is minecraft:scale's value, the size the client draws the mob at (a rabbit 0.6,
	// babies their group's own).
	scale float32
	// dw is the DwellerComponent's state and the trade window's player (dweller.go);
	// trade the trade components' state (trade.go); pathNodes scratch for PathNodes.
	dw    dweller
	trade tradeState
	// kinetic is the running use_kinetic_weapon charge (kinetic.go).
	kinetic   KineticCharge
	pathNodes []behavior.Pos
	// moveSpeed is the speed the move control last chose, kept between ticks so walking
	// speeds up a tenth at a time; a move control with nowhere to go sets it to 0.
	moveSpeed float32
	// speedSetting is BDS's per-mob speed setting, which the move controls set and the
	// ground and water travel read in place of the movement attribute. It keeps its value
	// while the mob stands still.
	speedSetting float32

	// rnd is the mob's own random, seeded from its ID, so what it draws does not depend on
	// which mobs think on which core.
	rnd *Random
	// thinking is set during Tick: ops queue instead of running, flag changes wait for Apply.
	thinking   bool
	flagsDirty bool
	ops        []op
	snap       Snapshot
	// initOther is the "other" of the mob's init event, such as the mob it transformed from;
	// nil after the first refresh.
	initOther behavior.Actor
	// heldScratch is heldItems' list of the items a player holds, kept for the next call.
	heldScratch []string
	// tickAI is set by TickPhysics when Publish and Tick should run this tick; noAITick and
	// stillTick are what TickPhysics found for Tick (no_ai set, and not moving by itself).
	tickAI, noAITick, stillTick bool
	// allay is what an allay remembers (allay.go).
	allay allay
	// transport is the transport_items and flower offer state.
	transport transporting
	// blaze is a blaze's hovering.
	blaze blaze.Hover
	// serial is set while the goals run one mob at a time (Goals): ops that change another
	// mob's AI state then run at once instead of waiting for Apply.
	serial bool
	// onBox is told the snapshot's box each time it is taken (SetBoxListener).
	onBox func(behavior.Box)

	v view
}

// New makes a mob of the type at pos. method is how it came to be (spawned, born, loaded),
// which picks the event its definition runs first.
func (rt *Runtime) New(typ string, uniqueID int64, runtimeID uint64, pos behavior.Vec3, yaw float32, hooks Hooks, method definition.InitMethod) (*Mob, error) {
	return rt.NewWithEvent(typ, uniqueID, runtimeID, pos, yaw, hooks, method, "")
}

// NewWithEvent is New with the event a mob starts with when method is
// definition.InitEvent, as an identifier such as minecraft:pillager<event> asks.
func (rt *Runtime) NewWithEvent(typ string, uniqueID int64, runtimeID uint64, pos behavior.Vec3, yaw float32, hooks Hooks, method definition.InitMethod, initEvent string) (*Mob, error) {
	def, ok := rt.defs[typ]
	if !ok {
		return nil, fmt.Errorf("mob: no definition for %s", typ)
	}
	m := &Mob{
		rt: rt, hooks: hooks, typ: typ, walk: behavior.WalkKindOf(typ), class: classOf(typ), id: behavior.ID(uniqueID), rid: runtimeID,
		target: behavior.NoID, lastHurtBy: behavior.NoID, lastHurtMob: behavior.NoID, lastHurtByPlayer: behavior.NoID, lastCause: -1, leashHolder: behavior.NoID, owner: behavior.NoID, dw: dweller{trading: behavior.NoID}, love: love{partner: behavior.NoID},
		targetLeader: behavior.NoID, caravanHead: behavior.NoID, caravanTail: behavior.NoID, ride: riding{vehicle: behavior.NoID, left: behavior.NoID},
		yaw: yaw, headYaw: yaw, bodyYaw: yaw, prevYaw: yaw,
		finder: path.NewFinder(),
		hp:     newHealth(defaultHealth), speedAttr: newMovement(), followRange: newFollowRange(), knockback: newKnockback(), luck: newLuck(), attack: newAttack(),
		underwaterSpeed: defaultLiquidSpeed, lavaSpeed: defaultLiquidSpeed,
	}
	m.rnd = NewRandom(uint64(uniqueID)) //nolint:gosec // the bits of the ID seed the random
	m.v = view{blocks: rt.Blocks, env: rt.Env, rnd: m.rnd, m: m}
	m.navigate.m = m
	m.body = physics.Body{Pos: pos, PrevPos: pos, Yaw: yaw, SwimSpeed: 1, MaxAutoStep: m.class.maxAutoStep(), AirSpeed: defaultAirSpeed, HasPhysics: true, Vex: m.class.vex, JumpBoost: noEffect, Levitation: noEffect, WingFlapDrag: m.class.wingFlapDrag}
	m.flags.Set(FlagHasGravity, true)
	m.flags.Set(FlagCollision, true)
	if v := m.class.ambientInterval; v > 0 {
		m.setData(state.DataAmbientInterval, v)
	}
	for _, d := range m.class.shows {
		m.setData(d.Key, d.Value)
	}
	if own := m.class.before; own != nil {
		own(m)
	}
	m.inst = definition.New(def, m, method, initEvent)
	m.presetHealth(def)
	m.geneEvents = method != definition.InitLoaded
	m.arrival = arrivalSound(method)
	m.entered = method == definition.InitLoaded
	m.ride.addRiders = method != definition.InitLoaded
	m.setSize(0.6, 1.8)
	if own := m.class.start; own != nil {
		own(m, method)
	}
	m.startHorns()
	m.snapshot()
	return m, nil
}

// Type is the mob's entity type.
func (m *Mob) Type() string { return m.typ }

// Families is the mob's type_family list.
func (m *Mob) Families() []string { return m.families }

// Body is the mob's movement state.
func (m *Mob) Body() *physics.Body { return &m.body }

// Flags are the mob's actor flags.
func (m *Mob) Flags() *path.ActorFlags { return &m.flags }

// Rotation is the mob's pitch, yaw, head yaw and body yaw.
func (m *Mob) Rotation() (pitch, yaw, headYaw, bodyYaw float32) {
	return m.pitch, m.yaw, m.headYaw, m.bodyYaw
}

// Scale is the size the client draws the mob at, from minecraft:scale (1 without it).
func (m *Mob) Scale() float32 {
	if m.scale <= 0 {
		return 1
	}
	return m.scale
}

// Size is the mob's collision width and height, with its scale applied.
func (m *Mob) Size() (w, h float32) { return m.body.Width, m.body.Height }

// MaxHealth is the health attribute's maximum.
func (m *Mob) MaxHealth() float32 { return m.hp.Max() }

// SetHealthBoost puts Health Boost's modifier (an addition) on the health maximum, 0 to take
// it off. As BDS's attribute instance does when its maximum drops, health above the new
// maximum is cut to it; a rising maximum leaves health as it is.
func (m *Mob) SetHealthBoost(v float32) {
	if v == 0 {
		m.hp.RemoveModifier(healthBoostID)
		return
	}
	m.hp.PutModifier(attribute.Modifier{ID: healthBoostID, Name: healthBoostName, Amount: v, Operation: attribute.OperationAdd, Operand: attribute.OperandMax})
}

// HealthValue is the mob's health.
func (m *Mob) HealthValue() float32 { return m.hp.Value() }

// SetHealth sets the health straight, between 0 and the maximum, with no hurt or death
// handling: for actors that run their own damage, as BDS's armour stand burns its health
// attribute down.
func (m *Mob) SetHealth(h float32) { m.hp.SetValue(max(h, 0)) }

// AttackDamage is the attack component's damage.

// LavaSpeed is the mob's movement speed in lava.
func (m *Mob) LavaSpeed() float32 { return m.lavaSpeed }

// JumpStrength is the horse.jump_strength attribute's value and maximum; ok is false
// without it.
func (m *Mob) JumpStrength() (v, mx float32, ok bool) {
	return m.jumpStrength, m.jumpStrengthMax, m.hasJumpStrength
}

// MovementSpeed is the movement attribute.
func (m *Mob) MovementSpeed() float32 { return m.speedAttr.Value() }

// MaxMovementSpeed is the most the movement attribute can be.
func (m *Mob) MaxMovementSpeed() float32 { return m.speedAttr.Max() }

// Dead reports a mob with no health left.
func (m *Mob) Dead() bool { return m.hp.Value() <= 0 }

// setSize gives the mob the definition size w by h. As in BDS, the box the mob moves and
// collides with is that size times its scale (half for most babies), at least minBoxSide on
// each side; the actor data still carries the unscaled size, and clients apply the scale.
func (m *Mob) setSize(w, h float32) {
	m.defW, m.defH = w, h
	s := m.Scale()
	w, h = max(w*s, minBoxSide), max(h*s, minBoxSide)
	m.body.Width, m.body.Height = w, h
	m.body.Box = boxAt(m.body.Pos, w, h)
	m.customBox = false
}

// minBoxSide is the smallest a side of a scaled collision box gets, in blocks, as in BDS.
const minBoxSide = 0.005

// rescale fits the box to a scale that changed, keeping the definition size. A shulker
// fits its own box every tick (shulker.go), so it is left alone.
func (m *Mob) rescale() {
	if m.class.shulker || m.defW == 0 {
		return
	}
	s := m.Scale()
	w, h := max(m.defW*s, minBoxSide), max(m.defH*s, minBoxSide)
	if absf(w-m.body.Width) > boxSlack || absf(h-m.body.Height) > boxSlack {
		m.setSize(m.defW, m.defH)
	}
}

// SyncedSize is the size the mob's actor data carries: the definition size, unscaled, as
// BDS sends it (clients multiply it by the scale themselves).
func (m *Mob) SyncedSize() (w, h float32) { return m.defW, m.defH }

func boxAt(p path.Vec3, w, h float32) path.Box {
	return path.Box{Min: path.Vec3{X: p.X - w/2, Y: p.Y, Z: p.Z - w/2}, Max: path.Vec3{X: p.X + w/2, Y: p.Y + h, Z: p.Z + w/2}}
}

// TickPhysics runs the first part of the thinking half of one tick of the mob on region r, in BDS
// 1.26.60's system order: the definition's pending changes and the actor tick, then the
// movement pipeline, which moves the mob by what its controls decided on the previous tick.
// The region runs every mob's TickPhysics, then every mob's Publish, Goals and Tick, as BDS
// runs each system over every actor before the next. It may run at the same time as other
// mobs' TickPhysics (see think.go). It reports whether the mob's death has ended and it should be
// removed; then Tick does nothing this tick.
func (m *Mob) TickPhysics(r *world.Region) (remove bool) {
	m.v.r = r
	m.tickAI = false
	if !m.trace.Step() {
		return false
	}
	m.traceTick()
	m.thinking = true
	remove = m.move()
	m.thinking = false
	return remove
}

// Build reads a new mob's parts from its definition, with what its init event adds, without
// waiting for its first tick; what the event does to others waits for that tick's Apply. It does
// nothing to a mob already built. Runs: the goroutine of region r, which the mob is in.
func (m *Mob) Build(r *world.Region) {
	m.v.r = r
	if !m.inst.Changed() && m.inst.Components() != nil {
		return
	}
	m.thinking = true
	m.refresh()
	m.thinking = false
}

// Publish takes the snapshot the other mobs read while they run Tick, so their goals see
// where the mob moved to this tick. It may run at the same time as other mobs' Publish and
// reads nothing of them.
func (m *Mob) Publish() {
	if m.tickAI {
		m.snapshot()
	}
}

// Goals runs the mob's goal selector after every mob's Publish, one mob at a time on the
// region's goroutine, newest first, as BDS's goal system visits mobs. What the goals do to
// other mobs' AI state (targets, love, caravans, mingling, events) lands at once, so the mobs
// after it see it, and the mob's snapshot is taken again for them.
func (m *Mob) Goals() {
	if !m.tickAI {
		return
	}
	m.thinking, m.serial = true, true
	m.tickFlock()
	m.sel.Tick(m.noAITick)
	m.boostTick()
	m.hasPushedBy = false
	m.thinking, m.serial = false, false
	m.snapshot()
}

// Tick runs the rest of the thinking half after every mob's Goals: navigation, the move
// control, the jump and look controls and the body control, then the state components and the
// sensors. It may run at the same time as other mobs' Tick (see think.go); call Apply after it.
// It reports whether the mob despawned and should be removed after that Apply.
func (m *Mob) Tick() (remove bool) {
	if !m.tickAI {
		return false
	}
	m.tickAI = false
	m.thinking = true
	m.splash.on = m.splash.on && !m.splash.seen
	if m.inst.Changed() {
		// What a goal's event added is built first.
		m.refresh()
	}
	m.think()
	remove = m.systemTick()
	m.splash.seen = true
	m.thinking = false
	return remove
}

// think is Tick's work: the AI systems after the goals, which read only the mob itself and
// the other mobs' snapshots.
func (m *Mob) think() {
	if m.nv != nil {
		nm := m.navMob()
		if nav.ShouldTick(false, m.noAITick, m.hp.Value()) {
			m.nv.Tick(pathWorld{&m.v}, &nm)
		}
		m.openDoorsTick(&nm)
		m.breakDoorsTick(&nm)
		m.traceWanted()
	}
	if own := m.class.think; own != nil {
		own(m)
	}
	if !m.stillTick && !m.steer.driving {
		m.moveControl()
	}
	m.jumpControl()
	m.hopAnimation()
	if m.steer.driving {
		// The rider's steering owns the facing (steer_dash.go).
		return
	}
	m.lookControl()
	m.bodyControl()
}

// SetPos moves the mob, as a teleport does.
func (m *Mob) SetPos(p behavior.Vec3) {
	m.body.Pos, m.body.PrevPos = p, p
	m.body.Box = boxAt(p, m.body.Width, m.body.Height)
	m.customBox = false
	if !m.thinking {
		m.snapshot()
	}
}

// Ready builds the mob from its definition before it is in the world, so its size,
// attributes and flags are known: the natural spawner checks them before adding it. r is the
// region it will join. Runs: owner of r.
func (m *Mob) Ready(r *world.Region) {
	m.v.r = r
	if m.inst.Components() == nil {
		m.refresh()
	}
	m.snapshot()
}

// EnsureReady is Ready for a mob already in r that has not ticked since it was made or loaded, so
// what others ask of it is known; for any other it does nothing. Runs: owner.
func (m *Mob) EnsureReady(r *world.Region) {
	if m.inst != nil && m.inst.Components() == nil {
		m.Ready(r)
	}
}

// Definition is the mob's entity file, nil for none. Runs: anywhere.
func (m *Mob) Definition() *definition.Definition {
	if m.inst == nil {
		return nil
	}
	return m.inst.Definition()
}

// RunEvent runs a definition event on the mob. It reports false, as BDS's /event counts a
// failure, when the mob's file has no such event, the event already runs on the mob (a loop)
// or a listener vetoed it; an event whose own filter fails still ran.
func (m *Mob) RunEvent(name string) bool {
	if m.inst == nil {
		return false
	}
	return m.inst.Execute(name, m.tester(nil))
}

// The variants BDS's skeleton class sets for each kind.
const (
	skeletonVariant int32 = iota
	witherSkeletonVariant
	strayVariant
	boggedVariant
	parchedVariant
)
