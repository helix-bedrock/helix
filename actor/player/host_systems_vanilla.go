package player

import (
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Systems are the steps of a player's block breaking and placing, its
// movement state, health and food. Each
// starts as vanilla's (BDS 1.26.60) and may be replaced in Setup, or
// wrapped by keeping the old value and calling it:
//
//	sys := s.Systems()
//	next := sys.BreakTime
//	sys.BreakTime = func(b *helix.BreakInfo) float32 { return next(b) * 2 }
//
// They run on the player's region tick.
type Systems struct {
	// EnchantOptions makes an enchanting table's options, Anvil and Grindstone their
	// screens' results.
	EnchantOptions EnchantOptionsFunc
	// EnchantRequire says what picking a table's option asks of the player, Bookshelves
	// how many shelves count around a table.
	EnchantRequire EnchantRequireFunc
	Bookshelves    BookshelvesFunc
	Anvil          AnvilFunc
	// AnvilWear runs after an anvil at pos was used.
	AnvilWear  func(p *Player, r *world.Region, pos cube.Pos)
	Grindstone GrindstoneFunc
	// Loom is what a loom makes, ShieldBanner what a shield and a banner crafted together make,
	// CraftPot what four sherds or bricks crafted together make,
	// CraftRepair what two worn items crafted together make.
	Loom         LoomFunc
	ShieldBanner ShieldBannerFunc
	CraftPot     CraftPotFunc
	CraftRepair  CraftRepairFunc
	// BlockPermission decides where a player may break blocks and use items on them.
	BlockPermission BlockPermissionFunc
	// Breaking.
	BreakStart  BreakStartFunc
	BreakTime   BreakTimeFunc
	ToolSpeed   ToolSpeedFunc
	BreakTick   BreakTickFunc
	BreakFinish BreakFinishFunc
	Wear        WearFunc
	// Drops is what a broken block drops.
	Drops DropsFunc
	// Placing.
	PlaceState PlaceStateFunc
	PlaceCheck PlaceCheckFunc
	Place      PlaceFunc
	// UseBlock is a click on a block, before the held item is used.
	UseBlock UseBlockFunc
	// Movement state, after the movement handler.
	MoveFlags  MoveFlagsFunc
	Jump       JumpFunc
	Fall       FallFunc
	FallDamage FallDamageFunc
	MoveCost   MoveCostFunc
	// Gliding: StartGlide decides a start, GlideTick runs each tick (time, wear, stopping),
	// GlideCrash is running into a wall.
	StartGlide StartGlideFunc
	GlideTick  GlideTickFunc
	GlideCrash GlideCrashFunc
	// Firework is a firework rocket exploding: its particles, then its damage.
	Firework FireworkFunc
	// Health and food.
	Hurt HurtFunc
	// TakeHit hurts a player with a Hit; HitParts adds the target's parts to it.
	TakeHit  TakeHitFunc
	HitParts HitPartsFunc
	Exhaust  ExhaustFunc
	FoodTick FoodTickFunc
	Die      DieFunc
	// Explode runs explosions.
	Explode ExplodeFunc
	Respawn RespawnFunc
	// FurnaceFuel is how long an item burns in a furnace, FurnaceResult what a furnace
	// makes of an item, FurnaceXP the experience one smelted item gives.
	FurnaceFuel   FurnaceFuelFunc
	FurnaceResult FurnaceResultFunc
	FurnaceXP     FurnaceXPFunc
	// BrewFuel is how many brews a fuel item gives a brewing stand, BrewResult what a bottle
	// becomes with an ingredient.
	BrewFuel   BrewFuelFunc
	BrewResult BrewResultFunc
	// OutOfWorld says whether an entity is in the void, Void what the void does to it.
	OutOfWorld  OutOfWorldFunc
	Void        VoidFunc
	ShieldUp    ShieldUpFunc
	ShieldBlock ShieldBlockFunc
	Totem       TotemFunc
	// Hitting.
	Attack      AttackFunc
	AttackParts AttackPartsFunc
	Knockback   KnockbackFunc
	// Using items in the air.
	UseItem    UseItemFunc
	EquipArmor EquipArmorFunc
	FoodOf     FoodOfFunc
	Eat        EatFunc
	// Items in the world.
	DropItem DropItemFunc
	PickUp   PickUpFunc
	// StructureMob spawns a mob a generated structure placed, on its chunk's first tick.
	StructureMob StructureMobFunc
	// StructureCart spawns a minecart a generated structure may place, on its chunk's
	// first tick.
	StructureCart StructureCartFunc
	// ItemLifetime is how many ticks old items vanish at, from the start. It
	// can change while running with Host.SetItemLifetime.
	ItemLifetime int32
}

// MoveFlagsFunc sets the player's movement states (sneaking, sprinting...)
// from its PlayerAuthInput input flags.
type MoveFlagsFunc func(p *Player, in protocol.InputFlags)

// JumpFunc runs when the player starts a jump.
type JumpFunc func(p *Player)

// FallFunc updates the player's fall distance after a movement and lands
// it.
type FallFunc func(p *Player, m *MoveInfo)

// FallDamageFunc lands the player after falling distance blocks.
type FallDamageFunc func(p *Player, distance float32)

// MoveCostFunc returns the exhaustion a movement costs.
type MoveCostFunc func(p *Player, m *MoveInfo) float32

// HurtFunc deals damage to the player; false if it was not hurt.
type HurtFunc func(p *Player, damage float32, src DamageSource) bool

// FoodTickFunc is the player's hunger once a tick: regaining health and starving.
type FoodTickFunc func(p *Player)

// ExhaustFunc adds exhaustion to the player and burns its food.
type ExhaustFunc func(p *Player, amount float32)

// BlockBehaviour is what a block type does. Every method is optional: a
// behaviour implements the interfaces below it needs, and vanilla's
// default applies to the rest.
type BlockBehaviour any

// PlacementStater picks the state a block is placed in, as BDS does: facing, half, axis and so on.
type PlacementStater interface {
	PlacementState(pl *Placement) (uint32, bool)
}

// Replaceable reports whether a block is replaced by a block placed on it,
// such as air (BDS's canBeBuiltOver).
type Replaceable interface {
	Replaceable(block uint32) bool
}

// eventLists are the listeners of every built-in event. The Setup fills them while it is open
// and the frozen gameplay fires them; both hold the same lists.
type eventLists struct {
	// The player list: logging in, joining, leaving and kicks.
	loginEv listeners[LoginEvent]
	joinEv  listeners[JoinEvent]
	quitEv  listeners[QuitEvent]
	kickEv  listeners[KickEvent]
	// What players do: commands, the held slot, picking up, attacking, using entities,
	// swinging and beds.
	commandEv  listeners[CommandEvent]
	heldSlotEv listeners[HeldSlotEvent]
	pickupEv   listeners[ItemPickupEvent]
	attackEv   listeners[AttackEvent]
	interactEv listeners[EntityInteractEvent]
	swingEv    listeners[SwingEvent]
	bedEnterEv listeners[BedEnterEvent]
	bedLeaveEv listeners[BedLeaveEvent]
	signEditEv listeners[SignEditEvent]
	emoteEv    listeners[EmoteEvent]
	// The player's state: health, effects and its items' wear.
	healEv       listeners[HealEvent]
	effectEv     listeners[EffectEvent]
	itemDamageEv listeners[ItemDamageEvent]
	itemBreakEv  listeners[ItemBreakEvent]
	// The player's own: hunger, portals and dimensions, skin, respawn point and books.
	foodEv      listeners[FoodEvent]
	portalEv    listeners[PortalEvent]
	dimensionEv listeners[DimensionChangeEvent]
	skinEv      listeners[SkinChangeEvent]
	spawnSetEv  listeners[SpawnSetEvent]
	bookEditEv  listeners[BookEditEvent]
	// Mobs.
	mobHurtEv  listeners[MobHurtEvent]
	mobDeathEv listeners[MobDeathEvent]
	mobSpawnEv listeners[MobSpawnEvent]
	// Raids.
	raidStartEv listeners[RaidStartEvent]
	raidWaveEv  listeners[RaidWaveEvent]
	raidEndEv   listeners[RaidEndEvent]
	// Projectiles.
	projectileLaunchEv listeners[ProjectileLaunchEvent]
	projectileHitEv    listeners[ProjectileHitEvent]
	// Items lying in the world.
	itemSpawnEv   listeners[ItemSpawnEvent]
	itemDespawnEv listeners[ItemDespawnEvent]
	itemMergeEv   listeners[ItemMergeEvent]

	// entityRemoveEv fires as an entity leaves the world without dying (entity_removeevents.go).
	entityRemoveEv listeners[EntityRemoveEvent]
	// The world: lightning, the night skipped, rain and thunder.
	lightningEv listeners[LightningStrikeEvent]
	timeSkipEv  listeners[TimeSkipEvent]
	weatherEv   listeners[WeatherChangeEvent]
	thunderEv   listeners[ThunderChangeEvent]
	// tickStateEv fires before the world's ticks are frozen, stepped or sprinted (host_tickstate.go).
	tickStateEv listeners[TickStateEvent]
	// Blocks growing, spreading and wasting on their own, and bone meal.
	blockGrowEv     listeners[BlockGrowEvent]
	blockSpreadEv   listeners[BlockSpreadEvent]
	blockFadeEv     listeners[BlockFadeEvent]
	moistureEv      listeners[MoistureChangeEvent]
	structureGrowEv listeners[StructureGrowEvent]
	fertilizeEv     listeners[BlockFertilizeEvent]
	// Fire.
	igniteEv listeners[BlockIgniteEvent]
	burnEv   listeners[BlockBurnEvent]
	// Liquids.
	fromToEv listeners[BlockFromToEvent]
	formEv   listeners[BlockFormEvent]
	// Circuits.
	pistonExtendEv  listeners[PistonExtendEvent]
	pistonRetractEv listeners[PistonRetractEvent]
	notePlayEv      listeners[NotePlayEvent]
	dispenseEv      listeners[BlockDispenseEvent]
	// Buckets.
	bucketFillEv   listeners[BucketFillEvent]
	bucketEmptyEv  listeners[BucketEmptyEvent]
	bucketEntityEv listeners[BucketEntityEvent]
	// Rides and leads.
	mountEv    listeners[MountEvent]
	leashEv    listeners[LeashEvent]
	unleashEv  listeners[UnleashEvent]
	dismountEv listeners[DismountEvent]
	// Animals, trades and burning.
	tameEv    listeners[TameEvent]
	breedEv   listeners[BreedEvent]
	tradeEv   listeners[TradeEvent]
	combustEv listeners[CombustEvent]
	// Chunks.
	chunkLoadEv   listeners[ChunkLoadEvent]
	chunkUnloadEv listeners[ChunkUnloadEvent]
	// Vehicles and paintings.
	vehicleDamageEv  listeners[VehicleDamageEvent]
	vehicleDestroyEv listeners[VehicleDestroyEvent]
	hangingBreakEv   listeners[HangingBreakEvent]
	hangingPlaceEv   listeners[HangingPlaceEvent]
	// Life: dying, respawning, the game mode and the permission level.
	deathEv      listeners[DeathEvent]
	respawnEv    listeners[RespawnEvent]
	gameModeEv   listeners[GameModeEvent]
	permissionEv listeners[PermissionEvent]
	// permissionChangeEv fires before a permission level or custom abilities change.
	permissionChangeEv listeners[PermissionChangeEvent]
	// Moving.
	moveEv     listeners[MoveEvent]
	moveFlagEv listeners[MoveFlagEvent]
	jumpEv     listeners[JumpEvent]
	flyEv      listeners[FlyEvent]
	glideEv    listeners[GlideEvent]
	teleportEv listeners[TeleportEvent]
	voidEv     listeners[VoidEvent]
	// Blocks.
	breakEv     listeners[BlockBreakEvent]
	placeEv     listeners[BlockPlaceEvent]
	useEv       listeners[BlockUseEvent]
	dropsEv     listeners[BlockDropsEvent]
	blockFallEv listeners[BlockFallEvent]
	xpEv        listeners[ExperienceEvent]
	// Items.
	itemUseEv   listeners[ItemUseEvent]
	itemEatEv   listeners[ItemEatEvent]
	itemDropEv  listeners[ItemDropEvent]
	itemLoadEv  listeners[ItemLoadEvent]
	fishCatchEv listeners[FishCatchEvent]
	fireworkEv  listeners[FireworkEvent]
	// Combat: hits, shields, totems, armour and explosions.
	hitEv            listeners[HitEvent]
	blockEv          listeners[PlayerBlockEvent]
	totemEv          listeners[PlayerTotemEvent]
	armorEquipEv     listeners[ArmorEquipEvent]
	explosionEv      listeners[ExplosionEvent]
	explosionStartEv listeners[ExplosionStartEvent]
	explosionHitEv   listeners[ExplosionHitEvent]
	tntPrimeEv       listeners[TNTPrimeEvent]
	// Containers and chests.
	containerOpenEv  listeners[ContainerOpenEvent]
	containerCloseEv listeners[ContainerCloseEvent]
	containerItemEv  listeners[ContainerItemEvent]
	// containerTransferEv and containerPickupEv are hoppers', droppers' and crafters'.
	containerTransferEv listeners[ContainerTransferEvent]
	containerPickupEv   listeners[ContainerPickupEvent]
	inventoryViewEv     listeners[InventoryViewEvent]
	chestPairEv         listeners[ChestPairEvent]
	chestSpillEv        listeners[ChestSpillEvent]
	// Crafting, enchanting and the other workstations.
	craftEv          listeners[CraftEvent]
	craftRepairEv    listeners[CraftRepairEvent]
	craftPotEv       listeners[CraftPotEvent]
	smithEv          listeners[SmithEvent]
	loomEv           listeners[LoomEvent]
	shieldBannerEv   listeners[ShieldBannerEvent]
	enchantOptionsEv listeners[EnchantOptionsEvent]
	enchantEv        listeners[EnchantEvent]
	anvilEv          listeners[AnvilEvent]
	grindstoneEv     listeners[GrindstoneEvent]
	furnaceBurnEv    listeners[FurnaceBurnEvent]
	furnaceSmeltEv   listeners[FurnaceSmeltEvent]
	campfireCookEv   listeners[CampfireCookEvent]
	brewEv           listeners[BrewEvent]
}

// gameplay is the frozen gameplay setup.
type gameplay struct {
	eventLists
	// blockUses and itemUses are what clicking a vanilla block and using a vanilla item do, by
	// name.
	blockUses map[string]blockUse
	itemUses  map[string]itemUse
	// events are the events something listens to.
	events []refresher
	// toGlobal carries events to Global listeners; the Host starts it.
	toGlobal *globalQueue
	// custom are the listeners of the events declared with NewEvent, by their ids.
	custom []any
	sys    Systems
	// itemLifetime is how many ticks old items vanish at.
	itemLifetime *plugin.Changes[int32]
	enchants     *tableChanges[int16, Enchantment]
	// enchantRules is what enchanting reads about items and blocks.
	enchantRules *plugin.Changes[enchanting]
	effects      *tableChanges[int32, Effect]
	potions      *tableChanges[int32, Potion]
	blocks       *plugin.Changes[map[string]BlockBehaviour]
	mining       *mining
	// durability, replaceables and notReplacedBy are helix-data's
	// the break_place table of items.json.
	durability map[string]data.Durability
	// fireResistant are the items whose dropped item fire and lava do not hurt (helix-data's
	// the item_flags table of items.json).
	fireResistant map[string]bool
	// handEquipped are the items held like a tool or weapon (helix-data's the item_flags table
	// of items.json).
	handEquipped  map[string]bool
	replaceables  map[string]bool
	notReplacedBy map[string]map[string]bool
	// placement is helix-data's blocks.json (placement).
	placement map[string]data.Placement
	// explorers are helix-data's kinds of explorer maps.
	explorers []data.ExplorerMap
	// signs is which sign item and blocks belong together.
	signs signTable
	// trials are what trial spawners do.
	trials spawner.Configs
	// combat is helix-data's item_combat table of items.json.
	combat *combatTable
	// kinetic is each item's minecraft:kinetic_weapon, piercing its minecraft:piercing_weapon,
	// swing its minecraft:swing_sounds and attackCooldown its attack minecraft:cooldown
	// (combat_kinetic.go, combat_spear.go).
	kinetic        map[string]mob.KineticWeapon
	piercing       map[string]piercingWeapon
	swing          map[string]swingSounds
	attackCooldown map[string]attackCooldown
	// tuning is the default of every Tune, which clearing goes back to.
	tuning *plugin.Changes[tuneTable]
	// breathable is every player's minecraft:breathable.
	breathable *plugin.Changes[state.BreathableConfig]
	// shoulderRules are every player's minecraft:rideable: the shoulder seats.
	shoulderRules ride.Rules
	// banners is what banners and looms read.
	banners *plugin.Changes[BannerTable]
	// motives are the paintings there are, in BDS's order.
	motives *plugin.Changes[motiveList]
	// dropRules replace blocks' drop rules; a nil rule drops nothing.
	dropRules *plugin.Changes[map[string]loot.Rule]
}

// gameState is the gameplay part of the Setup while it is open.
type gameState struct {
	eventLists
	// sets are the events something listens to, frozen with the gameplay.
	sets []eventSet
	// custom are the listeners of the events declared with NewEvent, by their ids.
	custom map[int]any
	sys    Systems
	// draft is the Systems of the owner setting up now.
	draft *systemsDraft
	// itemLifetime is how many ticks old items vanish at.
	itemLifetime *plugin.Changes[int32]
	enchants     *tableChanges[int16, Enchantment]
	// enchantRules is what enchanting reads about items and blocks.
	enchantRules *plugin.Changes[enchanting]
	effects      *tableChanges[int32, Effect]
	potions      *tableChanges[int32, Potion]
	blocks       *plugin.Changes[map[string]BlockBehaviour]
	// banners is what banners and looms read.
	banners *plugin.Changes[BannerTable]
	// motives are the paintings there are, in BDS's order.
	motives *plugin.Changes[motiveList]
	// dropRules replace blocks' drop rules; a nil rule drops nothing.
	dropRules *plugin.Changes[map[string]loot.Rule]
	// tuning is the default of every Tune.
	tuning *plugin.Changes[tuneTable]
	// breathable is every player's minecraft:breathable.
	breathable *plugin.Changes[state.BreathableConfig]
	// shoulderRules are every player's minecraft:rideable.
	shoulderRules ride.Rules
	// out is the gameplay freeze fills; vanilla's steps read its tables,
	// so they can be wrapped before the freeze.
	out *gameplay
}

func newGameState() *gameState {
	return &gameState{itemLifetime: plugin.Value[int32](itemLifetime), enchantRules: rulesChanges(newEnchanting()), enchants: plugin.Map[int16, *Enchantment](nil), effects: plugin.Map[int32, *Effect](nil), potions: plugin.Map[int32, *Potion](nil), blocks: plugin.Map(map[string]BlockBehaviour{nameTNT: tntBlock{}, blockname.RespawnAnchor: &respawnAnchorBlock{}}), dropRules: plugin.Map[string, loot.Rule](nil), breathable: plugin.Value(state.BreathableConfig{}), tuning: plugin.Value(vanillaTuning(exhaustionValues{})), motives: plugin.Value(motiveList{}), out: &gameplay{}}
}

// RegisterEnchantment adds an enchantment or replaces the one with its ID.
func (s *Setup) RegisterEnchantment(e Enchantment) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	if old, ok := s.Enchantment(e.ID); ok {
		s.h.log.Info("enchantment replaced", "name", e.Name, "was", old.Name, "by", s.owner)
	}
	setEntry(s.h.game.enchants, s.by(), e.ID, e)
	return nil
}

// Enchantment returns the registered enchantment with id as it is so far.
func (s *Setup) Enchantment(id int16) (Enchantment, bool) {
	e, ok := s.h.game.enchants.Get()[id]
	if !ok {
		return Enchantment{}, false
	}
	return *e, true
}

// EditEnchantment changes the registered enchantment with id, false if there is none. fn gets
// a copy to change, whose functions it may wrap.
func (s *Setup) EditEnchantment(id int16, fn func(e *Enchantment)) bool {
	if s.h.frozen {
		return false
	}
	return editEntry(s.h.game.enchants, s.by(), id, func(e *Enchantment) { fn(e); e.ID = id }, enchantOver)
}

// RegisterEffect adds an effect or replaces the one with its ID.
func (s *Setup) RegisterEffect(e Effect) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	if old, ok := s.Effect(e.ID); ok {
		s.h.log.Info("effect replaced", "name", e.Name, "was", old.Name, "by", s.owner)
	}
	setEntry(s.h.game.effects, s.by(), e.ID, e)
	return nil
}

// Effect returns the registered effect with id as it is so far.
func (s *Setup) Effect(id int32) (Effect, bool) {
	e, ok := s.h.game.effects.Get()[id]
	if !ok {
		return Effect{}, false
	}
	return *e, true
}

// EditEffect changes the registered effect with id, false if there is none. fn gets a copy to
// change, whose functions it may wrap.
func (s *Setup) EditEffect(id int32, fn func(e *Effect)) bool {
	if s.h.frozen {
		return false
	}
	return editEntry(s.h.game.effects, s.by(), id, func(e *Effect) { fn(e); e.ID = id }, effectOver)
}

// SetBlockBehaviour sets what the block type name does, replacing its
// behaviour.
func (s *Setup) SetBlockBehaviour(name string, b BlockBehaviour) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	s.h.game.blocks.Set(s.by(), name, func(m *map[string]BlockBehaviour) { (*m)[name] = b })
	return nil
}

// OnBlockBreak listens to players breaking blocks.
func OnBlockBreak(s *Setup, fn func(e *BlockBreakEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.breakEv, fn, p, opts...)
}

// OnBlockPlace listens to players placing blocks.
func OnBlockPlace(s *Setup, fn func(e *BlockPlaceEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.placeEv, fn, p, opts...)
}

// OnBlockUse listens to players clicking blocks.
func OnBlockUse(s *Setup, fn func(e *BlockUseEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.useEv, fn, p, opts...)
}

// OnItemDrop listens to players' items entering the world.
func OnItemDrop(s *Setup, fn func(e *ItemDropEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemDropEv, fn, p, opts...)
}

// OnItemLoad listens to saved items coming back with their chunks.
func OnItemLoad(s *Setup, fn func(e *ItemLoadEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemLoadEv, fn, p, opts...)
}

// refreshPlugins makes everything plugins change what the ones enabled now make it.
func (g *gameplay) refreshPlugins() {
	g.refreshEvents()
	for _, c := range g.changes() {
		c.Refresh()
	}
}

// changes are the values plugins change. Each must be in here.
func (g *gameplay) changes() []interface {
	Run()
	Refresh()
} {
	return []interface {
		Run()
		Refresh()
	}{g.itemLifetime, g.tuning, g.enchants, g.enchantRules, g.effects, g.potions, g.blocks, g.dropRules, g.breathable, g.banners, g.motives}
}

// refreshEvents makes every event call the plugins enabled now.
func (g *gameplay) refreshEvents() {
	for _, ev := range g.events {
		ev.refresh()
	}
}

// addListener adds fn to one of the Setup's event lists.
func addListener[E any](s *Setup, l *listeners[E], fn func(e *E), p Priority, opts ...ListenOption) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	fresh := l.set == nil
	l.add(s.ownerState(), p, fn, opts...)
	if fresh {
		s.h.game.sets = append(s.h.game.sets, l.set)
	}
	return nil
}

// vanillaGameplay registers BDS's enchantments, effects and steps.
func vanillaGameplay(s *Setup) error {
	if err := vanillaEnchanting(s); err != nil {
		return err
	}
	for _, e := range vanillaEffects() {
		if err := s.RegisterEffect(e); err != nil {
			return err
		}
	}
	potions, err := vanillaPotions(s.h.game.effects.Get())
	if err != nil {
		return err
	}
	for _, p := range potions {
		if err := s.RegisterPotion(p); err != nil {
			return err
		}
	}
	motives, err := vanillaMotives()
	if err != nil {
		return err
	}
	if err := s.SetMotives(motives); err != nil {
		return err
	}
	sys, g := s.Systems(), s.h.game.out
	sys.EnchantOptions = vanillaEnchantOptions
	sys.EnchantRequire = vanillaEnchantRequire
	sys.Bookshelves = vanillaBookshelves
	sys.Anvil = vanillaAnvil
	sys.AnvilWear = vanillaAnvilWear
	sys.Grindstone = vanillaGrindstone
	sys.Loom = vanillaLoom
	sys.ShieldBanner = vanillaShieldBanner
	sys.CraftRepair = vanillaCraftRepair
	sys.CraftPot = vanillaCraftPot
	sys.BlockPermission = vanillaBlockPermission
	sys.BreakStart = func(p *Player, pos cube.Pos, face int32) bool {
		return p.s.game.sys.BlockPermission(p, pos, face, true)
	}
	sys.ToolSpeed = func(b *BreakInfo) float32 { return g.mining.toolSpeed(b) }
	sys.BreakTime = g.vanillaBreakTime
	sys.Wear = func(b *BreakInfo) int32 { return g.wear(b) }
	sys.BreakTick = vanillaBreakTick
	sys.BreakFinish = vanillaBreakFinish
	sys.Drops = vanillaDrops
	sys.PlaceState = vanillaPlaceState
	sys.PlaceCheck = vanillaPlaceCheck
	sys.Place = vanillaPlace
	sys.UseBlock = vanillaUseBlock
	sys.DropItem = vanillaDropItem
	sys.PickUp = vanillaPickUp
	sys.StructureMob = vanillaStructureMob
	sys.StructureCart = vanillaStructureCart
	sys.ItemLifetime = itemLifetime
	sys.MoveFlags = vanillaMoveFlags
	sys.Jump = vanillaJump
	sys.Fall = vanillaFall
	sys.FallDamage = vanillaFallDamage
	sys.MoveCost = vanillaMoveCost
	sys.StartGlide = vanillaStartGlide
	sys.GlideTick = vanillaGlideTick
	sys.GlideCrash = vanillaGlideCrash
	sys.Firework = vanillaFirework
	sys.Hurt = vanillaHurt
	sys.TakeHit = vanillaTakeHit
	sys.HitParts = vanillaHitParts
	sys.Exhaust = vanillaExhaust
	sys.FoodTick = vanillaFoodTick
	sys.Attack = vanillaAttack
	sys.AttackParts = vanillaAttackParts
	sys.Knockback = vanillaKnockback
	sys.UseItem = vanillaUseItem
	sys.FoodOf = vanillaFoodOf
	sys.Eat = vanillaEat
	sys.Die = vanillaDie
	sys.Explode = vanillaExplode
	sys.Respawn = vanillaRespawn
	sys.FurnaceFuel = vanillaFurnaceFuel
	sys.FurnaceResult = vanillaFurnaceResult
	sys.FurnaceXP = vanillaFurnaceXP
	sys.BrewFuel = vanillaBrewFuel
	sys.BrewResult = vanillaBrewResult
	sys.OutOfWorld = vanillaOutOfWorld
	sys.Void = vanillaVoid
	sys.ShieldUp = vanillaShieldUp
	sys.ShieldBlock = vanillaShieldBlock
	sys.Totem = vanillaTotem
	sys.EquipArmor = vanillaEquipArmor
	ex, err := vanillaExhaustionValues()
	if err != nil {
		return err
	}
	s.h.game.tuning = plugin.Value(vanillaTuning(ex))
	breathable, err := vanillaBreathable()
	if err != nil {
		return err
	}
	if err := s.SetBreathable(breathable); err != nil {
		return err
	}
	if s.h.game.shoulderRules, err = vanillaShoulderRules(); err != nil {
		return err
	}
	return nil
}

// freezeGameplay ends the gameplay part of the Setup.
func (s *Setup) freezeGameplay() (*gameplay, error) {
	m, err := loadMining()
	if err != nil {
		return nil, err
	}
	bp, err := data.BreakPlaceData()
	if err != nil {
		return nil, err
	}
	explorers, err := data.ReadExplorerMaps()
	if err != nil {
		return nil, err
	}
	signs, err := newSignTable()
	if err != nil {
		return nil, err
	}
	trials, err := spawner.LoadConfigs()
	if err != nil {
		return nil, err
	}
	placement, err := data.PlacementData()
	if err != nil {
		return nil, err
	}
	spears, err := loadKinetic()
	if err != nil {
		return nil, err
	}
	combat, err := loadCombat()
	if err != nil {
		return nil, err
	}
	flags, err := data.AllItemFlags()
	if err != nil {
		return nil, err
	}
	gs := s.h.game
	gs.commitSystems()
	if err := gs.loadBanners(); err != nil {
		return nil, err
	}
	g := gs.out
	*g = gameplay{
		eventLists:     gs.eventLists,
		tuning:         gs.tuning,
		breathable:     gs.breathable,
		shoulderRules:  gs.shoulderRules,
		combat:         combat,
		kinetic:        spears.kinetic,
		piercing:       spears.piercing,
		swing:          spears.swing,
		attackCooldown: spears.cooldown,
		sys:            gs.sys,
		itemLifetime:   gs.itemLifetime,
		enchants:       gs.enchants,
		enchantRules:   gs.enchantRules,
		effects:        gs.effects,
		potions:        gs.potions,
		blocks:         gs.blocks,
		mining:         m,
		durability:     bp.Items,
		fireResistant:  set(flags.FireResistant),
		handEquipped:   set(flags.HandEquipped),
		replaceables:   set(bp.Replaceable),
		notReplacedBy:  map[string]map[string]bool{},
		placement:      placement,
		explorers:      explorers,
		signs:          signs,
		trials:         trials,
		banners:        gs.banners,
		motives:        gs.motives,
		dropRules:      gs.dropRules,
		blockUses:      vanillaBlockUses(),
		itemUses:       vanillaItemUses(),
	}
	for name, by := range bp.NotReplacedBy {
		g.notReplacedBy[name] = set(by)
	}
	g.freezeEvents(gs.sets)
	g.freezeCustom(gs.custom)
	return g, nil
}

// freezeEvents puts every event's listeners in the order they run, once registration ends,
// their Global listeners' copies going through one queue.
func (g *gameplay) freezeEvents(sets []eventSet) {
	g.toGlobal = newGlobalQueue()
	for _, set := range sets {
		set.freeze(g.toGlobal)
		g.events = append(g.events, set)
	}
}
