// Package mob runs mobs from their entity definitions with the entity library: the
// definition's components become the mob's goals, navigation, move control and physics,
// ticked in BDS's order. Nothing here knows any mob by name: a zombie and a cow differ only
// in their definition, as in BDS.
//
// Sensors and event components run (sensors.go), and the mob state components (state.go);
// loot and saving are not hooked up yet. The player package's Mob actor owns the entity, packets and damage.
package mob

import (
	"encoding/json"
	"fmt"
	"log/slog"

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
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
)

// BDS's actor flag numbers the runtime sets itself.
const (
	FlagNoAI       = 16
	FlagCanClimb   = 19
	FlagCanWalk    = 22
	FlagBreathing  = 35
	FlagHasGravity = 49
	FlagCollision  = 48
)

// BDS's defaults for a mob without the components that set them.
const (
	defaultMaxAutoStep = 0.5625
	defaultAirSpeed    = 0.02
	// defaultLiquidSpeed is the underwater and lava movement every BDS mob
	// registers (Mob attribute setup); definitions may override it.
	defaultLiquidSpeed = 0.02
	defaultFollowRange = 16
	defaultHealth      = 10
	// hurtTicks is how long a mob only takes damage above its last hurt.
	hurtTicks = 10
	// deathTicks is how long a dead mob stays before it is removed.
	deathTicks = 20
)

// Runtime is what every mob of a server shares: the block tables, the engine's answers and
// the goal registry. Runs: read from any region once built.
type Runtime struct {
	Blocks *Blocks
	Env    Env
	// Goals maps goal components to factories; vanilla's by default.
	Goals *component.Registry
	// Villages is the village system dwellers belong to, nil for none (dweller.go).
	Villages Villages
	// Walk is the blocks the walk target scores look for (behavior.WalkTarget);
	// BDS's by default. Set it before mobs tick.
	Walk behavior.WalkBlocks
	// ItemRules answers the item components' item questions (items.go); nil gives mobs no
	// item components. Set it before mobs tick.
	ItemRules behavior.ItemRules
	// Scores answers Molang's query.scoreboard: the score an entity, by unique ID, has in
	// an objective, ok false when it has none. nil answers 0 for every query. Set it
	// before mobs tick; it is called from region goroutines.
	Scores func(objective string, uniqueID int64) (score int32, ok bool)
	// Log is where the runtime logs definitions it cannot run.
	Log *slog.Logger
	// parser reads definitions; parsed definitions are cached by type.
	parser *definition.Parser
	defs   map[string]*definition.Definition
	// sounds are the level sound events' numbers by name.
	sounds map[string]int
}

// NewRuntime returns a runtime with vanilla's goals.
func NewRuntime(b *Blocks, env Env, log *slog.Logger) *Runtime {
	rt := &Runtime{Blocks: b, Env: env, Goals: component.Vanilla(), Walk: behavior.DefaultWalkBlocks(), Log: log, parser: definition.NewParser(), defs: map[string]*definition.Definition{}, sounds: map[string]int{}}
	for n := range packet.SoundEventCount {
		if name := packet.SoundEventName(n); name != "" {
			rt.sounds[name] = n
		}
	}
	return rt
}

// SoundName is the name of a level sound event number, "" for none.
func SoundName(n int) string {
	if n == behavior.NoSound {
		return ""
	}
	return packet.SoundEventName(n)
}

// SoundKnown reports whether name is a level sound event. BDS reads a definition's sound
// names into these numbers, so a name that is not one plays nothing.
func SoundKnown(name string) bool {
	_, ok := packet.SoundEventNumber(name)
	return ok
}

// Parse reads and caches the definition of an entity type. Call it at boot for every type,
// so regions only read the cache.
func (rt *Runtime) Parse(typ string, raw json.RawMessage) error {
	def, warnings, err := rt.parser.Parse(raw)
	if err != nil {
		return fmt.Errorf("mob: parse %s: %w", typ, err)
	}
	addVexGoals(typ, def)
	for _, w := range warnings {
		rt.Log.Debug("entity definition", "type", typ, "warning", w)
	}
	rt.defs[typ] = def
	return nil
}

// Definition is typ's parsed definition.
func (rt *Runtime) Definition(typ string) (*definition.Definition, bool) {
	d, ok := rt.defs[typ]
	return d, ok
}

// Has reports a parsed definition for typ.
func (rt *Runtime) Has(typ string) bool { _, ok := rt.defs[typ]; return ok }

// ArmorHooks is what an engine that knows the mob's armour implements on its Hooks: what
// the armour leaves of damage amount of cause from by, as BDS's Mob hurt (armour, protection
// enchantments, Resistance, then absorption), after the hurt time has taken its part.
type ArmorHooks interface {
	AfterArmor(m *Mob, amount float32, cause int, by behavior.ID) float32
}

// DepthStriderHooks is what an engine whose mobs wear enchanted boots implements on its
// Hooks: the Depth Strider level of the boots the mob wears, 0 for none. It is asked each
// tick the mob was in water, before it moves.
type DepthStriderHooks interface {
	DepthStrider(m *Mob) int32
}

// HurtingHooks is what an engine that lets others refuse or change a mob's hurts implements on
// its Hooks: the damage amount of cause from by the mob takes once its damage sensors and its
// hurt time let the hurt through, before the hurt time starts and the armour takes its share;
// false for none.
type HurtingHooks interface {
	Hurting(m *Mob, amount float32, cause int, by behavior.ID) (float32, bool)
}

// DamageHooks answer whether an item has taken damage: the engine keeps item damage in the
// stack's Data, which the mob never reads. has_damaged_equipment asks it.
type DamageHooks interface {
	ItemDamaged(it behavior.Item) bool
}

// Hooks are what the engine does for one mob: its packets and its effects on others. They
// run on the region's goroutine, never while mobs think.
type Hooks interface {
	// Attack is a melee hit on the entity with the ID; it reports a hit and whether the
	// entity died. It runs in the mob's Apply.
	Attack(m *Mob, target behavior.ID) (hit, killed bool)
	// Swing swings the mob's arm for those who see it.
	Swing(m *Mob)
	// Sound plays a level sound event at p.
	Sound(m *Mob, sound int, p behavior.Vec3)
	// FlagsChanged tells those who see the mob that its actor flags or air changed.
	FlagsChanged(m *Mob)
	// Shoot fires the projectile def (aux value aux) at the target as minecraft:shooter
	// does, at power when above 0, playing sound (a level sound event, NoSound for none).
	Shoot(m *Mob, target behavior.ID, def string, aux int32, power float32, sound int)
	// ActorEvent sends an actor event about the mob.
	ActorEvent(m *Mob, id int)
	// Hurt hurts the mob through the engine's hurt (its packets included) with no attacker.
	Hurt(m *Mob, amount float32, cause int)
	// Born makes the baby of a mating beside the parent m (as BDS's breeding
	// does) and returns it as the mob runtime sees it, nil when
	// none was made. It runs in m's Apply.
	Born(m *Mob, b state.Birth) behavior.Actor
	// Experience drops experience orbs worth amount at the mob.
	Experience(m *Mob, amount int32)
	// Ignite sets the entity with the ID on fire for at least seconds: a melee hit's
	// can_spread_on_fire. It runs in the mob's Apply.
	Ignite(m *Mob, target behavior.ID, seconds int32)
	// LeashDropped is the mob's leash coming off; dropLead drops a lead
	// item at the mob.
	LeashDropped(m *Mob, dropLead bool)
}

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
	// parents are a baby's parents' genes, until it takes its own from them.
	parents *[2]*state.Genetics
	// savedHealth is a restored health the first rebuild puts in place of the default, 0 for none.
	savedHealth float32
	// rolled are the attributes rolled from their components (attrroll.go).
	rolled [rollCount]rolledAttr
	// blends are the parents' attributes a baby blends into its first roll.
	blends   [rollCount]attrBlend
	families []string
	// molangVars are the variable. variables Molang expressions set on the mob, by full
	// lower-case name (variable.x); nil until the first one.
	molangVars map[string]molangValue
	sel        goal.Selector
	nv         *nav.Navigation
	navigate   navigator
	finder     *path.Finder
	movement   component.Movement
	hasMove    bool
	ctl        move.Control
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
	// see squid.go.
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
	// wasResting is a bat's resting flag of the tick before.
	// life is the ticks left of a limited lifetime, 0 without one (summon.go).
	life       int32
	wasResting bool
	// breath is where the look control aims from (breathing.go).
	breath breathRatio
	// eye is where the mob's eyes are on its box (eyes.go).
	eye eyeRatio
	// head is where the mob's head attach point is (breathing.go).
	head eyeRatio
	// defW and defH are the definition's collision size in blocks before the scale, as the
	// actor data sends it; the body's size is these times the scale (setSize).
	defW, defH float32

	// hp is the health attribute: its value the health, its default maximum the health at
	// full before Health Boost, whose modifier raises its maximum (attributes.go).
	hp attribute.Instance
	// speedAttr is the movement attribute, its base the rolled speed and its modifiers
	// sprinting, effects, freezing, boosting and drinking (sprint.go).
	speedAttr attribute.Instance
	// followRange and knockback are follow_range and knockback_resistance; luck is
	// minecraft:luck, which every mob carries and nothing in vanilla reads (attributes.go).
	followRange, knockback, luck attribute.Instance
	// attack is minecraft:attack_damage, from the attack component's damage (its highest):
	// its range is that one value, so the Strength and Weakness modifiers on it change
	// nothing and the Attack hooks work the damage out (attributes.go).
	attack attribute.Instance
	// underwaterSpeed is minecraft:underwater_movement's value, in blocks a tick.
	underwaterSpeed float32
	// jumpStrength is minecraft:horse.jump_strength, which the client of a rider steering
	// the horse jumps by; hasJumpStrength is false without the component.
	jumpStrength, jumpStrengthMax float32
	hasJumpStrength               bool
	// lavaSpeed is minecraft:lava_movement's value, in blocks a tick.
	lavaSpeed float32
	// attackMin is the attack component's lowest damage (guardians roll in the range).
	attackMin float32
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
	// (forget.go).
	lastHurtByTime int32
	lastHurtStamp  int32
	lastHurtAmount float32
	hurtTime       int32
	// playerHitTime counts down from playerHitTicks after a player hurt the mob: Molang's
	// query.last_hit_by_player.
	playerHitTime int32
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
	// selfTester is the state components' tester of the mob alone (readStates).
	selfTester definition.Tester
	// shulkerNear is scratch space for the actors physWorld.shulkerBoxes looks through.
	shulkerNear []behavior.Actor
	// standBoxes is scratch space for StandingOn.
	standBoxes []path.Box
	lastCause  int
	deathTime  int32
	// wither is the state of the wither's goals (wither.go).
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
	// trusted are the IDs the trust component holds (trust.go).
	trusted []behavior.ID
	// chasing, targetLeader, caravanHead and caravanTail are play's, follow_target_captain's
	// and follow_caravan's state (pack.go).
	chasing                                bool
	targetLeader, caravanHead, caravanTail behavior.ID
	// hurtThisTick and wasHurt are BDS 1.26.60's hurt flags (wasHurt is copied from
	// hurtThisTick each tick); pushedBy is who last pushed the mob; rollCount is the panda's
	// roll counter (flyer.go, golem.go, panda.go).
	hurtThisTick, wasHurt bool
	pushedBy              behavior.ID
	hasPushedBy           bool
	rollCount             int32
	// sitSettled is set the tick the panda's sitting transition ends (panda.go).
	sitSettled bool
	// customBox is set while a goal's own box stands in for the mob's size;
	// hurtAt is the tick of the last hurt that landed;
	// fallImmune is the mob's fall damage immunity; ramHorn is the ram's horn dropper
	// flag; mingle is the mingle goal's state, set when hasMingle is (jumper.go, ram.go, mingle.go).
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
	// savedInts are a loaded or newborn mob's colour, variant and mark variant, each used
	// once when its component is first applied (RestoreIntData).
	savedInts []DataValue
	// wolf is a wolf's wet and shake state (wolf.go).
	wolf wolfShake
	// strengthDef is the minecraft:strength last read, nil without one (horse.go).
	strengthDef json.RawMessage
	// saved is the age and breeding state a save holds, put back once the components are
	// built; births is scratch space for a mating's babies.
	saved  *SavedState
	births []state.Birth
	// pendingHome is a home set before the components were built (a loaded mob, a bee a
	// hive lets out), put on minecraft:home once they are (hive.go).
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
	// freeze is the freeze strength, 0 to 1 (freeze.go).
	freeze      float32
	air, maxAir int16
	// sensors are the definition's sensors and event components (sensors.go), sensorEnv what
	// they run with, sensorComps the components they were read from.
	sensors     *sensor.Set
	sensorEnv   sensor.Env
	sensorComps definition.Group
	swellDir    int32
	// swell is the creeper's swell, 0 to 30 (creeper.go); blast the explosion its
	// minecraft:explode queued for Apply.
	swell int32
	// transforming is set while a due transformation waits for Apply.
	transforming bool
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
	prefPath    *path.PreferredPath
	breakable   func(path.Block) bool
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
	// shulker is where a shulker sits (shulker.go).
	shulker   shulkerState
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
	// tickAI is set by TickPhysics when Publish and Tick should run this tick; noAITick and
	// stillTick are what TickPhysics found for Tick (no_ai set, and not moving by itself).
	tickAI, noAITick, stillTick bool
	// blazeOffset is the height over its target's head a blaze hovers at, blazeTicks the
	// ticks left until it picks another (blaze.go).
	// healFed is set by a Feed that healed the mob, until the engine takes it.
	healFed bool
	// transport is the transport_items and flower offer state.
	transport   transporting
	blazeOffset float32
	blazeTicks  int32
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
		rt: rt, hooks: hooks, typ: typ, walk: behavior.WalkKindOf(typ), breath: breathRatioOf(typ), eye: eyeRatioOf(typ), head: headRatioOf(typ), id: behavior.ID(uniqueID), rid: runtimeID,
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
	m.body = physics.Body{Pos: pos, PrevPos: pos, Yaw: yaw, SwimSpeed: 1, MaxAutoStep: defaultMaxAutoStep, AirSpeed: defaultAirSpeed, HasPhysics: true, Vex: typ == entityname.Vex, JumpBoost: -1, Levitation: -1, WingFlapDrag: typ == "minecraft:chicken" || typ == entityname.Parrot}
	m.flags.Set(FlagHasGravity, true)
	m.flags.Set(FlagCollision, true)
	m.dragonInit()
	m.flags.Set(FlagBreathing, true)
	m.flags.Set(FlagCanClimb, true)
	// BDS's skeleton class gives each kind its own variant before the definition runs; the
	// wither skeleton's 1 keeps it from the wither effect.
	if v, ok := skeletonVariants[typ]; ok {
		m.setData(state.DataVariant, v)
	}
	m.inst = definition.New(def, m, method, initEvent)
	m.presetHealth(def)
	m.geneEvents = method != definition.InitLoaded
	m.ride.addRiders = method != definition.InitLoaded
	m.setSize(0.6, 1.8)
	// A new shulker gets its block-sized box at once, as in BDS; a loaded one keeps the
	// default size until its first tick off a vehicle (shulkerTick).
	if typ == entityname.Shulker {
		if method == definition.InitLoaded {
			m.shulker.waitSeat = true
		} else {
			m.setSize(1, 1)
		}
	}
	m.markElder()
	m.startHorns()
	m.startBat()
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

// JumpStrength is the horse.jump_strength attribute's value and maximum; ok is false
// without it.
func (m *Mob) JumpStrength() (v, mx float32, ok bool) {
	return m.jumpStrength, m.jumpStrengthMax, m.hasJumpStrength
}

// MovementSpeed is the movement attribute.
func (m *Mob) MovementSpeed() float32 { return m.speedAttr.Value() }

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
	if m.typ == entityname.Shulker || m.defW == 0 {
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
	m.sel.Tick(m.noAITick)
	m.hasPushedBy = false
	m.thinking, m.serial = false, false
	m.snapshot()
}

// Tick runs the rest of the thinking half after every mob's Goals: navigation, the move
// control, the jump and look controls and the body control. It may run at the same time as
// other mobs' Tick (see think.go); call Apply after it.
func (m *Mob) Tick() {
	if !m.tickAI {
		return
	}
	m.tickAI = false
	m.thinking = true
	m.angryTick()
	m.think()
	m.thinking = false
}

// angryTick runs minecraft:angry after the goals, where BDS 1.26.60's angry system runs: a
// target a goal just picked (on_target_acquired adding the angry group) that angry's filters
// reject is dropped in the same tick, so the clients never see it. The group a goal's event
// added is built first.
func (m *Mob) angryTick() {
	if m.inst.Changed() {
		m.refresh()
	}
	if m.states != nil {
		m.states.TickAngry(&m.stateEnv)
	}
}

// move is TickPhysics' work; it leaves tickAI set when the AI half should run.
func (m *Mob) move() (remove bool) {
	if m.inst.Changed() || m.inst.Components() == nil {
		m.refresh()
	}
	if m.ride.ridersQueued {
		m.ride.ridersQueued = false
		m.do(op{kind: opAddRiders})
	}
	if m.hurtTime > 0 {
		m.hurtTime--
	}
	m.forgetHurtBy()
	m.wasHurt, m.hurtThisTick = m.hurtThisTick, false
	if m.playerHitTime > 0 {
		m.playerHitTime--
	}
	if m.Dead() {
		// A death that skipped Hurt (health set to 0) runs the class's death here.
		m.horseDied()
		m.deathTime++
		ends := max(deathTicks, m.wither.deathTicks)
		if m.isDragon() {
			// The dragon stays where it is as it dies, for longer than other mobs, and roars
			// once on the tick BDS's death tick sees dragonDeathSoundAt. The rise players
			// see after a fight is their client's own.
			if m.deathTime-1 == dragonDeathSoundAt {
				m.PlaySoundAt(soundDeath, m.AttachPos(attachBody))
			}
			m.body.Vel = behavior.Vec3{}
			m.body.PrevPos = m.body.Pos
			ends = dragonDeathTicks
		}
		if m.deathTime >= ends {
			m.queueSlimeSplit()
			return true
		}
		return false
	}
	m.dropInvalidTarget()
	m.creeperTick()
	m.endermanTick()
	m.shulkerTick()
	m.rollTick()
	if m.stateTick() || m.lifeTick() {
		return true
	}
	m.boostTick()
	m.madTick()
	m.standTick()
	m.camelTick()
	m.flowerTick()
	m.wolfTick()
	m.batTick()
	m.sensorTick()
	m.freezeTick()
	m.dwellerTick()
	m.prevPitch, m.prevYaw = m.pitch, m.yaw
	m.lookSet = false
	m.noActionTime++
	m.ticks++

	m.noAITick = m.flags.Has(FlagNoAI)
	m.squidPreStep()
	m.fishPreStep()
	m.guardianPreStep()
	m.stillTick = m.ridingStill()
	if m.isDragon() {
		m.dragonStep()
	} else if !m.stillTick {
		m.physicsTick()
		m.squidStep()
		m.movedTick()
	}
	m.shulkerMoved()
	m.trackMovement()
	m.breakBlocksTick()
	m.tickAI = true
	return false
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
	m.batThink()
	if !m.stillTick && !m.steer.driving {
		m.moveControl()
	}
	m.jumpControl()
	if m.steer.driving {
		// The rider's steering owns the facing (camel.go).
		return
	}
	m.lookControl()
	m.bodyControl()
}

// refresh rebuilds the mob from its definition's components, as BDS's reload: goals,
// navigation, movement, attributes and size.
func (m *Mob) refresh() {
	m.inst.Refresh(m.tester(m.initOther), m.rebuild)
	m.initOther = nil
	// Saved values count only for the components the mob loaded with.
	m.savedInts = m.savedInts[:0]
	m.flagsChanged()
}

// rebuild reads the mob's parts from its active components comps: attributes,
// navigation, movement, states, sensors and goals.
func (m *Mob) rebuild(comps definition.Group) {
	order := m.inst.Order()
	prev := m.stateComps
	m.readAttributes(comps)
	m.readStrength(comps)
	m.readNavigation(order, prev, comps)
	m.readMovement(order, comps)
	m.readJump(comps)
	ctx := component.Context{World: goalWorld{&m.v}, Mob: m.goalSelf(), Resolver: resolver{m}, Readded: m.inst.Readded}
	m.readStates(ctx, comps)
	m.readPathSettings()
	m.readDynamicJump()
	m.readOpenDoors()
	m.readBreakDoors()
	m.scale = 1
	if m.states != nil && m.states.Scale != nil {
		m.scale = m.states.Scale.Value
	}
	m.rescale()
	m.readRideable()
	m.readSensors(ctx, comps)
	m.rollHorns()
	goals, warnings := m.rt.Goals.Build(ctx, order, comps)
	for _, w := range warnings {
		m.rt.Log.Debug("mob goal", "type", m.typ, "warning", w)
	}
	goals.Update(&m.sel, func(name string) bool { return m.unchanged(name, prev, comps) })
}

// unchanged reports a component the mob already had with the same settings in prev and that no
// event added again: BDS's reload leaves it alone.
func (m *Mob) unchanged(name string, prev, comps definition.Group) bool {
	old, had := prev[name]
	now, has := comps[name]
	return had && has && string(old) == string(now) && !m.inst.Readded(name)
}

// readNavigation sets up the mob's navigation from its components; none leaves it
// without. One that did not change keeps its path.
func (m *Mob) readNavigation(order []string, prev, comps definition.Group) {
	n, name, ok, err := component.Navigation(order, comps)
	if !ok {
		m.nv, m.avoid = nil, nil
		return
	}
	if err != nil {
		m.rt.Log.Debug("mob navigation", "type", m.typ, "err", err)
	}
	if m.nv != nil && m.nv.Kind == n.Kind && m.unchanged(name, prev, comps) {
		return
	}
	m.nv = n
	m.avoid = m.rt.Blocks.descriptorMatcher(n.BlocksToAvoid)
	nm := m.navMob()
	m.nv.Init(&nm)
}

// readMovement reads the mob's movement component; none leaves it unable to move.
func (m *Mob) readMovement(order []string, comps definition.Group) {
	mv, ok, err := component.ReadMovement(order, comps)
	if !ok && m.typ == entityname.Dolphin {
		// BDS's dolphin has its control from its class: its definition names none.
		mv, ok = component.Movement{Name: movementDolphin, MaxTurn: defaultMaxTurn}, true
	}
	if !ok {
		m.hasMove = false
		return
	}
	if err != nil {
		m.rt.Log.Debug("mob movement", "type", m.typ, "err", err)
	}
	m.movement, m.hasMove = mv, true
	m.readSway(mv.JSON)
	m.ctl.MaxTurn = mv.MaxTurn
}

// readJump reads whether the mob has a jump control, and gives squids their flag.
func (m *Mob) readJump(comps definition.Group) {
	_, static := comps[jumpStatic]
	_, dynamic := comps[jumpDynamic]
	m.jumpCtl = static || dynamic
	m.body.Squid = isSquid(m.typ)
}

// presetHealth gives a new mob its definition's fixed health before its components are
// first read on its first tick: BDS builds an actor's components as it is made, so its
// health is its own from the start (a creeper reads 20, never the default 10). A rolled
// range is left to that first read, which draws it once.
func (m *Mob) presetHealth(def *definition.Definition) {
	l, ok := limits(def.Components[attrHealth])
	if !ok || l.lo != l.hi {
		return
	}
	v := min(max(l.lo, l.min), l.max)
	m.setHealthRange(v)
}

// readAttributes reads the attribute components the minimal hookup uses.
func (m *Mob) readAttributes(comps definition.Group) {
	if v, ok := m.roll(rollHealth, comps[attrHealth]); ok {
		m.setHealthRange(v)
	}
	if m.savedHealth > 0 {
		// A save's health replaces the definition's once its components are read.
		m.hp.SetValue(m.savedHealth)
		m.savedHealth = 0
	}
	if v, ok := m.roll(rollMovement, comps[attrMovement]); ok {
		m.speedAttr.SetBase(v)
	}
	if v, _, ok := attributeValue(comps["minecraft:underwater_movement"]); ok {
		m.underwaterSpeed = v
	}
	if v, _, ok := attributeValue(comps["minecraft:lava_movement"]); ok {
		m.lavaSpeed = v
	}
	m.body.AirSpeed = defaultAirSpeed
	if v, _, ok := attributeValue(comps["minecraft:flying_speed"]); ok {
		m.body.AirSpeed = v
	}
	if v, _, ok := attributeValue(comps["minecraft:follow_range"]); ok {
		m.followRange.SetBase(v)
	}
	m.readKnockback(comps[attrKnockbackResistance])
	_, m.jumpStrengthMax, m.hasJumpStrength = attributeValue(comps[attrJump])
	if v, ok := m.roll(rollJump, comps[attrJump]); ok {
		m.jumpStrength = v
	}
	m.attackMin = 0
	m.attack.SetRange(0, 0, 0)
	m.attackEffect = attackEffect{}
	raw, hasAttack := comps["minecraft:attack"]
	m.hasAttack = hasAttack
	if hasAttack {
		var a struct {
			Damage json.RawMessage `json:"damage"`
		}
		if json.Unmarshal(raw, &a) == nil {
			var rg behavior.Range[float32]
			if rg.UnmarshalJSON(a.Damage) == nil {
				m.attackMin = rg.Min
				m.attack.SetRange(rg.Max, rg.Max, rg.Max)
			}
		}
		m.attackEffect = parseAttackEffect(raw)
	}
	if raw, ok := comps["minecraft:collision_box"]; ok {
		var b struct{ Width, Height float32 }
		if json.Unmarshal(raw, &b) == nil {
			m.setSize(b.Width, b.Height)
		}
	}
	m.families = m.families[:0]
	if raw, ok := comps["minecraft:type_family"]; ok {
		var f struct {
			Family []string `json:"family"`
		}
		if json.Unmarshal(raw, &f) == nil {
			m.families = append(m.families, f.Family...)
		}
	}
	m.flags.Set(behavior.FlagFireImmune, comps["minecraft:fire_immune"] != nil)
	if raw, ok := comps["minecraft:physics"]; ok {
		var p struct {
			HasGravity   *bool `json:"has_gravity"`
			HasCollision *bool `json:"has_collision"`
		}
		if json.Unmarshal(raw, &p) == nil {
			m.flags.Set(FlagHasGravity, p.HasGravity == nil || *p.HasGravity)
			m.flags.Set(FlagCollision, p.HasCollision == nil || *p.HasCollision)
		}
	}
	m.persistent = m.persistent || comps["minecraft:persistent"] != nil
}

// attributeValue reads an attribute component: value and max, value as a number or a range.
func attributeValue(raw json.RawMessage) (v, mx float32, ok bool) {
	if raw == nil {
		return 0, 0, false
	}
	var a struct {
		Value json.RawMessage `json:"value"`
		Max   *float32        `json:"max"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Value == nil {
		return 0, 0, false
	}
	var rg behavior.Range[float32]
	if rg.UnmarshalJSON(a.Value) != nil {
		return 0, 0, false
	}
	v = rg.Max
	mx = v
	if a.Max != nil {
		mx = *a.Max
	}
	return v, mx, true
}

// navMob is the mob as navigation sees it.
func (m *Mob) navMob() nav.Mob {
	nm := nav.Mob{
		Pos: m.body.Pos, Vel: m.body.Vel, Box: m.body.Box, Width: m.body.Width, Height: m.body.Height,
		CanFly: m.flags.Has(nav.ActorCanFly), CanSwim: m.flags.Has(nav.ActorCanSwim), CanWalk: m.flags.Has(nav.ActorCanWalk),
		OnGround: m.body.OnGround, WasInWater: m.body.WasInWater, InLava: m.body.Travel() == physics.TravelLava,
		HorizontalCollision: m.body.HorizontalCollision[0] || m.body.HorizontalCollision[1],
		Actor:               flagActor{m}, Difficulty: m.rt.Env.Difficulty(), MobGriefing: m.rt.Env.MobGriefing(), Trace: m.trace,
		FireImmune: m.flags.Has(behavior.FlagFireImmune), OpensDoors: m.flags.Has(behavior.FlagDoorOpener),
		BreakDoors: m.breakDoorsOf(),
		Amphibious: m.hasMove && m.movement.Name == movementAmphibious,
		NoNewPath:  m.flags.Has(behavior.FlagCannotTarget),
		Riding:     m.ride.vehicle != behavior.NoID,
		Wither:     m.typ == entityname.Wither, PreferredPath: m.prefPath != nil, OnHotBlock: m.onHotBlock,
		ClimbPowderSnow: m.climbsPowderSnow(),
	}
	if nm.Riding {
		nm.VehicleOnGround = actorOnGround(m.actor(m.ride.vehicle))
	}
	if m.hasMove {
		nm.MoveControl = &m.ctl
		if m.movement.Name == movementDolphin {
			nm.MoveControl = dolphinControl{m}
		}
	}
	return nm
}

// actorOnGround reports whether a is on the ground: from its snapshot for another mob, so
// it reads nothing another mob's think may be writing. It is false for nil.
func actorOnGround(a behavior.Actor) bool {
	switch v := a.(type) {
	case *Snapshot:
		return v.onGround
	case moveActor:
		return v.OnGround()
	}
	return false
}

// flagActor is the navigation's view of the mob's actor flags.
type flagActor struct{ m *Mob }

func (a flagActor) Flag(n int) bool        { return a.m.flags.Has(n) }
func (a flagActor) SetFlag(n int, on bool) { a.m.SetFlag(n, on) }

// moveControl runs the movement component's control on the wanted position navigation set.
func (m *Mob) moveControl() {
	if !m.hasMove {
		return
	}
	b := move.Body{
		Pos: m.body.Pos, Vel: m.body.Vel, Box: m.body.Box, Width: m.body.Width,
		Pitch: m.pitch, Yaw: m.yaw, BodyYaw: m.bodyYaw, HeadYaw: m.headYaw, Flags: m.flags,
		OnGround: m.body.OnGround, WasOnGround: m.wasOnGround, WasInWater: m.body.WasInWater, InWater: m.body.LiquidPulls(physWorld{&m.v}),
		MovementSpeed: m.speedAttr.Value(), AirSpeed: m.body.AirSpeed, MaxAutoStep: m.body.MaxAutoStep,
		Speed: m.speedSetting, MoveSpeed: m.moveSpeed,
		LocalMove: m.body.Input, Jump: &m.jump, Look: &m.look,
	}
	b.Eye.X, b.Eye.Y, b.Eye.Z = m.headPos()
	// The walking controls speed up towards the end of the path the mob follows (as
	// BDS's move control does with the navigation's last node); without them the speed stays 0.
	var end path.Pos
	if m.nv != nil {
		if p, _ := m.nv.Path(); p != nil && len(p.Points) > 0 {
			end = p.Points[len(p.Points)-1].Pos
			b.PathEnd = &end
		}
	}
	var target path.Vec3
	if t := m.rt.Env.Actor(m.v.r, m.target); t != nil {
		target = t.Pos()
		b.Target = &target
	}
	switch m.movement.Name {
	case "minecraft:movement.generic":
		move.Generic(pathWorld{&m.v}, &b, &m.ctl)
	case "minecraft:movement.fly":
		move.Fly(&b, &m.ctl)
	case "minecraft:movement.hover":
		move.Hover(&b, &m.ctl)
	case "minecraft:movement.jump":
		m.slimeMove(&b)
	case "minecraft:movement.sway":
		m.swayMove(&b)
	case movementAmphibious:
		move.Amphibious(&b, &m.ctl, m.nv != nil && !m.nv.Done(), m.underwaterSpeed, m.body.Height)
	case "minecraft:movement.skip":
		m.hopMove(&b)
	case "minecraft:movement.glide":
		if g := m.movement.Glider; g != nil {
			move.Glide(&b, &m.ctl, g, m.body.HorizontalCollision[0] || m.body.HorizontalCollision[1])
		}
	case movementDolphin:
		m.dolphinMove(&b)
	default:
		move.Basic(&b, &m.ctl)
	}
	// A mob on a player's shoulder keeps its yaw, as BDS, which never sends a shoulder
	// parrot's yaw: the client turns it with the player.
	if !m.ride.onPlayer {
		m.yaw, m.bodyYaw = b.Yaw, b.BodyYaw
	}
	// The controls' moving drives the next move (ctlMoving); the moving flag clients see is
	// whether the mob really moved (movedTick, Seated).
	m.ctlMoving = b.Flags.Has(flagMoving)
	b.Flags.Set(flagMoving, m.flags.Has(flagMoving))
	m.pitch = b.Pitch
	m.speedSetting, m.moveSpeed = b.Speed, b.MoveSpeed
	m.body.Input = b.LocalMove
	m.body.Vel = b.Vel
	// The controls set flags such as moving, which BDS sends: a client stops a parrot's
	// dance when it moves.
	if m.flags != b.Flags {
		m.flags = b.Flags
		m.flagsChanged()
	}
}

// travelSpeed is the speed the ground and water travel move a mob by. BDS reads the mob's
// speed setting there, not its movement attribute, so a mob walking at a speed modifier
// moves by the attribute times the modifier, squared by the move input. A mob a player
// steers with WASD has its setting set to the movement attribute first, as BDS does for a
// vehicle with a controlling rider (its sprint bonus is not ported).
func (m *Mob) travelSpeed() float32 {
	if m.flags.Has(state.FlagWASDControlled) {
		m.speedSetting = m.speedAttr.Value()
	}
	return m.speedSetting
}

func (m *Mob) physicsTick() {
	m.body.PrevPos = m.body.Pos
	m.body.Yaw = m.yaw
	m.body.Flags = m.flags
	m.body.Flags.Set(flagMoving, m.ctlMoving)
	m.body.NoBlockCollision = !m.flags.Has(FlagCollision)
	m.body.MovementSpeed = m.travelSpeed()
	// A rider-steered flyer without gravity (a harnessed happy ghast) loses its up and down
	// speed as it loses its level speed, as BDS's float travel damps all three axes alike;
	// otherwise a climb or a drift down it was given never stopped.
	m.body.VerticalFriction = m.flags.Has(state.FlagWASDFreeCameraControlled) && !m.flags.Has(FlagHasGravity)
	m.body.DepthStrider = 0
	if h, ok := m.hooks.(DepthStriderHooks); ok && m.body.WasInWater {
		m.body.DepthStrider = h.DepthStrider(m)
	}
	air, steered := m.steerMove()
	m.body.Attrs.Underwater, m.body.Attrs.Lava = &m.underwaterSpeed, &m.lavaSpeed
	m.body.Jumping = m.jump.Jumping
	m.jump.Jumping = false
	m.body.Nav = physics.Nav{Present: m.nv != nil, Following: m.nv != nil && !m.nv.Done()}
	if m.nv != nil {
		if m.nv.Kind == nav.KindFloat {
			m.body.Nav.Travel = physics.NavTravelFloat
		}
		m.body.Nav.CanSink = m.nv.Flags&nav.FlagCanSink != 0
		m.body.Nav.CanWalkInLava = m.nv.Flags&nav.FlagCanWalkInLava != 0
	}
	if t := m.rt.Env.Actor(m.v.r, m.target); t != nil {
		m.body.HasTarget, m.body.Target = true, t.Pos()
	} else {
		m.body.HasTarget = false
	}
	m.blockClimb()
	m.beforeMove()
	m.applyBody()
	m.liquidPush()
	m.blazePreTravel()
	m.wasOnGround = m.body.OnGround
	m.body.Tick(physWorld{&m.v})
	if steered {
		m.body.AirSpeed = air
	}
	m.slimeSounds()
	if !m.customBox {
		m.body.Box = boxAt(m.body.Pos, m.body.Width, m.body.Height)
	}
	wasIn := m.body.WasInWater
	m.body.UpdateLiquid(physWorld{&m.v}, m.ridingBoat())
	m.waterSplash(wasIn)
	m.body.HeadInWater = m.headInWater()
	m.blockSlowdown()
	m.traceBlocks()
}

// movedTick sets the moving flag clients see: on while the mob's position changes, by its
// own steps, a fall or a push, as the captures of BDS show (a parrot's dance stops on it).
func (m *Mob) movedTick() {
	dx, dy, dz := m.body.Pos.X-m.body.PrevPos.X, m.body.Pos.Y-m.body.PrevPos.Y, m.body.Pos.Z-m.body.PrevPos.Z
	m.SetFlag(flagMoving, dx*dx+dy*dy+dz*dz > seatMovingSq)
}

// liquidPush is BDS 1.26.60's LiquidPhysicsSystem push before the mob moves: the
// current of the lava or water in the body's liquid boxes, the same push items get. Lava
// counts before water, so a mob with lava only in an extra collision box is in lava, whose
// current is not looked for there, and the water around it does not push it either.
func (m *Mob) liquidPush() {
	lava, water := m.body.LiquidBoxes()
	area := blockArea(water)
	for _, box := range m.body.SubBoxes {
		if (physWorld{&m.v}).ContainsMaterial(box, path.MaterialLava) {
			area = liquid.Area{Min: cube.Pos{1, 1, 1}} // no blocks
			break
		}
	}
	push := liquid.Push(m.v.blocks.reg, m.v.r, blockArea(lava), area)
	m.body.Vel.X += push[0]
	m.body.Vel.Y += push[1]
	m.body.Vel.Z += push[2]
	if push != [3]float32{} {
		m.traceVel("liquid current", behavior.Vec3{X: push[0], Y: push[1], Z: push[2]})
	}
}

// blockArea is the blocks a box covers.
func blockArea(b path.Box) liquid.Area {
	return liquid.Area{
		Min: cube.Pos{int(floor32(b.Min.X)), int(floor32(b.Min.Y)), int(floor32(b.Min.Z))},
		Max: cube.Pos{int(floor32(b.Max.X)), int(floor32(b.Max.Y)), int(floor32(b.Max.Z))},
	}
}

// ridingBoat reports a vehicle that is a boat, whose riders BDS never counts as in water.
func (m *Mob) ridingBoat() bool {
	v := m.Vehicle()
	if v == behavior.NoID {
		return false
	}
	a := m.rt.Env.Actor(m.v.r, v)
	if a == nil {
		return false
	}
	t := a.Type()
	return t == entityname.Boat || t == entityname.ChestBoat
}

// headInWater matches BDS 1.26.60 with water: the block at
// the mob's eyes is water whose surface, by BDS's liquid height, is above them.
func (m *Mob) headInWater() bool {
	eyes := m.Eyes()
	p := path.Pos{X: floor32(m.body.Pos.X), Y: floor32(eyes.Y), Z: floor32(m.body.Pos.Z)}
	b := m.v.block(p, 0)
	if m.v.blocks.Path(b).Material != path.MaterialWater {
		return false
	}
	depth, _ := m.v.blocks.reg.States(b)[statename.LiquidDepth].(int32)
	if depth >= liquidFalling {
		depth = 0
	}
	return float32(p.Y)+1-float32(depth)/liquidLevels > eyes.Y
}

// The liquid depths: liquidFalling and above is falling liquid, a full block; liquidLevels
// divides the depth into the block's height.
const (
	liquidFalling = 8
	liquidLevels  = 9
)

// Hurt takes damage from the attacker (NoID for none) with a cause. It applies BDS's hurt
// time: within it only damage above the last hurt counts. It reports the damage dealt.
func (m *Mob) Hurt(amount float32, by behavior.ID, cause int, tick uint64) float32 {
	return m.hurt(amount, by, cause, tick, false)
}

// HurtIgnoringCooldown is Hurt with the hurt time skipped, as BDS's hurt cooldown bypass
// does for the guardian's magic hit: the damage counts in full and a new hurt
// time starts.
func (m *Mob) HurtIgnoringCooldown(amount float32, by behavior.ID, cause int, tick uint64) float32 {
	return m.hurt(amount, by, cause, tick, true)
}

func (m *Mob) hurt(amount float32, by behavior.ID, cause int, tick uint64, ignoreCooldown bool) float32 {
	if m.Dead() || amount <= 0 || m.parrotShielded(cause) {
		return 0
	}
	attacker := m.actor(by)
	if m.isDragon() {
		var ok bool
		if amount, ok = m.dragonHurt(amount, cause, attacker); !ok {
			return 0
		}
	}
	amount, ok := m.damageSensed(amount, cause, attacker)
	if !ok || amount <= 0 {
		m.traceHurt("hurt stopped by damage sensor", amount, cause)
		return 0
	}
	if h, ok := m.hooks.(HurtingHooks); ok && (m.hurtTime <= 0 || ignoreCooldown || amount > m.lastHurtAmount) {
		if amount, ok = h.Hurting(m, amount, cause, by); !ok || amount <= 0 {
			m.traceHurt("hurt refused by the engine", amount, cause)
			return 0
		}
	}
	if m.shulkerHurt(cause) {
		m.traceHurt("hurt stopped by the shulker", amount, cause)
		return 0
	}
	m.endermanHurt(amount, attacker)
	m.batHurt()
	dealt := amount
	if m.hurtTime > 0 && !ignoreCooldown {
		if amount <= m.lastHurtAmount {
			m.traceHurt("hurt ignored in hurt time", amount, cause)
			return 0
		}
		dealt = amount - m.lastHurtAmount
	} else {
		m.hurtTime = hurtTicks
	}
	m.hurtThisTick, m.hurtAt = true, tick
	m.lastHurtAmount = amount
	if h, ok := m.hooks.(ArmorHooks); ok {
		dealt = h.AfterArmor(m, dealt, cause, by)
	}
	m.traceHurt("hurt", dealt, cause)
	before := m.hp.Value()
	m.hp.SetValue(max(m.hp.Value()-dealt, 0))
	m.damageDealt(cause, attacker)
	m.endermanHurtEffects(dealt)
	m.shulkerHurtEffects()
	m.lastCause = cause
	if by != behavior.NoID {
		m.lastHurtBy, m.lastHurtTick = by, tick
		m.lastHurtByTime = lastHurtByTicks
	}
	m.noActionTime = 0
	m.fire(onHurt, attacker)
	if attacker != nil && attacker.IsPlayer() {
		m.lastHurtByPlayer = attacker.ID()
		m.playerHitTime = playerHitTicks
		m.fire(onHurtByPlayer, attacker)
	}
	if m.dragonDies(attacker, cause) {
		// The dragon's death goal takes over: it keeps 1 health until it reaches the podium.
	} else if m.Dead() {
		m.horseDied()
		m.fire(onDeath, attacker)
	}
	m.dragonSatHurt(before)
	m.wolfHurt(attacker, dealt)
	m.snapshot()
	return dealt
}

// Knock pushes the mob as a hit does.
func (m *Mob) Knock(v behavior.Vec3) {
	m.traceVel("knocked", v)
	m.body.Vel = v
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

// skeletonVariants are the variants BDS's skeleton class sets for each kind.
var skeletonVariants = map[string]int32{
	entityname.Skeleton: 0, entityname.WitherSkeleton: 1, entityname.Stray: 2,
	entityname.Bogged: 3, entityname.Parched: 4,
}
