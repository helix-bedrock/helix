package player

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix/block/sculk"
	"github.com/helix-bedrock/helix/game/aimassist"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/game/worldmap"

	"github.com/helix-bedrock/helix/command"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/connect"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/poi"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/server/pack"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// Level holds the level.dat values players need, copied once when the
// world opens so player goroutines never touch the world's level.dat.
type Level struct {
	Name string
	Seed int64
	// StartCount is level.dat's worldStartCount as this run of the server read it: the high
	// 32 bits of every entity unique ID handed out in this run (newUniqueID). A world BDS
	// has never started reads -1; each start saves one less.
	StartCount int64
	GameMode   int32
	// Difficulty is the difficulty the world opened with; Host.Difficulty is the live one.
	Difficulty int32
	Spawn      [3]int32
	Generator  int32
	// Surface is the Y a player stands on in a flat world, used while the
	// spawn has no height yet; 0 when unknown.
	Surface int32
	// Rules are the game rules the world opened with; Host.GameRules is the live ones.
	Rules gamerule.Rules
	// NoMobSpawning stops mobs spawning on their own whatever the domobspawning rule says.
	// Blocks that spawn mobs, such as monster spawners, still follow the rule.
	NoMobSpawning bool
	// NoCheats starts the world with cheats off: players can run only the commands BDS lets
	// them run then, such as /list, /tell and /kick. Host.SetCheats changes it.
	NoCheats bool
	// Achievements is whether players can earn achievements in this world while its cheats are off:
	// joining clients are then told so. Off, they are told achievements are disabled.
	Achievements bool
}

// HostConfig is what the server gives the players.
type HostConfig struct {
	Log       *slog.Logger
	Registry  *registry.Registry
	Overworld *world.Dimension
	// Nether and End are the other two dimensions; nil leaves them closed.
	Nether, End *world.Dimension
	// Portals are the server's portal blocks and records; nil turns portals off.
	Portals *portal.Portals
	// OnEnterEnd runs each time a player is placed in the End, by joining there or by any
	// dimension change (portal, command, respawn): the server builds the exit portal and
	// spawns the dragon the first time. It may run off the End's regions.
	OnEnterEnd func()
	// OnDragonDeath runs when an ender dragon's death has run its course, on its region:
	// the server opens the exit portal and the next gateway and places the egg the first
	// time. It returns the experience the dragon drops. Nil drops the definition's.
	OnDragonDeath func() int32
	// DragonXP returns the experience the fight's dragon drops in all, without ending the
	// fight: more for the first dragon than for later ones. Nil drops no experience while
	// the dragon dies, only what OnDragonDeath returns at the end.
	DragonXP func() int32
	// OnEndCrystalPlaced runs when a player places an end crystal in the End, on its region:
	// the dragon fight checks the exit portal for the four crystals that respawn the dragon.
	OnEndCrystalPlaced func()
	// OnEndCrystalGone runs when an end crystal in the End explodes, with its unique ID, on
	// its region: breaking one of the four respawn crystals stops the respawn.
	OnEndCrystalGone func(id int64)
	// EndLand reports whether the End's generator puts land in chunk (chunkX, chunkZ),
	// loaded or not: end gateways read it to find where a new gateway goes. Nil sees
	// land nowhere, so new gateways go as far out as they can and on islands they build.
	EndLand func(chunkX, chunkZ int32) bool
	Store   mcdb.PlayerStore
	// OnGameRules runs after each change of the game rules with the new ones, one change at a
	// time: the server hands them to the clock, the weather, fire and the dimensions.
	OnGameRules func(gamerule.Rules)
	// WorldStore holds the world's level keys, where maps are saved; nil keeps maps in
	// memory only.
	WorldStore mcdb.WorldStore
	Level      Level
	// ViewDistance is the largest view radius in chunks a player gets.
	ViewDistance int32
	// MaxPlayers is how many players may be online at once. Host.SetMaxPlayers changes it.
	MaxPlayers int
	// OnMaxPlayers runs after each change of the player limit, for the server list. Nil: none.
	OnMaxPlayers func()
	// Stop asks the server to shut down as it does normally, without waiting for it. Nil: it
	// cannot be stopped from here.
	Stop func()
	// Saves holds the world's files still for a backup (/save). Nil: there is no /save.
	Saves WorldSaver
	// Redstone is the numbers redstone runs by. Nil means BDS's.
	Redstone *circuit.Settings
	// Blocks is the ticker of every dimension, which /fill and /clone ask what a block does of its
	// own. Nil: nothing.
	Blocks world.BlockTicker
	// Farm is farming: bone meal, hoes, trampling and where crops may go. Nil turns them off.
	Farm *farm.Ticker
	// Fire is fire's ticker, which lightning asks where fire may go. Nil: lightning sets none.
	Fire *fire.Ticker
	// Liquids is water and lava, which the plugins hear flow and form. Nil: they hear none.
	Liquids *liquid.Liquids
	// OnPanic is told of a panic in a player's or the global goroutine, recovered so the
	// server can tell everyone and stop. Nil only logs it.
	OnPanic func(v any, stack []byte)
	// OnTick runs every server tick on the global goroutine, and must be quick.
	OnTick func()
	// OnPlayerPanic, if not nil, is told of a panic in one player's own work; true stops the server
	// as OnPanic does, instead of only disconnecting the player.
	OnPlayerPanic func(p *Player, v any, stack []byte) (stop bool)
	// Items stores big contents of items (shulker boxes of books) on their own, so items
	// keep only a reference (game/item). Nil keeps them in the items.
	Items ItemContents
	// TracePackets names packet types logged whole, both ways, at info level, such as
	// "Interact" (actor/player/debug_mob.go). Empty logs none.
	TracePackets []string
	// Operators is the server's operator list (permissions.json), which gives each joining
	// player its permission level; online players get a new level when it changes. Nil leaves
	// players at the level they were saved with.
	Operators *ops.List
	// Allowlist is the server's allowlist, for /allowlist and who may join a full server. Nil: none.
	Allowlist *allowlist.List
	// ReloadPacketLimits reads the packet limits' file again. Nil: there is none.
	ReloadPacketLimits func() error
	// DefaultPermission is the permission level of players joining for the first time: visitor,
	// member or operator. Nil means member.
	DefaultPermission *ops.Level
	// Scoreboard is the world's scoreboard, loaded from the world; nil starts an empty one
	// that is not saved.
	Scoreboard *scoreboard.Board
	// Packs are the behaviour packs the world runs with, the topmost first; nil for none.
	Packs pack.Stack
	// MobEvents are the world's mob event switches; nil has all of them on, unsaved.
	MobEvents *gamerule.MobEvents
	// TickingAreas are the world's ticking areas, held from HoldTickingAreas on; nil starts with none,
	// unsaved.
	TickingAreas *tickingarea.Areas
	// Schedule is what /schedule set to run later; nil starts empty, unsaved.
	Schedule *function.Schedule
}

// Host runs the players of one server: it admits them, owns the player
// list (on the global owner) and holds the frozen handlers and gameplay
// they run on.
type Host struct {
	// enchantIDs numbers enchanting tables' options.
	enchantIDs atomic.Uint32
	// soundHandles numbers the sounds that are stopped later.
	soundHandles atomic.Uint64
	// consoleHold is taken by the console command that holds dimensions (host_console.go).
	consoleHold sync.Mutex
	log         *slog.Logger
	onPanic     func(v any, stack []byte)
	onTick      func()
	// ticks is the Host's part in freezing and stepping the world's ticks (host_tickstate.go).
	ticks tickGate
	// onPlayerPanic is HostConfig.OnPlayerPanic.
	onPlayerPanic func(p *Player, v any, stack []byte) bool
	reg           *registry.Registry
	recipes       crafting.Book
	overworld     *world.Dimension
	nether, end   *world.Dimension
	portals       *portal.Portals
	// blocks is Config.Blocks.
	blocks     world.BlockTicker
	farm       *farm.Ticker
	onEnterEnd func()
	// onDragonDeath is Config.OnDragonDeath.
	onDragonDeath func() int32
	// dragonXP is Config.DragonXP.
	dragonXP func() int32
	// onEndCrystalPlaced is Config.OnEndCrystalPlaced; onEndCrystalGone Config.OnEndCrystalGone.
	onEndCrystalPlaced func()
	onEndCrystalGone   func(id int64)
	// endLand is HostConfig.EndLand.
	endLand     func(chunkX, chunkZ int32) bool
	playerStore mcdb.PlayerStore
	// held moves big contents of items to disk; nil without HostConfig.Items.
	held         *item.Writer
	level        Level
	viewDistance int32
	// maxPlayers is how many players may be online at once; maxPlayersCap is the most
	// SetMaxPlayers allows.
	maxPlayers    atomic.Int32
	maxPlayersCap int
	// onMaxPlayers, stopServer and saves are HostConfig's OnMaxPlayers, Stop and Saves.
	onMaxPlayers func()
	stopServer   func()
	saves        WorldSaver
	// mobEvents are the world's mob event switches, never nil.
	mobEvents *gamerule.MobEvents
	// ticking holds the world's ticking areas and their chunks.
	ticking tickingAreas
	// achievementsLost is whether the world lost its achievements while it was open.
	achievementsLost atomic.Bool
	// defaultLevel is the permission level of players joining for the first time.
	defaultLevel atomic.Uint32
	// noCheats is whether the world's cheats are off.
	noCheats atomic.Bool
	// projectileSpecs are what each kind of projectile does, read when first needed.
	projectileSpecs sync.Map
	// redstone is the numbers redstone runs by.
	redstone *circuit.Settings

	handlers handlers
	// trace is the packet types logged whole (HostConfig.TracePackets).
	trace packetTrace
	// commands are the server's commands, shared with the Setup they were registered on.
	commands *command.Manager
	game     *gameplay
	global   *global
	// connections works out the arms of fences and the like as they are placed.
	connections *connect.Table
	// attach is what holds torches, lanterns and ladders.
	attach *attach.Table
	// sculk is the block states sculk catalysts' charge spreads with.
	sculk *sculk.Blocks
	// circuits is what redstone answers for. Set before any player joins.
	circuits CircuitHooks
	// operators is HostConfig.Operators: the operator list; nil for none.
	operators *ops.List
	// allowlist and reloadPacketLimits are HostConfig's; nil for none.
	allowlist          *allowlist.List
	reloadPacketLimits func() error
	// packs is HostConfig.Packs. Never changed.
	packs pack.Stack
	// board is the world's scoreboard; its changes are sent to the players (host_scoreboard.go).
	board *scoreboard.Board
	// boards are the scoreboards watched for the players who see them.
	boards boardViews
	// belowName is the objective the world scoreboard's belowname slot shows, nil for
	// none; kept from the board's changes, which come in order (host_scoreboard.go).
	belowName atomic.Pointer[scoreboard.Objective]
	// clock is the world's time. Set before any player joins.
	clock *daytime.Clock
	// weather is the world's weather and chunkWeather what says where it rains; nil for none.
	// They are atomic: SetWeather sets them while the regions read them.
	weather      atomic.Pointer[weather.Weather]
	chunkWeather atomic.Pointer[weather.Ticker]
	// falling is how falling blocks land; nil lands nothing. Set before any player joins.
	falling *fall.Table
	// fire is fire's ticker, which lightning asks where fire may go; nil sets none.
	fire *fire.Ticker
	// liquids is water and lava; nil for none.
	liquids *liquid.Liquids
	// difficulty is the level's difficulty, 0 peaceful to 3 hard; /difficulty changes it.
	difficulty atomic.Int32
	// ruleSet is the game rules now, never nil; SetGameRules swaps in a changed copy. onRules
	// is told of each change, held in order by ruleMu.
	ruleSet atomic.Pointer[gamerule.Rules]
	ruleMu  sync.Mutex
	onRules func(gamerule.Rules)
	// movedSpawn is the world's spawn once SetWorldSpawn moved it, nil while Level.Spawn, the
	// one the world opened with, still stands.
	movedSpawn atomic.Pointer[[3]int32]
	// chests holds which blocks are chests and what lets them open.
	chests *chestTable
	// doubleSlabs is every double slab by its single one.
	doubleSlabs map[string]string
	// coppers knows the copper blocks' oxidation stages and wax.
	coppers *copper.Table
	// ores are the redstone ores, which light up when touched.
	ores blockuse.Ores
	// furnaces are BDS's fuel, experience and cook times.
	furnaces *container.FurnaceFacts
	// discs is the music discs by item name.
	discs map[string]data.MusicDisc
	// drops holds what each block drops.
	drops *loot.Table
	// entityLoot are the entity loot tables: mob death drops and equipment.
	entityLoot *loot.EntityTables
	// foods holds what each item does when eaten, from the items' own data.
	foods map[string]FoodItem
	// mobFoods are the foods as mobs eat them (mob.FoodEnv).
	mobFoods map[string]mob.Food
	// runtimeIDs numbers players' entities; stackIDs numbers item stacks
	// for the network, as BDS does with one counter for the whole server.
	runtimeIDs atomic.Uint64
	stackIDs   atomic.Int32
	// uniqueIDs is the last entity unique ID handed out (newUniqueID).
	uniqueIDs atomic.Uint64
	// storageIDs numbers storage items (bundles) for the network, BDS's dynamic
	// container IDs: one counter for the level, the first being 0.
	storageIDs atomic.Int32
	// mobs runs every mob from its entity definition.
	mobs *mob.Runtime
	// playerEvents is the events of the player's entity file (BDS's raid omen events), read
	// at boot, which /event entity runs on a player. Read only after boot.
	playerEvents map[string]struct{}
	// insomnia is after how many ticks without sleep phantoms may come to a player.
	insomnia int32
	// actorShapes are the families and boxes of the entity types, by type. Written at boot.
	actorShapes map[string]actorShape
	// propertySync is a SyncActorProperty for each mob type with client-synced properties,
	// sent on join (mob_props.go).
	propertySync []packet.Packet
	// sharedRaw caches the encoding of the packets every joiner gets alike.
	sharedRaw sharedRaw
	// poiTypes are the types of points of interest, pois the points of every open dimension
	// (host_poi.go). Set at boot.
	poiTypes *poi.Types
	pois     []poiDim
	// villages runs the villages of every dimension (mob_village.go).
	villages *villages
	// traders are when the wandering trader comes, by dimension (mob_trader.go). Set at boot.
	traders []*traders
	// raidGroups are the mobs of each wave of a raid.
	raidGroups raid.Groups
	// tradeTables are the trade tables by path; tradeIDs numbers trade offers for the
	// network (container_trade.go).
	tradeTables map[string]*trade.Table
	tradeIDs    atomic.Int32
	// spawning is the natural mob spawner; nil when its data did not load.
	spawning *spawning
	// mobScratch holds the mob runtime's entity scan buffers (mobScratch).
	mobScratch sync.Pool
	// maps is every loaded map; worldmap.Palette what blocks and biomes draw on them.
	maps *worldmap.Store
	// trackers are the lodestone tracking records compasses point by.
	trackers *trackDB
	// structures are the saved structures structure blocks and /structure share.
	structures *structureStore
	// queue holds the structure loads that are not finished.
	queue structureQueue
	// aimAssist is what aim assist aims at.
	aimAssist *aimassist.Table
	// dialogues are the scenes NPCs show.
	dialogues dialogues
	// functions are the world's functions and what runs them.
	functions  functionQueue
	mapPalette *worldmap.Palette
	// globalTicks counts the global owner's ticks, for saving maps.
	globalTicks uint64
	// tuning is the live value of every Tune.
	tuning *tuningOver
	wg     sync.WaitGroup
}

// newUniqueID hands out the next entity unique ID as BDS's level does: the start count
// in the high 32 bits and one counter for every entity in the low ones, counted up before
// it is taken, so the first player in a world BDS never started is -4294967295. A saved
// entity keeps the ID it was saved with. Runs: anywhere.
func (s *Host) newUniqueID() int64 { return int64(s.uniqueIDs.Add(1)) } //nolint:gosec // the ID's bits

// NewHost freezes setup and returns the Host that runs players with it.
// Close stops it.
func NewHost(conf HostConfig, setup *Setup) (*Host, error) {
	g, err := setup.freezeGameplay()
	if err != nil {
		return nil, fmt.Errorf("player: gameplay: %w", err)
	}
	t, err := loadHostTables(conf.Registry)
	if err != nil {
		return nil, err
	}
	if conf.Redstone == nil {
		conf.Redstone = circuit.NewSettings(circuit.DefaultConfig())
	}
	h := &Host{
		log:     conf.Log,
		trace:   newPacketTrace(conf.TracePackets),
		onPanic: conf.OnPanic,
		onTick:  conf.OnTick,

		onPlayerPanic:      conf.OnPlayerPanic,
		reg:                conf.Registry,
		aimAssist:          aimassist.NewTable(conf.Registry.CameraAimAssist),
		overworld:          conf.Overworld,
		nether:             conf.Nether,
		end:                conf.End,
		portals:            conf.Portals,
		onEnterEnd:         conf.OnEnterEnd,
		onDragonDeath:      conf.OnDragonDeath,
		dragonXP:           conf.DragonXP,
		onEndCrystalPlaced: conf.OnEndCrystalPlaced,
		onEndCrystalGone:   conf.OnEndCrystalGone,
		endLand:            conf.EndLand,
		playerStore:        conf.Store,
		level:              conf.Level,
		viewDistance:       conf.ViewDistance,
		maxPlayersCap:      max(conf.MaxPlayers, maxConnections),
		onMaxPlayers:       conf.OnMaxPlayers,
		stopServer:         conf.Stop,
		saves:              conf.Saves,
		redstone:           conf.Redstone,
		blocks:             conf.Blocks,
		farm:               conf.Farm,
		fire:               conf.Fire,
		liquids:            conf.Liquids,
		handlers:           setup.freeze(),
		commands:           setup.h.commands,
		game:               g,
		connections:        t.connections,
		attach:             t.attach,
		sculk:              sculk.NewBlocks(conf.Registry.Blocks),
		chests:             t.chests,
		doubleSlabs:        newDoubleSlabs(conf.Registry.Blocks),
		coppers:            copper.NewTable(conf.Registry.Blocks),
		ores:               blockuse.OresOf(conf.Registry.Blocks),
		furnaces:           t.furnaces,
		discs:              t.discs,
		drops:              t.drops,
		entityLoot:         t.entityLoot,
		foods:              item.Foods(conf.Registry.Items),
		operators:          conf.Operators,
		allowlist:          conf.Allowlist,
		reloadPacketLimits: conf.ReloadPacketLimits,
		packs:              conf.Packs,
	}
	h.mobFoods = mobFoodTable(h.foods)
	if h.mapPalette, err = worldmap.LoadPalette(conf.Registry); err != nil {
		return nil, err
	}
	h.maps = worldmap.NewStore(conf.WorldStore, h.log)
	h.trackers = newTrackDB(conf.WorldStore)
	h.structures = newStructureStore(conf.WorldStore)
	if conf.Items != nil {
		h.held = item.NewWriter(conf.Items, h.log)
	}
	h.maxPlayers.Store(int32(conf.MaxPlayers)) //nolint:gosec // a player count
	h.noCheats.Store(conf.Level.NoCheats)
	h.defaultLevel.Store(uint32(PermissionMember))
	if conf.DefaultPermission != nil {
		h.defaultLevel.Store(uint32(*conf.DefaultPermission))
	}
	h.global = newGlobal(h.panicked)
	if g.toGlobal != nil {
		g.toGlobal.start(h.global.run)
	}
	if h.mobEvents = conf.MobEvents; h.mobEvents == nil {
		h.mobEvents, _ = gamerule.LoadMobEvents(nil)
	}
	h.setUpScoreboard(conf.Scoreboard, conf.Overworld, conf.Nether, conf.End)
	h.setUpTickingAreas(conf.TickingAreas)
	h.startStructureQueue()
	h.setUpFunctions(conf.Schedule)
	h.setUpCommands()
	if h.operators != nil {
		h.operators.OnChange(h.operatorsChanged)
	}
	for _, c := range g.changes() {
		c.Run()
	}
	setup.h.owners.OnChange(g.refreshPlugins)
	h.setUpMobs()
	h.commands.SetEnumOptions(command.EnumEntityProperty, h.entityProperties())
	h.commands.SetEnumOptions(command.EnumEntityEvents, h.entityEvents())
	h.difficulty.Store(conf.Level.Difficulty)
	h.onRules = conf.OnGameRules
	h.ruleSet.Store(&conf.Level.Rules)
	h.uniqueIDs.Store(uint64(uint32(conf.Level.StartCount)) << 32) //nolint:gosec // the low 32 bits are the ID's high half, as BDS takes them
	h.tuning = newTuningOver(g.tuning)
	setup.h.owners.OnChange(h.tuning.server.Refresh)
	setup.h.owners.OnChange(h.refreshVisibility)
	h.setUpPOI()
	h.setUpTraders()
	h.hookDimensions()
	h.hookBlockChanges()
	h.global.run(func() {
		h.global.tick = h.globalTick
		if h.overworld != nil {
			h.global.length = h.overworld.TickLength
		}
	})
	return h, nil
}

// hostTables are the block and item tables a Host loads from data when it is made.
type hostTables struct {
	connections *connect.Table
	attach      *attach.Table
	chests      *chestTable
	furnaces    *container.FurnaceFacts
	discs       map[string]data.MusicDisc
	drops       *loot.Table
	entityLoot  *loot.EntityTables
}

// loadHostTables loads the tables a Host reads its blocks' and items' behaviour from.
func loadHostTables(reg *registry.Registry) (t hostTables, err error) {
	if t.connections, err = connect.New(reg.Blocks); err != nil {
		return t, fmt.Errorf("player: connections: %w", err)
	}
	if t.attach, err = attach.New(reg.Blocks); err != nil {
		return t, fmt.Errorf("player: attached blocks: %w", err)
	}
	if t.discs, err = loadDiscs(); err != nil {
		return t, err
	}
	if t.chests, err = newChestTable(reg.Blocks); err != nil {
		return t, fmt.Errorf("player: chests: %w", err)
	}
	if t.drops, err = loot.New(); err != nil {
		return t, fmt.Errorf("player: drops: %w", err)
	}
	if t.entityLoot, err = loot.NewEntityTables(); err != nil {
		return t, fmt.Errorf("player: entity loot: %w", err)
	}
	if t.furnaces, err = container.LoadFurnaceFacts(); err != nil {
		return t, fmt.Errorf("player: furnaces: %w", err)
	}
	return t, nil
}

// hookDimensions has every open dimension load its saved entities and run its block
// entities through the Host (Nether fortress spawners and bastion chests included).
func (h *Host) hookDimensions() {
	for _, d := range []*world.Dimension{h.overworld, h.nether, h.end} {
		if d != nil {
			d.SetEntityLoader(h.loadEntity)
			d.SetEntityLook(h.lookAtEntity)
			d.SetChunkHooks(h.chunkHooks())
			d.SetBlockEntities(chestEntities{s: h})
		}
	}
}

// Admit takes a connection that finished the login and plays it until it
// leaves, on its own goroutine. The duplicate and full checks run again on
// the global owner, which owns the player list, because two logins of the
// same player, or for the last free slot, may pass the login at once.
// changed runs when the player count changed. Runs: anywhere.
func (h *Host) Admit(c *network.Conn, changed func()) {
	id, err := uuid.Parse(c.Identity().Identity)
	if err != nil {
		// A NetherNet close waits for the client to acknowledge it, and this is the one
		// goroutine every join goes through.
		go h.refuse(c, packet.DisconnectReasonNotAuthenticated)
		return
	}
	p := h.newPlayer(c, id)
	var dup, full bool
	h.global.call(func() { dup, full = h.admit(p) })
	switch {
	case dup:
		go h.refuse(c, packet.DisconnectReasonServerIdConflict)
		return
	case full:
		go h.refuse(c, packet.DisconnectReasonServerFull)
		return
	}
	h.log.Info("Player connected", "name", p.name, "xuid", p.xuid, "addr", c.RemoteAddr())
	changed()
	h.wg.Add(1)
	go h.run(p, changed)
}

// run plays an admitted player until it leaves, then takes it off the player list and
// closes its connection. It is the player's goroutine.
func (h *Host) run(p *Player, changed func()) {
	defer h.playerDone()
	h.playOne(p)
	p.left.Store(true)
	h.global.call(func() { h.global.leave(p) })
	if err := p.conn.Close(); err != nil && !isClosed(err) {
		h.log.Debug("close connection", "name", p.name, "err", err)
	}
	h.log.Info("Player disconnected", "name", p.name, "xuid", p.xuid)
	changed()
}

// playOne plays p. A panic in it ends only p's stay.
func (h *Host) playOne(p *Player) {
	defer p.guard()
	p.play()
}

// guard is deferred around what runs for one player only: a panic there disconnects that player
// and nobody else, so a packet that finds a mistake cannot stop the server. Panics in what players
// share still stop it.
func (p *Player) guard() {
	v := recover()
	if v == nil {
		return
	}
	stack := debug.Stack()
	if p.s.onPlayerPanic != nil && p.s.onPlayerPanic(p, v, stack) {
		p.s.panicked(v, stack)
		return
	}
	if p.broken.Swap(true) {
		p.s.log.Error("Player panicked again while leaving", "name", p.name, "panic", v, "stack", string(stack))
		return
	}
	p.s.log.Error("Player panicked; disconnecting them", "name", p.name, "xuid", p.xuid, "panic", v, "stack", string(stack))
	if p.conn != nil {
		// A close may wait for the client, and this may be a region's tick.
		go p.s.refuse(p.conn, packet.DisconnectReasonUnrecoverableError)
	}
}

// playerDone is deferred by a player's goroutine: it recovers a panic and marks the
// goroutine finished for Close.
func (h *Host) playerDone() {
	if v := recover(); v != nil {
		h.panicked(v, debug.Stack())
	}
	h.wg.Done()
}

// admit puts p on the player list unless a player with its identity is already
// online or the server is full, and says which. Global owner only.
func (h *Host) admit(p *Player) (dup, full bool) {
	_, dup = h.global.players[p.uuid]
	full = len(h.global.players) >= h.MaxPlayers() && !h.joinsFull(p)
	if !dup && !full {
		h.global.add(p)
	}
	return dup, full
}

// refuse disconnects a connection that is not let in.
func (h *Host) refuse(c *network.Conn, reason int32) {
	if err := c.Disconnect(reason, ""); err != nil && !isClosed(err) {
		h.log.Debug("refuse player", "name", c.Identity().DisplayName, "err", err)
	}
}

// Online returns the players online, as of the global owner's last change.
// Runs: anywhere.
func (h *Host) Online() []*Player { return h.global.online() }

// Find returns the online player with the identity UUID id. Runs:
// anywhere.
func (h *Host) Find(id uuid.UUID) (*Player, bool) {
	for _, p := range h.global.online() {
		if p.uuid == id {
			return p, true
		}
	}
	return nil, false
}

// MaxPlayers is how many players may be online at once. Runs: anywhere.
func (h *Host) MaxPlayers() int { return int(h.maxPlayers.Load()) }

// MobEvents are the world's mob events, which /mobevent turns off and on. Runs: anywhere.
func (h *Host) MobEvents() *gamerule.MobEvents { return h.mobEvents }

// Broadcast sends a packet to every player online. Runs: anywhere.
func (h *Host) Broadcast(pk packet.Packet) {
	for _, p := range h.global.online() {
		p.sendNow(pk)
	}
}

// Kick sends every player online a disconnect with reason and closes their connections,
// without waiting for anything to tick. It returns once each disconnect was delivered or its
// connection gave up waiting (a NetherNet close waits for the client to acknowledge it), all
// players at the same time. Runs: anywhere.
func (h *Host) Kick(reason int32) {
	var wg sync.WaitGroup
	for _, p := range h.global.online() {
		wg.Go(func() { h.refuse(p.conn, reason) })
	}
	wg.Wait()
}

// panicked passes a recovered panic to OnPanic, or logs it.
func (h *Host) panicked(v any, stack []byte) {
	if h.onPanic != nil {
		h.onPanic(v, stack)
		return
	}
	h.log.Error("Player goroutine panicked", "panic", v, "stack", string(stack))
}

// Close disconnects every player with reason, waits for them to be saved
// and stops the global owner.
func (h *Host) Close(reason int32) {
	h.Kick(reason)
	h.wg.Wait()
	h.functions.close()
	h.global.close()
	h.maps.Save()
	h.saveVillages()
	h.saveTraders()
	h.savePOIs()
	h.held.Stop()
}

// isClosed reports whether err only says the connection was closed.
func isClosed(err error) bool {
	return errors.Is(err, net.ErrClosed) || errors.Is(err, conn.ErrClosed) || errors.Is(err, os.ErrDeadlineExceeded)
}
